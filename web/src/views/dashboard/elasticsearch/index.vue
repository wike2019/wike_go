<script setup lang="ts">
import {
  ES_LAYOUT,
  formatBytes,
  formatDuration,
  formatMetricValue,
  latest,
  usageColor,
  type ESNode,
  type MonitorOverview,
} from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

const isBlocked = (o: MonitorOverview) => !o.es

const HEALTH: Record<string, { label: string; tag: 'success' | 'warning' | 'danger'; color: string }> = {
  green: { label: '绿色', tag: 'success', color: 'var(--el-color-success)' },
  yellow: { label: '黄色', tag: 'warning', color: 'var(--el-color-warning)' },
  red: { label: '红色', tag: 'danger', color: 'var(--el-color-danger)' },
}

function health(status: string | null | undefined) {
  return (status && HEALTH[status]) || { label: status || '—', tag: 'info' as const, color: undefined }
}

/** 与 Elasticsearch 的磁盘水位一致：85% 起不再分配副本，90% 起迁出分片 */
function diskColor(v: number | null) {
  if (v === null) return undefined
  if (v >= 90) return 'var(--el-color-danger)'
  if (v >= 85) return 'var(--el-color-warning)'
  return undefined
}

function warnIfPositive(v: number | null) {
  return v ? 'var(--el-color-warning)' : undefined
}

function heapPct(n: ESNode) {
  return n.heapMax > 0 ? (n.heapUsed / n.heapMax) * 100 : null
}

function diskPct(n: ESNode) {
  return n.diskTotal > 0 ? ((n.diskTotal - n.diskAvailable) / n.diskTotal) * 100 : null
}

function productName(distribution: string | undefined) {
  return distribution === 'opensearch' ? 'OpenSearch' : 'Elasticsearch'
}
</script>

<template>
  <DashboardPage :layout="ES_LAYOUT" :is-blocked="isBlocked">
    <template #title="{ overview }">
      <span class="title-main">{{ productName(overview?.es?.distribution) }}</span>
      <span v-if="overview?.es" class="hint">
        {{ overview.es.addr }}
        <template v-if="overview.es.clusterName"> · {{ overview.es.clusterName }}</template>
        <template v-if="overview.es.version"> · v{{ overview.es.version }}</template>
      </span>
    </template>

    <template #blocked>
      <el-empty description="未启用 Elasticsearch 监控，请修改配置文件 server/config.yaml：将 monitor.elasticsearch.enabled 设为 true 并填写 monitor.elasticsearch.address 后重启服务" />
    </template>

    <template #stats="{ overview }">
      <StatCard label="运行状态" :color="overview.es?.up ? 'var(--el-color-success)' : 'var(--el-color-danger)'">
        {{ overview.es?.up ? '正常' : '不可用' }}
        <template #sub>
          <span v-if="overview.es?.up">
            响应 {{ formatMetricValue(latest(overview, 'es.latency_ms'), 'ms') }} · 已运行
            {{ latest(overview, 'es.uptime') === null ? '—' : formatDuration(latest(overview, 'es.uptime')!) }}
          </span>
          <span v-else class="danger" :title="overview.es?.error">{{ overview.es?.error || '—' }}</span>
        </template>
      </StatCard>
      <StatCard label="集群健康" :color="health(overview.es?.status).color">
        {{ overview.es?.up ? health(overview.es.status).label : '—' }}
        <template #sub>
          活跃分片 {{ formatMetricValue(latest(overview, 'es.active_shards_pct'), 'percent') }}
        </template>
      </StatCard>
      <StatCard label="未分配分片" :color="warnIfPositive(latest(overview, 'es.unassigned_shards'))">
        {{ latest(overview, 'es.unassigned_shards') ?? '—' }}
        <template #sub>
          活跃 {{ latest(overview, 'es.active_shards') ?? '—' }} · 主分片
          {{ latest(overview, 'es.active_primary_shards') ?? '—' }}
        </template>
      </StatCard>
      <StatCard label="节点">
        {{ latest(overview, 'es.nodes') ?? '—' }}
        <template #sub>数据节点 {{ latest(overview, 'es.data_nodes') ?? '—' }}</template>
      </StatCard>
      <StatCard label="每秒写入">
        {{ formatMetricValue(latest(overview, 'es.index_per_sec'), 'perSecond') }}
        <template #sub>平均 {{ formatMetricValue(latest(overview, 'es.index_latency_ms'), 'ms') }}</template>
      </StatCard>
      <StatCard label="每秒查询">
        {{ formatMetricValue(latest(overview, 'es.search_per_sec'), 'perSecond') }}
        <template #sub>平均 {{ formatMetricValue(latest(overview, 'es.search_latency_ms'), 'ms') }}</template>
      </StatCard>
      <StatCard label="堆内存使用率" :color="usageColor(latest(overview, 'es.heap_used_pct'))">
        {{ formatMetricValue(latest(overview, 'es.heap_used_pct'), 'percent') }}
        <template #sub>
          {{ formatMetricValue(latest(overview, 'es.heap_used'), 'bytes') }} /
          {{ formatMetricValue(latest(overview, 'es.heap_max'), 'bytes') }}
        </template>
      </StatCard>
      <StatCard label="磁盘使用率" :color="diskColor(latest(overview, 'es.disk_used_pct'))">
        {{ formatMetricValue(latest(overview, 'es.disk_used_pct'), 'percent') }}
        <template #sub>使用率最高的节点</template>
      </StatCard>
      <StatCard label="文档">
        {{ formatMetricValue(latest(overview, 'es.docs'), 'count') }}
        <template #sub>
          索引 {{ latest(overview, 'es.indices') ?? '—' }} · 存储
          {{ formatMetricValue(latest(overview, 'es.store_size'), 'bytes') }}
        </template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-alert
        v-if="overview.es?.up && overview.es.statsError"
        type="warning"
        show-icon
        :closable="false"
        class="metrics-alert"
        title="部分统计接口调用失败，对应指标暂缺；开启认证时请确认账号有 monitor 权限"
        :description="overview.es.statsError"
      />
      <el-descriptions v-if="overview.es" :column="4" size="small">
        <el-descriptions-item label="地址">{{ overview.es.addr }}</el-descriptions-item>
        <el-descriptions-item label="集群名">{{ overview.es.clusterName || '—' }}</el-descriptions-item>
        <el-descriptions-item label="版本">
          {{ overview.es.version ? `${productName(overview.es.distribution)} ${overview.es.version}` : '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="集群健康">
          <el-tag v-if="overview.es.up" :type="health(overview.es.status).tag" size="small">
            {{ health(overview.es.status).label }}
          </el-tag>
          <template v-else>—</template>
        </el-descriptions-item>
        <el-descriptions-item label="待处理任务">{{ latest(overview, 'es.pending_tasks') ?? '—' }}</el-descriptions-item>
        <el-descriptions-item label="页面更新">{{ updatedAt || '—' }}</el-descriptions-item>
      </el-descriptions>
    </template>

    <template #footer="{ overview }">
      <el-card shadow="never" class="plain-card">
        <template #header>
          <div class="card-header">
            <span>节点</span>
          </div>
        </template>
        <el-table :data="overview.es?.nodes ?? []" size="small" empty-text="没有节点数据">
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="ip" label="地址" width="170" />
          <el-table-column label="角色" min-width="220">
            <template #default="{ row }">{{ row.roles?.join('，') || '—' }}</template>
          </el-table-column>
          <el-table-column label="堆内存" width="200">
            <template #default="{ row }">
              <span :style="{ color: usageColor(heapPct(row)) }">{{ formatMetricValue(heapPct(row), 'percent') }}</span>
              <span class="hint"> {{ formatBytes(row.heapUsed) }} / {{ formatBytes(row.heapMax) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="CPU" width="90">
            <template #default="{ row }">{{ row.cpu < 0 ? '—' : formatMetricValue(row.cpu, 'percent') }}</template>
          </el-table-column>
          <el-table-column label="磁盘" width="200">
            <template #default="{ row }">
              <span :style="{ color: diskColor(diskPct(row)) }">{{ formatMetricValue(diskPct(row), 'percent') }}</span>
              <span v-if="row.diskTotal" class="hint"> 剩余 {{ formatBytes(row.diskAvailable) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="运行时长" width="130">
            <template #default="{ row }">{{ formatDuration(row.uptime) }}</template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="plain-card">
        <template #header>
          <div class="card-header">
            <span>索引</span>
            <span class="hint">
              按存储大小排序，不含隐藏索引和系统索引<template v-if="overview.es?.truncated">，仅列出最大的 100 个</template>
            </span>
          </div>
        </template>
        <el-table :data="overview.es?.indices ?? []" size="small" empty-text="没有索引">
          <el-table-column prop="name" label="索引" min-width="220" />
          <el-table-column label="健康" width="100">
            <template #default="{ row }">
              <el-tag v-if="row.status === 'close'" type="info" size="small">已关闭</el-tag>
              <el-tag v-else :type="health(row.health).tag" size="small">{{ health(row.health).label }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="主分片 / 副本" width="130">
            <template #default="{ row }">{{ row.primaries }} / {{ row.replicas }}</template>
          </el-table-column>
          <el-table-column label="文档数" width="160">
            <template #default="{ row }">
              {{ row.status === 'close' ? '—' : formatMetricValue(row.docs, 'count') }}
            </template>
          </el-table-column>
          <el-table-column label="存储大小（含副本）" width="170">
            <template #default="{ row }">{{ row.status === 'close' ? '—' : formatBytes(row.storeSize) }}</template>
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
