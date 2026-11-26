<script setup lang="ts">
import {
  MYSQL_LAYOUT,
  formatBytes,
  formatDuration,
  formatMetricValue,
  latest,
  usageColor,
  type MonitorOverview,
} from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

const isBlocked = (o: MonitorOverview) => !o.mysql

/** 缓冲池命中率低于 99% 说明较多读请求落到磁盘，低于 95% 标红 */
function hitRateColor(v: number | null) {
  if (v === null) return undefined
  if (v < 95) return 'var(--el-color-danger)'
  if (v < 99) return 'var(--el-color-warning)'
  return undefined
}

function slowColor(v: number | null) {
  return v ? 'var(--el-color-warning)' : undefined
}
</script>

<template>
  <DashboardPage :layout="MYSQL_LAYOUT" :is-blocked="isBlocked">
    <template #title="{ overview }">
      <span class="title-main">MySQL</span>
      <span v-if="overview?.mysql" class="hint">
        {{ overview.mysql.addr }}/{{ overview.mysql.database }}
        <template v-if="overview.mysql.version"> · v{{ overview.mysql.version }}</template>
      </span>
    </template>

    <template #blocked>
      <el-empty description="未启用 MySQL，请修改配置文件 server/config.yaml：将 mysql.enabled 设为 true 并填写 mysql.host、mysql.database 等连接信息后重启服务" />
    </template>

    <template #stats="{ overview }">
      <StatCard label="运行状态" :color="overview.mysql?.up ? 'var(--el-color-success)' : 'var(--el-color-danger)'">
        {{ overview.mysql?.up ? '正常' : '不可用' }}
        <template #sub>
          <span v-if="overview.mysql?.up">
            已运行 {{ latest(overview, 'mysql.uptime') === null ? '—' : formatDuration(latest(overview, 'mysql.uptime')!) }}
          </span>
          <span v-else class="danger" :title="overview.mysql?.error">{{ overview.mysql?.error || '—' }}</span>
        </template>
      </StatCard>
      <StatCard label="响应延迟">
        {{ formatMetricValue(latest(overview, 'mysql.latency_ms'), 'ms') }}
        <template #sub>PING 往返耗时</template>
      </StatCard>
      <StatCard label="连接数" :color="usageColor(latest(overview, 'mysql.conn_used_pct'))">
        {{ latest(overview, 'mysql.threads_connected') ?? '—' }}
        <template #sub>
          上限 {{ overview.mysql?.maxConnections || '—' }} ·
          {{ formatMetricValue(latest(overview, 'mysql.conn_used_pct'), 'percent') }}
        </template>
      </StatCard>
      <StatCard label="活跃线程">
        {{ latest(overview, 'mysql.threads_running') ?? '—' }}
        <template #sub>历史最大连接 {{ latest(overview, 'mysql.max_used_connections') ?? '—' }}</template>
      </StatCard>
      <StatCard label="每秒查询">
        {{ formatMetricValue(latest(overview, 'mysql.qps'), 'perSecond') }}
        <template #sub>事务 {{ formatMetricValue(latest(overview, 'mysql.tps'), 'perSecond') }}</template>
      </StatCard>
      <StatCard label="慢查询" :color="slowColor(latest(overview, 'mysql.slow_per_sec'))">
        {{ formatMetricValue(latest(overview, 'mysql.slow_per_sec'), 'perSecond') }}
        <template #sub>
          <template v-if="overview.mysql?.slowQueryLog">阈值 {{ overview.mysql.longQueryTime }} 秒</template>
          <template v-else>慢查询日志未开启 · 阈值 {{ overview.mysql?.longQueryTime ?? '—' }} 秒</template>
        </template>
      </StatCard>
      <StatCard label="缓冲池命中率" :color="hitRateColor(latest(overview, 'mysql.buffer_pool_hit_rate'))">
        {{ formatMetricValue(latest(overview, 'mysql.buffer_pool_hit_rate'), 'percent') }}
        <template #sub>使用率 {{ formatMetricValue(latest(overview, 'mysql.buffer_pool_used_pct'), 'percent') }}</template>
      </StatCard>
      <StatCard label="数据大小">
        {{ formatMetricValue(latest(overview, 'mysql.data_size'), 'bytes') }}
        <template #sub>库 {{ overview.mysql?.database || '—' }}，含索引</template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-descriptions v-if="overview.mysql" :column="4" size="small">
        <el-descriptions-item label="地址">{{ overview.mysql.addr }}</el-descriptions-item>
        <el-descriptions-item label="数据库">{{ overview.mysql.database || '—' }}</el-descriptions-item>
        <el-descriptions-item label="版本">{{ overview.mysql.version || '—' }}</el-descriptions-item>
        <el-descriptions-item label="发行版">{{ overview.mysql.versionComment || '—' }}</el-descriptions-item>
        <el-descriptions-item label="字符集">{{ overview.mysql.characterSet || '—' }}</el-descriptions-item>
        <el-descriptions-item label="最大连接数">{{ overview.mysql.maxConnections || '—' }}</el-descriptions-item>
        <el-descriptions-item label="缓冲池大小">
          {{ overview.mysql.bufferPoolSize ? formatBytes(overview.mysql.bufferPoolSize) : '—' }}
        </el-descriptions-item>
        <el-descriptions-item label="只读">{{ overview.mysql.up ? (overview.mysql.readOnly ? '是' : '否') : '—' }}</el-descriptions-item>
        <el-descriptions-item label="慢查询日志">
          {{ overview.mysql.up ? (overview.mysql.slowQueryLog ? '已开启' : '未开启') : '—' }}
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
