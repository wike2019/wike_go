import { computed, markRaw, reactive, ref, shallowRef } from 'vue'
import { ElMessage } from 'element-plus'
import { getMeetingTicket, meetingSocketUrl } from '@/api/meeting'
import type {
  ChatMessage,
  MediaState,
  MeetingPeer,
  MeetingRoom,
  ServerMessage,
  SignalPayload,
} from '@/types/meeting'

export type MeetingStatus = 'idle' | 'connecting' | 'joined' | 'reconnecting' | 'closed'

export interface RemotePeer extends MeetingPeer {
  /** 按 MediaStream.id 保存收到的流，结合 state 中的 streamId/screenStreamId 区分摄像头和屏幕 */
  streams: Record<string, MediaStream>
  /** 同一个流上新增轨道时递增，通知视频元素重新绑定 */
  trackVersion: number
  connection: RTCPeerConnectionState
}

type SenderKind = 'audio' | 'camera' | 'screen'

interface Link {
  pc: RTCPeerConnection
  /** perfect negotiation：双方同时发起 offer 时，polite 一方回退并接受对方的 offer */
  polite: boolean
  makingOffer: boolean
  ignoreOffer: boolean
  senders: Partial<Record<SenderKind, RTCRtpSender>>
  /** 串行处理信令，避免 candidate 早于 remote description 被处理 */
  queue: Promise<void>
}

const MAX_RECONNECT = 3

const AUDIO_CONSTRAINTS: MediaTrackConstraints = {
  echoCancellation: true,
  noiseSuppression: true,
  autoGainControl: true,
}

const CAMERA_CONSTRAINTS: MediaTrackConstraints = {
  width: { ideal: 640 },
  height: { ideal: 360 },
  frameRate: { ideal: 24, max: 30 },
}

/** 全连接模式下每人需向其余每人各推一路视频，人数越多单路码率越低 */
function cameraBitrate(remoteCount: number) {
  if (remoteCount <= 2) return 800_000
  if (remoteCount <= 5) return 500_000
  return 300_000
}

const SCREEN_BITRATE = 1_500_000

export function mediaErrorMessage(err: unknown, device: string): string {
  const name = err instanceof DOMException ? err.name : ''
  if (!window.isSecureContext) return `当前页面不是 HTTPS 或 localhost，浏览器禁止使用${device}`
  if (name === 'NotAllowedError') return `未获得${device}权限，请在浏览器地址栏中允许访问`
  if (name === 'NotFoundError') return `未检测到可用的${device}`
  if (name === 'NotReadableError') return `${device}被其他程序占用`
  return `无法使用${device}：${err instanceof Error ? err.message : String(err)}`
}

export function useMeeting() {
  const status = ref<MeetingStatus>('idle')
  const closedReason = ref('')
  const room = ref<MeetingRoom>()
  const self = ref<MeetingPeer>()
  const peers = ref<RemotePeer[]>([])
  const messages = ref<ChatMessage[]>([])
  const local = reactive({ audio: false, video: false, screen: false })

  // 两个流对象在整场会议中保持不变，id 作为 msid 告知对方哪一路是摄像头、哪一路是屏幕
  const localStream = shallowRef(markRaw(new MediaStream()))
  const screenStream = shallowRef(markRaw(new MediaStream()))
  /** 本地摄像头轨道变化时递增，通知预览元素重新绑定 */
  const localVersion = ref(0)

  let roomId = ''
  let ws: WebSocket | undefined
  let iceServers: RTCIceServer[] = []
  let micTrack: MediaStreamTrack | undefined
  let cameraTrack: MediaStreamTrack | undefined
  let screenTrack: MediaStreamTrack | undefined
  let reconnectAttempts = 0
  let reconnectTimer: ReturnType<typeof setTimeout> | undefined
  let chatSeq = 0
  let generation = 0
  let ticketCtrl = new AbortController()
  let micPending: number | undefined
  let cameraPending: number | undefined
  let screenPending: number | undefined
  const links = new Map<string, Link>()

  function isCurrent(expected: number) {
    return expected === generation && status.value !== 'closed'
  }

  function acceptStream(stream: MediaStream, expected: number) {
    if (isCurrent(expected)) return true
    stream.getTracks().forEach((track) => track.stop())
    return false
  }

  const screenSharer = computed(() => {
    if (local.screen) return self.value
    return peers.value.find((p) => p.state.screen && p.streams[p.state.screenStreamId])
  })

  function localState(): MediaState {
    return {
      audio: local.audio,
      video: local.video,
      screen: local.screen,
      streamId: localStream.value.id,
      screenStreamId: screenStream.value.id,
    }
  }

  function send(msg: object) {
    if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify(msg))
  }

  function sendState() {
    send({ type: 'state', data: localState() })
  }

  function findPeer(id: string) {
    return peers.value.find((p) => p.id === id)
  }

  // ---------- 本地媒体 ----------

  async function enableMic() {
    const expected = generation
    if (!isCurrent(expected) || micPending === expected) return
    micPending = expected
    try {
      if (!micTrack) {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: AUDIO_CONSTRAINTS })
        if (!acceptStream(stream, expected)) return
        micTrack = stream.getAudioTracks()[0]
        localStream.value.addTrack(micTrack)
        syncAllTracks()
      }
      micTrack.enabled = true
      local.audio = true
      sendState()
    } finally {
      if (micPending === expected) micPending = undefined
    }
  }

  /** 静音只关闭轨道输出，不释放设备，恢复时无需重新协商 */
  function muteMic() {
    if (micTrack) micTrack.enabled = false
    local.audio = false
    sendState()
  }

  async function toggleMic() {
    const expected = generation
    try {
      if (local.audio) muteMic()
      else await enableMic()
    } catch (err) {
      if (isCurrent(expected)) ElMessage.error(mediaErrorMessage(err, '麦克风'))
    }
  }

  async function enableCamera() {
    const expected = generation
    if (!isCurrent(expected) || cameraTrack || cameraPending === expected) return
    cameraPending = expected
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ video: CAMERA_CONSTRAINTS })
      if (!acceptStream(stream, expected)) return
      cameraTrack = stream.getVideoTracks()[0]
      localStream.value.addTrack(cameraTrack)
      local.video = true
      localVersion.value++
      syncAllTracks()
      sendState()
    } finally {
      if (cameraPending === expected) cameraPending = undefined
    }
  }

  /** 关闭摄像头时释放设备（摄像头指示灯熄灭），发送端置空而不移除，再次开启时无需重新协商 */
  function disableCamera() {
    if (cameraTrack) {
      cameraTrack.stop()
      localStream.value.removeTrack(cameraTrack)
      cameraTrack = undefined
    }
    local.video = false
    localVersion.value++
    syncAllTracks()
    sendState()
  }

  async function toggleCamera() {
    const expected = generation
    try {
      if (local.video) disableCamera()
      else await enableCamera()
    } catch (err) {
      if (isCurrent(expected)) ElMessage.error(mediaErrorMessage(err, '摄像头'))
    }
  }

  async function startScreen() {
    const expected = generation
    if (!isCurrent(expected) || screenTrack || screenPending === expected) return
    const other = peers.value.find((p) => p.state.screen)
    if (other) {
      ElMessage.warning(`${other.name} 正在共享屏幕`)
      return
    }
    if (!navigator.mediaDevices?.getDisplayMedia) {
      ElMessage.error('当前浏览器不支持屏幕共享')
      return
    }
    let stream: MediaStream
    screenPending = expected
    try {
      stream = await navigator.mediaDevices.getDisplayMedia({ video: { frameRate: { ideal: 15, max: 30 } }, audio: false })
    } catch (err) {
      // 用户在选择窗口中点了取消
      if (err instanceof DOMException && err.name === 'NotAllowedError') return
      if (isCurrent(expected)) ElMessage.error(mediaErrorMessage(err, '屏幕共享'))
      return
    } finally {
      if (screenPending === expected) screenPending = undefined
    }
    if (!acceptStream(stream, expected)) return
    screenTrack = stream.getVideoTracks()[0]
    screenTrack.contentHint = 'detail'
    // 用户通过浏览器自带的“停止共享”按钮结束时
    const track = screenTrack
    screenTrack.addEventListener('ended', () => {
      if (isCurrent(expected) && screenTrack === track) stopScreen()
    })
    screenStream.value.addTrack(screenTrack)
    local.screen = true
    syncAllTracks()
    sendState()
  }

  function stopScreen() {
    if (!screenTrack) return
    screenTrack.stop()
    screenStream.value.removeTrack(screenTrack)
    screenTrack = undefined
    local.screen = false
    syncAllTracks()
    sendState()
  }

  function toggleScreen() {
    if (local.screen) stopScreen()
    else startScreen()
  }

  // ---------- WebRTC 连接 ----------

  function createLink(peer: RemotePeer): Link {
    const pc = new RTCPeerConnection({ iceServers })
    const link: Link = {
      pc,
      polite: (self.value?.id ?? '') > peer.id,
      makingOffer: false,
      ignoreOffer: false,
      senders: {},
      queue: Promise.resolve(),
    }
    const signal = (data: SignalPayload) => send({ type: 'signal', to: peer.id, data })

    pc.onnegotiationneeded = async () => {
      try {
        link.makingOffer = true
        await pc.setLocalDescription()
        if (pc.localDescription) signal({ description: pc.localDescription.toJSON() })
      } catch (err) {
        console.warn('[meeting] negotiation failed', err)
      } finally {
        link.makingOffer = false
      }
    }
    pc.onicecandidate = ({ candidate }) => {
      if (candidate) signal({ candidate: candidate.toJSON() })
    }
    pc.ontrack = ({ streams }) => {
      const target = findPeer(peer.id)
      const stream = streams[0]
      if (!target || !stream) return
      target.streams[stream.id] = markRaw(stream)
      target.trackVersion++
    }
    pc.onconnectionstatechange = () => {
      const target = findPeer(peer.id)
      if (target) target.connection = pc.connectionState
      if (pc.connectionState === 'failed') pc.restartIce()
      if (pc.connectionState === 'connected') applyBitrates(link)
    }

    links.set(peer.id, link)
    syncTracks(link)
    return link
  }

  function handleSignal(from: string, data: SignalPayload) {
    const link = links.get(from)
    if (!link) return
    link.queue = link.queue
      .then(async () => {
        const { pc } = link
        if ('description' in data) {
          const description = data.description
          const collision = description.type === 'offer' && (link.makingOffer || pc.signalingState !== 'stable')
          link.ignoreOffer = !link.polite && collision
          if (link.ignoreOffer) return
          await pc.setRemoteDescription(description)
          if (description.type === 'offer') {
            await pc.setLocalDescription()
            if (pc.localDescription) send({ type: 'signal', to: from, data: { description: pc.localDescription.toJSON() } })
          }
        } else if ('candidate' in data) {
          try {
            await pc.addIceCandidate(data.candidate)
          } catch (err) {
            if (!link.ignoreOffer) throw err
          }
        }
      })
      .catch((err) => console.warn('[meeting] signal failed', err))
  }

  /** 让发送端与本地轨道保持一致：首次出现的轨道 addTrack（触发协商），之后只替换轨道 */
  function syncTracks(link: Link) {
    const desired: Record<SenderKind, [MediaStreamTrack | undefined, MediaStream]> = {
      audio: [micTrack, localStream.value],
      camera: [cameraTrack, localStream.value],
      screen: [screenTrack, screenStream.value],
    }
    for (const kind of Object.keys(desired) as SenderKind[]) {
      const [track, stream] = desired[kind]
      const sender = link.senders[kind]
      if (sender) {
        if (sender.track !== (track ?? null)) sender.replaceTrack(track ?? null).catch(() => undefined)
      } else if (track) {
        link.senders[kind] = link.pc.addTrack(track, stream)
      }
    }
    applyBitrates(link)
  }

  function syncAllTracks() {
    links.forEach(syncTracks)
  }

  function applyBitrates(link: Link) {
    const limits: Partial<Record<SenderKind, number>> = {
      camera: cameraBitrate(links.size),
      screen: SCREEN_BITRATE,
    }
    for (const [kind, maxBitrate] of Object.entries(limits) as [SenderKind, number][]) {
      const sender = link.senders[kind]
      if (!sender) continue
      const params = sender.getParameters()
      // 协商完成前 encodings 可能为空，连接建立后会再次设置
      if (!params.encodings?.length || params.encodings[0].maxBitrate === maxBitrate) continue
      params.encodings[0].maxBitrate = maxBitrate
      sender.setParameters(params).catch(() => undefined)
    }
  }

  function addPeer(info: MeetingPeer) {
    removePeer(info.id)
    peers.value.push({ ...info, streams: {}, trackVersion: 0, connection: 'new' })
    createLink(findPeer(info.id)!)
    links.forEach(applyBitrates)
  }

  function removePeer(id: string) {
    links.get(id)?.pc.close()
    links.delete(id)
    peers.value = peers.value.filter((p) => p.id !== id)
  }

  function closeLinks() {
    links.forEach((link) => link.pc.close())
    links.clear()
    peers.value = []
  }

  // ---------- 信令 ----------

  function onMessage(msg: ServerMessage) {
    switch (msg.type) {
      case 'welcome':
        closeLinks()
        room.value = msg.data.room
        self.value = msg.data.self
        status.value = 'joined'
        reconnectAttempts = 0
        sendState()
        msg.data.peers.forEach(addPeer)
        break
      case 'join':
        addPeer(msg.data)
        break
      case 'leave':
        removePeer(msg.from)
        links.forEach(applyBitrates)
        break
      case 'signal':
        handleSignal(msg.from, msg.data)
        break
      case 'state': {
        const peer = findPeer(msg.from)
        if (peer) peer.state = msg.data
        break
      }
      case 'chat':
        messages.value.push({
          id: ++chatSeq,
          from: msg.from,
          name: msg.data.name,
          text: msg.data.text,
          time: msg.data.time,
          self: msg.from === self.value?.id,
        })
        break
      case 'screen-denied':
        ElMessage.warning(msg.data.msg)
        stopScreen()
        break
      case 'error':
        ElMessage.error(msg.data.msg)
        break
      case 'rejected':
      case 'kicked':
      case 'ended':
        close(msg.data.msg)
        break
    }
  }

  async function connect(expected: number) {
    if (!isCurrent(expected)) return
    const { ticket, iceServers: servers } = await getMeetingTicket(roomId, ticketCtrl.signal)
    if (!isCurrent(expected)) return
    iceServers = servers
    const socket = new WebSocket(meetingSocketUrl(ticket))
    ws = socket
    socket.onmessage = (event) => {
      if (!isCurrent(expected) || ws !== socket) return
      try {
        onMessage(JSON.parse(event.data) as ServerMessage)
      } catch (err) {
        console.warn('[meeting] bad message', err)
      }
    }
    socket.onclose = () => {
      if (ws !== socket || !isCurrent(expected)) return
      ws = undefined
      scheduleReconnect(expected)
    }
  }

  /** 信令断开后重连，成功后服务端会下发新的 welcome，与其他人重新建立连接 */
  function scheduleReconnect(expected: number) {
    if (!isCurrent(expected)) return
    closeLinks()
    if (reconnectAttempts >= MAX_RECONNECT) {
      close('与会议服务器的连接已断开')
      return
    }
    status.value = 'reconnecting'
    const delay = 1000 * 2 ** reconnectAttempts++
    reconnectTimer = setTimeout(() => {
      connect(expected).catch(() => scheduleReconnect(expected))
    }, delay)
  }

  /** 先获取音视频设备再换取入会凭证，避免用户在权限弹窗停留过久导致凭证过期 */
  async function join(id: string, options: { audio: boolean; video: boolean }) {
    if (status.value === 'connecting' || status.value === 'joined' || status.value === 'reconnecting') return
    const expected = ++generation
    ticketCtrl = new AbortController()
    roomId = id
    status.value = 'connecting'
    closedReason.value = ''
    if (options.audio) await enableMic().catch((err) => {
      if (isCurrent(expected)) ElMessage.warning(mediaErrorMessage(err, '麦克风'))
    })
    if (!isCurrent(expected)) return
    if (options.video) await enableCamera().catch((err) => {
      if (isCurrent(expected)) ElMessage.warning(mediaErrorMessage(err, '摄像头'))
    })
    if (!isCurrent(expected)) return
    try {
      await connect(expected)
    } catch (err) {
      if (!isCurrent(expected)) return
      close('')
      throw err
    }
  }

  function sendChat(text: string) {
    const trimmed = text.trim()
    if (!trimmed) return false
    send({ type: 'chat', data: { text: trimmed } })
    return true
  }

  /** 主持人结束会议，服务端会通知所有人（包括自己）会议已结束 */
  function endForAll() {
    send({ type: 'end' })
  }

  function close(reason = '') {
    if (status.value === 'closed') return
    generation++
    ticketCtrl.abort()
    status.value = 'closed'
    closedReason.value = reason
    clearTimeout(reconnectTimer)
    const socket = ws
    ws = undefined
    socket?.close(1000)
    closeLinks()
    for (const stream of [localStream.value, screenStream.value]) stream.getTracks().forEach((track) => track.stop())
    micTrack = cameraTrack = screenTrack = undefined
    localStream.value = markRaw(new MediaStream())
    screenStream.value = markRaw(new MediaStream())
    local.audio = local.video = local.screen = false
  }

  return {
    status,
    closedReason,
    room,
    self,
    peers,
    messages,
    local,
    localStream,
    screenStream,
    localVersion,
    screenSharer,
    join,
    close,
    endForAll,
    toggleMic,
    toggleCamera,
    toggleScreen,
    sendChat,
  }
}
