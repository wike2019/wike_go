<script setup lang="ts">
import {
  POSTGRES_LAYOUT,
  formatBytes,
  formatDuration,
  formatMetricValue,
  latest,
  usageColor,
  type MonitorOverview,
} from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

const isBlocked = (o: MonitorOverview) => !o.postgres

/** 缓存命中率低于 99% 说明较多读请求落到磁盘，低于 95% 标红 */
function hitRateColor(v: number | null) {
  if (v === null) return undefined
  if (v < 95) return 'var(--el-color-danger)'
  if (v < 99) return 'var(--el-color-warning)'
  return undefined
}

/** 事务持续 1 分钟以上为警告，10 分钟以上标红，长事务会阻止 VACUUM 回收死元组 */
function xactColor(v: number | null) {
  if (v === null) return undefined
  if (v >= 600) return 'var(--el-color-danger)'
  if (v >= 60) return 'var(--el-color-warning)'
  return undefined
}

function warnIfPositive(v: number | null) {
  return v ? 'var(--el-color-warning)' : undefined
}

function slowLog(v: string | undefined) {
  if (!v) return '—'
  return v === '-1' ? '未开启' : `超过 ${v} 记录`
}
</script>

<template>
  <DashboardPage :layout="POSTGRES_LAYOUT" :is-blocked="isBlocked">
    <template #title="{ overview }">
      <span class="title-main">PostgreSQL</span>
      <span v-if="overview?.postgres" class="hint">
        {{ overview.postgres.addr }}/{{ overview.postgres.database }}
        <template v-if="overview.postgres.version"> · v{{ overview.postgres.version }}</template>
      </span>
    </template>

    <template #blocked>
      <el-empty description="未启用 PostgreSQL 监控，请修改配置文件 server/config.yaml：将 monitor.postgres.enabled 设为 true 并填写 monitor.postgres.host 等连接信息后重启服务" />
    </template>

    <template #stats="{ overview }">
      <StatCard label="运行状态" :color="overview.postgres?.up ? 'var(--el-color-success)' : 'var(--el-color-danger)'">
        {{ overview.postgres?.up ? (overview.postgres.inRecovery ? '正常（备库）' : '正常') : '不可用' }}
        <template #sub>
          <span v-if="overview.postgres?.up">
            已运行 {{ latest(overview, 'postgres.uptime') === null ? '—' : formatDuration(latest(overview, 'postgres.uptime')!) }}
          </span>
          <span v-else class="danger" :title="overview.postgres?.error">{{ overview.postgres?.error || '—' }}</span>
        </template>
      </StatCard>
      <StatCard label="响应延迟">
        {{ formatMetricValue(latest(overview, 'postgres.latency_ms'), 'ms') }}
        <template #sub>PING 往返耗时</template>
      </StatCard>
      <StatCard label="连接数" :color="usageColor(latest(overview, 'postgres.conn_used_pct'))">
        {{ latest(overview, 'postgres.connections') ?? '—' }}
        <template #sub>
          上限 {{ overview.postgres?.maxConnections || '—' }} ·
          {{ formatMetricValue(latest(overview, 'postgres.conn_used_pct'), 'percent') }}
        </template>
      </StatCard>
      <StatCard label="活跃连接" :color="warnIfPositive(latest(overview, 'postgres.idle_in_tx'))">
        {{ latest(overview, 'postgres.active_connections') ?? '—' }}
        <template #sub>事务中空闲 {{ latest(overview, 'postgres.idle_in_tx') ?? '—' }}</template>
      </StatCard>
      <StatCard label="每秒事务">
        {{ formatMetricValue(latest(overview, 'postgres.tps'), 'perSecond') }}
        <template #sub>回滚 {{ formatMetricValue(latest(overview, 'postgres.rollback_per_sec'), 'perSecond') }}</template>
      </StatCard>
      <StatCard label="缓存命中率" :color="hitRateColor(latest(overview, 'postgres.cache_hit_rate'))">
        {{ formatMetricValue(latest(overview, 'postgres.cache_hit_rate'), 'percent') }}
        <template #sub>
          shared_buffers {{ overview.postgres?.sharedBuffers ? formatBytes(overview.postgres.sharedBuffers) : '—' }}
        </template>
      </StatCard>
      <StatCard label="最长事务" :color="xactColor(latest(overview, 'postgres.longest_xact'))">
        {{ formatMetricValue(latest(overview, 'postgres.longest_xact'), 'seconds') }}
        <template #sub>锁等待 {{ latest(overview, 'postgres.lock_waits') ?? '—' }}</template>
      </StatCard>
      <StatCard label="数据库大小">
        {{ formatMetricValue(latest(overview, 'postgres.db_size'), 'bytes') }}
        <template #sub>库 {{ overview.postgres?.database || '—' }}</template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-descriptions v-if="overview.postgres" :column="4" size="small">
        <el-descriptions-item label="地址">{{ overview.postgres.addr }}</el-descriptions-item>
        <el-descriptions-item label="数据库">{{ overview.postgres.database || '—' }}</el-descriptions-item>
        <el-descriptions-item label="版本">{{ overview.postgres.version || '—' }}</el-descriptions-item>
        <el-descriptions-item label="角色">
          {{ overview.postgres.up ? (overview.postgres.inRecovery ? '备库' : '主库') : '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="编码">{{ overview.postgres.encoding || '—' }}</el-descriptions-item>
        <el-descriptions-item label="最大连接数">{{ overview.postgres.maxConnections || '—' }}</el-descriptions-item>
        <el-descriptions-item label="shared_buffers">
          {{ overview.postgres.sharedBuffers ? formatBytes(overview.postgres.sharedBuffers) : '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="慢查询日志">
          {{ overview.postgres.up ? slowLog(overview.postgres.logMinDuration) : '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="扩展" :span="3">
          {{ overview.postgres.extensions?.join('，') || '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="页面更新">{{ updatedAt || '—' }}</el-descriptions-item>
      </el-descriptions>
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

.danger {
  color: var(--el-color-danger);
}
</style>
