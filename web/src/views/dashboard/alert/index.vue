<script setup lang="ts">
import { computed, onMounted, reactive, ref, useTemplateRef } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Check, Delete, Edit, Message, Plus, Refresh, Search } from '@element-plus/icons-vue'
import {
  ackAlertEvent,
  deleteAlertRule,
  getAlertEventPage,
  getAlertRules,
  getMonitorMetrics,
  getMonitorOverview,
  testAlertRule,
  updateAlertRule,
} from '@/api/monitor'
import { useButtonAuth } from '@/composables/useButtonAuth'
import { usePermissionStore } from '@/stores/permission'
import { formatDateTime } from '@/types/operationLog'
import {
  ALERT_SEVERITIES,
  alertDuration,
  formatDuration,
  formatMetricValue,
  severityMeta,
  type AlertEvent,
  type AlertEventQuery,
  type AlertRule,
  type MetricDef,
  type MonitorOverview,
} from '@/types/monitor'
import AlertRuleDialog from './components/AlertRuleDialog.vue'

type Filters = Pick<AlertEventQuery, 'status' | 'severity' | 'ruleId'>

const can = useButtonAuth()
const permission = usePermissionStore()
const dialogRef = useTemplateRef('dialogRef')
const tab = ref<'events' | 'rules'>('events')
const metrics = ref<MetricDef[]>([])
const overview = ref<MonitorOverview>()

const eventsLoading = ref(false)
const events = ref<AlertEvent[]>([])
const total = ref(0)
const filters = reactive<Filters>({})
const query = reactive<AlertEventQuery>({ page: 1, count: 10 })

const rulesLoading = ref(false)
const alertRules = ref<AlertRule[]>([])
const testing = ref<number>()

const metricMap = computed(() => new Map(metrics.value.map((m) => [m.key, m])))

function metricLabel(key: string, series: string) {
  const name = metricMap.value.get(key)?.name ?? key
  return series ? `${name}（${series}）` : name
}

function formatValue(key: string, value: number) {
  return formatMetricValue(value, metricMap.value.get(key)?.unit ?? 'count')
}

async function loadEvents() {
  eventsLoading.value = true
  try {
    const res = await getAlertEventPage(query)
    events.value = res.data
    total.value = res.page.sumCount
  } finally {
    eventsLoading.value = false
  }
}

async function loadRules() {
  rulesLoading.value = true
  try {
    alertRules.value = await getAlertRules()
  } finally {
    rulesLoading.value = false
  }
}

function handleSearch() {
  Object.assign(query, filters, { page: 1 })
  loadEvents()
}

function handleReset() {
  Object.assign(filters, { status: undefined, severity: undefined, ruleId: undefined })
  handleSearch()
}

function handleSizeChange() {
  query.page = 1
  loadEvents()
}

async function handleAck(event: AlertEvent) {
  await ackAlertEvent(event.id)
  ElMessage.success('已确认')
  await loadEvents()
}

async function handleEnabledChange(rule: AlertRule) {
  try {
    await updateAlertRule(rule.id, { ...rule })
    ElMessage.success(rule.enabled ? '已启用' : '已停用')
  } finally {
    await loadRules()
  }
}

async function handleTest(rule: AlertRule) {
  testing.value = rule.id
  try {
    await testAlertRule(rule.id)
    ElMessage.success('测试通知已发送，请查收')
  } finally {
    testing.value = undefined
  }
}

async function handleDelete(rule: AlertRule) {
  const confirmed = await ElMessageBox.confirm(
    `确定要删除告警规则「${rule.name}」吗？已产生的告警事件会保留。`,
    '提示',
    { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
  )
    .then(() => true)
    .catch(() => false)
  if (!confirmed) return

  await deleteAlertRule(rule.id)
  ElMessage.success('删除成功')
  await loadRules()
}

function openRuleDialog(rule?: AlertRule) {
  // 打开时刷新一次概览，序列下拉框里才有最新的磁盘、网卡等选项
  getMonitorOverview()
    .then((o) => (overview.value = o))
    .catch(() => undefined)
  dialogRef.value?.open(rule)
}

onMounted(() => {
  getMonitorMetrics().then((list) => (metrics.value = list))
  loadEvents()
  loadRules()
})
</script>

<template>
  <div class="alert-page">
    <el-card shadow="never" class="main-card">
      <el-tabs v-model="tab">
        <el-tab-pane label="告警事件" name="events">
          <el-form :model="filters" inline class="filters" @submit.prevent="handleSearch">
            <el-form-item label="状态">
              <el-select v-model="filters.status" placeholder="请选择" clearable class="select">
                <el-option label="告警中" value="firing" />
                <el-option label="已恢复" value="resolved" />
              </el-select>
            </el-form-item>
            <el-form-item label="级别">
              <el-select v-model="filters.severity" placeholder="请选择" clearable class="select">
                <el-option v-for="s in ALERT_SEVERITIES" :key="s.value" :label="s.label" :value="s.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="规则">
              <el-select v-model="filters.ruleId" placeholder="请选择" clearable filterable class="rule-select">
                <el-option v-for="r in alertRules" :key="r.id" :label="r.name" :value="r.id" />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :icon="Search" native-type="submit">查询</el-button>
              <el-button :icon="Refresh" @click="handleReset">重置</el-button>
            </el-form-item>
          </el-form>

          <el-table v-loading="eventsLoading" :data="events" row-key="id">
            <el-table-column label="级别" width="80">
              <template #default="{ row }">
                <el-tag :type="severityMeta(row.severity).tag" disable-transitions>
                  {{ severityMeta(row.severity).label }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="ruleName" label="规则" min-width="150" show-overflow-tooltip />
            <el-table-column label="指标" min-width="170" show-overflow-tooltip>
              <template #default="{ row }">{{ metricLabel(row.metric, row.series) }}</template>
            </el-table-column>
            <el-table-column label="值 / 条件" min-width="170">
              <template #default="{ row }">
                <span :class="{ danger: row.status === 'firing' }">{{ formatValue(row.metric, row.value) }}</span>
                <span class="hint"> / {{ row.operator }} {{ formatValue(row.metric, row.threshold) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tag :type="row.status === 'firing' ? 'danger' : 'success'" effect="plain" disable-transitions>
                  {{ row.status === 'firing' ? '告警中' : '已恢复' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="触发时间" width="170">
              <template #default="{ row }">{{ formatDateTime(row.firedAt) }}</template>
            </el-table-column>
            <el-table-column label="持续" width="110">
              <template #default="{ row }">{{ alertDuration(row) }}</template>
            </el-table-column>
            <el-table-column label="通知" width="90">
              <template #default="{ row }">
                <el-tooltip v-if="row.notifyError" :content="row.notifyError" placement="top">
                  <el-tag type="danger" disable-transitions>失败</el-tag>
                </el-tooltip>
                <el-tooltip v-else-if="row.notifiedAt" :content="formatDateTime(row.notifiedAt)" placement="top">
                  <el-tag type="success" disable-transitions>已发送</el-tag>
                </el-tooltip>
                <span v-else class="hint">—</span>
              </template>
            </el-table-column>
            <el-table-column label="确认" width="150" fixed="right">
              <template #default="{ row }">
                <el-tooltip v-if="row.ackAt" :content="formatDateTime(row.ackAt)" placement="top">
                  <span class="hint">{{ row.ackBy }} 已确认</span>
                </el-tooltip>
                <el-button v-else-if="can('ack')" type="primary" link :icon="Check" @click="handleAck(row)">
                  确认
                </el-button>
                <span v-else class="hint">未确认</span>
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
              @current-change="loadEvents"
              @size-change="handleSizeChange"
            />
          </div>
        </el-tab-pane>

        <el-tab-pane label="告警规则" name="rules">
          <div class="toolbar">
            <el-button v-if="permission.isSuperAdmin" type="primary" :icon="Plus" @click="openRuleDialog()">
              新增规则
            </el-button>
            <el-button :icon="Refresh" @click="loadRules">刷新</el-button>
            <span class="hint">规则每个采集周期评估一次；指标持续满足条件达到设定时长后触发告警，恢复后自动解除</span>
          </div>
          <el-table v-loading="rulesLoading" :data="alertRules" row-key="id">
            <el-table-column prop="name" label="规则名称" min-width="150" show-overflow-tooltip />
            <el-table-column label="指标" min-width="170" show-overflow-tooltip>
              <template #default="{ row }">{{ metricLabel(row.metric, row.series) }}</template>
            </el-table-column>
            <el-table-column label="条件" min-width="150">
              <template #default="{ row }">
                {{ row.operator }} {{ formatValue(row.metric, row.threshold) }}
                <span class="hint">持续 {{ row.forSeconds ? formatDuration(row.forSeconds) : '0秒' }}</span>
              </template>
            </el-table-column>
            <el-table-column label="级别" width="80">
              <template #default="{ row }">
                <el-tag :type="severityMeta(row.severity).tag" disable-transitions>
                  {{ severityMeta(row.severity).label }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="重复通知" width="110">
              <template #default="{ row }">
                {{ row.repeatMinutes ? `每 ${formatDuration(row.repeatMinutes * 60)}` : '不重复' }}
              </template>
            </el-table-column>
            <el-table-column label="收件人" min-width="180" show-overflow-tooltip>
              <template #default="{ row }">{{ row.receivers || '超级管理员' }}</template>
            </el-table-column>
            <el-table-column label="启用" width="80">
              <template #default="{ row }">
                <el-switch
                  v-model="row.enabled"
                  :disabled="!permission.isSuperAdmin"
                  @change="handleEnabledChange(row)"
                />
              </template>
            </el-table-column>
            <el-table-column v-if="permission.isSuperAdmin" label="操作" width="240" fixed="right">
              <template #default="{ row }">
                <el-button
                  type="primary"
                  link
                  :icon="Message"
                  :loading="testing === row.id"
                  @click="handleTest(row)"
                >
                  测试通知
                </el-button>
                <el-button type="primary" link :icon="Edit" @click="openRuleDialog(row)">编辑</el-button>
                <el-button type="danger" link :icon="Delete" @click="handleDelete(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <AlertRuleDialog ref="dialogRef" :metrics="metrics" :overview="overview" @saved="loadRules" />
  </div>
</template>

<style scoped>
.main-card {
  border: none;
}

.filters :deep(.el-form-item) {
  margin-bottom: 12px;
}

.select {
  width: 140px;
}

.rule-select {
  width: 200px;
}

.toolbar {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 12px;
}

.toolbar .hint {
  margin-left: 8px;
}

.hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.danger {
  color: var(--el-color-danger);
  font-weight: 600;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
