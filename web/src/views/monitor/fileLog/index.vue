<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ArrowLeft, ArrowRight, Document, Refresh, Search, Top } from '@element-plus/icons-vue'
import { getLogContent, getLogDates, getLogFiles } from '@/api/fileLog'
import { formatSize, LOG_PAGE_LINES, parseLogLine, toDateKey, type LogFile, type LogLine } from '@/types/fileLog'
import { formatDateTime } from '@/types/operationLog'

interface LogTab {
  key: string
  date: string
  file: LogFile
  lines: LogLine[]
  /** 已加载内容在文件中的起始字节，大于 0 表示还有更早的内容 */
  start: number
  loading: boolean
}

const WEEKDAYS = ['一', '二', '三', '四', '五', '六', '日']
const DEFAULT_FILES = ['all.log', 'info.log']

const logDates = ref(new Set<string>())
const datesLoading = ref(false)
const month = ref(firstOfMonth(new Date()))
const selectedDate = ref('')
const files = ref<LogFile[]>([])
const filesLoading = ref(false)

const tabs = ref<LogTab[]>([])
const activeKey = ref('')
const keyword = ref('')
const wrap = ref(false)
const viewer = ref<HTMLElement>()

const activeTab = computed(() => tabs.value.find((t) => t.key === activeKey.value))

const monthTitle = computed(() => `${month.value.getFullYear()} 年 ${month.value.getMonth() + 1} 月`)

// 固定 6 行，周一为每周第一天
const calendarDays = computed(() => {
  const first = month.value
  const offset = (first.getDay() + 6) % 7
  return Array.from({ length: 42 }, (_, i) => {
    const d = new Date(first.getFullYear(), first.getMonth(), i - offset + 1)
    const key = toDateKey(d)
    return { key, day: d.getDate(), inMonth: d.getMonth() === first.getMonth(), hasLog: logDates.value.has(key) }
  })
})

const visibleLines = computed(() => {
  const all = (activeTab.value?.lines ?? []).map((line, i) => ({ line, no: i + 1 }))
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return all
  return all.filter(({ line }) => `${line.text}\n${line.stacktrace ?? ''}`.toLowerCase().includes(kw))
})

function firstOfMonth(d: Date) {
  return new Date(d.getFullYear(), d.getMonth(), 1)
}

function shiftMonth(delta: number) {
  month.value = new Date(month.value.getFullYear(), month.value.getMonth() + delta, 1)
}

function tabKey(date: string, file: string) {
  return `${date}/${file}`
}

/** 把文本按搜索关键字切分，命中部分用于高亮 */
function segments(text: string) {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return [{ text, hit: false }]
  const lower = text.toLowerCase()
  const out: { text: string; hit: boolean }[] = []
  let i = 0
  for (let j = lower.indexOf(kw); j >= 0; j = lower.indexOf(kw, i)) {
    if (j > i) out.push({ text: text.slice(i, j), hit: false })
    out.push({ text: text.slice(j, j + kw.length), hit: true })
    i = j + kw.length
  }
  if (i < text.length) out.push({ text: text.slice(i), hit: false })
  return out
}

async function loadDates() {
  datesLoading.value = true
  try {
    const dates = await getLogDates()
    logDates.value = new Set(dates)
    return dates
  } finally {
    datesLoading.value = false
  }
}

async function selectDate(date: string) {
  selectedDate.value = date
  filesLoading.value = true
  try {
    files.value = await getLogFiles(date)
  } finally {
    filesLoading.value = false
  }
}

function openFile(file: LogFile) {
  const key = tabKey(selectedDate.value, file.name)
  activeKey.value = key
  if (tabs.value.some((t) => t.key === key)) return
  tabs.value.push({ key, date: selectedDate.value, file, lines: [], start: 0, loading: false })
  reloadTab(tabs.value[tabs.value.length - 1]!)
}

function closeTab(key: string | number) {
  const index = tabs.value.findIndex((t) => t.key === key)
  if (index === -1) return
  tabs.value.splice(index, 1)
  if (activeKey.value === key) {
    activeKey.value = tabs.value[Math.min(index, tabs.value.length - 1)]?.key ?? ''
  }
}

async function fetchLines(tab: LogTab, end?: number) {
  tab.loading = true
  try {
    const res = await getLogContent({ date: tab.date, file: tab.file.name, end, lines: LOG_PAGE_LINES })
    tab.file = { ...tab.file, size: res.size }
    return res
  } finally {
    tab.loading = false
  }
}

async function reloadTab(tab: LogTab) {
  if (tab.loading) return
  const res = await fetchLines(tab)
  tab.lines = res.lines.map(parseLogLine)
  tab.start = res.start
  if (tab.key === activeKey.value) scrollToBottom()
}

async function loadEarlier() {
  const tab = activeTab.value
  if (!tab || tab.loading || tab.start <= 0) return
  const res = await fetchLines(tab, tab.start)
  const el = viewer.value
  const fromBottom = el ? el.scrollHeight - el.scrollTop : 0
  tab.lines = [...res.lines.map(parseLogLine), ...tab.lines]
  tab.start = res.start
  // 保持当前看到的内容不跳动
  await nextTick()
  if (el && tab.key === activeKey.value) el.scrollTop = el.scrollHeight - fromBottom
}

async function scrollToBottom() {
  await nextTick()
  if (viewer.value) viewer.value.scrollTop = viewer.value.scrollHeight
}

async function handleRefresh() {
  const tab = activeTab.value
  await Promise.all([
    loadDates(),
    selectedDate.value ? selectDate(selectedDate.value) : undefined,
    tab ? reloadTab(tab) : undefined,
  ])
  const latest = files.value.find((f) => tab && tabKey(selectedDate.value, f.name) === tab.key)
  if (tab && latest) tab.file = latest
}

watch(activeKey, scrollToBottom)

// 默认打开最近一天的汇总日志
onMounted(async () => {
  const [latest] = await loadDates()
  if (!latest) return
  const [y, m] = latest.split('-').map(Number)
  month.value = new Date(y!, m! - 1, 1)
  await selectDate(latest)
  const file =
    DEFAULT_FILES.map((name) => files.value.find((f) => f.name === name)).find(Boolean) ?? files.value[0]
  if (file) openFile(file)
})
</script>

<template>
  <div class="file-log-page">
    <el-card shadow="never" class="side-card">
      <div v-loading="datesLoading" class="calendar">
        <div class="calendar-header">
          <el-button :icon="ArrowLeft" size="small" text @click="shiftMonth(-1)" />
          <span class="month-title">{{ monthTitle }}</span>
          <el-button :icon="ArrowRight" size="small" text @click="shiftMonth(1)" />
        </div>
        <div class="calendar-grid">
          <span v-for="w in WEEKDAYS" :key="w" class="weekday">{{ w }}</span>
          <button
            v-for="d in calendarDays"
            :key="d.key"
            type="button"
            class="day"
            :class="{ 'is-other': !d.inMonth, 'has-log': d.hasLog, 'is-selected': d.key === selectedDate }"
            :disabled="!d.hasLog"
            @click="selectDate(d.key)"
          >
            {{ d.day }}
          </button>
        </div>
        <div class="legend">
          <span><i class="dot has-log" />有日志</span>
          <span><i class="dot is-selected" />已选择</span>
        </div>
      </div>

      <el-divider />

      <div v-loading="filesLoading" class="file-section">
        <div v-if="selectedDate" class="file-header">
          <span>{{ selectedDate }}</span>
          <el-tag size="small" type="info" disable-transitions>{{ files.length }} 个文件</el-tag>
        </div>
        <div
          v-for="f in files"
          :key="f.name"
          class="file-item"
          :class="{ active: activeKey === tabKey(selectedDate, f.name) }"
          @click="openFile(f)"
        >
          <el-icon><Document /></el-icon>
          <span class="file-name">{{ f.name }}</span>
          <span class="hint">{{ formatSize(f.size) }}</span>
        </div>
        <el-empty
          v-if="!filesLoading && !files.length"
          :description="selectedDate ? '当天没有日志文件' : '请选择有日志的日期'"
          :image-size="60"
        />
      </div>
    </el-card>

    <el-card shadow="never" class="main-card">
      <template v-if="activeTab">
        <el-tabs v-model="activeKey" type="card" closable class="log-tabs" @tab-remove="closeTab">
          <el-tab-pane v-for="t in tabs" :key="t.key" :name="t.key">
            <template #label>
              <span :title="t.key">{{ t.file.name }}<span class="hint"> · {{ t.date.slice(5) }}</span></span>
            </template>
          </el-tab-pane>
        </el-tabs>

        <div class="toolbar">
          <el-input v-model="keyword" :prefix-icon="Search" placeholder="搜索已加载内容" clearable class="search" />
          <el-switch v-model="wrap" active-text="自动换行" />
          <span class="hint status">
            已加载 {{ activeTab.lines.length }} 行 · {{ activeTab.start > 0 ? '还有更早内容' : '已到文件开头' }}
            <template v-if="keyword.trim()"> · 匹配 {{ visibleLines.length }} 行</template>
          </span>
          <el-button :icon="Refresh" :loading="activeTab.loading" @click="handleRefresh">刷新</el-button>
        </div>

        <div class="meta">
          <b>{{ activeTab.file.name }}</b>
          <span>{{ formatSize(activeTab.file.size) }}</span>
          <span>{{ activeTab.date }}</span>
          <span>更新于 {{ formatDateTime(activeTab.file.modTime) }}</span>
        </div>

        <div ref="viewer" v-loading="activeTab.loading && !activeTab.lines.length" class="viewer" :class="{ wrap }">
          <div v-if="activeTab.start > 0" class="load-earlier">
            <el-button size="small" round :icon="Top" :loading="activeTab.loading" @click="loadEarlier">
              查看更早日志
            </el-button>
          </div>
          <div v-for="{ line, no } in visibleLines" :key="no" class="line" :class="line.level && `level-${line.level}`">
            <span class="line-no">{{ no }}</span>
            <span class="line-text"
              ><template v-for="(s, i) in segments(line.text)" :key="i"
                ><mark v-if="s.hit">{{ s.text }}</mark><template v-else>{{ s.text }}</template></template
              ><span v-if="line.stacktrace" class="stack">{{ '\n' + line.stacktrace }}</span></span
            >
          </div>
          <div v-if="!activeTab.loading && !visibleLines.length" class="viewer-empty">
            {{ keyword.trim() ? '已加载内容中没有匹配项' : '文件为空' }}
          </div>
        </div>
      </template>
      <el-empty v-else description="从左侧选择日期和日志文件" />
    </el-card>
  </div>
</template>

<style scoped>
.file-log-page {
  display: flex;
  gap: 12px;
  height: calc(100vh - 56px - 32px);
  min-height: 480px;
}

.el-card {
  border: none;
}

.side-card {
  flex-shrink: 0;
  width: 280px;
  overflow: auto;
}

.main-card {
  flex: 1;
  min-width: 0;
}

.main-card :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  height: 100%;
  box-sizing: border-box;
}

.hint {
  font-size: 12px;
  font-weight: normal;
  color: var(--el-text-color-secondary);
}

.calendar-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
}

.month-title {
  font-weight: 600;
}

.calendar-grid {
  display: grid;
  grid-template-columns: repeat(7, 1fr);
  gap: 4px;
}

.weekday {
  font-size: 12px;
  line-height: 24px;
  text-align: center;
  color: var(--el-text-color-secondary);
}

.day {
  height: 30px;
  padding: 0;
  font-size: 13px;
  color: var(--el-text-color-placeholder);
  background: transparent;
  border: none;
  border-radius: 6px;
  cursor: not-allowed;
}

.day.is-other {
  opacity: 0.45;
}

.day.has-log {
  color: var(--el-color-success-dark-2);
  background: var(--el-color-success-light-9);
  cursor: pointer;
}

.day.has-log:hover {
  background: var(--el-color-success-light-7);
}

.day.is-selected,
.day.is-selected:hover {
  color: #fff;
  background: var(--el-color-primary);
}

.legend {
  display: flex;
  gap: 16px;
  margin-top: 10px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.legend span {
  display: flex;
  align-items: center;
  gap: 4px;
}

.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.dot.has-log {
  background: var(--el-color-success);
}

.dot.is-selected {
  background: var(--el-color-primary);
}

.file-section {
  min-height: 80px;
}

.file-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 8px;
  font-size: 13px;
  font-weight: 600;
}

.file-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  font-size: 13px;
  border-radius: 6px;
  cursor: pointer;
}

.file-item:hover {
  background: var(--el-fill-color-light);
}

.file-item.active {
  color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}

.file-name {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.log-tabs :deep(.el-tabs__header) {
  margin-bottom: 12px;
}

.log-tabs :deep(.el-tabs__content) {
  display: none;
}

.toolbar {
  display: flex;
  align-items: center;
  gap: 16px;
}

.search {
  width: 260px;
}

.status {
  margin-left: auto;
}

.meta {
  display: flex;
  gap: 16px;
  margin: 12px 0 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.meta b {
  color: var(--el-text-color-primary);
}

.viewer {
  position: relative;
  flex: 1;
  min-height: 0;
  padding: 8px 0;
  overflow: auto;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
  color: #d4d4d4;
  background: #1e1e1e;
  border-radius: 6px;
}

.load-earlier {
  position: sticky;
  top: 0;
  z-index: 1;
  display: flex;
  justify-content: center;
  padding-bottom: 8px;
}

.line {
  display: flex;
  width: max-content;
  min-width: 100%;
  white-space: pre;
}

.viewer.wrap .line {
  width: auto;
  white-space: pre-wrap;
  word-break: break-all;
}

.line:hover {
  background: rgb(255 255 255 / 4%);
}

.line-no {
  flex-shrink: 0;
  width: 56px;
  padding-right: 12px;
  text-align: right;
  color: #6e7681;
  user-select: none;
}

.line-text {
  flex: 1;
  padding-right: 12px;
}

.level-error {
  color: #f89898;
}

.level-warn {
  color: #eebe77;
}

.level-debug {
  color: #909399;
}

.stack {
  color: #8b949e;
}

mark {
  color: #000;
  background: #e6a23c;
  border-radius: 2px;
}

.viewer-empty {
  padding: 40px 0;
  text-align: center;
  color: #8b949e;
}
</style>
