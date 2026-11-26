<script setup lang="ts">
import { computed } from 'vue'
import VChart from 'vue-echarts'
import { MONITOR_CHART_GROUP } from '@/utils/echarts'
import { formatMetricValue, hasData, type ChartSeries, type MetricUnit } from '@/types/monitor'

const props = defineProps<{
  title: string
  unit: MetricUnit
  series: ChartSeries[]
  from: number
  to: number
  max?: number
  loading?: boolean
}>()

const empty = computed(() => !hasData(props.series))
const manySeries = computed(() => props.series.length > 1)

const option = computed(() => ({
  animation: false,
  grid: { left: 8, right: 16, top: 12, bottom: manySeries.value ? 30 : 8, containLabel: true },
  tooltip: {
    trigger: 'axis',
    confine: true,
    valueFormatter: (v: number | null) => formatMetricValue(v, props.unit),
  },
  legend: {
    show: manySeries.value,
    type: 'scroll',
    bottom: 0,
    icon: 'roundRect',
    itemWidth: 10,
    itemHeight: 4,
    textStyle: { fontSize: 11 },
  },
  xAxis: {
    type: 'time',
    min: props.from,
    max: props.to,
    axisLabel: { hideOverlap: true, fontSize: 11 },
    splitLine: { show: false },
  },
  yAxis: {
    type: 'value',
    max: props.max,
    axisLabel: { fontSize: 11, formatter: (v: number) => formatMetricValue(v, props.unit, true) },
    splitLine: { lineStyle: { type: 'dashed' } },
  },
  series: props.series.map((s) => ({
    type: 'line',
    name: s.name,
    data: s.data,
    showSymbol: false,
    lineStyle: { width: 1.5 },
    areaStyle: manySeries.value ? undefined : { opacity: 0.12 },
    emphasis: { focus: 'series' },
  })),
}))
</script>

<template>
  <el-card shadow="never" class="metric-chart">
    <div class="title">{{ title }}</div>
    <div class="body">
      <VChart :option="option" :group="MONITOR_CHART_GROUP" :loading="loading && empty" autoresize class="chart" />
      <div v-if="empty && !loading" class="empty">暂无数据</div>
    </div>
  </el-card>
</template>

<style scoped>
.metric-chart {
  border: none;
}

.metric-chart :deep(.el-card__body) {
  padding: 12px 12px 8px;
}

.title {
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.body {
  position: relative;
  height: 220px;
  margin-top: 8px;
}

.chart {
  width: 100%;
  height: 100%;
}

.empty {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--el-text-color-placeholder);
  pointer-events: none;
}
</style>
