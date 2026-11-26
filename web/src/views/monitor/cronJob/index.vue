<script setup lang="ts">
import { onMounted, reactive, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Document, Edit, Plus, Refresh, Search, VideoPlay } from '@element-plus/icons-vue'
import { deleteCustomJob, getCronJobPage, saveCronJobEnabled, triggerCronJob } from '@/api/cronJob'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { usePermissionStore } from '@/stores/permission'
import { shortFuncName, type CronJob, type CronJobQuery } from '@/types/cronJob'
import { formatDateTime } from '@/types/operationLog'
import CronJobDialog from './components/CronJobDialog.vue'
import CronJobLogDrawer from './components/CronJobLogDrawer.vue'

type Filters = Pick<CronJobQuery, 'name' | 'type' | 'enabled'>

const can = useButtonAuth()
const permission = usePermissionStore()
const dialogRef = useTemplateRef('dialogRef')
const logDrawerRef = useTemplateRef('logDrawerRef')
const loading = ref(false)
const jobs = ref<CronJob[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const query = reactive<CronJobQuery>({ page: 1, count: 10 })

async function loadJobs() {
  loading.value = true
  try {
    const res = await getCronJobPage(query)
    jobs.value = res.data
    total.value = res.page.sumCount
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  Object.assign(query, filters, { page: 1 })
  loadJobs()
}

function handleReset() {
  Object.assign(filters, { name: '', type: undefined, enabled: undefined })
  handleSearch()
}

function handleSizeChange() {
  query.page = 1
  loadJobs()
}

async function handleEnabledChange(job: CronJob) {
  try {
    await saveCronJobEnabled(job.id, job.enabled)
    ElMessage.success(job.enabled ? '已启用' : '已停用')
  } finally {
    await loadJobs()
  }
}

async function handleTrigger(job: CronJob) {
  const confirmed = await ElMessageBox.confirm(`确定要立即执行任务「${job.name}」吗？`, '提示', {
    type: 'warning',
    confirmButtonText: '执行',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await triggerCronJob(job.id)
  ElMessage.success('已触发，执行结果请查看日志')
  setTimeout(loadJobs, 1000)
}

async function handleDelete(job: CronJob) {
  const confirmed = await ElMessageBox.confirm(`确定要删除任务「${job.name}」吗？执行日志会一并删除。`, '提示', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await deleteCustomJob(job.id)
  ElMessage.success('删除成功')
  if (jobs.value.length === 1 && query.page > 1) query.page--
  await loadJobs()
}

onMounted(loadJobs)
</script>

<template>
  <div class="cron-job-page">
    <el-card shadow="never" class="search-card">
      <el-form :model="filters" inline @submit.prevent="handleSearch">
        <el-form-item label="任务名">
          <el-input v-model="filters.name" placeholder="搜索任务名或说明" clearable />
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="filters.type" placeholder="请选择" clearable class="select">
            <el-option label="函数" value="func" />
            <el-option label="脚本" value="script" />
            <el-option label="Webhook" value="webhook" />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filters.enabled" placeholder="请选择" clearable class="select">
            <el-option label="启用" :value="true" />
            <el-option label="停用" :value="false" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
          <el-button :icon="Refresh" @click="handleReset">重置</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div v-if="permission.isSuperAdmin" class="toolbar">
        <el-button type="primary" :icon="Plus" @click="dialogRef?.open()">新增任务</el-button>
      </div>
      <el-table v-loading="loading" :data="jobs" row-key="id">
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="任务名" min-width="150" show-overflow-tooltip />
        <el-table-column prop="remark" label="说明" min-width="240" show-overflow-tooltip />
        <el-table-column prop="cron" label="cron" width="130" show-overflow-tooltip />
        <el-table-column label="执行内容" min-width="200">
          <template #default="{ row }">
            <el-tag v-if="row.type === 'script'" type="warning" disable-transitions>
              脚本 · {{ row.interpreter }}
            </el-tag>
            <el-tooltip v-else-if="row.type === 'webhook'" :content="row.url" placement="top">
              <el-tag type="primary" disable-transitions class="func">Webhook · {{ row.method }}</el-tag>
            </el-tooltip>
            <el-tooltip v-else :content="row.func" placement="top">
              <el-tag type="info" disable-transitions class="func">{{ shortFuncName(row.func) }}</el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="启用" width="80">
          <template #default="{ row }">
            <el-switch v-model="row.enabled" :disabled="!can('edit')" @change="handleEnabledChange(row)" />
          </template>
        </el-table-column>
        <el-table-column label="下次执行" width="170">
          <template #default="{ row }">{{ row.nextRunAt ? formatDateTime(row.nextRunAt) : '—' }}</template>
        </el-table-column>
        <el-table-column label="上次执行" width="220">
          <template #default="{ row }">
            <template v-if="row.lastRun">
              <el-tooltip :disabled="row.lastRun.success" :content="row.lastRun.error" placement="top">
                <el-tag :type="row.lastRun.success ? 'success' : 'danger'" disable-transitions>
                  {{ row.lastRun.success ? '成功' : '失败' }}
                </el-tag>
              </el-tooltip>
              <span class="last-run-time">{{ formatDateTime(row.lastRun.createdAt) }}</span>
            </template>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="300" fixed="right">
          <template #default="{ row }">
            <el-button v-if="can('trigger')" type="primary" link :icon="VideoPlay" @click="handleTrigger(row)">
              触发
            </el-button>
            <el-button type="primary" link :icon="Document" @click="logDrawerRef?.open(row)">日志</el-button>
            <el-button v-if="can('edit')" type="primary" link :icon="Edit" @click="dialogRef?.open(row)">
              编辑
            </el-button>
            <el-button
              v-if="row.type !== 'func' && permission.isSuperAdmin"
              type="danger"
              link
              :icon="Delete"
              @click="handleDelete(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination">
        <el-pagination
          v-model:current-page="query.page"
          v-model:page-size="query.count"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next, jumper"
          background
          @current-change="loadJobs"
          @size-change="handleSizeChange"
        />
      </div>
    </el-card>

    <CronJobDialog ref="dialogRef" @saved="loadJobs" />
    <CronJobLogDrawer ref="logDrawerRef" />
  </div>
</template>

<style scoped>
.cron-job-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.search-card,
.table-card {
  border: none;
}

.search-card :deep(.el-form-item) {
  margin-bottom: 0;
}

.select {
  width: 160px;
}

.toolbar {
  margin-bottom: 12px;
}

.func {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
}

.last-run-time {
  margin-left: 8px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
