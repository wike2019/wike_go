/** 与后端 server/monitor 的指标单位保持一致 */
export type MetricUnit =
  | 'percent'
  | 'bytes'
  | 'bytesPerSecond'
  | 'perSecond'
  | 'perMinute'
  | 'ms'
  | 'seconds'
  | 'count'

export type MetricGroup = 'host' | 'process' | 'http' | 'app' | 'redis' | 'mysql' | 'postgres' | 'milvus' | 'es'

export const METRIC_GROUPS: { value: MetricGroup; label: string }[] = [
  { value: 'host', label: '主机' },
  { value: 'process', label: 'wike 进程' },
  { value: 'http', label: 'HTTP 请求' },
  { value: 'app', label: '业务与存储' },
  { value: 'redis', label: 'Redis' },
  { value: 'mysql', label: 'MySQL' },
  { value: 'postgres', label: 'PostgreSQL' },
  { value: 'milvus', label: 'Milvus' },
  { value: 'es', label: 'Elasticsearch' },
]

export interface MetricDef {
  key: string
  name: string
  group: MetricGroup
  unit: MetricUnit
  /** 同一指标有多条序列时区分用的标签，如磁盘的 mount */
  seriesTag?: string
}

export interface SeriesValue {
  series: string
  value: number | null
}

export interface HostInfo {
  hostname: string
  os: string
  platform: string
  platformVersion: string
  kernelVersion: string
  arch: string
  cpuModel: string
  physicalCores: number
  logicalCores: number
  memTotal: number
  bootTime: number
  goVersion: string
  pid: number
  startTime: number
}

export interface StoreStatus {
  /** tdengine 或 memory（未配置时序库） */
  type: string
  ready: boolean
  lastError: string
  lastErrorAt: number
  lastWriteAt: number
  dropped: number
}

export interface RouteStat {
  route: string
  requests: number
  qps: number
  avgMs: number
  p50: number
  p95: number
  p99: number
  rate4xx: number
  rate5xx: number
}

export interface RedisKeyspace {
  db: string
  keys: number
  expires: number
}

export interface RedisInfo {
  addr: string
  up: boolean
  error?: string
  version: string
  mode: string
  role: string
  os: string
  connectedSlaves: number
  /** 0 表示未设置上限 */
  maxmemory: number
  maxmemoryPolicy: string
  keyspace: RedisKeyspace[] | null
}

export interface MysqlInfo {
  addr: string
  database: string
  up: boolean
  error?: string
  version: string
  versionComment: string
  maxConnections: number
  bufferPoolSize: number
  readOnly: boolean
  characterSet: string
  slowQueryLog: boolean
  /** 慢查询阈值，秒 */
  longQueryTime: number
}

export interface PostgresInfo {
  addr: string
  database: string
  up: boolean
  error?: string
  version: string
  versionFull: string
  maxConnections: number
  sharedBuffers: number
  /** 为 true 表示备库 */
  inRecovery: boolean
  encoding: string
  /** log_min_duration_statement 原值，-1 表示未开启慢查询日志 */
  logMinDuration: string
  /** 当前库已安装的扩展，如 "vector 0.8.5" */
  extensions: string[] | null
}

export interface MilvusCollection {
  database: string
  name: string
  /** 只统计已 flush 的数据，刚写入的行不计入 */
  rows: number
  /** LoadStateLoaded、LoadStateLoading、LoadStateNotLoad */
  loadState: string
  loadProgress: number
  error?: string
}

export interface MilvusInfo {
  addr: string
  metricsAddr: string
  database: string
  up: boolean
  error?: string
  /** 指标端口不可用时缺少吞吐、延迟和资源指标 */
  metricsError?: string
  version: string
  databases: string[] | null
  collections: MilvusCollection[] | null
  /** 集合过多时只列出前 100 个 */
  truncated: boolean
}

export type ESHealth = 'green' | 'yellow' | 'red'

export interface ESNode {
  id: string
  name: string
  ip: string
  roles: string[] | null
  heapUsed: number
  heapMax: number
  /** ES 进程的 CPU 占比，-1 表示未知 */
  cpu: number
  diskTotal: number
  diskAvailable: number
  /** 秒 */
  uptime: number
}

export interface ESIndex {
  name: string
  health: string
  /** open 或 close，关闭的索引没有文档数和大小 */
  status: string
  primaries: number
  replicas: number
  docs: number
  /** 含副本 */
  storeSize: number
}

export interface ESInfo {
  addr: string
  up: boolean
  error?: string
  /** 集群、节点或索引统计失败时对应指标暂缺 */
  statsError?: string
  clusterName: string
  version: string
  /** elasticsearch 或 opensearch */
  distribution: string
  status: ESHealth | ''
  nodes: ESNode[] | null
  /** 按存储大小从大到小，不含隐藏索引和系统索引 */
  indices: ESIndex[] | null
  /** 索引过多时只列出最大的 100 个 */
  truncated: boolean
}

export interface MonitorOverview {
  enabled: boolean
  host: string
  /** 采集周期，秒 */
  interval: number
  /** 最近一次采集的毫秒时间戳，尚未采集时为 0 */
  time: number
  info: HostInfo
  store: StoreStatus
  metrics: Record<string, SeriesValue[]>
  routes: RouteStat[] | null
  /** 未接入 Redis 时为 null */
  redis: RedisInfo | null
  /** 未配置 mysql 时为 null */
  mysql: MysqlInfo | null
  /** 未配置 monitor.postgres 时为 null */
  postgres: PostgresInfo | null
  /** 未配置 milvus.address 时为 null */
  milvus: MilvusInfo | null
  /** 未配置 monitor.elasticsearch.address 时为 null */
  es: ESInfo | null
  firing: number
}

/** [毫秒时间戳, 窗口聚合值]，值为 null 表示该窗口无数据 */
export type Sample = [number, number | null]

export interface Series {
  name: string
  data: Sample[]
}

export interface SeriesResult {
  metric: string
  /** 聚合窗口，秒 */
  step: number
  source: 'tdengine' | 'memory'
  series: Series[] | null
}

export interface SeriesResponse {
  from: number
  to: number
  results: SeriesResult[]
}

export interface SeriesQuery {
  metrics: string
  range?: string
  start?: number
  end?: number
}

export const TIME_RANGES = [
  { value: '15m', label: '最近 15 分钟' },
  { value: '1h', label: '最近 1 小时' },
  { value: '6h', label: '最近 6 小时' },
  { value: '24h', label: '最近 24 小时' },
  { value: '7d', label: '最近 7 天' },
  { value: '30d', label: '最近 30 天' },
] as const

export const REFRESH_OPTIONS = [
  { value: 0, label: '不自动刷新' },
  { value: 15, label: '每 15 秒' },
  { value: 30, label: '每 30 秒' },
  { value: 60, label: '每 1 分钟' },
  { value: 300, label: '每 5 分钟' },
] as const

const BYTE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']

export function formatBytes(value: number, digits = 1) {
  let v = value
  let i = 0
  while (Math.abs(v) >= 1024 && i < BYTE_UNITS.length - 1) {
    v /= 1024
    i++
  }
  return `${i === 0 ? Math.round(v) : v.toFixed(digits)} ${BYTE_UNITS[i]}`
}

/** 把秒数格式化为「3天 4小时」这样的文字，只保留最大的两级 */
export function formatDuration(seconds: number) {
  const parts: string[] = []
  let rest = Math.max(0, Math.floor(seconds))
  for (const [size, unit] of [
    [86400, '天'],
    [3600, '小时'],
    [60, '分钟'],
    [1, '秒'],
  ] as const) {
    if (rest >= size || (size === 1 && parts.length === 0)) {
      parts.push(`${Math.floor(rest / size)}${unit}`)
      rest %= size
    }
    if (parts.length === 2) break
  }
  return parts.join(' ')
}

function trimNumber(v: number, digits: number) {
  return Number(v.toFixed(digits)).toString()
}

/** 按单位格式化指标值；compact 用于坐标轴，位数更少 */
export function formatMetricValue(value: number | null | undefined, unit: MetricUnit, compact = false): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  switch (unit) {
    case 'percent':
      return `${trimNumber(value, compact ? 0 : 1)}%`
    case 'bytes':
      return formatBytes(value, compact ? 0 : 1)
    case 'bytesPerSecond':
      return `${formatBytes(value, compact ? 0 : 1)}/s`
    case 'perSecond':
      return `${trimNumber(value, compact ? 1 : 2)}/s`
    case 'perMinute':
      return `${trimNumber(value, 1)}/min`
    case 'ms':
      return value >= 1000 ? `${trimNumber(value / 1000, 2)} s` : `${trimNumber(value, compact ? 0 : 1)} ms`
    case 'seconds':
      return formatDuration(value)
    default:
      return trimNumber(value, compact ? 1 : 2)
  }
}

export interface Panel {
  title: string
  metrics: string[]
  unit: MetricUnit
  /** 纵轴上限，如使用率固定为 100 */
  max?: number
  /** 占两列宽度 */
  wide?: boolean
}

export interface PanelGroup {
  key: string
  title: string
  panels: Panel[]
}

/** 服务器监控页的面板布局；每组的指标通过一次趋势查询取得，后端单次最多 30 个指标 */
export const SERVER_LAYOUT: PanelGroup[] = [
  {
    key: 'cpu-mem',
    title: 'CPU 与内存',
    panels: [
      { title: 'CPU 使用率', metrics: ['cpu.usage'], unit: 'percent', max: 100 },
      { title: '系统负载', metrics: ['cpu.load1', 'cpu.load5', 'cpu.load15'], unit: 'count' },
      { title: '内存使用率', metrics: ['mem.used_pct', 'mem.swap_used_pct'], unit: 'percent', max: 100 },
      { title: '内存用量', metrics: ['mem.used', 'mem.available'], unit: 'bytes' },
      { title: '每核 CPU 使用率', metrics: ['cpu.core_usage'], unit: 'percent', max: 100, wide: true },
    ],
  },
  {
    key: 'disk',
    title: '磁盘',
    panels: [
      { title: '磁盘使用率', metrics: ['disk.used_pct'], unit: 'percent', max: 100 },
      { title: '磁盘读写速率', metrics: ['diskio.read_bps', 'diskio.write_bps'], unit: 'bytesPerSecond' },
      { title: '磁盘 IOPS', metrics: ['diskio.read_iops', 'diskio.write_iops'], unit: 'perSecond' },
    ],
  },
  {
    key: 'net',
    title: '网络',
    panels: [
      { title: '网络流量', metrics: ['net.rx_bps', 'net.tx_bps'], unit: 'bytesPerSecond' },
      { title: '网络错误和丢包', metrics: ['net.errors'], unit: 'perSecond' },
      {
        title: 'TCP 连接（仅 Linux）',
        metrics: ['sys.tcp_established', 'sys.tcp_time_wait', 'sys.tcp_close_wait'],
        unit: 'count',
      },
    ],
  },
]

export const APP_LAYOUT: PanelGroup[] = [
  {
    key: 'process',
    title: 'wike 进程',
    panels: [
      { title: '进程 CPU 占比', metrics: ['proc.cpu'], unit: 'percent' },
      { title: '进程内存', metrics: ['proc.rss', 'proc.heap'], unit: 'bytes' },
      { title: 'Goroutine 和线程', metrics: ['proc.goroutines', 'proc.threads'], unit: 'count' },
      { title: '打开的文件句柄（仅 Linux）', metrics: ['proc.fds'], unit: 'count' },
      { title: 'GC 频率', metrics: ['proc.gc_per_min'], unit: 'perMinute' },
      { title: 'GC 平均暂停', metrics: ['proc.gc_pause_ms'], unit: 'ms' },
    ],
  },
  {
    key: 'business',
    title: '业务与存储',
    panels: [
      { title: '在线用户和会议', metrics: ['app.online_users', 'app.meeting_rooms', 'app.meeting_peers'], unit: 'count' },
      { title: 'SQLite 数据库大小', metrics: ['db.size'], unit: 'bytes' },
      { title: '监控数据写入异常', metrics: ['monitor.store_failures', 'monitor.dropped_points'], unit: 'count' },
    ],
  },
]

export const API_LAYOUT: PanelGroup[] = [
  {
    key: 'http',
    title: '全部接口',
    panels: [
      { title: '请求 QPS', metrics: ['http.qps'], unit: 'perSecond' },
      { title: '响应时间', metrics: ['http.avg_ms', 'http.p50', 'http.p95', 'http.p99'], unit: 'ms' },
      { title: '错误比例', metrics: ['http.rate_4xx', 'http.rate_5xx'], unit: 'percent' },
    ],
  },
]

export const REDIS_LAYOUT: PanelGroup[] = [
  {
    key: 'redis-perf',
    title: '性能',
    panels: [
      { title: '可用率', metrics: ['redis.up'], unit: 'percent', max: 100 },
      { title: '响应延迟', metrics: ['redis.latency_ms'], unit: 'ms' },
      { title: '每秒命令数', metrics: ['redis.ops_per_sec'], unit: 'perSecond' },
      { title: '命中率', metrics: ['redis.hit_rate'], unit: 'percent', max: 100 },
      { title: 'CPU 占比（单核）', metrics: ['redis.cpu'], unit: 'percent' },
      { title: '网络流量', metrics: ['redis.net_in_bps', 'redis.net_out_bps'], unit: 'bytesPerSecond' },
    ],
  },
  {
    key: 'redis-mem',
    title: '内存',
    panels: [
      {
        title: '内存用量',
        metrics: ['redis.used_memory', 'redis.used_memory_rss', 'redis.used_memory_peak'],
        unit: 'bytes',
      },
      { title: '内存使用率（设置 maxmemory 时）', metrics: ['redis.mem_used_pct'], unit: 'percent', max: 100 },
      { title: '内存碎片率', metrics: ['redis.mem_frag_ratio'], unit: 'count' },
    ],
  },
  {
    key: 'redis-conn',
    title: '连接与 Key',
    panels: [
      { title: '连接数', metrics: ['redis.clients', 'redis.blocked_clients'], unit: 'count' },
      { title: '连接速率', metrics: ['redis.connections_per_sec', 'redis.rejected_per_sec'], unit: 'perSecond' },
      { title: 'Key 数量', metrics: ['redis.keys', 'redis.expires'], unit: 'count' },
      { title: '过期与淘汰', metrics: ['redis.expired_per_sec', 'redis.evicted_per_sec'], unit: 'perSecond' },
    ],
  },
]

export const MYSQL_LAYOUT: PanelGroup[] = [
  {
    key: 'mysql-perf',
    title: '性能',
    panels: [
      { title: '可用率', metrics: ['mysql.up'], unit: 'percent', max: 100 },
      { title: '响应延迟', metrics: ['mysql.latency_ms'], unit: 'ms' },
      { title: '每秒查询与事务', metrics: ['mysql.qps', 'mysql.tps'], unit: 'perSecond' },
      {
        title: '语句类型',
        metrics: ['mysql.select_per_sec', 'mysql.insert_per_sec', 'mysql.update_per_sec', 'mysql.delete_per_sec'],
        unit: 'perSecond',
      },
      { title: '慢查询与磁盘临时表', metrics: ['mysql.slow_per_sec', 'mysql.tmp_disk_tables_per_sec'], unit: 'perSecond' },
      { title: '网络流量', metrics: ['mysql.net_in_bps', 'mysql.net_out_bps'], unit: 'bytesPerSecond' },
    ],
  },
  {
    key: 'mysql-conn',
    title: '连接与锁',
    panels: [
      { title: '连接数', metrics: ['mysql.threads_connected', 'mysql.threads_running'], unit: 'count' },
      { title: '连接使用率', metrics: ['mysql.conn_used_pct'], unit: 'percent', max: 100 },
      { title: '连接速率', metrics: ['mysql.connections_per_sec', 'mysql.aborted_per_sec'], unit: 'perSecond' },
      { title: '行锁等待', metrics: ['mysql.row_lock_waits_per_sec'], unit: 'perSecond' },
    ],
  },
  {
    key: 'mysql-innodb',
    title: 'InnoDB 与存储',
    panels: [
      { title: '缓冲池命中率', metrics: ['mysql.buffer_pool_hit_rate'], unit: 'percent', max: 100 },
      {
        title: '缓冲池使用率与脏页',
        metrics: ['mysql.buffer_pool_used_pct', 'mysql.buffer_pool_dirty_pct'],
        unit: 'percent',
        max: 100,
      },
      { title: '数据大小（含索引）', metrics: ['mysql.data_size'], unit: 'bytes' },
    ],
  },
]

export const POSTGRES_LAYOUT: PanelGroup[] = [
  {
    key: 'postgres-perf',
    title: '性能',
    panels: [
      { title: '可用率', metrics: ['postgres.up'], unit: 'percent', max: 100 },
      { title: '响应延迟', metrics: ['postgres.latency_ms'], unit: 'ms' },
      { title: '每秒事务与回滚', metrics: ['postgres.tps', 'postgres.rollback_per_sec'], unit: 'perSecond' },
      {
        title: '行读写',
        metrics: [
          'postgres.rows_fetched_per_sec',
          'postgres.rows_inserted_per_sec',
          'postgres.rows_updated_per_sec',
          'postgres.rows_deleted_per_sec',
        ],
        unit: 'perSecond',
      },
      { title: '缓存命中率', metrics: ['postgres.cache_hit_rate'], unit: 'percent', max: 100 },
      { title: '扫描行数', metrics: ['postgres.rows_returned_per_sec'], unit: 'perSecond' },
    ],
  },
  {
    key: 'postgres-conn',
    title: '连接、事务与锁',
    panels: [
      {
        title: '连接数',
        metrics: ['postgres.connections', 'postgres.active_connections', 'postgres.idle_in_tx'],
        unit: 'count',
      },
      { title: '连接使用率', metrics: ['postgres.conn_used_pct'], unit: 'percent', max: 100 },
      { title: '最长事务', metrics: ['postgres.longest_xact'], unit: 'seconds' },
      { title: '锁等待', metrics: ['postgres.lock_waits'], unit: 'count' },
      { title: '死锁', metrics: ['postgres.deadlocks_per_sec'], unit: 'perSecond' },
    ],
  },
  {
    key: 'postgres-storage',
    title: 'WAL 与存储',
    panels: [
      { title: 'WAL 生成速率', metrics: ['postgres.wal_bps'], unit: 'bytesPerSecond' },
      { title: '临时文件写入', metrics: ['postgres.temp_bytes_per_sec'], unit: 'bytesPerSecond' },
      { title: '数据库大小', metrics: ['postgres.db_size'], unit: 'bytes' },
      { title: '复制延迟（仅备库）', metrics: ['postgres.replication_lag'], unit: 'seconds' },
    ],
  },
]

export const MILVUS_LAYOUT: PanelGroup[] = [
  {
    key: 'milvus-perf',
    title: '请求与延迟',
    panels: [
      { title: '可用率', metrics: ['milvus.up'], unit: 'percent', max: 100 },
      { title: '响应延迟', metrics: ['milvus.latency_ms'], unit: 'ms' },
      {
        title: '每秒请求',
        metrics: ['milvus.search_qps', 'milvus.query_qps', 'milvus.write_qps'],
        unit: 'perSecond',
      },
      {
        title: '平均请求延迟',
        metrics: ['milvus.search_latency_ms', 'milvus.query_latency_ms', 'milvus.mutation_latency_ms'],
        unit: 'ms',
      },
      {
        title: '向量吞吐',
        metrics: ['milvus.search_vectors_per_sec', 'milvus.insert_vectors_per_sec'],
        unit: 'perSecond',
      },
      { title: '失败请求', metrics: ['milvus.fail_per_sec'], unit: 'perSecond' },
    ],
  },
  {
    key: 'milvus-data',
    title: '数据',
    panels: [
      { title: '集合数量', metrics: ['milvus.collections', 'milvus.loaded_collections'], unit: 'count' },
      { title: '实体总数（已 flush）', metrics: ['milvus.rows'], unit: 'count' },
      { title: '库数量', metrics: ['milvus.databases'], unit: 'count' },
    ],
  },
  {
    key: 'milvus-resource',
    title: '资源',
    panels: [
      { title: 'CPU 占比（单核）', metrics: ['milvus.cpu'], unit: 'percent' },
      { title: '常驻内存', metrics: ['milvus.rss'], unit: 'bytes' },
      { title: '网络流量', metrics: ['milvus.net_in_bps', 'milvus.net_out_bps'], unit: 'bytesPerSecond' },
    ],
  },
]

export const ES_LAYOUT: PanelGroup[] = [
  {
    key: 'es-cluster',
    title: '集群与分片',
    panels: [
      { title: '可用率', metrics: ['es.up'], unit: 'percent', max: 100 },
      { title: '响应延迟', metrics: ['es.latency_ms'], unit: 'ms' },
      { title: '集群状态（0 绿 · 1 黄 · 2 红）', metrics: ['es.status'], unit: 'count', max: 2 },
      { title: '活跃分片', metrics: ['es.active_shards', 'es.active_primary_shards'], unit: 'count' },
      {
        title: '异常分片',
        metrics: ['es.unassigned_shards', 'es.initializing_shards', 'es.relocating_shards'],
        unit: 'count',
      },
      { title: '待处理集群任务', metrics: ['es.pending_tasks'], unit: 'count' },
    ],
  },
  {
    key: 'es-perf',
    title: '读写',
    panels: [
      { title: '每秒写入与查询（分片级）', metrics: ['es.index_per_sec', 'es.search_per_sec'], unit: 'perSecond' },
      { title: '平均耗时（分片级）', metrics: ['es.index_latency_ms', 'es.search_latency_ms'], unit: 'ms' },
      { title: '线程池拒绝', metrics: ['es.rejected_per_sec'], unit: 'perSecond' },
    ],
  },
  {
    key: 'es-resource',
    title: 'JVM 与存储',
    panels: [
      { title: '堆内存使用率（最高节点）', metrics: ['es.heap_used_pct'], unit: 'percent', max: 100 },
      { title: '堆内存用量（全部节点）', metrics: ['es.heap_used', 'es.heap_max'], unit: 'bytes' },
      { title: 'Old GC 频率', metrics: ['es.old_gc_per_min'], unit: 'perMinute' },
      { title: 'CPU 占比（最高节点）', metrics: ['es.cpu'], unit: 'percent', max: 100 },
      { title: '磁盘使用率（最高节点）', metrics: ['es.disk_used_pct'], unit: 'percent', max: 100 },
      { title: '存储大小（含副本）', metrics: ['es.store_size'], unit: 'bytes' },
      { title: '文档总数', metrics: ['es.docs'], unit: 'count' },
    ],
  },
]

export const DASHBOARD_LAYOUTS: Record<string, PanelGroup[]> = {
  server: SERVER_LAYOUT,
  app: APP_LAYOUT,
  api: API_LAYOUT,
  redis: REDIS_LAYOUT,
  mysql: MYSQL_LAYOUT,
  postgres: POSTGRES_LAYOUT,
  milvus: MILVUS_LAYOUT,
  es: ES_LAYOUT,
}

export function groupMetrics(group: PanelGroup) {
  return [...new Set(group.panels.flatMap((p) => p.metrics))]
}

export interface ChartSeries {
  name: string
  data: Sample[]
}

/**
 * 把面板涉及的指标结果展开为图表序列：
 * 单指标多序列时用序列名（如磁盘挂载点），多指标时用指标名，两者兼有时拼接
 */
export function panelSeries(panel: Panel, results: Map<string, SeriesResult>, defs: Map<string, MetricDef>) {
  const out: ChartSeries[] = []
  for (const key of panel.metrics) {
    const metricName = defs.get(key)?.name ?? key
    for (const s of results.get(key)?.series ?? []) {
      const parts = panel.metrics.length > 1 ? [metricName] : []
      if (s.name) parts.push(s.name)
      out.push({ name: parts.join(' · ') || metricName, data: s.data })
    }
  }
  return out
}

export function hasData(series: ChartSeries[]) {
  return series.some((s) => s.data.some(([, v]) => v !== null))
}

/** 取某指标全部序列中的最大最新值，如多块磁盘里使用率最高的一块 */
export function maxLatest(overview: MonitorOverview | undefined, key: string) {
  let best: SeriesValue | undefined
  for (const v of overview?.metrics[key] ?? []) {
    if (v.value !== null && (!best || v.value > (best.value ?? -Infinity))) best = v
  }
  return best
}

export function sumLatest(overview: MonitorOverview | undefined, key: string) {
  const values = (overview?.metrics[key] ?? []).map((v) => v.value).filter((v): v is number => v !== null)
  return values.length ? values.reduce((a, b) => a + b, 0) : null
}

export function latest(overview: MonitorOverview | undefined, key: string) {
  return overview?.metrics[key]?.[0]?.value ?? null
}

/** 使用率达到 70% 为警告，达到 90% 为危险，与服务器状态页一致 */
export function usageColor(percent: number | null | undefined) {
  if (percent === null || percent === undefined) return 'var(--el-text-color-primary)'
  if (percent >= 90) return 'var(--el-color-danger)'
  if (percent >= 70) return 'var(--el-color-warning)'
  return 'var(--el-color-primary)'
}

export type AlertOperator = '>' | '>=' | '<' | '<='
export type AlertSeverity = 'info' | 'warning' | 'critical'
export type AlertStatus = 'firing' | 'resolved'

export interface AlertRule {
  id: number
  name: string
  metric: string
  /** 为空时对指标的每条序列（如每块磁盘）分别判断 */
  series: string
  operator: AlertOperator
  threshold: number
  forSeconds: number
  severity: AlertSeverity
  /** 持续告警时重复通知的间隔，0 表示不重复 */
  repeatMinutes: number
  /** 逗号分隔的邮箱，为空时通知填写了邮箱的超级管理员 */
  receivers: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export type AlertRuleForm = Omit<AlertRule, 'id' | 'createdAt' | 'updatedAt'>

export interface AlertEvent {
  id: number
  ruleId: number
  ruleName: string
  metric: string
  series: string
  severity: AlertSeverity
  operator: AlertOperator
  threshold: number
  value: number
  status: AlertStatus
  firedAt: string
  resolvedAt: string | null
  notifiedAt: string | null
  notifyError: string
  ackBy: string
  ackAt: string | null
}

export interface AlertEventQuery {
  page: number
  count: number
  status?: AlertStatus
  severity?: AlertSeverity
  ruleId?: number
}

export const ALERT_OPERATORS: AlertOperator[] = ['>', '>=', '<', '<=']

export const ALERT_SEVERITIES = [
  { value: 'info', label: '提示', tag: 'info' },
  { value: 'warning', label: '警告', tag: 'warning' },
  { value: 'critical', label: '严重', tag: 'danger' },
] as const

export function severityMeta(severity: string) {
  return ALERT_SEVERITIES.find((s) => s.value === severity) ?? { value: severity, label: severity, tag: 'info' as const }
}

/** 告警持续时长，未恢复时计算到 now */
export function alertDuration(event: AlertEvent, now = Date.now()) {
  const end = event.resolvedAt ? new Date(event.resolvedAt).getTime() : now
  return formatDuration((end - new Date(event.firedAt).getTime()) / 1000)
}
