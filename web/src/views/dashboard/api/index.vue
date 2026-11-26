<script setup lang="ts">
import { API_LAYOUT, formatMetricValue, latest } from '@/types/monitor'
import DashboardPage from '../components/DashboardPage.vue'
import StatCard from '../components/StatCard.vue'

function rateColor(v: number | null, danger: number) {
  return v !== null && v >= danger ? 'var(--el-color-danger)' : undefined
}
</script>

<template>
  <DashboardPage :layout="API_LAYOUT">
    <template #title="{ overview }">
      <span class="title-main">接口监控</span>
      <span v-if="overview" class="hint">卡片为最近一个采集周期（{{ overview.interval }} 秒）的统计，不含 WebSocket</span>
    </template>

    <template #stats="{ overview }">
      <StatCard label="请求 QPS">{{ formatMetricValue(latest(overview, 'http.qps'), 'perSecond') }}</StatCard>
      <StatCard label="平均响应时间">{{ formatMetricValue(latest(overview, 'http.avg_ms'), 'ms') }}</StatCard>
      <StatCard label="P50 响应时间">{{ formatMetricValue(latest(overview, 'http.p50'), 'ms') }}</StatCard>
      <StatCard label="P95 响应时间">{{ formatMetricValue(latest(overview, 'http.p95'), 'ms') }}</StatCard>
      <StatCard label="P99 响应时间">{{ formatMetricValue(latest(overview, 'http.p99'), 'ms') }}</StatCard>
      <StatCard label="4xx 比例" :color="rateColor(latest(overview, 'http.rate_4xx'), 20)">
        {{ formatMetricValue(latest(overview, 'http.rate_4xx'), 'percent') }}
      </StatCard>
      <StatCard label="5xx 比例" :color="rateColor(latest(overview, 'http.rate_5xx'), 1)">
        {{ formatMetricValue(latest(overview, 'http.rate_5xx'), 'percent') }}
      </StatCard>
    </template>

    <template #footer="{ overview }">
      <el-card shadow="never" class="plain-card">
        <template #header>
          <div class="card-header">
            <span>接口请求排行</span>
            <span class="hint">最近一个采集周期，按请求量排序，最多显示 10 个</span>
          </div>
        </template>
        <el-table :data="overview.routes ?? []" size="small" empty-text="该周期内没有请求">
          <el-table-column prop="route" label="路由" min-width="260" show-overflow-tooltip />
          <el-table-column prop="requests" label="请求数" width="90" />
          <el-table-column label="QPS" width="100">
            <template #default="{ row }">{{ formatMetricValue(row.qps, 'perSecond') }}</template>
          </el-table-column>
          <el-table-column label="平均" width="100">
            <template #default="{ row }">{{ formatMetricValue(row.avgMs, 'ms') }}</template>
          </el-table-column>
          <el-table-column label="P50" width="100">
            <template #default="{ row }">{{ formatMetricValue(row.p50, 'ms') }}</template>
          </el-table-column>
          <el-table-column label="P95" width="100">
            <template #default="{ row }">{{ formatMetricValue(row.p95, 'ms') }}</template>
          </el-table-column>
          <el-table-column label="P99" width="100">
            <template #default="{ row }">{{ formatMetricValue(row.p99, 'ms') }}</template>
          </el-table-column>
          <el-table-column label="4xx" width="90">
            <template #default="{ row }">{{ formatMetricValue(row.rate4xx, 'percent') }}</template>
          </el-table-column>
          <el-table-column label="5xx" width="90">
            <template #default="{ row }">
              <span :class="{ danger: row.rate5xx > 0 }">{{ formatMetricValue(row.rate5xx, 'percent') }}</span>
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
