<script setup lang="ts">
import { formatDateTime } from '@/types/operationLog'
import { APP_LAYOUT, formatMetricValue, latest, type MonitorOverview } from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

function storeText(o: MonitorOverview) {
  if (o.store.type !== 'tdengine') return '内存模式'
  return o.store.ready ? 'TDengine 正常' : 'TDengine 异常'
}

function formatTime(ms: number) {
  return ms ? formatDateTime(new Date(ms).toISOString()) : '—'
}
</script>

<template>
  <DashboardPage :layout="APP_LAYOUT">
    <template #title="{ overview }">
      <span class="title-main">wike 服务</span>
      <span v-if="overview" class="hint">PID {{ overview.info.pid }} · {{ overview.info.goVersion }}</span>
    </template>

    <template #stats="{ overview }">
      <StatCard label="进程 CPU 占比">
        {{ formatMetricValue(latest(overview, 'proc.cpu'), 'percent') }}
        <template #sub>按 {{ overview.info.logicalCores }} 个逻辑核折算</template>
      </StatCard>
      <StatCard label="常驻内存">
        {{ formatMetricValue(latest(overview, 'proc.rss'), 'bytes') }}
        <template #sub>Go 堆 {{ formatMetricValue(latest(overview, 'proc.heap'), 'bytes') }}</template>
      </StatCard>
      <StatCard label="Goroutine">
        {{ latest(overview, 'proc.goroutines') ?? '—' }}
        <template #sub>线程 {{ latest(overview, 'proc.threads') ?? '—' }}</template>
      </StatCard>
      <StatCard label="GC 频率">
        {{ formatMetricValue(latest(overview, 'proc.gc_per_min'), 'perMinute') }}
        <template #sub>平均暂停 {{ formatMetricValue(latest(overview, 'proc.gc_pause_ms'), 'ms') }}</template>
      </StatCard>
      <StatCard label="在线用户">
        {{ latest(overview, 'app.online_users') ?? '—' }}
      </StatCard>
      <StatCard label="会议房间 / 参会人数">
        {{ latest(overview, 'app.meeting_rooms') ?? '—' }}
        <span class="divider">/</span>
        {{ latest(overview, 'app.meeting_peers') ?? '—' }}
      </StatCard>
      <StatCard label="SQLite 数据库">
        {{ formatMetricValue(latest(overview, 'db.size'), 'bytes') }}
      </StatCard>
      <StatCard
        label="监控时序库"
        small
        :color="overview.store.type === 'tdengine' && !overview.store.ready ? 'var(--el-color-danger)' : undefined"
      >
        {{ storeText(overview) }}
        <template #sub>累计丢弃 {{ overview.store.dropped }} 个数据点</template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-descriptions :column="4" size="small">
        <el-descriptions-item label="Go 版本">{{ overview.info.goVersion }}</el-descriptions-item>
        <el-descriptions-item label="进程">PID {{ overview.info.pid }}</el-descriptions-item>
        <el-descriptions-item label="启动于">{{ formatTime(overview.info.startTime) }}</el-descriptions-item>
        <el-descriptions-item label="采集周期">{{ overview.interval }} 秒</el-descriptions-item>
        <el-descriptions-item label="时序库">{{ overview.store.type }}</el-descriptions-item>
        <el-descriptions-item label="最近写入">{{ formatTime(overview.store.lastWriteAt) }}</el-descriptions-item>
        <el-descriptions-item label="最近写入错误">
          <span :class="{ danger: overview.store.lastError }">
            {{ overview.store.lastError ? `${overview.store.lastError}（${formatTime(overview.store.lastErrorAt)}）` : '无' }}
          </span>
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
  color: var(--el-text-color-secondary);
}

.divider {
  margin: 0 2px;
  color: var(--el-text-color-placeholder);
}

.danger {
  color: var(--el-color-danger);
}
</style>
