<script setup lang="ts">
import { reactive, ref } from 'vue'
import { Refresh, Search } from '@element-plus/icons-vue'
import { getCronJobLogPage } from '@/api/cronJob'
import type { CronJob, CronJobLog, CronJobLogQuery } from '@/types/cronJob'
import { formatDateTime } from '@/types/operationLog'

const visible = ref(false)
const loading = ref(false)
const job = ref<CronJob>()
const logs = ref<CronJobLog[]>([])
const total = ref(0)
const success = ref<boolean>()
const timeRange = ref<[string, string] | null>(null)
const query = reactive<CronJobLogQuery>({ page: 1, count: 10 })

async function loadLogs() {
  if (!job.value) return
  loading.value = true
  try {
    const res = await getCronJobLogPage(job.value.id, query)
    logs.value = res.data
    total.value = res.page.sumCount
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  const [startTime, endTime] = timeRange.value ?? []
  Object.assign(query, { success: success.value, startTime, endTime, page: 1 })
  loadLogs()
}

function handleSizeChange() {
  query.page = 1
  loadLogs()
}

function open(row: CronJob) {
  job.value = row
  logs.value = []
  total.value = 0
  success.value = undefined
  timeRange.value = null
  visible.value = true
  handleSearch()
}

defineExpose({ open })
</script>

<template>
  <el-drawer v-model="visible" :title="`执行日志 - ${job?.name ?? ''}`" size="860px" destroy-on-close>
    <el-form inline class="filters" @submit.prevent="handleSearch">
      <el-form-item label="结果">
        <el-select v-model="success" placeholder="全部" clearable class="select">
          <el-option label="成功" :value="true" />
          <el-option label="失败" :value="false" />
        </el-select>
      </el-form-item>
      <el-form-item label="执行时间">
        <el-date-picker
          v-model="timeRange"
          type="datetimerange"
          value-format="YYYY-MM-DD HH:mm:ss"
          start-placeholder="开始时间"
          end-placeholder="结束时间"
          :default-time="[new Date(2000, 0, 1, 0, 0, 0), new Date(2000, 0, 1, 23, 59, 59)]"
        />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
        <el-button :icon="Refresh" @click="loadLogs">刷新</el-button>
      </el-form-item>
    </el-form>

    <el-table v-loading="loading" :data="logs" row-key="id">
      <el-table-column v-if="job && job.type !== 'func'" type="expand">
        <template #default="{ row }">
          <pre v-if="row.output" class="output">{{ row.output }}</pre>
          <div v-else class="no-output">无输出</div>
        </template>
      </el-table-column>
      <el-table-column label="开始时间" width="170">
        <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column label="触发方式" width="90">
        <template #default="{ row }">
          <el-tag :type="row.manual ? 'warning' : 'info'" disable-transitions>
            {{ row.manual ? '手动' : '定时' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="结果" width="80">
        <template #default="{ row }">
          <el-tag :type="row.success ? 'success' : 'danger'" disable-transitions>
            {{ row.success ? '成功' : '失败' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="耗时" width="100">
        <template #default="{ row }">{{ row.duration }} ms</template>
      </el-table-column>
      <el-table-column label="错误信息" min-width="200" show-overflow-tooltip>
        <template #default="{ row }">
          <span v-if="row.error" class="error">{{ row.error }}</span>
          <span v-else>-</span>
        </template>
      </el-table-column>
    </el-table>

    <div class="pagination">
      <el-pagination
        v-model:current-page="query.page"
        v-model:page-size="query.count"
        :total="total"
        :page-sizes="[10, 20, 50, 100]"
        layout="total, sizes, prev, pager, next"
        background
        @current-change="loadLogs"
        @size-change="handleSizeChange"
      />
    </div>
  </el-drawer>
</template>

<style scoped>
.filters :deep(.el-form-item) {
  margin-bottom: 12px;
}

.select {
  width: 120px;
}

.error {
  color: var(--el-color-danger);
}

.output {
  max-height: 360px;
  margin: 0 16px;
  padding: 12px;
  overflow: auto;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
  background: var(--el-fill-color-light);
  border-radius: 4px;
}

.no-output {
  margin: 0 16px;
  color: var(--el-text-color-secondary);
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
