<script setup lang="ts">
import {
  REDIS_LAYOUT,
  formatBytes,
  formatDuration,
  formatMetricValue,
  latest,
  usageColor,
  type MonitorOverview,
} from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

const isBlocked = (o: MonitorOverview) => !o.redis

/** 命中率低于 80% 提示关注，低于 50% 标红 */
function hitRateColor(v: number | null) {
  if (v === null) return undefined
  if (v < 50) return 'var(--el-color-danger)'
  if (v < 80) return 'var(--el-color-warning)'
  return undefined
}

/** 碎片率大于 1.5 说明内存浪费较多，小于 1 说明使用了 swap */
function fragColor(v: number | null) {
  if (v === null) return undefined
  return v > 1.5 || v < 1 ? 'var(--el-color-warning)' : undefined
}
</script>

<template>
  <DashboardPage :layout="REDIS_LAYOUT" :is-blocked="isBlocked">
    <template #title="{ overview }">
      <span class="title-main">Redis</span>
      <span v-if="overview?.redis" class="hint">
        {{ overview.redis.addr }}
        <template v-if="overview.redis.version"> · v{{ overview.redis.version }}</template>
      </span>
    </template>

    <template #blocked>
      <el-empty description="服务端未接入 Redis，无法采集 Redis 指标" />
    </template>

    <template #stats="{ overview }">
      <StatCard label="运行状态" :color="overview.redis?.up ? 'var(--el-color-success)' : 'var(--el-color-danger)'">
        {{ overview.redis?.up ? '正常' : '不可用' }}
        <template #sub>
          <span v-if="overview.redis?.up">
            已运行 {{ latest(overview, 'redis.uptime') === null ? '—' : formatDuration(latest(overview, 'redis.uptime')!) }}
          </span>
          <span v-else class="danger" :title="overview.redis?.error">{{ overview.redis?.error || '—' }}</span>
        </template>
      </StatCard>
      <StatCard label="响应延迟">
        {{ formatMetricValue(latest(overview, 'redis.latency_ms'), 'ms') }}
        <template #sub>PING 往返耗时</template>
      </StatCard>
      <StatCard label="已用内存" :color="usageColor(latest(overview, 'redis.mem_used_pct'))">
        {{ formatMetricValue(latest(overview, 'redis.used_memory'), 'bytes') }}
        <template #sub>
          <template v-if="overview.redis?.maxmemory">
            上限 {{ formatBytes(overview.redis.maxmemory) }} ·
            {{ formatMetricValue(latest(overview, 'redis.mem_used_pct'), 'percent') }}
          </template>
          <template v-else>峰值 {{ formatMetricValue(latest(overview, 'redis.used_memory_peak'), 'bytes') }}</template>
        </template>
      </StatCard>
      <StatCard label="内存碎片率" :color="fragColor(latest(overview, 'redis.mem_frag_ratio'))">
        {{ formatMetricValue(latest(overview, 'redis.mem_frag_ratio'), 'count') }}
        <template #sub>常驻 {{ formatMetricValue(latest(overview, 'redis.used_memory_rss'), 'bytes') }}</template>
      </StatCard>
      <StatCard label="连接数">
        {{ latest(overview, 'redis.clients') ?? '—' }}
        <template #sub>阻塞 {{ latest(overview, 'redis.blocked_clients') ?? '—' }}</template>
      </StatCard>
      <StatCard label="每秒命令数">
        {{ formatMetricValue(latest(overview, 'redis.ops_per_sec'), 'perSecond') }}
        <template #sub>CPU {{ formatMetricValue(latest(overview, 'redis.cpu'), 'percent') }}</template>
      </StatCard>
      <StatCard label="命中率" :color="hitRateColor(latest(overview, 'redis.hit_rate'))">
        {{ formatMetricValue(latest(overview, 'redis.hit_rate'), 'percent') }}
        <template #sub>最近一个采集周期内的查询</template>
      </StatCard>
      <StatCard label="Key 总数">
        {{ latest(overview, 'redis.keys') ?? '—' }}
        <template #sub>带过期时间 {{ latest(overview, 'redis.expires') ?? '—' }}</template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-descriptions v-if="overview.redis" :column="4" size="small">
        <el-descriptions-item label="地址">{{ overview.redis.addr }}</el-descriptions-item>
        <el-descriptions-item label="版本">{{ overview.redis.version || '—' }}</el-descriptions-item>
        <el-descriptions-item label="运行模式">{{ overview.redis.mode || '—' }}</el-descriptions-item>
        <el-descriptions-item label="角色">
          {{ overview.redis.role || '—' }}
          <template v-if="overview.redis.connectedSlaves">· {{ overview.redis.connectedSlaves }} 个从节点</template>
        </el-descriptions-item>
        <el-descriptions-item label="操作系统">{{ overview.redis.os || '—' }}</el-descriptions-item>
        <el-descriptions-item label="最大内存">
          {{ overview.redis.maxmemory ? formatBytes(overview.redis.maxmemory) : '不限制' }}
        </el-descriptions-item>
        <el-descriptions-item label="淘汰策略">{{ overview.redis.maxmemoryPolicy || '—' }}</el-descriptions-item>
        <el-descriptions-item label="页面更新">{{ updatedAt || '—' }}</el-descriptions-item>
      </el-descriptions>
    </template>

    <template #footer="{ overview }">
      <el-card shadow="never" class="plain-card">
        <template #header>
          <div class="card-header">
            <span>Keyspace</span>
            <span class="hint">各库的 key 数量</span>
          </div>
        </template>
        <el-table :data="overview.redis?.keyspace ?? []" size="small" empty-text="没有数据">
          <el-table-column prop="db" label="库" width="120" />
          <el-table-column prop="keys" label="Key 数量" />
          <el-table-column prop="expires" label="带过期时间" />
          <el-table-column label="过期占比">
            <template #default="{ row }">
              {{ row.keys ? formatMetricValue((row.expires / row.keys) * 100, 'percent') : '—' }}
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

.danger {
  color: var(--el-color-danger);
}
</style>
