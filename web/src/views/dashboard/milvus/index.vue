<script setup lang="ts">
import {
  MILVUS_LAYOUT,
  formatDuration,
  formatMetricValue,
  latest,
  type MilvusCollection,
  type MonitorOverview,
} from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

const isBlocked = (o: MonitorOverview) => !o.milvus

/** 平均搜索延迟超过 200ms 提示关注，超过 1s 标红，与默认告警阈值一致 */
function latencyColor(v: number | null) {
  if (v === null) return undefined
  if (v >= 1000) return 'var(--el-color-danger)'
  if (v >= 200) return 'var(--el-color-warning)'
  return undefined
}

function warnIfPositive(v: number | null) {
  return v ? 'var(--el-color-warning)' : undefined
}

const LOAD_STATES: Record<string, { label: string; tag: 'success' | 'warning' | 'info' }> = {
  LoadStateLoaded: { label: '已加载', tag: 'success' },
  LoadStateLoading: { label: '加载中', tag: 'warning' },
  LoadStateNotLoad: { label: '未加载', tag: 'info' },
}

function loadState(row: MilvusCollection) {
  const s = LOAD_STATES[row.loadState] ?? { label: row.loadState || '—', tag: 'info' as const }
  return row.loadState === 'LoadStateLoading' ? { ...s, label: `${s.label} ${row.loadProgress}%` } : s
}
</script>

<template>
  <DashboardPage :layout="MILVUS_LAYOUT" :is-blocked="isBlocked">
    <template #title="{ overview }">
      <span class="title-main">Milvus</span>
      <span v-if="overview?.milvus" class="hint">
        {{ overview.milvus.addr }}
        <template v-if="overview.milvus.version"> · {{ overview.milvus.version }}</template>
      </span>
    </template>

    <template #blocked>
      <el-empty description="未启用 Milvus，请修改配置文件 server/config.yaml：将 milvus.enabled 设为 true 并填写 milvus.address 后重启服务" />
    </template>

    <template #stats="{ overview }">
      <StatCard label="运行状态" :color="overview.milvus?.up ? 'var(--el-color-success)' : 'var(--el-color-danger)'">
        {{ overview.milvus?.up ? '正常' : '不可用' }}
        <template #sub>
          <span v-if="overview.milvus?.up">
            已运行 {{ latest(overview, 'milvus.uptime') === null ? '—' : formatDuration(latest(overview, 'milvus.uptime')!) }}
          </span>
          <span v-else class="danger" :title="overview.milvus?.error">{{ overview.milvus?.error || '—' }}</span>
        </template>
      </StatCard>
      <StatCard label="响应延迟">
        {{ formatMetricValue(latest(overview, 'milvus.latency_ms'), 'ms') }}
        <template #sub>列出集合的往返耗时</template>
      </StatCard>
      <StatCard label="每秒搜索">
        {{ formatMetricValue(latest(overview, 'milvus.search_qps'), 'perSecond') }}
        <template #sub>
          查询 {{ formatMetricValue(latest(overview, 'milvus.query_qps'), 'perSecond') }} · 写入
          {{ formatMetricValue(latest(overview, 'milvus.write_qps'), 'perSecond') }}
        </template>
      </StatCard>
      <StatCard label="平均搜索延迟" :color="latencyColor(latest(overview, 'milvus.search_latency_ms'))">
        {{ formatMetricValue(latest(overview, 'milvus.search_latency_ms'), 'ms') }}
        <template #sub>查询 {{ formatMetricValue(latest(overview, 'milvus.query_latency_ms'), 'ms') }}</template>
      </StatCard>
      <StatCard label="失败请求" :color="warnIfPositive(latest(overview, 'milvus.fail_per_sec'))">
        {{ formatMetricValue(latest(overview, 'milvus.fail_per_sec'), 'perSecond') }}
        <template #sub>含参数错误和限流拒绝</template>
      </StatCard>
      <StatCard label="集合">
        {{ latest(overview, 'milvus.collections') ?? '—' }}
        <template #sub>
          已加载 {{ latest(overview, 'milvus.loaded_collections') ?? '—' }} · 库
          {{ latest(overview, 'milvus.databases') ?? '—' }}
        </template>
      </StatCard>
      <StatCard label="实体总数">
        {{ formatMetricValue(latest(overview, 'milvus.rows'), 'count') }}
        <template #sub>只统计已 flush 的数据</template>
      </StatCard>
      <StatCard label="CPU 占比">
        {{ formatMetricValue(latest(overview, 'milvus.cpu'), 'percent') }}
        <template #sub>常驻内存 {{ formatMetricValue(latest(overview, 'milvus.rss'), 'bytes') }}</template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-alert
        v-if="overview.milvus?.up && overview.milvus.metricsError"
        type="warning"
        show-icon
        :closable="false"
        class="metrics-alert"
        :title="`无法读取 ${overview.milvus.metricsAddr} 的 /metrics，请求量、延迟和资源指标暂缺`"
        :description="overview.milvus.metricsError"
      />
      <el-descriptions v-if="overview.milvus" :column="4" size="small">
        <el-descriptions-item label="地址">{{ overview.milvus.addr }}</el-descriptions-item>
        <el-descriptions-item label="指标地址">{{ overview.milvus.metricsAddr }}</el-descriptions-item>
        <el-descriptions-item label="版本">{{ overview.milvus.version || '—' }}</el-descriptions-item>
        <el-descriptions-item label="默认库">{{ overview.milvus.database }}</el-descriptions-item>
        <el-descriptions-item label="全部库" :span="3">
          {{ overview.milvus.databases?.join('，') || '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="页面更新">{{ updatedAt || '—' }}</el-descriptions-item>
      </el-descriptions>
    </template>

    <template #footer="{ overview }">
      <el-card shadow="never" class="plain-card">
        <template #header>
          <div class="card-header">
            <span>集合</span>
            <span class="hint">
              行数只含已 flush 的数据<template v-if="overview.milvus?.truncated">，集合较多，仅列出前 100 个</template>
            </span>
          </div>
        </template>
        <el-table :data="overview.milvus?.collections ?? []" size="small" empty-text="没有集合">
          <el-table-column prop="database" label="库" width="160" />
          <el-table-column prop="name" label="集合" min-width="200" />
          <el-table-column label="行数" width="160">
            <template #default="{ row }">{{ row.error ? '—' : formatMetricValue(row.rows, 'count') }}</template>
          </el-table-column>
          <el-table-column label="加载状态" width="140">
            <template #default="{ row }">
              <span v-if="row.error" class="danger" :title="row.error">查询失败</span>
              <el-tag v-else :type="loadState(row).tag" size="small">{{ loadState(row).label }}</el-tag>
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>
  </DashboardPage>
</template>

<style scoped>
.title-main {
  font-size: 16px;
  font-weight: 600;
}

.hint {
  font-size: 12px;
  font-weight: normal;
  color: var(--el-text-color-secondary);
}

.plain-card {
  border: none;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
}

.metrics-alert {
  margin-bottom: 12px;
}

.danger {
  color: var(--el-color-danger);
}
</style>
