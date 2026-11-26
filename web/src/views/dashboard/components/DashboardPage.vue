<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import { getMonitorMetrics, getMonitorOverview, getMonitorSeries } from '@/api/monitor'
import {
  REFRESH_OPTIONS,
  TIME_RANGES,
  groupMetrics,
  panelSeries,
  type MetricDef,
  type MonitorOverview,
  type PanelGroup,
  type SeriesResult,
} from '@/types/monitor'
import MetricChart from './MetricChart.vue'

interface GroupData {
  from: number
  to: number
  results: Map<string, SeriesResult>
}

const props = defineProps<{
  layout: PanelGroup[]
  /** 返回 true 时不显示卡片和图表，改为显示 blocked 插槽，如未接入 Redis */
  isBlocked?: (overview: MonitorOverview) => boolean
}>()

defineSlots<{
  title?(props: { overview: MonitorOverview | undefined }): unknown
  blocked?(props: { overview: MonitorOverview }): unknown
  stats?(props: { overview: MonitorOverview }): unknown
  info?(props: { overview: MonitorOverview; updatedAt: string }): unknown
  footer?(props: { overview: MonitorOverview }): unknown
}>()

const CUSTOM = 'custom'

const overview = ref<MonitorOverview>()
const defs = ref(new Map<string, MetricDef>())
const range = ref<string>('1h')
const customRange = ref<[Date, Date]>()
const refreshSeconds = ref(30)
const expanded = ref(props.layout.map((g) => g.key))
const groups = reactive(new Map<string, GroupData>())
const loadingGroups = reactive(new Set<string>())
const loading = ref(false)
const updatedAt = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
let active = true
let seq = 0

const blocked = computed(() => !!overview.value && !!props.isBlocked?.(overview.value))
/** 未启用 TDengine 时没有历史数据，整页只提示修改配置 */
const storeDisabled = computed(() => !!overview.value && overview.value.store.type !== 'tdengine')
const isCustom = computed(() => range.value === CUSTOM)
const autoRefresh = computed(() => !isCustom.value && refreshSeconds.value > 0)
const fromMemory = computed(() =>
  [...groups.values()].some((g) => [...g.results.values()].some((r) => r.source === 'memory')),
)

function seriesParams() {
  if (isCustom.value && customRange.value) {
    return { start: customRange.value[0].getTime(), end: customRange.value[1].getTime() }
  }
  return { range: isCustom.value ? '1h' : range.value }
}

async function loadGroup(group: PanelGroup, id: number) {
  loadingGroups.add(group.key)
  try {
    const res = await getMonitorSeries({ metrics: groupMetrics(group).join(','), ...seriesParams() })
    if (id !== seq) return
    groups.set(group.key, { from: res.from, to: res.to, results: new Map(res.results.map((r) => [r.metric, r])) })
  } finally {
    loadingGroups.delete(group.key)
  }
}

async function load() {
  clearTimeout(timer)
  const id = ++seq
  loading.value = true
  for (const key of [...groups.keys()]) {
    if (!expanded.value.includes(key)) groups.delete(key)
  }
  try {
    const tasks: Promise<unknown>[] = [
      getMonitorOverview().then((o) => {
        if (id === seq) overview.value = o
      }),
    ]
    if (overview.value?.enabled !== false && !storeDisabled.value && !blocked.value) {
      for (const g of props.layout) {
        if (expanded.value.includes(g.key)) tasks.push(loadGroup(g, id))
      }
    }
    await Promise.allSettled(tasks)
    if (id === seq) updatedAt.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
  } finally {
    if (id === seq) {
      loading.value = false
      schedule()
    }
  }
}

// 上一次请求结束后再计时，页面在后台时跳过本轮刷新
function schedule() {
  clearTimeout(timer)
  if (!active || !autoRefresh.value) return
  timer = setTimeout(() => {
    if (document.hidden) schedule()
    else load()
  }, refreshSeconds.value * 1000)
}

function handleRangeChange() {
  if (isCustom.value && !customRange.value) {
    const end = new Date()
    customRange.value = [new Date(end.getTime() - 3600 * 1000), end]
  }
  load()
}

// 折叠的分组不查询，首次展开时补查
watch(expanded, (keys) => {
  const id = seq
  for (const g of props.layout) {
    if (keys.includes(g.key) && !groups.has(g.key) && !loadingGroups.has(g.key)) loadGroup(g, id)
  }
})

watch(refreshSeconds, schedule)

onMounted(async () => {
  getMonitorMetrics().then((list) => (defs.value = new Map(list.map((m) => [m.key, m]))))
  await load()
})

onUnmounted(() => {
  active = false
  clearTimeout(timer)
})
</script>

<template>
  <div class="dashboard-page">
    <el-card shadow="never" class="toolbar-card">
      <div class="toolbar">
        <div class="title">
          <slot name="title" :overview="overview">
            <span class="title-main">{{ overview?.host || '—' }}</span>
          </slot>
        </div>
        <div class="controls">
          <el-select v-model="range" class="range-select" @change="handleRangeChange">
            <el-option v-for="r in TIME_RANGES" :key="r.value" :label="r.label" :value="r.value" />
            <el-option label="自定义" :value="CUSTOM" />
          </el-select>
          <el-date-picker
            v-if="isCustom"
            v-model="customRange"
            type="datetimerange"
            range-separator="至"
            :clearable="false"
            class="date-range"
            @change="load"
          />
          <el-select v-model="refreshSeconds" :disabled="isCustom" class="refresh-select">
            <el-option v-for="r in REFRESH_OPTIONS" :key="r.value" :label="r.label" :value="r.value" />
          </el-select>
          <el-button :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>
    </el-card>

    <el-card v-if="overview && !overview.enabled" shadow="never" class="plain-card">
      <el-empty description="服务器监控未启用，请修改配置文件 server/config.yaml：将 monitor.enabled 设为 true 后重启服务" />
    </el-card>

    <el-card v-else-if="storeDisabled" shadow="never" class="plain-card">
      <el-empty
        description="未启用时序数据库 TDengine，请修改配置文件 server/config.yaml：将 monitor.tdengine.enabled 设为 true 并填写 monitor.tdengine.dsn 后重启服务"
      />
    </el-card>

    <template v-else-if="overview">
      <el-alert
        v-if="!overview.store.ready"
        type="warning"
        show-icon
        :closable="false"
        title="时序数据库 TDengine 暂不可用，趋势图仅能显示内存中最近 1 小时的数据"
        :description="overview.store.lastError"
      />
      <el-alert
        v-else-if="fromMemory"
        type="info"
        show-icon
        :closable="false"
        title="部分趋势查询 TDengine 失败，已改用内存中的近期数据"
      />

      <el-card v-if="blocked" shadow="never" class="plain-card">
        <slot name="blocked" :overview="overview" />
      </el-card>

      <template v-else>
        <div v-if="$slots.stats" class="stat-row">
          <slot name="stats" :overview="overview" />
        </div>

        <el-card v-if="$slots.info" shadow="never" class="plain-card">
          <slot name="info" :overview="overview" :updated-at="updatedAt" />
        </el-card>

        <el-collapse v-model="expanded" class="groups">
          <el-collapse-item v-for="group in layout" :key="group.key" :name="group.key">
            <template #title>
              <span class="group-title">{{ group.title }}</span>
            </template>
            <div class="panel-grid">
              <MetricChart
                v-for="panel in group.panels"
                :key="panel.title"
                :class="{ wide: panel.wide }"
                :title="panel.title"
                :unit="panel.unit"
                :max="panel.max"
                :series="groups.get(group.key) ? panelSeries(panel, groups.get(group.key)!.results, defs) : []"
                :from="groups.get(group.key)?.from ?? 0"
                :to="groups.get(group.key)?.to ?? 0"
                :loading="loadingGroups.has(group.key)"
              />
            </div>
          </el-collapse-item>
        </el-collapse>

        <slot name="footer" :overview="overview" />
      </template>
    </template>

    <el-card v-else v-loading="loading" shadow="never" class="plain-card placeholder" />
  </div>
</template>

<style scoped>
.dashboard-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.el-card {
  border: none;
}

.toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.title {
  display: flex;
  gap: 10px;
  align-items: baseline;
  min-width: 0;
}

.title-main {
  font-size: 16px;
  font-weight: 600;
}

.controls {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.range-select {
  width: 150px;
}

.refresh-select {
  width: 130px;
}

.date-range {
  width: 360px;
}

.stat-row {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
  gap: 12px;
}

.groups {
  border: none;
}

.groups :deep(.el-collapse-item__header) {
  padding: 0 12px;
  border-radius: 4px;
}

.groups :deep(.el-collapse-item__wrap) {
  background: transparent;
  border: none;
}

.groups :deep(.el-collapse-item__content) {
  padding: 12px 0 4px;
}

.group-title {
  font-size: 14px;
  font-weight: 600;
}

.panel-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.panel-grid .wide {
  grid-column: 1 / -1;
}

.placeholder {
  min-height: 240px;
}

@media (max-width: 1200px) {
  .panel-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 768px) {
  .panel-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
