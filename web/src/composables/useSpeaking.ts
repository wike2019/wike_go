import { onBeforeUnmount, ref, watch, type Ref } from 'vue'

const POLL_MS = 200
/** 时域 RMS 超过该值视为在说话，约等于正常说话音量的下限 */
const SPEAKING_LEVEL = 0.02

interface Meter {
  stream: MediaStream
  trackId: string
  source: MediaStreamAudioSourceNode
  analyser: AnalyserNode
  buffer: Float32Array<ArrayBuffer>
}

/**
 * 根据各路音频的音量判断谁在说话。sources 的 key 为参会者ID，value 为包含音频轨道的流。
 * 远端 WebRTC 流需同时挂在 <audio>/<video> 元素上播放，Chrome 才会向 AudioContext 输出数据。
 */
export function useSpeaking(sources: Ref<Record<string, MediaStream | null | undefined>>) {
  const speaking = ref<Set<string>>(new Set())
  let ctx: AudioContext | undefined
  const meters = new Map<string, Meter>()

  function ensureContext() {
    ctx ??= new AudioContext()
    if (ctx.state === 'suspended') ctx.resume().catch(() => undefined)
    return ctx
  }

  function dispose(id: string) {
    const meter = meters.get(id)
    if (!meter) return
    meter.source.disconnect()
    meters.delete(id)
  }

  function sync() {
    const current = sources.value
    for (const id of meters.keys()) {
      const track = current[id]?.getAudioTracks()[0]
      if (!track || meters.get(id)!.trackId !== track.id) dispose(id)
    }
    for (const [id, stream] of Object.entries(current)) {
      const track = stream?.getAudioTracks()[0]
      if (!stream || !track || meters.has(id)) continue
      const audio = ensureContext()
      const source = audio.createMediaStreamSource(new MediaStream([track]))
      const analyser = audio.createAnalyser()
      analyser.fftSize = 512
      source.connect(analyser)
      meters.set(id, { stream, trackId: track.id, source, analyser, buffer: new Float32Array(analyser.fftSize) })
    }
  }

  function poll() {
    sync()
    const next = new Set<string>()
    for (const [id, meter] of meters) {
      const track = meter.stream.getAudioTracks()[0]
      if (!track?.enabled || track.muted) continue
      meter.analyser.getFloatTimeDomainData(meter.buffer)
      let sum = 0
      for (const v of meter.buffer) sum += v * v
      if (Math.sqrt(sum / meter.buffer.length) > SPEAKING_LEVEL) next.add(id)
    }
    const prev = speaking.value
    if (next.size !== prev.size || [...next].some((id) => !prev.has(id))) speaking.value = next
  }

  const timer = setInterval(poll, POLL_MS)
  watch(sources, sync, { deep: false })

  onBeforeUnmount(() => {
    clearInterval(timer)
    for (const id of [...meters.keys()]) dispose(id)
    ctx?.close().catch(() => undefined)
  })

  return speaking
}
