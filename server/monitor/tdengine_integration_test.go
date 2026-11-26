package monitor

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// 需要可用的 TDengine，如 WIKE_TDENGINE_DSN='root:taosdata@ws(192.168.3.2:6041)/' go test ./monitor/ -run TDStore
func TestTDStoreIntegration(t *testing.T) {
	dsn := os.Getenv("WIKE_TDENGINE_DSN")
	if dsn == "" {
		t.Skip("WIKE_TDENGINE_DSN not set")
	}
	database := fmt.Sprintf("wike_monitor_test_%d", time.Now().UnixNano())
	s, err := NewTDStore(dsn, database, 3)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t.Cleanup(func() {
		_, _ = s.db.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+database)
		_ = s.Close()
	})
	// 模拟旧版本留下的 app_stats：字段顺序不同，且残留已不再采集的字段
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(
		"CREATE DATABASE IF NOT EXISTS %s KEEP 3d DURATION 1d PRECISION 'ms'", database)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "CREATE STABLE "+s.stable(tableApp)+
		" (`ts` TIMESTAMP, `legacy_field` DOUBLE, `online_users` DOUBLE) TAGS (`host` VARCHAR(64))"); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(ctx); err != nil {
		t.Fatalf("second init should be idempotent: %v", err)
	}

	base := time.Now().Add(-10 * time.Minute).Truncate(time.Minute)
	snaps := []Snapshot{
		{Time: base, Points: []*Point{
			newPoint(tableCPU).set("usage", 10).set("load1", 1),
			newPoint(tableDisk, "/").set("used_pct", 40),
			newPoint(tableDisk, "/it's").set("used_pct", 60),
			newPoint(tableHTTP, allRoutes).set("p99", 12),
			newPoint(tableHTTP, "/api/v1/users").set("p99", 99),
			newPoint(tableApp).set("online_users", 7).set("db_size", 4096),
			newPoint(tableRedis, "10.0.0.1:6379").set("up", 100).set("ops_per_sec", 42),
		}},
		{Time: base.Add(30 * time.Second), Points: []*Point{
			newPoint(tableCPU).set("usage", 30),
			newPoint(tableHTTP, allRoutes).set("p99", 20),
		}},
	}
	if err := s.Write(ctx, "it-host", snaps); err != nil {
		t.Fatal(err)
	}

	query := func(key string) []Series {
		t.Helper()
		q := Query{Metric: LookupMetric(key), Host: "it-host", From: base, To: base.Add(3 * time.Minute), Step: time.Minute}
		series, err := s.Query(ctx, q)
		if err != nil {
			t.Fatalf("query %s: %v", key, err)
		}
		return series
	}

	cpu := query("cpu.usage")
	if len(cpu) != 1 || cpu[0].Name != "" || len(cpu[0].Data) != 3 {
		t.Fatalf("cpu = %+v", cpu)
	}
	if v := cpu[0].Data[0].V; cpu[0].Data[0].T != base.UnixMilli() || v == nil || *v != 20 {
		t.Fatalf("cpu avg window = %+v", cpu[0].Data[0])
	}
	if cpu[0].Data[1].V != nil {
		t.Fatalf("empty window should be null: %+v", cpu[0].Data[1])
	}

	disk := query("disk.used_pct")
	if len(disk) != 2 || disk[0].Name != "/" || disk[1].Name != "/it's" || *disk[1].Data[0].V != 60 {
		t.Fatalf("disk = %+v", disk)
	}

	p99 := query("http.p99")
	if len(p99) != 1 || *p99[0].Data[0].V != 20 {
		t.Fatalf("http p99 should use MAX over _all only: %+v", p99)
	}

	for key, want := range map[string]float64{"app.online_users": 7, "db.size": 4096, "redis.ops_per_sec": 42, "redis.up": 100} {
		if s := query(key); len(s) != 1 || s[0].Data[0].V == nil || *s[0].Data[0].V != want {
			t.Errorf("%s = %+v, want %v", key, s, want)
		}
	}
}
