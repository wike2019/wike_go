<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Microphone, Mute } from '@element-plus/icons-vue'

const props = withDefaults(
  defineProps<{
    stream: MediaStream | null | undefined
    name: string
    /** 本人画面需静音，避免回声 */
    muted?: boolean
    videoOn?: boolean
    audioOn?: boolean
    speaking?: boolean
    isHost?: boolean
    isSelf?: boolean
    /** 本人摄像头镜像显示，与照镜子一致 */
    mirror?: boolean
    /** 屏幕共享需完整显示，摄像头画面铺满 */
    fit?: 'cover' | 'contain'
    /** 流上的轨道变化时递增，触发重新绑定 */
    version?: number
    connection?: RTCPeerConnectionState
    showAudio?: boolean
  }>(),
  { fit: 'cover', version: 0, showAudio: true },
)

const video = ref<HTMLVideoElement>()
const needsGesture = ref(false)

const initial = computed(() => props.name.trim().charAt(0).toUpperCase() || '?')
const connecting = computed(() => props.connection === 'connecting' || props.connection === 'new')
const failed = computed(() => props.connection === 'failed' || props.connection === 'disconnected')

function bind() {
  const el = video.value
  if (!el) return
  if (el.srcObject !== (props.stream ?? null)) el.srcObject = props.stream ?? null
  if (!props.stream) return
  el.play().then(
    () => (needsGesture.value = false),
    (err: DOMException) => {
      // 浏览器阻止有声自动播放时，需要用户点击一次才能出声
      if (err.name === 'NotAllowedError') needsGesture.value = true
    },
  )
}

onMounted(bind)
watch(() => [props.stream, props.version, props.videoOn], bind, { flush: 'post' })
</script>

<template>
  <div class="tile" :class="{ speaking, contain: fit === 'contain' }">
    <video
      ref="video"
      autoplay
      playsinline
      :muted="muted"
      :class="{ mirror, hidden: !videoOn }"
      :style="{ objectFit: fit }"
    />
    <div v-if="!videoOn" class="avatar-wrap">
      <div class="avatar">{{ initial }}</div>
    </div>
    <div v-if="needsGesture" class="overlay action" @click="bind">点击播放声音</div>
    <div v-else-if="failed" class="overlay">连接中断，正在重试…</div>
    <div v-else-if="connecting && !isSelf" class="overlay subtle">连接中…</div>
    <div class="label">
      <el-icon v-if="showAudio" :class="audioOn ? 'mic-on' : 'mic-off'">
        <Microphone v-if="audioOn" />
        <Mute v-else />
      </el-icon>
      <span class="name">{{ name }}{{ isSelf ? '（我）' : '' }}</span>
      <span v-if="isHost" class="host">主持人</span>
    </div>
  </div>
</template>

<style scoped>
.tile {
  position: relative;
  overflow: hidden;
  width: 100%;
  height: 100%;
  min-height: 0;
  border-radius: 8px;
  background: #2b2d31;
  outline: 2px solid transparent;
  transition: outline-color 0.15s;
}

.tile.speaking {
  outline-color: #3ecf8e;
}

.tile.contain {
  background: #111;
}

video {
  width: 100%;
  height: 100%;
  display: block;
  background: transparent;
}

video.mirror {
  transform: scaleX(-1);
}

video.hidden {
  visibility: hidden;
}

.avatar-wrap {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
}

.avatar {
  display: flex;
  align-items: center;
  justify-content: center;
  width: clamp(40px, 22%, 88px);
  aspect-ratio: 1;
  border-radius: 50%;
  background: var(--el-color-primary);
  color: #fff;
  font-size: clamp(16px, 3vw, 34px);
  font-weight: 600;
}

.overlay {
  position: absolute;
  top: 8px;
  left: 50%;
  transform: translateX(-50%);
  padding: 4px 10px;
  border-radius: 12px;
  background: rgba(0, 0, 0, 0.6);
  color: #fff;
  font-size: 12px;
  white-space: nowrap;
}

.overlay.subtle {
  color: #bbb;
}

.overlay.action {
  cursor: pointer;
  background: var(--el-color-primary);
}

.label {
  position: absolute;
  left: 8px;
  bottom: 8px;
  display: flex;
  align-items: center;
  gap: 4px;
  max-width: calc(100% - 16px);
  padding: 2px 8px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.55);
  color: #fff;
  font-size: 12px;
  line-height: 20px;
}

.name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mic-on {
  color: #3ecf8e;
}

.mic-off {
  color: #f56c6c;
}

.host {
  flex-shrink: 0;
  padding: 0 4px;
  border-radius: 3px;
  background: var(--el-color-primary);
  font-size: 11px;
}
</style>
