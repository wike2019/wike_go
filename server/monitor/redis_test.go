package monitor

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type fakeRedis struct {
	info    string
	pingErr error
}

func (f *fakeRedis) Addr() string                         { return "10.0.0.1:6379" }
func (f *fakeRedis) Ping(context.Context) error           { return f.pingErr }
func (f *fakeRedis) Info(context.Context) (string, error) { return f.info, nil }
func redisInfoText(cmds, hits, misses, netIn, cpu float64) string {
	return fmt.Sprintf("# Server\r\nredis_version:7.2.4\r\nredis_mode:standalone\r\nos:Linux 6.1 x86_64\r\n"+
		"uptime_in_seconds:3600\r\n# Clients\r\nconnected_clients:12\r\nblocked_clients:1\r\n"+
		"# Memory\r\nused_memory:1048576\r\nused_memory_rss:2097152\r\nused_memory_peak:3145728\r\n"+
		"maxmemory:4194304\r\nmaxmemory_policy:allkeys-lru\r\nmem_fragmentation_ratio:2.00\r\n"+
		"# Stats\r\ntotal_connections_received:100\r\ntotal_commands_processed:%.0f\r\n"+
		"total_net_input_bytes:%.0f\r\ntotal_net_output_bytes:0\r\nrejected_connections:0\r\n"+
		"expired_keys:0\r\nevicted_keys:0\r\nkeyspace_hits:%.0f\r\nkeyspace_misses:%.0f\r\n"+
		"# Replication\r\nrole:master\r\nconnected_slaves:0\r\n"+
		"# CPU\r\nused_cpu_sys:%.2f\r\nused_cpu_user:0\r\n"+
		"# Keyspace\r\ndb10:keys=5,expires=1,avg_ttl=0\r\ndb0:keys=20,expires=3,avg_ttl=100\r\n",
		cmds, netIn, hits, misses, cpu)
}

func pointValue(t *testing.T, p *Point, field string) float64 {
	t.Helper()
	v, ok := p.get(field)
	if !ok {
		t.Fatalf("%s missing", field)
	}
	return v
}

func TestRedisCollectorRatesAndInfo(t *testing.T) {
	probe := &fakeRedis{info: redisInfoText(1000, 80, 20, 5000, 1)}
	r := newRedisCollector(probe)
	now := time.Unix(1_800_000_000, 0)
	p, err := r.collect(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if pointValue(t, p, "up") != 100 || pointValue(t, p, "mem_used_pct") != 25 || pointValue(t, p, "keys") != 25 ||
		pointValue(t, p, "expires") != 4 || pointValue(t, p, "mem_frag_ratio") != 2 || p.tag("addr") != "10.0.0.1:6379" {
		t.Fatalf("first point = %+v", p.Values)
	}
	if _, ok := p.get("ops_per_sec"); ok {
		t.Fatal("rates need two samples")
	}

	probe.info = redisInfoText(2500, 170, 30, 20000, 2.5)
	p, _ = r.collect(context.Background(), now.Add(15*time.Second))
	for field, want := range map[string]float64{"ops_per_sec": 100, "hit_rate": 90, "net_in_bps": 1000, "cpu": 10} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	info := r.latest()
	if !info.Up || info.Version != "7.2.4" || info.Role != "master" || info.Maxmemory != 4194304 ||
		info.MaxmemoryPolicy != "allkeys-lru" || len(info.Keyspace) != 2 || info.Keyspace[0].DB != "db0" {
		t.Fatalf("info = %+v", info)
	}

	// Redis 重启后计数器归零，不能算出负速率
	probe.info = redisInfoText(10, 1, 1, 10, 0.1)
	p, _ = r.collect(context.Background(), now.Add(30*time.Second))
	if _, ok := p.get("ops_per_sec"); ok {
		t.Fatal("counter reset should not produce a rate")
	}
}

func TestRedisCollectorDown(t *testing.T) {
	probe := &fakeRedis{info: redisInfoText(1, 0, 0, 0, 0), pingErr: errors.New("connection refused")}
	r := newRedisCollector(probe)
	p, err := r.collect(context.Background(), time.Now())
	if err == nil || pointValue(t, p, "up") != 0 {
		t.Fatalf("down point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("latency_ms"); ok {
		t.Fatal("latency should be empty when redis is down")
	}
	if info := r.latest(); info.Up || info.Error == "" || info.Addr == "" {
		t.Fatalf("info = %+v", info)
	}
}

func TestMonitorCollectsRedis(t *testing.T) {
	m := NewMonitor(Options{Enabled: true, DB: newTestDB(t), Host: "test-host"})
	m.SetRedis(&fakeRedis{info: redisInfoText(1, 0, 0, 0, 0)})
	m.Collect()
	o := m.Overview()
	if o.Redis == nil || !o.Redis.Up {
		t.Fatalf("redis info = %+v", o.Redis)
	}
	if v := o.Metrics["redis.up"]; len(v) != 1 || *v[0].Value != 100 {
		t.Fatalf("redis.up = %+v", v)
	}
	if v := o.Metrics["redis.clients"]; len(v) != 1 || *v[0].Value != 12 {
		t.Fatalf("redis.clients = %+v", v)
	}
}
