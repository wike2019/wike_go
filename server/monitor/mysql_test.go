package monitor

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

type fakeMysql struct {
	status  map[string]string
	vars    map[string]string
	size    float64
	pingErr error
	sizeErr error
}

func (f *fakeMysql) Addr() string               { return "10.0.0.2:3306" }
func (f *fakeMysql) Database() string           { return "biz" }
func (f *fakeMysql) Ping(context.Context) error { return f.pingErr }
func (f *fakeMysql) DataSize(context.Context) (float64, error) {
	return f.size, f.sizeErr
}
func (f *fakeMysql) Status(context.Context) (map[string]string, error) {
	return f.status, nil
}
func (f *fakeMysql) Variables(context.Context) (map[string]string, error) {
	return f.vars, nil
}

func mysqlStatus(questions, commits, reads, readRequests, bytesIn float64) map[string]string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return map[string]string{
		"Uptime": "7200", "Threads_connected": "30", "Threads_running": "4", "Max_used_connections": "45",
		"Innodb_row_lock_current_waits":  "1",
		"Innodb_buffer_pool_pages_total": "1000", "Innodb_buffer_pool_pages_free": "250", "Innodb_buffer_pool_pages_dirty": "50",
		"Questions": f(questions), "Com_commit": f(commits), "Com_rollback": "0",
		"Com_select": f(questions), "Com_insert": "0", "Com_update": "0", "Com_delete": "0",
		"Slow_queries": "0", "Bytes_received": f(bytesIn), "Bytes_sent": "0", "Connections": "10", "Aborted_connects": "0",
		"Innodb_row_lock_waits": "0", "Created_tmp_disk_tables": "0",
		"Innodb_buffer_pool_reads": f(reads), "Innodb_buffer_pool_read_requests": f(readRequests),
	}
}

func mysqlVars() map[string]string {
	return map[string]string{
		"version": "8.0.42", "version_comment": "MySQL Community Server - GPL", "max_connections": "120",
		"innodb_buffer_pool_size": "134217728", "read_only": "OFF", "character_set_server": "utf8mb4",
		"slow_query_log": "ON", "long_query_time": "2.000000",
	}
}

func TestMysqlCollectorRatesAndInfo(t *testing.T) {
	probe := &fakeMysql{status: mysqlStatus(1000, 100, 10, 1000, 5000), vars: mysqlVars(), size: 4096}
	c := newMysqlCollector(probe)
	now := time.Unix(1_800_000_000, 0)
	p, err := c.collect(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]float64{
		"up": 100, "threads_connected": 30, "conn_used_pct": 25, "buffer_pool_used_pct": 75,
		"buffer_pool_dirty_pct": 5, "data_size": 4096, "uptime": 7200,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	if p.tag("addr") != "10.0.0.2:3306" {
		t.Fatalf("addr tag = %q", p.tag("addr"))
	}
	if _, ok := p.get("qps"); ok {
		t.Fatal("rates need two samples")
	}

	probe.status = mysqlStatus(2500, 250, 20, 2000, 20000)
	p, _ = c.collect(context.Background(), now.Add(15*time.Second))
	for field, want := range map[string]float64{
		"qps": 100, "select_per_sec": 100, "tps": 10, "net_in_bps": 1000, "buffer_pool_hit_rate": 99,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	info := c.latest()
	if !info.Up || info.Version != "8.0.42" || info.Database != "biz" || info.MaxConnections != 120 ||
		info.BufferPoolSize != 134217728 || info.ReadOnly || !info.SlowQueryLog || info.LongQueryTime != 2 {
		t.Fatalf("info = %+v", info)
	}

	// MySQL 重启后计数器归零，不能算出负速率
	probe.status = mysqlStatus(10, 1, 1, 10, 10)
	p, _ = c.collect(context.Background(), now.Add(30*time.Second))
	if _, ok := p.get("qps"); ok {
		t.Fatal("counter reset should not produce a rate")
	}
}

func TestMysqlCollectorDown(t *testing.T) {
	probe := &fakeMysql{status: mysqlStatus(1, 0, 0, 0, 0), vars: mysqlVars(), pingErr: errors.New("connection refused")}
	c := newMysqlCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err == nil || pointValue(t, p, "up") != 0 {
		t.Fatalf("down point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("latency_ms"); ok {
		t.Fatal("latency should be empty when mysql is down")
	}
	if info := c.latest(); info.Up || info.Error == "" || info.Addr == "" || info.Database != "biz" {
		t.Fatalf("info = %+v", info)
	}
}

func TestMysqlCollectorDataSizeFailureKeepsUp(t *testing.T) {
	probe := &fakeMysql{status: mysqlStatus(1, 0, 0, 0, 0), vars: mysqlVars(), sizeErr: errors.New("denied")}
	c := newMysqlCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err == nil || pointValue(t, p, "up") != 100 || !c.latest().Up {
		t.Fatalf("point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("data_size"); ok {
		t.Fatal("data_size should be empty when the query fails")
	}
}

func TestMonitorCollectsMysql(t *testing.T) {
	m := NewMonitor(Options{Enabled: true, DB: newTestDB(t), Host: "test-host"})
	m.SetMysql(&fakeMysql{status: mysqlStatus(1, 0, 0, 0, 0), vars: mysqlVars()})
	m.Collect()
	o := m.Overview()
	if o.Mysql == nil || !o.Mysql.Up {
		t.Fatalf("mysql info = %+v", o.Mysql)
	}
	if v := o.Metrics["mysql.up"]; len(v) != 1 || *v[0].Value != 100 {
		t.Fatalf("mysql.up = %+v", v)
	}
	if v := o.Metrics["mysql.threads_connected"]; len(v) != 1 || *v[0].Value != 30 {
		t.Fatalf("mysql.threads_connected = %+v", v)
	}
}
