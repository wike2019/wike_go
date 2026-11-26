<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import { getKbTasks } from '@/api/knowledge'
import { formatDateTime } from '@/types/operationLog'
import { KB_TASK_STATUS, KB_TASK_TYPE, type KbTask } from '@/types/knowledge'

const props = defineProps<{ kbId: number }>()

const POLL_INTERVAL = 3000

const tasks = ref<KbTask[]>([])
const loading = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined

async function load() {
  clearTimeout(timer)
  loading.value = !tasks.value.length
  try {
    tasks.value = await getKbTasks(props.kbId)
    if (tasks.value.some((t) => t.status === 'pending' || t.status === 'running')) timer = setTimeout(load, POLL_INTERVAL)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.kbId,
  () => {
    tasks.value = []
    load()
  },
  { immediate: true },
)

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <div>
    <div class="toolbar">
      <el-text type="info" size="small">最近 7 天的后台任务，失败的任务会自动重试 3 次</el-text>
      <el-button :icon="Refresh" size="small" @click="load">刷新</el-button>
    </div>
    <el-table v-loading="loading" :data="tasks" row-key="id" size="small">
      <el-table-column prop="id" label="ID" width="70" />
      <el-table-column label="类型" width="120">
        <template #default="{ row }">{{ KB_TASK_TYPE[row.type] ?? row.type }}</template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag size="small" :type="KB_TASK_STATUS[row.status as keyof typeof KB_TASK_STATUS]?.type" disable-transitions>
            {{ KB_TASK_STATUS[row.status as keyof typeof KB_TASK_STATUS]?.label ?? row.status }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="refId" label="对象ID" width="90" />
      <el-table-column prop="attempts" label="尝试次数" width="90" />
      <el-table-column prop="error" label="错误" min-width="240" show-overflow-tooltip />
      <el-table-column label="创建时间" width="170">
        <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column label="更新时间" width="170">
        <template #default="{ row }">{{ formatDateTime(row.updatedAt) }}</template>
      </el-table-column>
    </el-table>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}
</style>
