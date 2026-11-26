package monitor

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisProbe 为 Redis 监控用到的命令，便于测试替换
type RedisProbe interface {
	Addr() string
	Ping(ctx context.Context) error
	Info(ctx context.Context) (string, error)
}

type goRedisProbe struct {
	rdb *redis.Client
}

func NewRedisProbe(rdb *redis.Client) RedisProbe {
	return goRedisProbe{rdb: rdb}
}

func (p goRedisProbe) Addr() string { return p.rdb.Options().Addr }

func (p goRedisProbe) Ping(ctx context.Context) error { return p.rdb.Ping(ctx).Err() }

func (p goRedisProbe) Info(ctx context.Context) (string, error) { return p.rdb.Info(ctx).Result() }

// RedisKeyspace 为 INFO keyspace 中一个库的 key 统计
type RedisKeyspace struct {
	DB      string `json:"db"`
	Keys    int64  `json:"keys"`
	Expires int64  `json:"expires"`
}

// RedisInfo 为 Redis 的基本信息，随每次采集刷新
type RedisInfo struct {
	Addr            string          `json:"addr"`
	Up              bool            `json:"up"`
	Error           string          `json:"error,omitempty"`
	Version         string          `json:"version"`
	Mode            string          `json:"mode"`
	Role            string          `json:"role"`
	OS              string          `json:"os"`
	ConnectedSlaves int64           `json:"connectedSlaves"`
	Maxmemory       int64           `json:"maxmemory"`
	MaxmemoryPolicy string          `json:"maxmemoryPolicy"`
	Keyspace        []RedisKeyspace `json:"keyspace"`
}

// redisCounters 为 INFO 中单调递增的计数器，两次采样的差值除以间隔得到速率
var redisCounters = []string{
	"total_commands_processed", "keyspace_hits", "keyspace_misses", "expired_keys", "evicted_keys",
	"total_net_input_bytes", "total_net_output_bytes", "total_connections_received", "rejected_connections",
	"used_cpu_sys", "used_cpu_user",
}

type redisCollector struct {
	probe RedisProbe

	mu       sync.Mutex
	prev     map[string]float64
	prevTime time.Time
	info     RedisInfo
}

func newRedisCollector(probe RedisProbe) *redisCollector {
	return &redisCollector{probe: probe, info: RedisInfo{Addr: probe.Addr()}}
}

func (r *redisCollector) latest() RedisInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	info := r.info
	info.Keyspace = append([]RedisKeyspace(nil), r.info.Keyspace...)
	return info
}

// collect 在 Redis 不可达时只记录 up=0，其余字段留空，恢复后从新的计数器基线重新计算速率
func (r *redisCollector) collect(ctx context.Context, now time.Time) (*Point, error) {
	addr := r.probe.Addr()
	p := newPoint(tableRedis, addr)
	start := time.Now()
	err := r.probe.Ping(ctx)
	latency := float64(time.Since(start)) / float64(time.Millisecond)
	var raw string
	if err == nil {
		raw, err = r.probe.Info(ctx)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.prev, r.prevTime = nil, time.Time{}
		r.info = RedisInfo{Addr: addr, Error: err.Error()}
		return p.set("up", 0), err
	}
	p.set("up", 100).set("latency_ms", latency)
	fields, keyspace := parseRedisInfo(raw)
	r.info = redisInfoFrom(addr, fields, keyspace)
	fillRedisPoint(p, fields, keyspace)

	cur := make(map[string]float64, len(redisCounters))
	for _, k := range redisCounters {
		if v, ok := fields[k]; ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				cur[k] = f
			}
		}
	}
	if r.prev != nil {
		fillRedisRates(p, r.prev, cur, now.Sub(r.prevTime).Seconds())
	}
	r.prev, r.prevTime = cur, now
	return p, nil
}

// parseRedisInfo 解析 INFO 输出，keyspace 分节单独解析为每个库的统计
func parseRedisInfo(raw string) (map[string]string, []RedisKeyspace) {
	fields := make(map[string]string)
	var keyspace []RedisKeyspace
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if db, isDB := strings.CutPrefix(k, "db"); isDB && strings.Contains(v, "keys=") {
			if _, err := strconv.Atoi(db); err == nil {
				keyspace = append(keyspace, parseKeyspace(k, v))
				continue
			}
		}
		fields[k] = v
	}
	sort.Slice(keyspace, func(i, j int) bool { return seriesLess(keyspace[i].DB[2:], keyspace[j].DB[2:]) })
	return fields, keyspace
}

func parseKeyspace(db, v string) RedisKeyspace {
	ks := RedisKeyspace{DB: db}
	for _, part := range strings.Split(v, ",") {
		name, value, _ := strings.Cut(part, "=")
		n, _ := strconv.ParseInt(value, 10, 64)
		switch name {
		case "keys":
			ks.Keys = n
		case "expires":
			ks.Expires = n
		}
	}
	return ks
}

func redisInfoFrom(addr string, f map[string]string, keyspace []RedisKeyspace) RedisInfo {
	info := RedisInfo{
		Addr:            addr,
		Up:              true,
		Version:         f["redis_version"],
		Mode:            f["redis_mode"],
		Role:            f["role"],
		OS:              f["os"],
		MaxmemoryPolicy: f["maxmemory_policy"],
		Keyspace:        keyspace,
	}
	info.ConnectedSlaves, _ = strconv.ParseInt(f["connected_slaves"], 10, 64)
	info.Maxmemory, _ = strconv.ParseInt(f["maxmemory"], 10, 64)
	return info
}

func fillRedisPoint(p *Point, f map[string]string, keyspace []RedisKeyspace) {
	num := func(k string) (float64, bool) {
		v, err := strconv.ParseFloat(f[k], 64)
		return v, err == nil && !math.IsNaN(v)
	}
	for field, key := range map[string]string{
		"used_memory":      "used_memory",
		"used_memory_rss":  "used_memory_rss",
		"used_memory_peak": "used_memory_peak",
		"mem_frag_ratio":   "mem_fragmentation_ratio",
		"clients":          "connected_clients",
		"blocked_clients":  "blocked_clients",
		"uptime":           "uptime_in_seconds",
	} {
		if v, ok := num(key); ok {
			p.set(field, v)
		}
	}
	if used, ok := num("used_memory"); ok {
		if limit, ok := num("maxmemory"); ok && limit > 0 {
			p.set("mem_used_pct", clampPercent(used/limit*100))
		}
	}
	if keyspace != nil || f["redis_version"] != "" {
		var keys, expires float64
		for _, ks := range keyspace {
			keys += float64(ks.Keys)
			expires += float64(ks.Expires)
		}
		p.set("keys", keys).set("expires", expires)
	}
}

// fillRedisRates 计数器变小说明 Redis 重启过，该字段本轮不出值
func fillRedisRates(p *Point, prev, cur map[string]float64, seconds float64) {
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
		"ops_per_sec":         "total_commands_processed",
		"expired_per_sec":     "expired_keys",
		"evicted_per_sec":     "evicted_keys",
		"net_in_bps":          "total_net_input_bytes",
		"net_out_bps":         "total_net_output_bytes",
		"connections_per_sec": "total_connections_received",
		"rejected_per_sec":    "rejected_connections",
	} {
		if d, ok := delta(key); ok {
			p.set(field, d/seconds)
		}
	}
	hits, ok1 := delta("keyspace_hits")
	misses, ok2 := delta("keyspace_misses")
	if ok1 && ok2 && hits+misses > 0 {
		p.set("hit_rate", hits/(hits+misses)*100)
	}
	sys, ok1 := delta("used_cpu_sys")
	user, ok2 := delta("used_cpu_user")
	if ok1 && ok2 {
		p.set("cpu", (sys+user)/seconds*100)
	}
}
