<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Promotion, Refresh } from '@element-plus/icons-vue'
import { createMeetingRoom, endMeetingRoom, getMeetingRooms } from '@/api/meeting'
import { useUserStore } from '@/stores/user'
import { formatRoomId, type MeetingRoom } from '@/types/meeting'
import { formatDateTime } from '@/types/operationLog'
import { loadJoinPrefs, saveJoinPrefs, type JoinPrefs } from '@/utils/meeting'

const emit = defineEmits<{ enter: [roomId: string, prefs: JoinPrefs] }>()

const userStore = useUserStore()
const rooms = ref<MeetingRoom[]>([])
const loading = ref(false)
const creating = ref(false)
const meetingName = ref('')
const joinCode = ref('')
const prefs = ref<JoinPrefs>(loadJoinPrefs())
const secure = window.isSecureContext
const supported = !!navigator.mediaDevices && typeof RTCPeerConnection !== 'undefined'
let timer: ReturnType<typeof setInterval> | undefined

const normalizedCode = computed(() => joinCode.value.replace(/\D/g, ''))

async function loadRooms() {
  loading.value = true
  try {
    rooms.value = await getMeetingRooms()
  } finally {
    loading.value = false
  }
}

function enter(roomId: string) {
  saveJoinPrefs(prefs.value)
  emit('enter', roomId, { ...prefs.value })
}

async function handleCreate() {
  creating.value = true
  try {
    const room = await createMeetingRoom(meetingName.value.trim())
    meetingName.value = ''
    enter(room.id)
  } finally {
    creating.value = false
  }
}

function handleJoin() {
  if (normalizedCode.value.length !== 9) {
    ElMessage.warning('请输入9位会议号')
    return
  }
  enter(normalizedCode.value)
}

async function handleEnd(room: MeetingRoom) {
  await ElMessageBox.confirm(`结束会议「${room.name}」后，所有参会者都将退出。`, '结束会议', {
    type: 'warning',
    confirmButtonText: '结束会议',
    confirmButtonClass: 'el-button--danger',
  })
  await endMeetingRoom(room.id)
  ElMessage.success('会议已结束')
  loadRooms()
}

onMounted(() => {
  loadRooms()
  timer = setInterval(() => {
    if (!loading.value) loadRooms()
  }, 10_000)
})
onUnmounted(() => clearInterval(timer))
</script>

<template>
  <div class="lobby">
    <el-alert
      v-if="!supported"
      type="error"
      :closable="false"
      show-icon
      title="当前浏览器不支持 WebRTC 音视频通话，请使用最新版 Chrome、Edge、Firefox 或 Safari"
    />
    <el-alert
      v-else-if="!secure"
      type="warning"
      :closable="false"
      show-icon
      title="当前页面不是 HTTPS 访问，浏览器会禁止使用摄像头、麦克风和屏幕共享，请通过 HTTPS 或 localhost 访问"
    />

    <div class="actions">
      <el-card shadow="never" class="action-card">
        <div class="action-head">
          <div class="action-icon create"><el-icon :size="22"><Plus /></el-icon></div>
          <div>
            <div class="action-title">快速会议</div>
            <div class="action-desc">创建会议并立即进入，最多 10 人参会</div>
          </div>
        </div>
        <el-input
          v-model="meetingName"
          maxlength="32"
          :placeholder="`会议名称（默认：${userStore.displayName}的会议）`"
          @keyup.enter="handleCreate"
        >
          <template #append>
            <el-button :loading="creating" @click="handleCreate">创建</el-button>
          </template>
        </el-input>
      </el-card>

      <el-card shadow="never" class="action-card">
        <div class="action-head">
          <div class="action-icon join"><el-icon :size="22"><Promotion /></el-icon></div>
          <div>
            <div class="action-title">加入会议</div>
            <div class="action-desc">输入 9 位会议号，或直接打开别人分享的入会链接</div>
          </div>
        </div>
        <el-input v-model="joinCode" maxlength="11" placeholder="会议号，如 123 456 789" @keyup.enter="handleJoin">
          <template #append>
            <el-button @click="handleJoin">加入</el-button>
          </template>
        </el-input>
      </el-card>
    </div>

    <div class="prefs">
      <el-checkbox v-model="prefs.audio">入会开启麦克风</el-checkbox>
      <el-checkbox v-model="prefs.video">入会开启摄像头</el-checkbox>
    </div>

    <el-card shadow="never" class="table-card">
      <template #header>
        <div class="card-header">
          <span>进行中的会议</span>
          <el-button :icon="Refresh" link :loading="loading" @click="loadRooms">刷新</el-button>
        </div>
      </template>
      <el-table v-loading="loading && !rooms.length" :data="rooms" row-key="id" empty-text="暂无进行中的会议">
        <el-table-column label="会议号" width="130">
          <template #default="{ row }">{{ formatRoomId(row.id) }}</template>
        </el-table-column>
        <el-table-column prop="name" label="会议名称" min-width="160" show-overflow-tooltip />
        <el-table-column prop="hostName" label="主持人" width="140" show-overflow-tooltip />
        <el-table-column label="人数" width="100">
          <template #default="{ row }">
            <el-tag :type="row.count >= row.capacity ? 'danger' : row.count ? 'success' : 'info'" disable-transitions>
              {{ row.count }}/{{ row.capacity }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" width="170">
          <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" :disabled="row.count >= row.capacity" @click="enter(row.id)">加入</el-button>
            <el-button
              v-if="row.hostId === userStore.profile?.user.id"
              link
              type="danger"
              @click="handleEnd(row).catch(() => undefined)"
            >
              结束
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.lobby {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.el-card {
  border: none;
}

.actions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.action-head {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
}

.action-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  flex-shrink: 0;
  border-radius: 10px;
  color: #fff;
}

.action-icon.create {
  background: var(--el-color-primary);
}

.action-icon.join {
  background: var(--el-color-success);
}

.action-title {
  font-size: 16px;
  font-weight: 600;
}

.action-desc {
  margin-top: 2px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.prefs {
  display: flex;
  gap: 16px;
  padding: 0 4px;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}

@media (max-width: 768px) {
  .actions {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
