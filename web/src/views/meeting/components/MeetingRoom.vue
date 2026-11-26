<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  ChatDotRound,
  CopyDocument,
  FullScreen,
  Microphone,
  Monitor,
  Mute,
  SwitchButton,
  User,
  VideoCamera,
  VideoPause,
} from '@element-plus/icons-vue'
import { getMeetingRoom } from '@/api/meeting'
import { useMeeting, type RemotePeer } from '@/composables/useMeeting'
import { useSpeaking } from '@/composables/useSpeaking'
import { formatRoomId, type MeetingRoom } from '@/types/meeting'
import ChatPanel from './ChatPanel.vue'
import VideoTile from './VideoTile.vue'
import { copyText, loadJoinPrefs, saveJoinPrefs, type JoinPrefs } from '@/utils/meeting'

const props = defineProps<{ roomId: string; autoJoin?: JoinPrefs | null }>()
const emit = defineEmits<{ leave: [] }>()

const meeting = useMeeting()
const { status, closedReason, room, self, peers, messages, local, localStream, localVersion, screenSharer } = meeting

const preview = ref<MeetingRoom>()
const previewError = ref('')
const prefs = ref<JoinPrefs>(loadJoinPrefs())
const joining = ref(false)
const panel = ref<'members' | 'chat' | null>(null)
const unread = ref(0)
const stage = ref<HTMLElement>()
const fullscreen = ref(false)
const elapsed = ref(0)
let clock: ReturnType<typeof setInterval> | undefined

const inMeeting = computed(() => status.value === 'joined' || status.value === 'reconnecting')
const memberCount = computed(() => peers.value.length + (self.value ? 1 : 0))
const isHost = computed(() => !!self.value?.isHost)

function cameraStream(peer: RemotePeer) {
  return peer.streams[peer.state.streamId] ?? null
}

interface Tile {
  key: string
  stream: MediaStream | null
  name: string
  isSelf: boolean
  isHost: boolean
  videoOn: boolean
  audioOn: boolean
  version: number
  connection?: RTCPeerConnectionState
}

const tiles = computed<Tile[]>(() => {
  const list: Tile[] = []
  if (self.value) {
    list.push({
      key: self.value.id,
      stream: localStream.value,
      name: self.value.name,
      isSelf: true,
      isHost: self.value.isHost,
      videoOn: local.video,
      audioOn: local.audio,
      version: localVersion.value,
    })
  }
  for (const p of peers.value) {
    list.push({
      key: p.id,
      stream: cameraStream(p),
      name: p.name,
      isSelf: false,
      isHost: p.isHost,
      videoOn: p.state.video && !!cameraStream(p),
      audioOn: p.state.audio,
      version: p.trackVersion,
      connection: p.connection,
    })
  }
  return list
})

const remoteScreen = computed(() => {
  const sharer = screenSharer.value
  if (!sharer || sharer.id === self.value?.id) return null
  const peer = sharer as RemotePeer
  return { name: peer.name, stream: peer.streams[peer.state.screenStreamId] ?? null, version: peer.trackVersion }
})

/** 宫格列数：1人1列，2-4人2列，5-9人3列，10人4列 */
const gridStyle = computed(() => {
  const n = tiles.value.length
  const cols = n <= 1 ? 1 : n <= 4 ? 2 : n <= 9 ? 3 : 4
  return { gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`, gridTemplateRows: `repeat(${Math.ceil(n / cols)}, minmax(0, 1fr))` }
})

const speakingSources = computed(() => {
  const sources: Record<string, MediaStream | null> = {}
  if (self.value) sources[self.value.id] = localStream.value
  for (const p of peers.value) sources[p.id] = cameraStream(p)
  return sources
})
const speaking = useSpeaking(speakingSources)

const elapsedText = computed(() => {
  const s = elapsed.value
  const pad = (v: number) => String(v).padStart(2, '0')
  return `${pad(Math.floor(s / 3600))}:${pad(Math.floor((s % 3600) / 60))}:${pad(s % 60)}`
})

async function loadPreview() {
  previewError.value = ''
  try {
    preview.value = await getMeetingRoom(props.roomId)
  } catch (err) {
    previewError.value = err instanceof Error ? err.message : '会议不存在或已结束'
  }
}

async function join(options: JoinPrefs) {
  saveJoinPrefs(options)
  joining.value = true
  elapsed.value = 0
  try {
    await meeting.join(props.roomId, options)
  } catch {
    // 接口错误已由请求拦截器提示，回到入会前页面
    rejoin()
  } finally {
    joining.value = false
  }
}

function rejoin() {
  status.value = 'idle'
  loadPreview()
}

async function leave() {
  if (isHost.value && memberCount.value > 1) {
    try {
      await ElMessageBox.confirm('结束会议后所有人都将退出；仅离开时会议继续进行。', '离开会议', {
        confirmButtonText: '结束会议',
        cancelButtonText: '仅离开',
        confirmButtonClass: 'el-button--danger',
        distinguishCancelAndClose: true,
        type: 'warning',
      })
      meeting.endForAll()
      return
    } catch (action) {
      if (action !== 'cancel') return
    }
  }
  meeting.close()
  emit('leave')
}

async function copyInvite() {
  const info = room.value ?? preview.value
  if (!info) return
  const text = `邀请您参加视频会议：${info.name}\n会议号：${formatRoomId(info.id)}\n入会链接：${window.location.href}`
  if (await copyText(text)) ElMessage.success('邀请信息已复制')
  else ElMessage.error('复制失败，请手动复制地址栏链接')
}

function togglePanel(name: 'members' | 'chat') {
  panel.value = panel.value === name ? null : name
}

function sendChat(text: string) {
  meeting.sendChat(text)
}

function toggleFullscreen() {
  if (document.fullscreenElement) document.exitFullscreen().catch(() => undefined)
  else stage.value?.requestFullscreen().catch(() => ElMessage.warning('当前浏览器不支持全屏'))
}

function onFullscreenChange() {
  fullscreen.value = document.fullscreenElement === stage.value
}

watch(
  () => messages.value.length,
  (len, prev) => {
    const last = messages.value[len - 1]
    if (len > prev && last && !last.self && panel.value !== 'chat') unread.value++
  },
)
watch(panel, (v) => {
  if (v === 'chat') unread.value = 0
})
watch(inMeeting, (v) => {
  clearInterval(clock)
  if (!v) return
  const start = Date.now() - elapsed.value * 1000
  clock = setInterval(() => (elapsed.value = Math.floor((Date.now() - start) / 1000)), 1000)
})

async function confirmLeaveRoute() {
  if (!inMeeting.value) return true
  try {
    await ElMessageBox.confirm('离开此页面将退出当前会议，确定离开吗？', '提示', { type: 'warning' })
    return true
  } catch {
    return false
  }
}

onBeforeRouteLeave(confirmLeaveRoute)
// 浏览器后退等只改变 ?room= 的导航
onBeforeRouteUpdate(confirmLeaveRoute)

onMounted(() => {
  document.addEventListener('fullscreenchange', onFullscreenChange)
  if (props.autoJoin) join(props.autoJoin)
  else loadPreview()
})

onBeforeUnmount(() => {
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  clearInterval(clock)
  meeting.close()
})
</script>

<template>
  <div class="meeting-room">
    <!-- 入会前 -->
    <div v-if="status === 'idle' || status === 'connecting'" class="center-panel">
      <el-card shadow="never" class="prejoin">
        <template v-if="previewError">
          <el-result icon="warning" :title="previewError">
            <template #extra><el-button @click="emit('leave')">返回会议列表</el-button></template>
          </el-result>
        </template>
        <template v-else>
          <div class="prejoin-title">{{ preview?.name ?? '加入会议' }}</div>
          <div class="prejoin-meta">
            <span>会议号 {{ formatRoomId(roomId) }}</span>
            <span v-if="preview">主持人 {{ preview.hostName }}</span>
            <span v-if="preview">{{ preview.count }}/{{ preview.capacity }} 人</span>
          </div>
          <div class="prejoin-options">
            <el-checkbox v-model="prefs.audio">入会开启麦克风</el-checkbox>
            <el-checkbox v-model="prefs.video">入会开启摄像头</el-checkbox>
          </div>
          <div class="prejoin-actions">
            <el-button @click="emit('leave')">返回</el-button>
            <el-button type="primary" :loading="joining || status === 'connecting'" @click="join(prefs)">
              加入会议
            </el-button>
          </div>
        </template>
      </el-card>
    </div>

    <!-- 会议结束或被移出 -->
    <div v-else-if="status === 'closed'" class="center-panel">
      <el-card shadow="never" class="prejoin">
        <el-result icon="info" :title="closedReason || '您已离开会议'">
          <template #extra>
            <el-button @click="emit('leave')">返回会议列表</el-button>
            <el-button type="primary" @click="rejoin">重新加入</el-button>
          </template>
        </el-result>
      </el-card>
    </div>

    <!-- 会议中 -->
    <div v-else ref="stage" class="stage" :class="{ fullscreen }">
      <div class="topbar">
        <div class="title">
          <span class="name">{{ room?.name }}</span>
          <span class="room-id" @click="copyInvite">
            {{ formatRoomId(roomId) }}
            <el-icon><CopyDocument /></el-icon>
          </span>
          <span class="elapsed">{{ elapsedText }}</span>
          <el-tag v-if="status === 'reconnecting'" type="warning" size="small" effect="dark">正在重新连接…</el-tag>
        </div>
        <el-tooltip :content="fullscreen ? '退出全屏' : '全屏'" placement="bottom">
          <el-icon class="topbar-btn" :size="18" @click="toggleFullscreen"><FullScreen /></el-icon>
        </el-tooltip>
      </div>

      <div class="body">
        <div class="main">
          <!-- 有人共享屏幕：大画面 + 右侧成员列 -->
          <template v-if="screenSharer">
            <div class="screen-area">
              <VideoTile
                v-if="remoteScreen"
                :stream="remoteScreen.stream"
                :name="`${remoteScreen.name} 的屏幕`"
                :version="remoteScreen.version"
                :video-on="!!remoteScreen.stream"
                :show-audio="false"
                muted
                fit="contain"
              />
              <div v-else class="self-sharing">
                <el-icon :size="48"><Monitor /></el-icon>
                <div>您正在共享屏幕</div>
                <el-button type="danger" @click="meeting.toggleScreen">停止共享</el-button>
              </div>
            </div>
            <div class="strip">
              <div v-for="t in tiles" :key="t.key" class="strip-item">
                <VideoTile
                  :stream="t.stream"
                  :name="t.name"
                  :muted="t.isSelf"
                  :mirror="t.isSelf"
                  :is-self="t.isSelf"
                  :is-host="t.isHost"
                  :video-on="t.videoOn"
                  :audio-on="t.audioOn"
                  :version="t.version"
                  :connection="t.connection"
                  :speaking="speaking.has(t.key)"
                />
              </div>
            </div>
          </template>

          <!-- 宫格 -->
          <div v-else class="grid" :style="gridStyle">
            <VideoTile
              v-for="t in tiles"
              :key="t.key"
              :stream="t.stream"
              :name="t.name"
              :muted="t.isSelf"
              :mirror="t.isSelf"
              :is-self="t.isSelf"
              :is-host="t.isHost"
              :video-on="t.videoOn"
              :audio-on="t.audioOn"
              :version="t.version"
              :connection="t.connection"
              :speaking="speaking.has(t.key)"
            />
          </div>
        </div>

        <aside v-if="panel" class="side">
          <div class="side-header">
            <span>{{ panel === 'members' ? `成员（${memberCount}）` : '聊天' }}</span>
            <el-button link @click="panel = null">收起</el-button>
          </div>
          <div v-if="panel === 'members'" class="members">
            <div v-for="t in tiles" :key="t.key" class="member">
              <div class="member-avatar">{{ t.name.charAt(0).toUpperCase() }}</div>
              <span class="member-name">{{ t.name }}{{ t.isSelf ? '（我）' : '' }}</span>
              <el-tag v-if="t.isHost" size="small">主持人</el-tag>
              <el-icon :class="t.audioOn ? 'on' : 'off'"><Microphone v-if="t.audioOn" /><Mute v-else /></el-icon>
              <el-icon :class="t.videoOn ? 'on' : 'off'"><VideoCamera v-if="t.videoOn" /><VideoPause v-else /></el-icon>
            </div>
          </div>
          <ChatPanel v-else :messages="messages" :disabled="status !== 'joined'" @send="sendChat" />
        </aside>
      </div>

      <div class="toolbar">
        <div class="tool" :class="{ off: !local.audio }" @click="meeting.toggleMic">
          <el-icon :size="22"><Microphone v-if="local.audio" /><Mute v-else /></el-icon>
          <span>{{ local.audio ? '静音' : '解除静音' }}</span>
        </div>
        <div class="tool" :class="{ off: !local.video }" @click="meeting.toggleCamera">
          <el-icon :size="22"><VideoCamera v-if="local.video" /><VideoPause v-else /></el-icon>
          <span>{{ local.video ? '关闭视频' : '开启视频' }}</span>
        </div>
        <div class="tool" :class="{ active: local.screen }" @click="meeting.toggleScreen">
          <el-icon :size="22"><Monitor /></el-icon>
          <span>{{ local.screen ? '停止共享' : '共享屏幕' }}</span>
        </div>
        <div class="tool" :class="{ active: panel === 'members' }" @click="togglePanel('members')">
          <el-icon :size="22"><User /></el-icon>
          <span>成员 {{ memberCount }}</span>
        </div>
        <div class="tool" :class="{ active: panel === 'chat' }" @click="togglePanel('chat')">
          <el-badge :value="unread" :hidden="!unread" :max="99">
            <el-icon :size="22"><ChatDotRound /></el-icon>
          </el-badge>
          <span>聊天</span>
        </div>
        <div class="tool" @click="copyInvite">
          <el-icon :size="22"><CopyDocument /></el-icon>
          <span>邀请</span>
        </div>
        <el-button class="leave-btn" type="danger" :icon="SwitchButton" @click="leave">
          {{ isHost && memberCount > 1 ? '结束/离开' : '离开会议' }}
        </el-button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.meeting-room {
  height: calc(100vh - 88px);
  min-height: 360px;
}

.center-panel {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
}

.prejoin {
  width: 420px;
  max-width: 100%;
  border: none;
}

.prejoin-title {
  font-size: 20px;
  font-weight: 600;
}

.prejoin-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  margin-top: 8px;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.prejoin-options {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 20px 0;
}

.prejoin-actions {
  display: flex;
  justify-content: flex-end;
}

.stage {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100%;
  overflow: hidden;
  border-radius: 8px;
  background: #1c1d20;
  color: #e5e6eb;
}

.stage.fullscreen {
  border-radius: 0;
}

.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 44px;
  padding: 0 16px;
  flex-shrink: 0;
  border-bottom: 1px solid #2c2e33;
}

.title {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
  font-size: 13px;
}

.title .name {
  overflow: hidden;
  font-size: 15px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.room-id {
  display: flex;
  align-items: center;
  gap: 4px;
  color: #a8abb2;
  cursor: pointer;
}

.elapsed {
  color: #a8abb2;
  font-variant-numeric: tabular-nums;
}

.topbar-btn {
  cursor: pointer;
  color: #a8abb2;
}

.body {
  display: flex;
  flex: 1;
  min-height: 0;
}

.main {
  display: flex;
  flex: 1;
  gap: 8px;
  min-width: 0;
  padding: 8px;
}

.grid {
  display: grid;
  flex: 1;
  gap: 8px;
  min-height: 0;
}

.screen-area {
  flex: 1;
  min-width: 0;
}

.self-sharing {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  height: 100%;
  border-radius: 8px;
  background: #111;
  color: #a8abb2;
}

.strip {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 220px;
  flex-shrink: 0;
  overflow-y: auto;
}

.strip-item {
  flex-shrink: 0;
  aspect-ratio: 16 / 9;
}

.side {
  display: flex;
  flex-direction: column;
  width: 300px;
  flex-shrink: 0;
  background: #fff;
  color: var(--el-text-color-primary);
}

.side-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 44px;
  padding: 0 12px;
  flex-shrink: 0;
  border-bottom: 1px solid var(--el-border-color-lighter);
  font-weight: 600;
}

.members {
  flex: 1;
  overflow-y: auto;
  padding: 8px 12px;
}

.member {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 40px;
}

.member-avatar {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  flex-shrink: 0;
  border-radius: 50%;
  background: var(--el-color-primary);
  color: #fff;
  font-size: 13px;
}

.member-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.member .on {
  color: var(--el-color-success);
}

.member .off {
  color: var(--el-color-danger);
}

.toolbar {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 64px;
  flex-shrink: 0;
  border-top: 1px solid #2c2e33;
  background: #232428;
}

.tool {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  min-width: 68px;
  height: 52px;
  padding: 0 6px;
  border-radius: 6px;
  cursor: pointer;
  font-size: 12px;
  color: #e5e6eb;
  user-select: none;
}

.tool:hover {
  background: #2f3136;
}

.tool.off .el-icon {
  color: #f56c6c;
}

.tool.active {
  color: var(--el-color-primary-light-3);
}

.leave-btn {
  position: absolute;
  right: 16px;
}

@media (max-width: 768px) {
  .strip {
    width: 120px;
  }

  .side {
    position: absolute;
    inset: 44px 0 64px auto;
    z-index: 2;
    width: min(300px, 100%);
  }

  .leave-btn {
    position: static;
  }

  .tool {
    min-width: 52px;
  }
}
</style>
