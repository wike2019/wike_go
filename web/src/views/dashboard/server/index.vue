<script setup lang="ts">
import { formatDateTime } from '@/types/operationLog'
import {
  SERVER_LAYOUT,
  formatBytes,
  formatDuration,
  formatMetricValue,
  latest,
  maxLatest,
  sumLatest,
  usageColor,
} from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'
</script>

<template>
  <DashboardPage :layout="SERVER_LAYOUT">
    <template #title="{ overview }">
      <span class="title-main">{{ overview?.host || '—' }}</span>
      <span v-if="overview?.info.platform" class="hint">
        {{ overview.info.platform }} {{ overview.info.platformVersion }} · {{ overview.info.arch }}
      </span>
    </template>

    <template #stats="{ overview }">
      <StatCard label="CPU 使用率" :color="usageColor(latest(overview, 'cpu.usage'))">
        {{ formatMetricValue(latest(overview, 'cpu.usage'), 'percent') }}
        <template #sub>{{ overview.info.logicalCores }} 逻辑核 · {{ overview.info.physicalCores }} 物理核</template>
      </StatCard>
      <StatCard label="内存使用率" :color="usageColor(latest(overview, 'mem.used_pct'))">
        {{ formatMetricValue(latest(overview, 'mem.used_pct'), 'percent') }}
        <template #sub>
          {{ formatMetricValue(latest(overview, 'mem.used'), 'bytes') }} / {{ formatBytes(overview.info.memTotal) }}
        </template>
      </StatCard>
      <StatCard label="磁盘最高使用率" :color="usageColor(maxLatest(overview, 'disk.used_pct')?.value)">
        {{ formatMetricValue(maxLatest(overview, 'disk.used_pct')?.value, 'percent') }}
        <template #sub>{{ maxLatest(overview, 'disk.used_pct')?.series || '—' }}</template>
      </StatCard>
      <StatCard label="系统负载">
        {{ formatMetricValue(latest(overview, 'cpu.load1'), 'count') }}
        <template #sub>
          5 分钟 {{ formatMetricValue(latest(overview, 'cpu.load5'), 'count') }} · 15 分钟
          {{ formatMetricValue(latest(overview, 'cpu.load15'), 'count') }}
        </template>
      </StatCard>
      <StatCard label="网络 接收 / 发送" small>
        {{ formatMetricValue(sumLatest(overview, 'net.rx_bps'), 'bytesPerSecond') }}
        <span class="divider">/</span>
        {{ formatMetricValue(sumLatest(overview, 'net.tx_bps'), 'bytesPerSecond') }}
      </StatCard>
      <StatCard label="TCP 已建立连接">
        {{ latest(overview, 'sys.tcp_established') ?? '—' }}
        <template #sub>TIME_WAIT {{ latest(overview, 'sys.tcp_time_wait') ?? '—' }}</template>
      </StatCard>
      <StatCard label="系统运行时长" small>
        {{ latest(overview, 'sys.uptime') === null ? '—' : formatDuration(latest(overview, 'sys.uptime')!) }}
        <template #sub>
          开机于
          {{ overview.info.bootTime ? formatDateTime(new Date(overview.info.bootTime).toISOString()) : '—' }}
        </template>
      </StatCard>
      <StatCard label="正在告警" :color="overview.firing > 0 ? 'var(--el-color-danger)' : undefined">
        {{ overview.firing }}
        <template #sub>全部监控项</template>
      </StatCard>
    </template>

    <template #info="{ overview, updatedAt }">
      <el-descriptions :column="4" size="small">
        <el-descriptions-item label="主机名">{{ overview.info.hostname || overview.host }}</el-descriptions-item>
        <el-descriptions-item label="CPU 型号">{{ overview.info.cpuModel || '—' }}</el-descriptions-item>
        <el-descriptions-item label="内核版本">{{ overview.info.kernelVersion || '—' }}</el-descriptions-item>
        <el-descriptions-item label="内存总量">{{ formatBytes(overview.info.memTotal) }}</el-descriptions-item>
        <el-descriptions-item label="采集周期">{{ overview.interval }} 秒</el-descriptions-item>
        <el-descriptions-item label="最近采集">
          {{ overview.time ? formatDateTime(new Date(overview.time).toISOString()) : '尚未采集' }}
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
</style>
