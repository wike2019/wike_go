package monitor

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

// MysqlProbe 为 MySQL 监控用到的查询，便于测试替换
type MysqlProbe interface {
	Addr() string
	Database() string
	Ping(ctx context.Context) error
	// Status 返回 SHOW GLOBAL STATUS 的全部变量
	Status(ctx context.Context) (map[string]string, error)
	// Variables 返回 mysqlVariables 中列出的全局变量
	Variables(ctx context.Context) (map[string]string, error)
	// DataSize 返回所连库全部表的数据和索引大小，来自 information_schema，MySQL 8 默认最多缓存一天
	DataSize(ctx context.Context) (float64, error)
}

type sqlMysqlProbe struct {
	db       *sql.DB
	addr     string
	database string
}

// OpenMysqlProbe 只解析连接串，不建立连接；监控只占用一个连接，查询超时由调用方的 ctx 控制
func OpenMysqlProbe(dsn string) (MysqlProbe, *sql.DB, error) {
	c, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		return nil, nil, err
	}
	c.Timeout = gaugeTimeout
	connector, err := mysqlDriver.NewConnector(c)
	if err != nil {
		return nil, nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(time.Hour)
	return &sqlMysqlProbe{db: db, addr: c.Addr, database: c.DBName}, db, nil
}

func (p *sqlMysqlProbe) Addr() string { return p.addr }

func (p *sqlMysqlProbe) Database() string { return p.database }

func (p *sqlMysqlProbe) Ping(ctx context.Context) error { return p.db.PingContext(ctx) }

func (p *sqlMysqlProbe) Status(ctx context.Context) (map[string]string, error) {
	return p.pairs(ctx, "SHOW GLOBAL STATUS")
}

func (p *sqlMysqlProbe) Variables(ctx context.Context) (map[string]string, error) {
	return p.pairs(ctx, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('"+strings.Join(mysqlVariables, "','")+"')")
}

func (p *sqlMysqlProbe) DataSize(ctx context.Context) (float64, error) {
	var size float64
	err := p.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(data_length + index_length), 0) FROM information_schema.tables WHERE table_schema = ?",
		p.database).Scan(&size)
	return size, err
}

func (p *sqlMysqlProbe) pairs(ctx context.Context, query string) (map[string]string, error) {
	rows, err := p.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v.String
	}
	return out, rows.Err()
}

var mysqlVariables = []string{
	"version", "version_comment", "max_connections", "innodb_buffer_pool_size", "read_only",
	"character_set_server", "slow_query_log", "long_query_time",
}

// MysqlInfo 为 MySQL 的基本信息，随每次采集刷新
type MysqlInfo struct {
	Addr           string  `json:"addr"`
	Database       string  `json:"database"`
	Up             bool    `json:"up"`
	Error          string  `json:"error,omitempty"`
	Version        string  `json:"version"`
	VersionComment string  `json:"versionComment"`
	MaxConnections int64   `json:"maxConnections"`
	BufferPoolSize int64   `json:"bufferPoolSize"`
	ReadOnly       bool    `json:"readOnly"`
	CharacterSet   string  `json:"characterSet"`
	SlowQueryLog   bool    `json:"slowQueryLog"`
	LongQueryTime  float64 `json:"longQueryTime"`
}

// mysqlCounters 为 SHOW GLOBAL STATUS 中单调递增的计数器，两次采样的差值除以间隔得到速率
var mysqlCounters = []string{
	"Questions", "Com_commit", "Com_rollback", "Com_select", "Com_insert", "Com_update", "Com_delete",
	"Slow_queries", "Bytes_received", "Bytes_sent", "Connections", "Aborted_connects",
	"Innodb_row_lock_waits", "Created_tmp_disk_tables", "Innodb_buffer_pool_reads", "Innodb_buffer_pool_read_requests",
}

type mysqlCollector struct {
	probe MysqlProbe

	mu       sync.Mutex
	prev     map[string]float64
	prevTime time.Time
	info     MysqlInfo
}

func newMysqlCollector(probe MysqlProbe) *mysqlCollector {
	return &mysqlCollector{probe: probe, info: MysqlInfo{Addr: probe.Addr(), Database: probe.Database()}}
}

func (c *mysqlCollector) latest() MysqlInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// collect 在 MySQL 不可达时只记录 up=0，其余字段留空，恢复后从新的计数器基线重新计算速率；
// 只有数据大小查询失败时仍视为可用，返回的错误仅用于记录日志
func (c *mysqlCollector) collect(ctx context.Context, now time.Time) (*Point, error) {
	addr := c.probe.Addr()
	p := newPoint(tableMysql, addr)
	start := time.Now()
	err := c.probe.Ping(ctx)
	latency := float64(time.Since(start)) / float64(time.Millisecond)
	var status, vars map[string]string
	if err == nil {
		status, err = c.probe.Status(ctx)
	}
	if err == nil {
		vars, err = c.probe.Variables(ctx)
	}
	if err != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.prev, c.prevTime = nil, time.Time{}
		c.info = MysqlInfo{Addr: addr, Database: c.probe.Database(), Error: err.Error()}
		return p.set("up", 0), err
	}
	size, sizeErr := c.probe.DataSize(ctx)

	c.mu.Lock()
	defer c.mu.Unlock()
	p.set("up", 100).set("latency_ms", latency)
	c.info = mysqlInfoFrom(addr, c.probe.Database(), vars)
	fillMysqlPoint(p, status, vars)
	if sizeErr == nil {
		p.set("data_size", size)
	}

	cur := make(map[string]float64, len(mysqlCounters))
	for _, k := range mysqlCounters {
		if f, err := strconv.ParseFloat(status[k], 64); err == nil {
			cur[k] = f
		}
	}
	if c.prev != nil {
		fillMysqlRates(p, c.prev, cur, now.Sub(c.prevTime).Seconds())
	}
	c.prev, c.prevTime = cur, now
	if sizeErr != nil {
		return p, fmt.Errorf("查询数据大小失败：%w", sizeErr)
	}
	return p, nil
}

func mysqlInfoFrom(addr, database string, v map[string]string) MysqlInfo {
	info := MysqlInfo{
		Addr:           addr,
		Database:       database,
		Up:             true,
		Version:        v["version"],
		VersionComment: v["version_comment"],
		ReadOnly:       v["read_only"] == "ON",
		CharacterSet:   v["character_set_server"],
		SlowQueryLog:   v["slow_query_log"] == "ON",
	}
	info.MaxConnections, _ = strconv.ParseInt(v["max_connections"], 10, 64)
	info.BufferPoolSize, _ = strconv.ParseInt(v["innodb_buffer_pool_size"], 10, 64)
	info.LongQueryTime, _ = strconv.ParseFloat(v["long_query_time"], 64)
	return info
}

func fillMysqlPoint(p *Point, status, vars map[string]string) {
	num := func(m map[string]string, k string) (float64, bool) {
		v, err := strconv.ParseFloat(m[k], 64)
		return v, err == nil
	}
	for field, key := range map[string]string{
		"uptime":                 "Uptime",
		"threads_connected":      "Threads_connected",
		"threads_running":        "Threads_running",
		"max_used_connections":   "Max_used_connections",
		"row_lock_current_waits": "Innodb_row_lock_current_waits",
	} {
		if v, ok := num(status, key); ok {
			p.set(field, v)
		}
	}
	if conns, ok := num(status, "Threads_connected"); ok {
		if limit, ok := num(vars, "max_connections"); ok && limit > 0 {
			p.set("conn_used_pct", clampPercent(conns/limit*100))
		}
	}
	if total, ok := num(status, "Innodb_buffer_pool_pages_total"); ok && total > 0 {
		if free, ok := num(status, "Innodb_buffer_pool_pages_free"); ok {
			p.set("buffer_pool_used_pct", clampPercent((total-free)/total*100))
		}
		if dirty, ok := num(status, "Innodb_buffer_pool_pages_dirty"); ok {
			p.set("buffer_pool_dirty_pct", clampPercent(dirty/total*100))
		}
	}
}

// fillMysqlRates 计数器变小说明 MySQL 重启过，该字段本轮不出值
func fillMysqlRates(p *Point, prev, cur map[string]float64, seconds float64) {
	if seconds <= 0 {
		return
	}
	delta := func(k string) (float64, bool) {
		a, ok1 := prev[k]
		b, ok2 := cur[k]
		if !ok1 || !ok2 || b < a {
			return 0, false
		}
		return b - a, true
	}
	for field, key := range map[string]string{
		"qps":                     "Questions",
		"select_per_sec":          "Com_select",
		"insert_per_sec":          "Com_insert",
		"update_per_sec":          "Com_update",
		"delete_per_sec":          "Com_delete",
		"slow_per_sec":            "Slow_queries",
		"net_in_bps":              "Bytes_received",
		"net_out_bps":             "Bytes_sent",
		"connections_per_sec":     "Connections",
		"aborted_per_sec":         "Aborted_connects",
		"row_lock_waits_per_sec":  "Innodb_row_lock_waits",
		"tmp_disk_tables_per_sec": "Created_tmp_disk_tables",
	} {
		if d, ok := delta(key); ok {
			p.set(field, d/seconds)
		}
	}
	commits, ok1 := delta("Com_commit")
	rollbacks, ok2 := delta("Com_rollback")
	if ok1 && ok2 {
		p.set("tps", (commits+rollbacks)/seconds)
	}
	requests, ok1 := delta("Innodb_buffer_pool_read_requests")
	reads, ok2 := delta("Innodb_buffer_pool_reads")
	if ok1 && ok2 && requests > 0 {
		p.set("buffer_pool_hit_rate", clampPercent((requests-reads)/requests*100))
	}
}
