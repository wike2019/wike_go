package monitor

import (
	"fmt"
	"math"
	"sort"
	"strconv"
)

// 指标单位，前端据此格式化数值
const (
	UnitPercent   = "percent"
	UnitBytes     = "bytes"
	UnitBytesRate = "bytesPerSecond"
	UnitPerSecond = "perSecond"
	UnitPerMinute = "perMinute"
	UnitMs        = "ms"
	UnitSeconds   = "seconds"
	UnitCount     = "count"
)

// Metric 为可查询、可配置告警的指标，查询接口只接受这里登记的指标，不拼接前端传入的字段名
type Metric struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Unit      string `json:"unit"`
	SeriesTag string `json:"seriesTag,omitempty"` // 同一指标有多条序列时用于区分的标签，如磁盘的 mount
	table     *Table
	field     string
	agg       string    // 按时间窗口聚合时使用的函数
	where     [2]string // 固定的标签过滤条件，如只取 route=_all
}

// 指标分组
const (
	GroupHost     = "host"
	GroupProcess  = "process"
	GroupHTTP     = "http"
	GroupApp      = "app"
	GroupRedis    = "redis"
	GroupMysql    = "mysql"
	GroupPostgres = "postgres"
	GroupMilvus   = "milvus"
	GroupES       = "es"
)

func metric(key, name, group, unit string, t *Table, field string) *Metric {
	return &Metric{Key: key, Name: name, Group: group, Unit: unit, table: t, field: field, agg: "AVG"}
}

func (m *Metric) by(tag string) *Metric {
	m.SeriesTag = tag
	return m
}

func (m *Metric) max() *Metric {
	m.agg = "MAX"
	return m
}

func (m *Metric) only(tag, value string) *Metric {
	m.where = [2]string{tag, value}
	return m
}

var metricList = []*Metric{
	metric("cpu.usage", "CPU 使用率", GroupHost, UnitPercent, tableCPU, "usage"),
	metric("cpu.core_usage", "每核 CPU 使用率", GroupHost, UnitPercent, tableCPUCore, "usage").by("core"),
	metric("cpu.load1", "1 分钟负载", GroupHost, UnitCount, tableCPU, "load1"),
	metric("cpu.load5", "5 分钟负载", GroupHost, UnitCount, tableCPU, "load5"),
	metric("cpu.load15", "15 分钟负载", GroupHost, UnitCount, tableCPU, "load15"),
	metric("mem.used_pct", "内存使用率", GroupHost, UnitPercent, tableMem, "used_pct"),
	metric("mem.used", "内存已用", GroupHost, UnitBytes, tableMem, "used"),
	metric("mem.available", "内存可用", GroupHost, UnitBytes, tableMem, "available"),
	metric("mem.swap_used_pct", "Swap 使用率", GroupHost, UnitPercent, tableMem, "swap_used_pct"),
	metric("disk.used_pct", "磁盘使用率", GroupHost, UnitPercent, tableDisk, "used_pct").by("mount"),
	metric("disk.used", "磁盘已用", GroupHost, UnitBytes, tableDisk, "used").by("mount"),
	metric("diskio.read_bps", "磁盘读取速率", GroupHost, UnitBytesRate, tableDiskIO, "read_bps").by("device"),
	metric("diskio.write_bps", "磁盘写入速率", GroupHost, UnitBytesRate, tableDiskIO, "write_bps").by("device"),
	metric("diskio.read_iops", "磁盘读 IOPS", GroupHost, UnitPerSecond, tableDiskIO, "read_iops").by("device"),
	metric("diskio.write_iops", "磁盘写 IOPS", GroupHost, UnitPerSecond, tableDiskIO, "write_iops").by("device"),
	metric("net.rx_bps", "网络接收速率", GroupHost, UnitBytesRate, tableNet, "rx_bps").by("iface"),
	metric("net.tx_bps", "网络发送速率", GroupHost, UnitBytesRate, tableNet, "tx_bps").by("iface"),
	metric("net.errors", "网络错误和丢包", GroupHost, UnitPerSecond, tableNet, "errors").by("iface"),
	metric("sys.tcp_established", "TCP ESTABLISHED", GroupHost, UnitCount, tableSys, "tcp_established"),
	metric("sys.tcp_time_wait", "TCP TIME_WAIT", GroupHost, UnitCount, tableSys, "tcp_time_wait"),
	metric("sys.tcp_close_wait", "TCP CLOSE_WAIT", GroupHost, UnitCount, tableSys, "tcp_close_wait"),
	metric("sys.tcp_listen", "TCP LISTEN", GroupHost, UnitCount, tableSys, "tcp_listen"),
	metric("sys.uptime", "系统运行时长", GroupHost, UnitSeconds, tableSys, "uptime").max(),

	metric("proc.cpu", "进程 CPU 占比", GroupProcess, UnitPercent, tableProc, "cpu"),
	metric("proc.rss", "进程常驻内存", GroupProcess, UnitBytes, tableProc, "rss"),
	metric("proc.heap", "Go 堆内存", GroupProcess, UnitBytes, tableProc, "heap"),
	metric("proc.goroutines", "Goroutine 数", GroupProcess, UnitCount, tableProc, "goroutines"),
	metric("proc.threads", "线程数", GroupProcess, UnitCount, tableProc, "threads"),
	metric("proc.fds", "打开的文件句柄", GroupProcess, UnitCount, tableProc, "fds"),
	metric("proc.gc_per_min", "GC 次数", GroupProcess, UnitPerMinute, tableProc, "gc_per_min"),
	metric("proc.gc_pause_ms", "GC 平均暂停", GroupProcess, UnitMs, tableProc, "gc_pause_ms").max(),

	metric("http.qps", "请求 QPS", GroupHTTP, UnitPerSecond, tableHTTP, "qps").only("route", allRoutes),
	metric("http.avg_ms", "平均响应时间", GroupHTTP, UnitMs, tableHTTP, "avg_ms").only("route", allRoutes),
	metric("http.p50", "P50 响应时间", GroupHTTP, UnitMs, tableHTTP, "p50").only("route", allRoutes).max(),
	metric("http.p95", "P95 响应时间", GroupHTTP, UnitMs, tableHTTP, "p95").only("route", allRoutes).max(),
	metric("http.p99", "P99 响应时间", GroupHTTP, UnitMs, tableHTTP, "p99").only("route", allRoutes).max(),
	metric("http.rate_4xx", "4xx 比例", GroupHTTP, UnitPercent, tableHTTP, "rate_4xx").only("route", allRoutes),
	metric("http.rate_5xx", "5xx 比例", GroupHTTP, UnitPercent, tableHTTP, "rate_5xx").only("route", allRoutes),

	metric("app.online_users", "在线用户", GroupApp, UnitCount, tableApp, "online_users"),
	metric("app.meeting_rooms", "会议房间数", GroupApp, UnitCount, tableApp, "meeting_rooms"),
	metric("app.meeting_peers", "参会人数", GroupApp, UnitCount, tableApp, "meeting_peers"),
	metric("db.size", "SQLite 数据库大小", GroupApp, UnitBytes, tableApp, "db_size"),
	metric("monitor.store_failures", "监控数据写入失败次数", GroupApp, UnitCount, tableApp, "store_failures").max(),
	metric("monitor.dropped_points", "监控数据丢弃点数", GroupApp, UnitCount, tableApp, "dropped_points").max(),

	// up 可用时记为 100，窗口平均值即可用率
	metric("redis.up", "Redis 可用率", GroupRedis, UnitPercent, tableRedis, "up"),
	metric("redis.latency_ms", "Redis 延迟", GroupRedis, UnitMs, tableRedis, "latency_ms").max(),
	metric("redis.used_memory", "Redis 已用内存", GroupRedis, UnitBytes, tableRedis, "used_memory"),
	metric("redis.used_memory_rss", "Redis 常驻内存", GroupRedis, UnitBytes, tableRedis, "used_memory_rss"),
	metric("redis.used_memory_peak", "Redis 内存峰值", GroupRedis, UnitBytes, tableRedis, "used_memory_peak").max(),
	metric("redis.mem_used_pct", "Redis 内存使用率", GroupRedis, UnitPercent, tableRedis, "mem_used_pct"),
	metric("redis.mem_frag_ratio", "Redis 内存碎片率", GroupRedis, UnitCount, tableRedis, "mem_frag_ratio"),
	metric("redis.clients", "Redis 连接数", GroupRedis, UnitCount, tableRedis, "clients"),
	metric("redis.blocked_clients", "Redis 阻塞连接数", GroupRedis, UnitCount, tableRedis, "blocked_clients").max(),
	metric("redis.connections_per_sec", "Redis 新建连接", GroupRedis, UnitPerSecond, tableRedis, "connections_per_sec"),
	metric("redis.rejected_per_sec", "Redis 拒绝连接", GroupRedis, UnitPerSecond, tableRedis, "rejected_per_sec").max(),
	metric("redis.ops_per_sec", "Redis 每秒命令数", GroupRedis, UnitPerSecond, tableRedis, "ops_per_sec"),
	metric("redis.hit_rate", "Redis 命中率", GroupRedis, UnitPercent, tableRedis, "hit_rate"),
	metric("redis.expired_per_sec", "Redis 过期 key", GroupRedis, UnitPerSecond, tableRedis, "expired_per_sec"),
	metric("redis.evicted_per_sec", "Redis 淘汰 key", GroupRedis, UnitPerSecond, tableRedis, "evicted_per_sec").max(),
	metric("redis.net_in_bps", "Redis 网络输入", GroupRedis, UnitBytesRate, tableRedis, "net_in_bps"),
	metric("redis.net_out_bps", "Redis 网络输出", GroupRedis, UnitBytesRate, tableRedis, "net_out_bps"),
	metric("redis.keys", "Redis key 总数", GroupRedis, UnitCount, tableRedis, "keys"),
	metric("redis.expires", "Redis 带过期时间的 key", GroupRedis, UnitCount, tableRedis, "expires"),
	metric("redis.cpu", "Redis CPU 占比", GroupRedis, UnitPercent, tableRedis, "cpu"),
	metric("redis.uptime", "Redis 运行时长", GroupRedis, UnitSeconds, tableRedis, "uptime").max(),

	metric("mysql.up", "MySQL 可用率", GroupMysql, UnitPercent, tableMysql, "up"),
	metric("mysql.latency_ms", "MySQL 延迟", GroupMysql, UnitMs, tableMysql, "latency_ms").max(),
	metric("mysql.uptime", "MySQL 运行时长", GroupMysql, UnitSeconds, tableMysql, "uptime").max(),
	metric("mysql.threads_connected", "MySQL 连接数", GroupMysql, UnitCount, tableMysql, "threads_connected"),
	metric("mysql.threads_running", "MySQL 活跃线程", GroupMysql, UnitCount, tableMysql, "threads_running").max(),
	metric("mysql.max_used_connections", "MySQL 历史最大连接数", GroupMysql, UnitCount, tableMysql, "max_used_connections").max(),
	metric("mysql.conn_used_pct", "MySQL 连接使用率", GroupMysql, UnitPercent, tableMysql, "conn_used_pct"),
	metric("mysql.connections_per_sec", "MySQL 新建连接", GroupMysql, UnitPerSecond, tableMysql, "connections_per_sec"),
	metric("mysql.aborted_per_sec", "MySQL 失败连接", GroupMysql, UnitPerSecond, tableMysql, "aborted_per_sec").max(),
	metric("mysql.qps", "MySQL 每秒查询", GroupMysql, UnitPerSecond, tableMysql, "qps"),
	metric("mysql.tps", "MySQL 每秒事务", GroupMysql, UnitPerSecond, tableMysql, "tps"),
	metric("mysql.select_per_sec", "MySQL SELECT", GroupMysql, UnitPerSecond, tableMysql, "select_per_sec"),
	metric("mysql.insert_per_sec", "MySQL INSERT", GroupMysql, UnitPerSecond, tableMysql, "insert_per_sec"),
	metric("mysql.update_per_sec", "MySQL UPDATE", GroupMysql, UnitPerSecond, tableMysql, "update_per_sec"),
	metric("mysql.delete_per_sec", "MySQL DELETE", GroupMysql, UnitPerSecond, tableMysql, "delete_per_sec"),
	metric("mysql.slow_per_sec", "MySQL 慢查询", GroupMysql, UnitPerSecond, tableMysql, "slow_per_sec").max(),
	metric("mysql.net_in_bps", "MySQL 网络输入", GroupMysql, UnitBytesRate, tableMysql, "net_in_bps"),
	metric("mysql.net_out_bps", "MySQL 网络输出", GroupMysql, UnitBytesRate, tableMysql, "net_out_bps"),
	metric("mysql.buffer_pool_hit_rate", "MySQL 缓冲池命中率", GroupMysql, UnitPercent, tableMysql, "buffer_pool_hit_rate"),
	metric("mysql.buffer_pool_used_pct", "MySQL 缓冲池使用率", GroupMysql, UnitPercent, tableMysql, "buffer_pool_used_pct"),
	metric("mysql.buffer_pool_dirty_pct", "MySQL 缓冲池脏页比例", GroupMysql, UnitPercent, tableMysql, "buffer_pool_dirty_pct"),
	metric("mysql.row_lock_waits_per_sec", "MySQL 行锁等待", GroupMysql, UnitPerSecond, tableMysql, "row_lock_waits_per_sec").max(),
	metric("mysql.row_lock_current_waits", "MySQL 当前行锁等待", GroupMysql, UnitCount, tableMysql, "row_lock_current_waits").max(),
	metric("mysql.tmp_disk_tables_per_sec", "MySQL 磁盘临时表", GroupMysql, UnitPerSecond, tableMysql, "tmp_disk_tables_per_sec"),
	metric("mysql.data_size", "MySQL 数据大小", GroupMysql, UnitBytes, tableMysql, "data_size").max(),

	metric("postgres.up", "PostgreSQL 可用率", GroupPostgres, UnitPercent, tablePostgres, "up"),
	metric("postgres.latency_ms", "PostgreSQL 延迟", GroupPostgres, UnitMs, tablePostgres, "latency_ms").max(),
	metric("postgres.uptime", "PostgreSQL 运行时长", GroupPostgres, UnitSeconds, tablePostgres, "uptime").max(),
	metric("postgres.connections", "PostgreSQL 连接数", GroupPostgres, UnitCount, tablePostgres, "connections"),
	metric("postgres.active_connections", "PostgreSQL 活跃连接", GroupPostgres, UnitCount, tablePostgres, "active_connections").max(),
	metric("postgres.idle_in_tx", "PostgreSQL 事务中空闲连接", GroupPostgres, UnitCount, tablePostgres, "idle_in_tx").max(),
	metric("postgres.conn_used_pct", "PostgreSQL 连接使用率", GroupPostgres, UnitPercent, tablePostgres, "conn_used_pct"),
	metric("postgres.longest_xact", "PostgreSQL 最长事务", GroupPostgres, UnitSeconds, tablePostgres, "longest_xact").max(),
	metric("postgres.lock_waits", "PostgreSQL 锁等待", GroupPostgres, UnitCount, tablePostgres, "lock_waits").max(),
	metric("postgres.tps", "PostgreSQL 每秒事务", GroupPostgres, UnitPerSecond, tablePostgres, "tps"),
	metric("postgres.rollback_per_sec", "PostgreSQL 回滚", GroupPostgres, UnitPerSecond, tablePostgres, "rollback_per_sec"),
	metric("postgres.cache_hit_rate", "PostgreSQL 缓存命中率", GroupPostgres, UnitPercent, tablePostgres, "cache_hit_rate"),
	metric("postgres.rows_returned_per_sec", "PostgreSQL 扫描行", GroupPostgres, UnitPerSecond, tablePostgres, "rows_returned_per_sec"),
	metric("postgres.rows_fetched_per_sec", "PostgreSQL 读取行", GroupPostgres, UnitPerSecond, tablePostgres, "rows_fetched_per_sec"),
	metric("postgres.rows_inserted_per_sec", "PostgreSQL 插入行", GroupPostgres, UnitPerSecond, tablePostgres, "rows_inserted_per_sec"),
	metric("postgres.rows_updated_per_sec", "PostgreSQL 更新行", GroupPostgres, UnitPerSecond, tablePostgres, "rows_updated_per_sec"),
	metric("postgres.rows_deleted_per_sec", "PostgreSQL 删除行", GroupPostgres, UnitPerSecond, tablePostgres, "rows_deleted_per_sec"),
	metric("postgres.temp_bytes_per_sec", "PostgreSQL 临时文件写入", GroupPostgres, UnitBytesRate, tablePostgres, "temp_bytes_per_sec"),
	metric("postgres.deadlocks_per_sec", "PostgreSQL 死锁", GroupPostgres, UnitPerSecond, tablePostgres, "deadlocks_per_sec").max(),
	metric("postgres.wal_bps", "PostgreSQL WAL 生成速率", GroupPostgres, UnitBytesRate, tablePostgres, "wal_bps"),
	metric("postgres.replication_lag", "PostgreSQL 复制延迟", GroupPostgres, UnitSeconds, tablePostgres, "replication_lag").max(),
	metric("postgres.db_size", "PostgreSQL 数据库大小", GroupPostgres, UnitBytes, tablePostgres, "db_size").max(),

	metric("milvus.up", "Milvus 可用率", GroupMilvus, UnitPercent, tableMilvus, "up"),
	metric("milvus.latency_ms", "Milvus 延迟", GroupMilvus, UnitMs, tableMilvus, "latency_ms").max(),
	metric("milvus.uptime", "Milvus 运行时长", GroupMilvus, UnitSeconds, tableMilvus, "uptime").max(),
	metric("milvus.databases", "Milvus 库数量", GroupMilvus, UnitCount, tableMilvus, "databases").max(),
	metric("milvus.collections", "Milvus 集合数量", GroupMilvus, UnitCount, tableMilvus, "collections").max(),
	metric("milvus.loaded_collections", "Milvus 已加载集合", GroupMilvus, UnitCount, tableMilvus, "loaded_collections"),
	metric("milvus.rows", "Milvus 实体总数", GroupMilvus, UnitCount, tableMilvus, "rows").max(),
	metric("milvus.search_qps", "Milvus 每秒搜索", GroupMilvus, UnitPerSecond, tableMilvus, "search_qps"),
	metric("milvus.query_qps", "Milvus 每秒查询", GroupMilvus, UnitPerSecond, tableMilvus, "query_qps"),
	metric("milvus.write_qps", "Milvus 每秒写入请求", GroupMilvus, UnitPerSecond, tableMilvus, "write_qps"),
	metric("milvus.fail_per_sec", "Milvus 失败请求", GroupMilvus, UnitPerSecond, tableMilvus, "fail_per_sec").max(),
	metric("milvus.search_vectors_per_sec", "Milvus 每秒搜索向量数", GroupMilvus, UnitPerSecond, tableMilvus, "search_vectors_per_sec"),
	metric("milvus.insert_vectors_per_sec", "Milvus 每秒写入向量数", GroupMilvus, UnitPerSecond, tableMilvus, "insert_vectors_per_sec"),
	metric("milvus.search_latency_ms", "Milvus 平均搜索延迟", GroupMilvus, UnitMs, tableMilvus, "search_latency_ms").max(),
	metric("milvus.query_latency_ms", "Milvus 平均查询延迟", GroupMilvus, UnitMs, tableMilvus, "query_latency_ms").max(),
	metric("milvus.mutation_latency_ms", "Milvus 平均写入延迟", GroupMilvus, UnitMs, tableMilvus, "mutation_latency_ms").max(),
	metric("milvus.net_in_bps", "Milvus 网络输入", GroupMilvus, UnitBytesRate, tableMilvus, "net_in_bps"),
	metric("milvus.net_out_bps", "Milvus 网络输出", GroupMilvus, UnitBytesRate, tableMilvus, "net_out_bps"),
	metric("milvus.cpu", "Milvus CPU 占比", GroupMilvus, UnitPercent, tableMilvus, "cpu"),
	metric("milvus.rss", "Milvus 常驻内存", GroupMilvus, UnitBytes, tableMilvus, "rss"),

	metric("es.up", "ES 可用率", GroupES, UnitPercent, tableES, "up"),
	metric("es.latency_ms", "ES 延迟", GroupES, UnitMs, tableES, "latency_ms").max(),
	metric("es.uptime", "ES 运行时长", GroupES, UnitSeconds, tableES, "uptime").max(),
	// 0 为绿色，1 为黄色，2 为红色
	metric("es.status", "ES 集群状态", GroupES, UnitCount, tableES, "status").max(),
	metric("es.nodes", "ES 节点数", GroupES, UnitCount, tableES, "nodes"),
	metric("es.data_nodes", "ES 数据节点数", GroupES, UnitCount, tableES, "data_nodes"),
	metric("es.active_shards", "ES 活跃分片", GroupES, UnitCount, tableES, "active_shards"),
	metric("es.active_primary_shards", "ES 活跃主分片", GroupES, UnitCount, tableES, "active_primary_shards"),
	metric("es.active_shards_pct", "ES 活跃分片比例", GroupES, UnitPercent, tableES, "active_shards_pct"),
	metric("es.relocating_shards", "ES 迁移中分片", GroupES, UnitCount, tableES, "relocating_shards").max(),
	metric("es.initializing_shards", "ES 初始化中分片", GroupES, UnitCount, tableES, "initializing_shards").max(),
	metric("es.unassigned_shards", "ES 未分配分片", GroupES, UnitCount, tableES, "unassigned_shards").max(),
	metric("es.pending_tasks", "ES 待处理集群任务", GroupES, UnitCount, tableES, "pending_tasks").max(),
	metric("es.indices", "ES 索引数量", GroupES, UnitCount, tableES, "indices").max(),
	metric("es.docs", "ES 文档总数", GroupES, UnitCount, tableES, "docs").max(),
	metric("es.store_size", "ES 存储大小", GroupES, UnitBytes, tableES, "store_size").max(),
	metric("es.index_per_sec", "ES 每秒写入文档", GroupES, UnitPerSecond, tableES, "index_per_sec"),
	metric("es.index_latency_ms", "ES 平均写入耗时", GroupES, UnitMs, tableES, "index_latency_ms").max(),
	metric("es.search_per_sec", "ES 每秒分片查询", GroupES, UnitPerSecond, tableES, "search_per_sec"),
	metric("es.search_latency_ms", "ES 平均查询耗时", GroupES, UnitMs, tableES, "search_latency_ms").max(),
	metric("es.rejected_per_sec", "ES 线程池拒绝", GroupES, UnitPerSecond, tableES, "rejected_per_sec").max(),
	metric("es.old_gc_per_min", "ES Old GC 次数", GroupES, UnitPerMinute, tableES, "old_gc_per_min"),
	metric("es.heap_used", "ES 堆内存已用", GroupES, UnitBytes, tableES, "heap_used"),
	metric("es.heap_max", "ES 堆内存上限", GroupES, UnitBytes, tableES, "heap_max").max(),
	metric("es.heap_used_pct", "ES 堆内存使用率（最高节点）", GroupES, UnitPercent, tableES, "heap_used_pct"),
	metric("es.cpu", "ES CPU 占比（最高节点）", GroupES, UnitPercent, tableES, "cpu"),
	metric("es.disk_used_pct", "ES 磁盘使用率（最高节点）", GroupES, UnitPercent, tableES, "disk_used_pct"),
}

var metricIndex = func() map[string]*Metric {
	idx := make(map[string]*Metric, len(metricList))
	for _, m := range metricList {
		if _, dup := idx[m.Key]; dup {
			panic("monitor: duplicate metric " + m.Key)
		}
		if _, ok := m.table.index[m.field]; !ok {
			panic("monitor: metric " + m.Key + " has unknown field " + m.field)
		}
		idx[m.Key] = m
	}
	return idx
}()

// Metrics 返回全部可查询的指标
func Metrics() []*Metric {
	return metricList
}

// LookupMetric 返回登记过的指标，未登记时返回 nil
func LookupMetric(key string) *Metric {
	return metricIndex[key]
}

// SeriesValue 为一条序列的最新值，Value 为 nil 表示本次未采集到
type SeriesValue struct {
	Series string   `json:"series"`
	Value  *float64 `json:"value"`
}

func (m *Metric) matches(p *Point) bool {
	return p.Table == m.table && (m.where[0] == "" || p.tag(m.where[0]) == m.where[1])
}

// Values 返回快照中该指标每条序列的取值，按序列名排序
func (m *Metric) Values(s Snapshot) []SeriesValue {
	var out []SeriesValue
	for _, p := range s.Points {
		if !m.matches(p) {
			continue
		}
		sv := SeriesValue{Series: p.tag(m.SeriesTag)}
		if v, ok := p.get(m.field); ok {
			sv.Value = &v
		}
		out = append(out, sv)
	}
	sort.Slice(out, func(i, j int) bool { return seriesLess(out[i].Series, out[j].Series) })
	return out
}

// seriesLess 让 core 这类数字序列按数值排序
func seriesLess(a, b string) bool {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	if errA == nil && errB == nil {
		return x < y
	}
	return a < b
}

// FormatValue 把指标值格式化为带单位的文本，用于告警通知
func FormatValue(v float64, unit string) string {
	switch unit {
	case UnitPercent:
		return fmt.Sprintf("%.1f%%", v)
	case UnitBytes:
		return formatBytes(v)
	case UnitBytesRate:
		return formatBytes(v) + "/s"
	case UnitPerSecond:
		return fmt.Sprintf("%.2f/s", v)
	case UnitPerMinute:
		return fmt.Sprintf("%.1f/min", v)
	case UnitMs:
		return fmt.Sprintf("%.1f ms", v)
	case UnitSeconds:
		return fmt.Sprintf("%.0f s", v)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatBytes(v float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	i := 0
	for math.Abs(v) >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.2f %s", v, units[i])
}
