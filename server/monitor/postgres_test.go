package monitor

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/wike2019/server/model"
)

type fakePostgres struct {
	stats   map[string]float64
	info    PostgresInfo
	pingErr error
}

func (f *fakePostgres) Addr() string               { return "10.0.0.3:5432" }
func (f *fakePostgres) Database() string           { return "zai_base" }
func (f *fakePostgres) Ping(context.Context) error { return f.pingErr }
func (f *fakePostgres) Stats(context.Context) (map[string]float64, error) {
	return f.stats, nil
}
func (f *fakePostgres) Info(context.Context) (PostgresInfo, error) { return f.info, nil }

func postgresStats(commits, hits, reads, inserted, wal float64) map[string]float64 {
	return map[string]float64{
		"uptime": 3600, "connections": 25, "active_connections": 3, "idle_in_tx": 1, "longest_xact": 12,
		"lock_waits": 0, "max_connections": 100, "db_size": 8192,
		"xact_commit": commits, "xact_rollback": 0, "blks_hit": hits, "blks_read": reads,
		"tup_returned": 0, "tup_fetched": 0, "tup_inserted": inserted, "tup_updated": 0, "tup_deleted": 0,
		"temp_bytes": 0, "deadlocks": 0, "wal_lsn": wal,
	}
}

func TestPostgresCollectorRatesAndInfo(t *testing.T) {
	probe := &fakePostgres{
		stats: postgresStats(1000, 9000, 1000, 0, 1<<20),
		info:  PostgresInfo{Version: "16.4", MaxConnections: 100, Extensions: []string{"vector 0.8.0"}},
	}
	c := newPostgresCollector(probe)
	now := time.Unix(1_800_000_000, 0)
	p, err := c.collect(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]float64{
		"up": 100, "connections": 25, "conn_used_pct": 25, "idle_in_tx": 1, "longest_xact": 12, "db_size": 8192, "uptime": 3600,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	if p.tag("addr") != "10.0.0.3:5432" {
		t.Fatalf("addr tag = %q", p.tag("addr"))
	}
	if _, ok := p.get("tps"); ok {
		t.Fatal("rates need two samples")
	}
	if _, ok := p.get("replication_lag"); ok {
		t.Fatal("primary should not report replication lag")
	}

	probe.stats = postgresStats(1150, 18900, 1100, 300, 1<<20+15*4096)
	p, _ = c.collect(context.Background(), now.Add(15*time.Second))
	for field, want := range map[string]float64{
		"tps": 10, "rows_inserted_per_sec": 20, "cache_hit_rate": 99, "wal_bps": 4096,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	info := c.latest()
	if !info.Up || info.Version != "16.4" || info.Database != "zai_base" || info.Addr != "10.0.0.3:5432" || len(info.Extensions) != 1 {
		t.Fatalf("info = %+v", info)
	}

	// pg_stat_reset 后计数器归零，不能算出负速率
	probe.stats = postgresStats(1, 1, 1, 0, 1<<21)
	p, _ = c.collect(context.Background(), now.Add(30*time.Second))
	if _, ok := p.get("tps"); ok {
		t.Fatal("counter reset should not produce a rate")
	}
}

func TestPostgresCollectorDown(t *testing.T) {
	c := newPostgresCollector(&fakePostgres{stats: postgresStats(0, 0, 0, 0, 0), pingErr: errors.New("connection refused")})
	p, err := c.collect(context.Background(), time.Now())
	if err == nil || pointValue(t, p, "up") != 0 {
		t.Fatalf("down point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("latency_ms"); ok {
		t.Fatal("latency should be empty when postgres is down")
	}
	if info := c.latest(); info.Up || info.Error == "" || info.Addr == "" || info.Database != "zai_base" {
		t.Fatalf("info = %+v", info)
	}
}

func TestMonitorCollectsPostgres(t *testing.T) {
	m := NewMonitor(Options{Enabled: true, DB: newTestDB(t), Host: "test-host"})
	m.SetPostgres(&fakePostgres{stats: postgresStats(0, 0, 0, 0, 0)})
	m.Collect()
	o := m.Overview()
	if o.Postgres == nil || !o.Postgres.Up {
		t.Fatalf("postgres info = %+v", o.Postgres)
	}
	if v := o.Metrics["postgres.connections"]; len(v) != 1 || *v[0].Value != 25 {
		t.Fatalf("postgres.connections = %+v", v)
	}
}

func TestPostgresDSN(t *testing.T) {
	cfg := viper.New()
	if PostgresDSN(cfg) != "" {
		t.Fatal("dsn should be empty without host")
	}
	cfg.Set("monitor.postgres.host", "192.168.3.2")
	cfg.Set("monitor.postgres.user", "postgres")
	cfg.Set("monitor.postgres.password", "p@ss/w:rd")
	cfg.Set("monitor.postgres.database", "zai_base")
	cfg.Set("monitor.postgres.sslmode", "disable")
	u, err := url.Parse(PostgresDSN(cfg))
	if err != nil {
		t.Fatal(err)
	}
	pass, _ := u.User.Password()
	if u.Host != "192.168.3.2:5432" || u.Path != "/zai_base" || pass != "p@ss/w:rd" || u.Query().Get("sslmode") != "disable" {
		t.Fatalf("dsn = %s", u)
	}
	probe, db, err := OpenPostgresProbe(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if probe.Addr() != "192.168.3.2:5432" || probe.Database() != "zai_base" {
		t.Fatalf("probe = %s/%s", probe.Addr(), probe.Database())
	}
}

// 已部署过的库只标记了第一批默认规则，升级后应补上 PostgreSQL 规则且只补一次
func TestMigrateSeedsPostgresRulesOnExistingInstall(t *testing.T) {
	db := newTestDB(t)
	db.Where("1 = 1").Delete(&model.AlertRule{})
	db.Where(&model.Setting{Key: model.SettingMonitorPostgresRulesSeeded}).Delete(&model.Setting{})
	for range 2 {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var rules []model.AlertRule
	db.Find(&rules)
	if len(rules) != len(postgresRules()) {
		t.Fatalf("rules = %+v", rules)
	}
	for _, r := range rules {
		if LookupMetric(r.Metric) == nil || !strings.HasPrefix(r.Metric, "postgres.") {
			t.Fatalf("unexpected rule %+v", r)
		}
	}
}

func TestPostgresProbeIntegration(t *testing.T) {
	dsn := os.Getenv("WIKE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WIKE_POSTGRES_DSN not set")
	}
	probe, db, err := OpenPostgresProbe(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := newPostgresCollector(probe)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	now := time.Now()
	if _, err := c.collect(ctx, now); err != nil {
		t.Fatal(err)
	}
	p, err := c.collect(ctx, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"up", "latency_ms", "uptime", "connections", "conn_used_pct", "db_size", "tps"} {
		if _, ok := p.get(field); !ok {
			t.Errorf("%s missing", field)
		}
	}
	t.Logf("info = %+v", c.latest())
}
