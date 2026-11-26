package monitor

import (
	"context"
	"database/sql"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/spf13/viper"
)

// PostgresProbe 为 PostgreSQL 监控用到的查询，便于测试替换
type PostgresProbe interface {
	Addr() string
	Database() string
	Ping(ctx context.Context) error
	// Stats 返回 postgresStatsQuery 的全部列，值为 NULL 的列不出现
	Stats(ctx context.Context) (map[string]float64, error)
	Info(ctx context.Context) (PostgresInfo, error)
}

type sqlPostgresProbe struct {
	db       *sql.DB
	addr     string
	database string
}

// PostgresDSN 按配置项 monitor.postgres 生成连接串，未配置 host 时返回空串
func PostgresDSN(cfg *viper.Viper) string {
	host := cfg.GetString("monitor.postgres.host")
	if host == "" {
		return ""
	}
	port := cfg.GetString("monitor.postgres.port")
	if port == "" {
		port = "5432"
	}
	database := cfg.GetString("monitor.postgres.database")
	if database == "" {
		database = "postgres"
	}
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(cfg.GetString("monitor.postgres.user"), cfg.GetString("monitor.postgres.password")),
		Host:   net.JoinHostPort(host, port),
		Path:   "/" + database,
	}
	if mode := cfg.GetString("monitor.postgres.sslmode"); mode != "" {
		u.RawQuery = url.Values{"sslmode": {mode}}.Encode()
	}
	return u.String()
}

// OpenPostgresProbe 只解析连接串，不建立连接；监控只占用一个连接，查询超时由调用方的 ctx 控制
func OpenPostgresProbe(dsn string) (PostgresProbe, *sql.DB, error) {
	c, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, nil, err
	}
	c.ConnectTimeout = gaugeTimeout
	c.RuntimeParams["application_name"] = "wike_monitor"
	db := stdlib.OpenDB(*c)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(time.Hour)
	addr := net.JoinHostPort(c.Host, strconv.Itoa(int(c.Port)))
	return &sqlPostgresProbe{db: db, addr: addr, database: c.Database}, db, nil
}

func (p *sqlPostgresProbe) Addr() string { return p.addr }

func (p *sqlPostgresProbe) Database() string { return p.database }

func (p *sqlPostgresProbe) Ping(ctx context.Context) error { return p.db.PingContext(ctx) }

// postgresStatsQuery 的计数器来自 pg_stat_database 全部库的合计；
// 连接只统计客户端连接，active 不含监控自身；备库上 wal_lsn 为 NULL，主库上 replication_lag 为 NULL
const postgresStatsQuery = `
SELECT
  EXTRACT(EPOCH FROM now() - pg_postmaster_start_time())::float8 AS uptime,
  a.connections, a.active_connections, a.idle_in_tx, a.longest_xact,
  (SELECT count(*) FROM pg_locks WHERE NOT granted)::float8 AS lock_waits,
  current_setting('max_connections')::float8 AS max_connections,
  pg_database_size(current_database())::float8 AS db_size,
  CASE WHEN pg_is_in_recovery() THEN NULL ELSE pg_wal_lsn_diff(pg_current_wal_lsn(), '0/0')::float8 END AS wal_lsn,
  CASE WHEN pg_is_in_recovery() THEN COALESCE(EXTRACT(EPOCH FROM now() - pg_last_xact_replay_timestamp()), 0)::float8 END AS replication_lag,
  d.*
FROM (
  SELECT
    count(*)::float8 AS connections,
    (count(*) FILTER (WHERE state = 'active' AND pid <> pg_backend_pid()))::float8 AS active_connections,
    (count(*) FILTER (WHERE state LIKE 'idle in transaction%'))::float8 AS idle_in_tx,
    COALESCE(EXTRACT(EPOCH FROM max(now() - xact_start) FILTER (WHERE state <> 'idle' AND pid <> pg_backend_pid())), 0)::float8 AS longest_xact
  FROM pg_stat_activity WHERE backend_type = 'client backend'
) a, (
  SELECT
    sum(xact_commit)::float8 AS xact_commit, sum(xact_rollback)::float8 AS xact_rollback,
    sum(blks_read)::float8 AS blks_read, sum(blks_hit)::float8 AS blks_hit,
    sum(tup_returned)::float8 AS tup_returned, sum(tup_fetched)::float8 AS tup_fetched,
    sum(tup_inserted)::float8 AS tup_inserted, sum(tup_updated)::float8 AS tup_updated,
    sum(tup_deleted)::float8 AS tup_deleted, sum(temp_bytes)::float8 AS temp_bytes,
    sum(deadlocks)::float8 AS deadlocks
  FROM pg_stat_database
) d`

func (p *sqlPostgresProbe) Stats(ctx context.Context) (map[string]float64, error) {
	rows, err := p.db.QueryContext(ctx, postgresStatsQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	values := make([]sql.NullFloat64, len(cols))
	dest := make([]any, len(cols))
	for i := range values {
		dest[i] = &values[i]
	}
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(cols))
	for i, col := range cols {
		if values[i].Valid {
			out[col] = values[i].Float64
		}
	}
	return out, rows.Err()
}

func (p *sqlPostgresProbe) Info(ctx context.Context) (PostgresInfo, error) {
	var info PostgresInfo
	var extensions string
	err := p.db.QueryRowContext(ctx, `
SELECT current_setting('server_version'), version(), current_setting('max_connections')::int8,
  pg_size_bytes(current_setting('shared_buffers')), pg_is_in_recovery(), current_setting('server_encoding'),
  current_setting('log_min_duration_statement'),
  COALESCE((SELECT string_agg(extname || ' ' || extversion, ',' ORDER BY extname) FROM pg_extension), '')`).Scan(
		&info.Version, &info.VersionFull, &info.MaxConnections, &info.SharedBuffers, &info.InRecovery,
		&info.Encoding, &info.LogMinDuration, &extensions)
	if extensions != "" {
		info.Extensions = strings.Split(extensions, ",")
	}
	return info, err
}

// PostgresInfo 为 PostgreSQL 的基本信息，随每次采集刷新
type PostgresInfo struct {
	Addr           string   `json:"addr"`
	Database       string   `json:"database"`
	Up             bool     `json:"up"`
	Error          string   `json:"error,omitempty"`
	Version        string   `json:"version"`
	VersionFull    string   `json:"versionFull"`
	MaxConnections int64    `json:"maxConnections"`
	SharedBuffers  int64    `json:"sharedBuffers"`
	InRecovery     bool     `json:"inRecovery"` // 为真表示备库
	Encoding       string   `json:"encoding"`
	LogMinDuration string   `json:"logMinDuration"` // 慢查询日志阈值，-1 表示未开启
	Extensions     []string `json:"extensions"`     // 当前库已安装的扩展，如 "vector 0.8.0"
}

// postgresCounters 为单调递增的计数器，两次采样的差值除以间隔得到速率
var postgresCounters = []string{
	"xact_commit", "xact_rollback", "blks_read", "blks_hit", "tup_returned", "tup_fetched",
	"tup_inserted", "tup_updated", "tup_deleted", "temp_bytes", "deadlocks", "wal_lsn",
}

type postgresCollector struct {
	probe PostgresProbe

	mu       sync.Mutex
	prev     map[string]float64
	prevTime time.Time
	info     PostgresInfo
}

func newPostgresCollector(probe PostgresProbe) *postgresCollector {
	return &postgresCollector{probe: probe, info: PostgresInfo{Addr: probe.Addr(), Database: probe.Database()}}
}

func (c *postgresCollector) latest() PostgresInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// collect 在 PostgreSQL 不可达或统计查询失败时只记录 up=0，恢复后从新的计数器基线重新计算速率
func (c *postgresCollector) collect(ctx context.Context, now time.Time) (*Point, error) {
	addr := c.probe.Addr()
	p := newPoint(tablePostgres, addr)
	start := time.Now()
	err := c.probe.Ping(ctx)
	latency := float64(time.Since(start)) / float64(time.Millisecond)
	var info PostgresInfo
	var stats map[string]float64
	if err == nil {
		info, err = c.probe.Info(ctx)
	}
	if err == nil {
		stats, err = c.probe.Stats(ctx)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.prev, c.prevTime = nil, time.Time{}
		c.info = PostgresInfo{Addr: addr, Database: c.probe.Database(), Error: err.Error()}
		return p.set("up", 0), err
	}
	info.Addr, info.Database, info.Up = addr, c.probe.Database(), true
	c.info = info
	p.set("up", 100).set("latency_ms", latency)
	fillPostgresPoint(p, stats)

	cur := make(map[string]float64, len(postgresCounters))
	for _, k := range postgresCounters {
		if v, ok := stats[k]; ok {
			cur[k] = v
		}
	}
	if c.prev != nil {
		fillPostgresRates(p, c.prev, cur, now.Sub(c.prevTime).Seconds())
	}
	c.prev, c.prevTime = cur, now
	return p, nil
}

func fillPostgresPoint(p *Point, stats map[string]float64) {
	for _, field := range []string{
		"uptime", "connections", "active_connections", "idle_in_tx", "longest_xact", "lock_waits", "db_size", "replication_lag",
	} {
		if v, ok := stats[field]; ok {
			p.set(field, v)
		}
	}
	if conns, ok := stats["connections"]; ok {
		if limit, ok := stats["max_connections"]; ok && limit > 0 {
			p.set("conn_used_pct", clampPercent(conns/limit*100))
		}
	}
}

// fillPostgresRates 计数器变小说明执行过 pg_stat_reset 或数据库重启，该字段本轮不出值
func fillPostgresRates(p *Point, prev, cur map[string]float64, seconds float64) {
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
		"rollback_per_sec":      "xact_rollback",
		"rows_returned_per_sec": "tup_returned",
		"rows_fetched_per_sec":  "tup_fetched",
		"rows_inserted_per_sec": "tup_inserted",
		"rows_updated_per_sec":  "tup_updated",
		"rows_deleted_per_sec":  "tup_deleted",
		"temp_bytes_per_sec":    "temp_bytes",
		"deadlocks_per_sec":     "deadlocks",
		"wal_bps":               "wal_lsn",
	} {
		if d, ok := delta(key); ok {
			p.set(field, d/seconds)
		}
	}
	commits, ok1 := delta("xact_commit")
	rollbacks, ok2 := delta("xact_rollback")
	if ok1 && ok2 {
		p.set("tps", (commits+rollbacks)/seconds)
	}
	hits, ok1 := delta("blks_hit")
	reads, ok2 := delta("blks_read")
	if ok1 && ok2 && hits+reads > 0 {
		p.set("cache_hit_rate", clampPercent(hits/(hits+reads)*100))
	}
}
