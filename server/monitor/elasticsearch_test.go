package monitor

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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

type fakeES struct {
	health   esHealth
	nodes    map[string]esNodeStats
	indices  []ESIndex
	downErr  error
	nodesErr error
}

func (f *fakeES) Addr() string { return "10.0.0.5:9200" }
func (f *fakeES) Root(context.Context) (esRoot, error) {
	var r esRoot
	r.Version.Number = "8.19.7"
	return r, nil
}
func (f *fakeES) Health(context.Context) (esHealth, error) { return f.health, f.downErr }
func (f *fakeES) ClusterStats(context.Context) (esClusterStats, error) {
	var s esClusterStats
	s.Indices.Count, s.Indices.Docs.Count, s.Indices.Store.SizeInBytes = 8, 400, 1<<20
	return s, nil
}
func (f *fakeES) NodeStats(context.Context) (map[string]esNodeStats, error) {
	return f.nodes, f.nodesErr
}
func (f *fakeES) Indices(context.Context) ([]ESIndex, error) { return f.indices, nil }

// esNode 构造节点统计，写入、查询、拒绝和 Old GC 计数器由参数给出
func esNode(name string, indexTotal, indexMs, queryTotal, queryMs, rejected, oldGC float64) esNodeStats {
	var s esNodeStats
	s.Name, s.IP, s.Roles = name, "172.20.0.6:9300", []string{"data", "master"}
	s.Indices.Indexing.IndexTotal, s.Indices.Indexing.IndexTimeMs = indexTotal, indexMs
	s.Indices.Search.QueryTotal, s.Indices.Search.QueryTimeMs = queryTotal, queryMs
	s.Process.CPU.Percent = 12
	s.JVM.UptimeMs = 3_600_000
	s.JVM.Mem.HeapUsed, s.JVM.Mem.HeapMax = 512<<20, 1<<30
	s.JVM.GC.Collectors = map[string]struct {
		Count float64 `json:"collection_count"`
	}{"old": {Count: oldGC}, "young": {Count: 999}}
	s.ThreadPool = map[string]struct {
		Rejected float64 `json:"rejected"`
	}{"search": {Rejected: rejected}, "write": {Rejected: 0}}
	s.FS.Total.Total, s.FS.Total.Available = 1000, 400
	return s
}

func newFakeES() *fakeES {
	return &fakeES{
		health: esHealth{
			ClusterName: "docker", Status: "yellow", Nodes: 2, DataNodes: 2,
			ActivePrimaryShards: 8, ActiveShards: 14, UnassignedShards: 2, ActiveShardsPercent: 87.5,
		},
		nodes: map[string]esNodeStats{
			"b": esNode("node-b", 100, 200, 50, 100, 0, 1),
			"a": esNode("node-a", 0, 0, 0, 0, 0, 0),
		},
		indices: []ESIndex{{Name: "kb_chunks", Health: "green", Status: "open", Primaries: 1, Docs: 374, StoreSize: 14882158}},
	}
}

func TestESCollectorRatesAndInfo(t *testing.T) {
	probe := newFakeES()
	probe.nodes["a"] = func() esNodeStats {
		n := esNode("node-a", 0, 0, 0, 0, 0, 0)
		n.JVM.Mem.HeapUsed = 900 << 20
		n.FS.Total.Available = 100
		n.Process.CPU.Percent = 55
		return n
	}()
	c := newESCollector(probe)
	now := time.Unix(1_800_000_000, 0)
	p, err := c.collect(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]float64{
		"up": 100, "status": 1, "nodes": 2, "active_shards": 14, "unassigned_shards": 2, "active_shards_pct": 87.5,
		"indices": 8, "docs": 400, "store_size": 1 << 20, "heap_used": 1412 << 20, "heap_max": 2 << 30,
		"heap_used_pct": 900.0 / 1024 * 100, "cpu": 55, "disk_used_pct": 90, "uptime": 3600,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	if _, ok := p.get("index_per_sec"); ok {
		t.Fatal("rates need two samples")
	}

	// node-b 正常增长，node-a 重启后计数器归零不计入，新节点 c 从下一轮开始计入
	probe.nodes = map[string]esNodeStats{
		"a": esNode("node-a", 0, 0, 0, 0, 0, 0),
		"b": esNode("node-b", 250, 500, 200, 400, 30, 2),
		"c": esNode("node-c", 1e6, 1e6, 1e6, 1e6, 1e6, 1e6),
	}
	probe.nodes["a"] = func() esNodeStats {
		n := esNode("node-a", 0, 0, 0, 0, 0, 0)
		n.Indices.Indexing.IndexTotal = -1
		return n
	}()
	p, _ = c.collect(context.Background(), now.Add(15*time.Second))
	for field, want := range map[string]float64{
		"index_per_sec": 10, "index_latency_ms": 2, "search_per_sec": 10, "search_latency_ms": 2,
		"rejected_per_sec": 2, "old_gc_per_min": 4,
	} {
		if got := pointValue(t, p, field); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	info := c.latest()
	if !info.Up || info.Status != "yellow" || info.Version != "8.19.7" || info.Distribution != "elasticsearch" || info.StatsError != "" {
		t.Fatalf("info = %+v", info)
	}
	if len(info.Nodes) != 3 || info.Nodes[0].Name != "node-a" || len(info.Indices) != 1 {
		t.Fatalf("nodes should be sorted by name: %+v", info.Nodes)
	}
}

func TestESCollectorDown(t *testing.T) {
	probe := newFakeES()
	probe.downErr = errors.New("connection refused")
	c := newESCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err == nil || pointValue(t, p, "up") != 0 {
		t.Fatalf("down point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("latency_ms"); ok {
		t.Fatal("latency should be empty when es is down")
	}
	if info := c.latest(); info.Up || info.Error == "" || info.Addr == "" {
		t.Fatalf("info = %+v", info)
	}
}

// 节点统计缺少权限时集群仍算可用，只缺少节点资源和速率指标
func TestESCollectorWithoutNodeStats(t *testing.T) {
	probe := newFakeES()
	probe.nodesErr = errors.New("GET /_nodes/stats/jvm,process,fs,indices,thread_pool: HTTP 403: action [cluster:monitor/nodes/stats] is unauthorized")
	c := newESCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err != nil || pointValue(t, p, "up") != 100 || pointValue(t, p, "docs") != 400 {
		t.Fatalf("point = %+v, err = %v", p.Values, err)
	}
	if _, ok := p.get("heap_used_pct"); ok {
		t.Fatal("heap should be empty without node stats")
	}
	if info := c.latest(); !info.Up || !strings.Contains(info.StatsError, "403") || info.Nodes != nil {
		t.Fatalf("info = %+v", info)
	}
}

func TestESCollectorTruncatesIndices(t *testing.T) {
	probe := newFakeES()
	probe.indices = make([]ESIndex, maxESIndices+5)
	c := newESCollector(probe)
	c.collect(context.Background(), time.Now())
	if info := c.latest(); len(info.Indices) != maxESIndices || !info.Truncated {
		t.Fatalf("indices = %d, truncated = %v", len(info.Indices), info.Truncated)
	}
}

func TestMonitorCollectsES(t *testing.T) {
	m := NewMonitor(Options{Enabled: true, DB: newTestDB(t), Host: "test-host"})
	m.SetES(newFakeES())
	m.Collect()
	o := m.Overview()
	if o.ES == nil || !o.ES.Up {
		t.Fatalf("es info = %+v", o.ES)
	}
	if v := o.Metrics["es.unassigned_shards"]; len(v) != 1 || *v[0].Value != 2 {
		t.Fatalf("es.unassigned_shards = %+v", v)
	}
	if _, err := json.Marshal(o); err != nil {
		t.Fatal(err)
	}
}

// fakeESServer 模拟 Elasticsearch 8 的只读接口，未携带正确认证头时与真实服务一样返回 401
func fakeESServer(t *testing.T, auth string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != auth {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"type":"security_exception","reason":"unable to authenticate user [elastic]"},"status":401}`)
			return
		}
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `{"cluster_name":"docker","version":{"number":"8.19.7","build_flavor":"default"}}`)
		case "/_cluster/health":
			io.WriteString(w, `{"cluster_name":"docker","status":"green","number_of_nodes":1,"number_of_data_nodes":1,
				"active_primary_shards":8,"active_shards":8,"unassigned_shards":0,"active_shards_percent_as_number":100.0}`)
		case "/_cluster/stats":
			if r.URL.Query().Get("filter_path") == "" {
				t.Error("cluster stats should use filter_path")
			}
			io.WriteString(w, `{"indices":{"count":8,"docs":{"count":400},"store":{"size_in_bytes":14960889}}}`)
		case "/_nodes/stats/jvm,process,fs,indices,thread_pool":
			io.WriteString(w, `{"nodes":{"XgwM":{"name":"elasticsearch","ip":"172.20.0.6:9300","roles":["data","master"],
				"indices":{"indexing":{"index_total":14,"index_time_in_millis":100},"search":{"query_total":0,"query_time_in_millis":0}},
				"process":{"cpu":{"percent":-1}},
				"jvm":{"uptime_in_millis":1795616025,"mem":{"heap_used_in_bytes":536870912,"heap_max_in_bytes":1073741824},
					"gc":{"collectors":{"old":{"collection_count":0}}}},
				"thread_pool":{"search":{"rejected":0},"write":{"rejected":0}},
				"fs":{"total":{"total_in_bytes":1000,"available_in_bytes":750}}}}}`)
		case "/_cat/indices":
			if q := r.URL.Query(); q.Get("format") != "json" || q.Get("bytes") != "b" {
				t.Errorf("cat indices query = %s", r.URL.RawQuery)
			}
			io.WriteString(w, `[{"index":"kb_chunks","health":"green","status":"open","pri":"1","rep":"0","docs.count":"374","store.size":"14882158"},
				{"index":"old","health":null,"status":"close","pri":"1","rep":"1","docs.count":null,"store.size":null}]`)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestHTTPESProbe(t *testing.T) {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("elastic:secret"))
	srv := fakeESServer(t, auth)
	defer srv.Close()
	cfg := viper.New()
	cfg.Set("monitor.elasticsearch.address", srv.URL)
	cfg.Set("monitor.elasticsearch.username", "elastic")
	cfg.Set("monitor.elasticsearch.password", "secret")
	probe, closer, err := OpenESProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	c := newESCollector(probe)
	p, err := c.collect(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if pointValue(t, p, "status") != 0 || pointValue(t, p, "heap_used_pct") != 50 || pointValue(t, p, "disk_used_pct") != 25 {
		t.Fatalf("point = %+v", p.Values)
	}
	if _, ok := p.get("cpu"); ok {
		t.Fatal("cpu of -1 means unknown and should be empty")
	}
	info := c.latest()
	if info.StatsError != "" || info.Version != "8.19.7" || len(info.Nodes) != 1 || len(info.Indices) != 2 {
		t.Fatalf("info = %+v", info)
	}
	if closed := info.Indices[1]; closed.Status != "close" || closed.Docs != 0 || closed.Replicas != 1 {
		t.Fatalf("closed index = %+v", closed)
	}

	cfg.Set("monitor.elasticsearch.password", "wrong")
	probe, closer, _ = OpenESProbe(cfg)
	defer closer.Close()
	if _, err := newESCollector(probe).collect(context.Background(), time.Now()); err == nil ||
		!strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("wrong password err = %v", err)
	}
}

func TestHTTPESProbeAPIKey(t *testing.T) {
	srv := fakeESServer(t, "ApiKey a2V5")
	defer srv.Close()
	cfg := viper.New()
	cfg.Set("monitor.elasticsearch.address", srv.URL)
	cfg.Set("monitor.elasticsearch.username", "elastic")
	cfg.Set("monitor.elasticsearch.api_key", "a2V5")
	probe, closer, _ := OpenESProbe(cfg)
	defer closer.Close()
	if _, err := probe.Health(context.Background()); err != nil {
		t.Fatalf("api_key should take precedence over username: %v", err)
	}
}

func TestOpenESProbeConfig(t *testing.T) {
	cfg := viper.New()
	if probe, closer, err := OpenESProbe(cfg); probe != nil || closer != nil || err != nil {
		t.Fatal("probe should be nil without monitor.elasticsearch.address")
	}
	cfg.Set("monitor.elasticsearch.address", "192.168.3.2")
	probe, closer, err := OpenESProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	if probe.Addr() != "192.168.3.2:9200" {
		t.Fatalf("addr = %s", probe.Addr())
	}
	cfg.Set("monitor.elasticsearch.address", "http://:9200")
	if _, _, err := OpenESProbe(cfg); err == nil {
		t.Fatal("address without host should be rejected")
	}
}

// 已部署过的库只标记了前几批默认规则，升级后应补上 ES 规则且只补一次
func TestMigrateSeedsESRulesOnExistingInstall(t *testing.T) {
	db := newTestDB(t)
	db.Where("1 = 1").Delete(&model.AlertRule{})
	db.Where(&model.Setting{Key: model.SettingMonitorESRulesSeeded}).Delete(&model.Setting{})
	for range 2 {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var rules []model.AlertRule
	db.Find(&rules)
	if len(rules) != len(esRules()) {
		t.Fatalf("rules = %+v", rules)
	}
	for _, r := range rules {
		if LookupMetric(r.Metric) == nil || !strings.HasPrefix(r.Metric, "es.") {
			t.Fatalf("unexpected rule %+v", r)
		}
	}
}

func TestESProbeIntegration(t *testing.T) {
	address := os.Getenv("WIKE_ES_ADDRESS")
	if address == "" {
		t.Skip("WIKE_ES_ADDRESS not set")
	}
	cfg := viper.New()
	cfg.Set("monitor.elasticsearch.address", address)
	cfg.Set("monitor.elasticsearch.username", os.Getenv("WIKE_ES_USERNAME"))
	cfg.Set("monitor.elasticsearch.password", os.Getenv("WIKE_ES_PASSWORD"))
	cfg.Set("monitor.elasticsearch.insecure_skip_verify", true)
	probe, closer, err := OpenESProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	c := newESCollector(probe)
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
	if info.StatsError != "" {
		t.Errorf("stats: %s", info.StatsError)
	}
	for _, field := range []string{"up", "latency_ms", "status", "nodes", "docs", "heap_used_pct", "disk_used_pct", "uptime", "index_per_sec"} {
		if _, ok := p.get(field); !ok {
			t.Errorf("%s missing", field)
		}
	}
	t.Logf("info = %+v", info)
}
