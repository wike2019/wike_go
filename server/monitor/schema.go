package monitor

import (
	"math"
	"time"
)

// Table 对应 TDengine 的一张超级表，全部字段为 DOUBLE，全部标签为 VARCHAR，host 标签隐含在每张表中
type Table struct {
	Name   string
	Tags   []string
	Fields []string
	index  map[string]int
}

func newTable(name string, tags []string, fields ...string) *Table {
	t := &Table{Name: name, Tags: tags, Fields: fields, index: make(map[string]int, len(fields))}
	for i, f := range fields {
		t.index[f] = i
	}
	return t
}

var (
	tableCPU     = newTable("host_cpu", nil, "usage", "load1", "load5", "load15")
	tableCPUCore = newTable("host_cpu_core", []string{"core"}, "usage")
	tableMem     = newTable("host_mem", nil, "used_pct", "used", "total", "available", "swap_used_pct", "swap_used")
	tableDisk    = newTable("host_disk", []string{"mount"}, "used_pct", "used", "total")
	tableDiskIO  = newTable("host_diskio", []string{"device"}, "read_bps", "write_bps", "read_iops", "write_iops")
	tableNet     = newTable("host_net", []string{"iface"}, "rx_bps", "tx_bps", "rx_pps", "tx_pps", "errors")
	tableSys     = newTable("host_sys", nil, "uptime", "tcp_established", "tcp_time_wait", "tcp_close_wait", "tcp_listen", "tcp_total")
	tableProc    = newTable("proc_stats", nil, "cpu", "rss", "heap", "goroutines", "threads", "fds", "gc_per_min", "gc_pause_ms")
	tableHTTP    = newTable("http_stats", []string{"route"}, "requests", "qps", "avg_ms", "p50", "p95", "p99", "rate_4xx", "rate_5xx")
	tableApp     = newTable("app_stats", nil, appFields...)
	tableRedis   = newTable("redis_stats", []string{"addr"},
		"up", "latency_ms", "used_memory", "used_memory_rss", "used_memory_peak", "mem_used_pct", "mem_frag_ratio",
		"clients", "blocked_clients", "connections_per_sec", "rejected_per_sec", "ops_per_sec", "hit_rate",
		"expired_per_sec", "evicted_per_sec", "net_in_bps", "net_out_bps", "keys", "expires", "cpu", "uptime")
	tableMysql = newTable("mysql_stats", []string{"addr"},
		"up", "latency_ms", "uptime", "threads_connected", "threads_running", "max_used_connections", "conn_used_pct",
		"connections_per_sec", "aborted_per_sec", "qps", "tps", "select_per_sec", "insert_per_sec", "update_per_sec",
		"delete_per_sec", "slow_per_sec", "net_in_bps", "net_out_bps", "buffer_pool_hit_rate", "buffer_pool_used_pct",
		"buffer_pool_dirty_pct", "row_lock_waits_per_sec", "row_lock_current_waits", "tmp_disk_tables_per_sec", "data_size")
	tablePostgres = newTable("postgres_stats", []string{"addr"},
		"up", "latency_ms", "uptime", "connections", "active_connections", "idle_in_tx", "conn_used_pct",
		"longest_xact", "lock_waits", "tps", "rollback_per_sec", "cache_hit_rate", "rows_returned_per_sec",
		"rows_fetched_per_sec", "rows_inserted_per_sec", "rows_updated_per_sec", "rows_deleted_per_sec",
		"temp_bytes_per_sec", "deadlocks_per_sec", "wal_bps", "replication_lag", "db_size")
	tableMilvus = newTable("milvus_stats", []string{"addr"},
		"up", "latency_ms", "databases", "collections", "loaded_collections", "rows",
		"search_qps", "query_qps", "write_qps", "fail_per_sec", "search_vectors_per_sec", "insert_vectors_per_sec",
		"search_latency_ms", "query_latency_ms", "mutation_latency_ms", "net_in_bps", "net_out_bps", "cpu", "rss", "uptime")
	tableES = newTable("es_stats", []string{"addr"},
		"up", "latency_ms", "status", "nodes", "data_nodes", "active_shards", "active_primary_shards", "active_shards_pct",
		"relocating_shards", "initializing_shards", "unassigned_shards", "pending_tasks", "indices", "docs", "store_size",
		"index_per_sec", "index_latency_ms", "search_per_sec", "search_latency_ms", "rejected_per_sec", "old_gc_per_min",
		"heap_used", "heap_max", "heap_used_pct", "cpu", "disk_used_pct", "uptime")
)

// appFields 为 app_stats 的字段，除 store_failures 和 dropped_points 外均由 SetGauge 注册的函数提供
var appFields = []string{
	"online_users", "meeting_rooms", "meeting_peers",
	"db_size", "store_failures", "dropped_points",
}

var tables = []*Table{tableCPU, tableCPUCore, tableMem, tableDisk, tableDiskIO, tableNet, tableSys, tableProc, tableHTTP, tableApp, tableRedis, tableMysql, tablePostgres, tableMilvus, tableES}

// allRoutes 是 http_stats 中汇总全部请求的 route 标签值
const allRoutes = "_all"

// Point 为某张表中一条序列在一次采集中的取值，Values 与 Table.Fields 一一对应，NaN 表示未采集到
type Point struct {
	Table  *Table
	Tags   []string
	Values []float64
}

func newPoint(t *Table, tags ...string) *Point {
	values := make([]float64, len(t.Fields))
	for i := range values {
		values[i] = math.NaN()
	}
	return &Point{Table: t, Tags: tags, Values: values}
}

func (p *Point) set(field string, v float64) *Point {
	i, ok := p.Table.index[field]
	if !ok {
		panic("monitor: unknown field " + p.Table.Name + "." + field)
	}
	p.Values[i] = v
	return p
}

func (p *Point) get(field string) (float64, bool) {
	i, ok := p.Table.index[field]
	if !ok || math.IsNaN(p.Values[i]) || math.IsInf(p.Values[i], 0) {
		return 0, false
	}
	return p.Values[i], true
}

func (p *Point) tag(name string) string {
	for i, t := range p.Table.Tags {
		if t == name && i < len(p.Tags) {
			return p.Tags[i]
		}
	}
	return ""
}

// Snapshot 为一次采集得到的全部数据点
type Snapshot struct {
	Time   time.Time
	Points []*Point
}
