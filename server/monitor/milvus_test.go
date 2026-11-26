package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/wike2019/server/model"
)

type fakeMilvus struct {
	collections map[string][]string
	rows        map[string]int64
	metrics     string
	downErr     error
	metricsErr  error
	statsErr    error
}

func (f *fakeMilvus) Addr() string        { return "10.0.0.4:19530" }
func (f *fakeMilvus) MetricsAddr() string { return "10.0.0.4:9091" }
func (f *fakeMilvus) Database() string    { return "default" }
func (f *fakeMilvus) Databases(context.Context) ([]string, error) {
	return []string{"default", "rag"}, nil
}
func (f *fakeMilvus) Collections(_ context.Context, db string) ([]string, error) {
	if f.downErr != nil {
		return nil, f.downErr
	}
	return f.collections[db], nil
}
func (f *fakeMilvus) Collection(_ context.Context, db, name string) (MilvusCollection, error) {
	if f.statsErr != nil {
		return MilvusCollection{}, f.statsErr
	}
	state := "LoadStateLoaded"
	if name == "archive" {
		state = "LoadStateNotLoad"
	}
	return MilvusCollection{Database: db, Name: name, Rows: f.rows[name], LoadState: state}, nil
}
func (f *fakeMilvus) Metrics(context.Context) (io.ReadCloser, error) {
	if f.metricsErr != nil {
		return nil, f.metricsErr
	}
	return io.NopCloser(strings.NewReader(f.metrics)), nil
}

// milvusMetricsText 仿照 Milvus /metrics 的输出，包含不参与统计的状态和函数，用于确认过滤条件
func milvusMetricsText(search, fails, latSum, cpu, inserted float64) string {
	return fmt.Sprintf(`# HELP milvus_proxy_req_count count of operation executed
# TYPE milvus_proxy_req_count counter
milvus_proxy_req_count{collection_name="docs",db_name="default",function_name="Search",node_id="1",status="total"} %[1]g
milvus_proxy_req_count{collection_name="docs",db_name="default",function_name="Search",node_id="1",status="success"} %[1]g
milvus_proxy_req_count{collection_name="docs",db_name="default",function_name="Search",node_id="1",status="fail",cause="user"} %[2]g
milvus_proxy_req_count{collection_name="",db_name="",function_name="ShowCollections",node_id="1",status="total"} 999
milvus_proxy_req_count{collection_name="docs",db_name="default",function_name="Insert",node_id="1",status="total"} 30
milvus_proxy_insert_vectors_count{collection_name="docs",db_name="default",node_id="1"} %[5]g
milvus_proxy_search_vectors_count{collection_name="docs",db_name="default",node_id="1"} %[1]g
milvus_proxy_sq_latency_bucket{collection_name="docs",db_name="default",node_id="1",query_type="search",le="+Inf"} %[1]g
milvus_proxy_sq_latency_sum{collection_name="docs",db_name="default",node_id="1",query_type="search"} %[3]g
milvus_proxy_sq_latency_count{collection_name="docs",db_name="default",node_id="1",query_type="search"} %[1]g
milvus_proxy_receive_bytes_count{collection_name="docs",db_name="default",msg_type="insert",node_id="1"} 4096
milvus_build_info{built="Mon Jan 1 00:00:00 UTC 2026",git_commit="abc123",version="v2.5.4"} 1
process_cpu_seconds_total %[4]g
process_resident_memory_bytes 1.073741824e+09
process_start_time_seconds 1.7999964e+09
go_goroutines 300
`, search, fails, latSum, cpu, inserted)
}

func newFakeMilvus() *fakeMilvus {
	return &fakeMilvus{
		collections: map[string][]string{"default": {"docs", "archive"}, "rag": {"chunks"}},
		rows:        map[string]int64{"docs": 1000, "archive": 50, "chunks": 7},
		metrics:     milvusMetricsText(100, 2, 1000, 12.5, 1000),
	}
}

func TestMilvusCollectorRatesAndInfo(t *testing.T) {
	probe := newFakeMilvus()
	c := newMilvusCollector(probe)
	now := time.Unix(1_800_000_000, 0)
	p, err := c.collect(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]float64{
		"up": 100, "databases": 2, "collections": 3, "loaded_collections": 2, "rows": 1057, "rss": 1 << 30, "uptime": 3600,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	if p.tag("addr") != "10.0.0.4:19530" {
		t.Fatalf("addr tag = %q", p.tag("addr"))
	}
	if _, ok := p.get("search_qps"); ok {
		t.Fatal("rates need two samples")
	}

	probe.metrics = milvusMetricsText(250, 17, 4000, 14, 1300)
	p, _ = c.collect(context.Background(), now.Add(15*time.Second))
	for field, want := range map[string]float64{
		"search_qps": 10, "fail_per_sec": 1, "search_latency_ms": 20, "cpu": 10, "insert_vectors_per_sec": 20,
		"search_vectors_per_sec": 10, "write_qps": 0, "net_in_bps": 0,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	if _, ok := p.get("query_latency_ms"); ok {
		t.Fatal("query latency should be empty without query requests")
	}
	info := c.latest()
	if !info.Up || info.Version != "v2.5.4" || len(info.Collections) != 3 || info.MetricsError != "" {
		t.Fatalf("info = %+v", info)
	}
	if first := info.Collections[0]; first.Database != "default" || first.Name != "archive" || first.LoadState != "LoadStateNotLoad" {
		t.Fatalf("collections should be sorted by db then name: %+v", info.Collections)
	}

	// Milvus 重启后计数器归零，不能算出负速率
	probe.metrics = milvusMetricsText(1, 0, 5, 0.1, 0)
	p, _ = c.collect(context.Background(), now.Add(30*time.Second))
	if _, ok := p.get("search_qps"); ok {
		t.Fatal("counter reset should not produce a rate")
	}
}

func TestMilvusCollectorDown(t *testing.T) {
	probe := newFakeMilvus()
	probe.downErr = errors.New("connection refused")
	c := newMilvusCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err == nil || pointValue(t, p, "up") != 0 {
		t.Fatalf("down point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("latency_ms"); ok {
		t.Fatal("latency should be empty when milvus is down")
	}
	if info := c.latest(); info.Up || info.Error == "" || info.Addr == "" || info.MetricsAddr == "" {
		t.Fatalf("info = %+v", info)
	}
}

// 指标端口不通时 Milvus 仍算可用，只缺少吞吐、延迟和资源指标
func TestMilvusCollectorWithoutMetrics(t *testing.T) {
	probe := newFakeMilvus()
	probe.metricsErr = errors.New("dial tcp 10.0.0.4:9091: connection refused")
	c := newMilvusCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err != nil || pointValue(t, p, "up") != 100 || pointValue(t, p, "collections") != 3 {
		t.Fatalf("point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("rss"); ok {
		t.Fatal("rss should be empty without metrics")
	}
	if info := c.latest(); !info.Up || !strings.Contains(info.MetricsError, "9091") {
		t.Fatalf("info = %+v", info)
	}
}

// 集合详情查询失败时不输出行数，避免趋势图出现假的下跌
func TestMilvusCollectorCollectionErrors(t *testing.T) {
	probe := newFakeMilvus()
	probe.statsErr = errors.New("collection not found")
	c := newMilvusCollector(probe)
	p, _ := c.collect(context.Background(), time.Now())
	if _, ok := p.get("rows"); ok {
		t.Fatal("rows should be empty when some collections failed")
	}
	if pointValue(t, p, "collections") != 3 {
		t.Fatal("collection count comes from the list and should still be reported")
	}
	if info := c.latest(); info.Collections[0].Error == "" {
		t.Fatalf("collection error missing: %+v", info.Collections)
	}
}

func TestParsePromLine(t *testing.T) {
	name, labels, v, ok := parsePromLine(`milvus_proxy_req_count{function_name="Search",path="a\"b\\c,d}",status="total"} 3.5e+02 1700000000000`)
	if !ok || name != "milvus_proxy_req_count" || v != 350 || labels["path"] != `a"b\c,d}` || labels["status"] != "total" {
		t.Fatalf("name=%q labels=%v v=%v ok=%v", name, labels, v, ok)
	}
	if name, labels, v, ok = parsePromLine("process_cpu_seconds_total 12.5"); !ok || name != "process_cpu_seconds_total" || labels != nil || v != 12.5 {
		t.Fatalf("name=%q labels=%v v=%v ok=%v", name, labels, v, ok)
	}
	for _, bad := range []string{`x{a="1"`, `x{a=1} 2`, `x{a="1"}`, `x NaNx`, ` 1`} {
		if _, _, _, ok := parsePromLine(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestParseMilvusMetricsRejectsOtherExporters(t *testing.T) {
	if _, _, _, err := parseMilvusMetrics(strings.NewReader("go_goroutines 10\nnode_load1 0.5\n")); err == nil {
		t.Fatal("metrics without milvus series should be rejected")
	}
}

func TestMonitorCollectsMilvus(t *testing.T) {
	m := NewMonitor(Options{Enabled: true, DB: newTestDB(t), Host: "test-host"})
	m.SetMilvus(newFakeMilvus())
	m.Collect()
	o := m.Overview()
	if o.Milvus == nil || !o.Milvus.Up {
		t.Fatalf("milvus info = %+v", o.Milvus)
	}
	if v := o.Metrics["milvus.collections"]; len(v) != 1 || *v[0].Value != 3 {
		t.Fatalf("milvus.collections = %+v", v)
	}
}

// fakeMilvusServer 模拟 Milvus 的 REST v2 接口和 /metrics，校验认证头和请求体
func fakeMilvusServer(t *testing.T, token string) *httptest.Server {
	t.Helper()
	reply := func(w http.ResponseWriter, data any) {
		json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			if r.Method != http.MethodGet {
				t.Errorf("metrics method = %s", r.Method)
			}
			io.WriteString(w, milvusMetricsText(1, 0, 1, 1, 1))
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s %s content-type=%q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			// Milvus 认证失败时 HTTP 状态码仍为 200
			json.NewEncoder(w).Encode(map[string]any{"code": 1800, "message": "user hasn't authenticated"})
			return
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/v2/vectordb/databases/list":
			reply(w, []string{"default"})
		case "/v2/vectordb/collections/list":
			if body["dbName"] != "default" {
				t.Errorf("dbName = %q", body["dbName"])
			}
			reply(w, []string{"docs"})
		case "/v2/vectordb/collections/get_stats":
			reply(w, map[string]any{"rowCount": 42})
		case "/v2/vectordb/collections/get_load_state":
			if body["collectionName"] != "docs" {
				t.Errorf("collectionName = %q", body["collectionName"])
			}
			reply(w, map[string]any{"loadState": "LoadStateLoaded"})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestHTTPMilvusProbe(t *testing.T) {
	srv := fakeMilvusServer(t, "root:Milvus")
	defer srv.Close()
	cfg := viper.New()
	cfg.Set("milvus.address", srv.URL)
	cfg.Set("milvus.username", "root")
	cfg.Set("milvus.password", "Milvus")
	cfg.Set("monitor.milvus.metrics_address", strings.TrimPrefix(srv.URL, "http://"))
	probe, closer, err := OpenMilvusProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	c := newMilvusCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if pointValue(t, p, "rows") != 42 || pointValue(t, p, "loaded_collections") != 1 {
		t.Fatalf("point = %+v", p.Values)
	}
	if info := c.latest(); info.Version != "v2.5.4" || info.MetricsError != "" {
		t.Fatalf("info = %+v", info)
	}

	cfg.Set("milvus.password", "wrong")
	probe, closer, _ = OpenMilvusProbe(cfg)
	defer closer.Close()
	if _, err := newMilvusCollector(probe).collect(context.Background(), time.Now()); err == nil || !strings.Contains(err.Error(), "1800") {
		t.Fatalf("wrong password err = %v", err)
	}
}

func TestOpenMilvusProbeConfig(t *testing.T) {
	cfg := viper.New()
	if probe, closer, err := OpenMilvusProbe(cfg); probe != nil || closer != nil || err != nil {
		t.Fatal("probe should be nil without milvus.address")
	}
	cfg.Set("milvus.address", "192.168.3.2")
	probe, closer, err := OpenMilvusProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	if probe.Addr() != "192.168.3.2:19530" || probe.MetricsAddr() != "192.168.3.2:9091" || probe.Database() != "default" {
		t.Fatalf("probe = %s %s %s", probe.Addr(), probe.MetricsAddr(), probe.Database())
	}
	cfg.Set("milvus.address", "https://milvus.example.com:443")
	cfg.Set("milvus.database", "rag")
	cfg.Set("monitor.milvus.metrics_address", "10.0.0.9")
	probe, closer, _ = OpenMilvusProbe(cfg)
	defer closer.Close()
	if probe.Addr() != "milvus.example.com:443" || probe.MetricsAddr() != "10.0.0.9:9091" || probe.Database() != "rag" {
		t.Fatalf("probe = %s %s %s", probe.Addr(), probe.MetricsAddr(), probe.Database())
	}
	cfg.Set("milvus.address", "http://:19530")
	if _, _, err := OpenMilvusProbe(cfg); err == nil {
		t.Fatal("address without host should be rejected")
	}
}

// 已部署过的库只标记了前几批默认规则，升级后应补上 Milvus 规则且只补一次
func TestMigrateSeedsMilvusRulesOnExistingInstall(t *testing.T) {
	db := newTestDB(t)
	db.Where("1 = 1").Delete(&model.AlertRule{})
	db.Where(&model.Setting{Key: model.SettingMonitorMilvusRulesSeeded}).Delete(&model.Setting{})
	for range 2 {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var rules []model.AlertRule
	db.Find(&rules)
	if len(rules) != len(milvusRules()) {
		t.Fatalf("rules = %+v", rules)
	}
	for _, r := range rules {
		if LookupMetric(r.Metric) == nil || !strings.HasPrefix(r.Metric, "milvus.") {
			t.Fatalf("unexpected rule %+v", r)
		}
	}
}

func TestMilvusProbeIntegration(t *testing.T) {
	address := os.Getenv("WIKE_MILVUS_ADDRESS")
	if address == "" {
		t.Skip("WIKE_MILVUS_ADDRESS not set")
	}
	cfg := viper.New()
	cfg.Set("milvus.address", address)
	cfg.Set("milvus.username", os.Getenv("WIKE_MILVUS_USERNAME"))
	cfg.Set("milvus.password", os.Getenv("WIKE_MILVUS_PASSWORD"))
	cfg.Set("monitor.milvus.metrics_address", os.Getenv("WIKE_MILVUS_METRICS_ADDRESS"))
	probe, closer, err := OpenMilvusProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	c := newMilvusCollector(probe)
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
	info := c.latest()
	if info.MetricsError != "" {
		t.Errorf("metrics: %s", info.MetricsError)
	}
	for _, field := range []string{"up", "latency_ms", "databases", "collections", "cpu", "rss", "uptime"} {
		if _, ok := p.get(field); !ok {
			t.Errorf("%s missing", field)
		}
	}
	t.Logf("info = %+v", info)
}
