package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/shirou/gopsutil/v3/cpu"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "monitor.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func zapNop() *zap.Logger {
	return zap.NewNop()
}

func near(a, b float64) bool {
	return math.Abs(a-b) < 1e-6
}

func TestHTTPRecorderFlush(t *testing.T) {
	h := NewHTTPRecorder()
	start := h.since
	for i := 0; i < 98; i++ {
		h.Observe("/api/v1/users", 200, 3*time.Millisecond)
	}
	h.Observe("/api/v1/users", 404, 3*time.Millisecond)
	h.Observe("/api/v1/users", 500, 800*time.Millisecond)
	h.Observe("/api/v1/menus", 200, 20*time.Millisecond)

	stats := h.Flush(start.Add(10 * time.Second))
	if len(stats) != 3 || stats[0].Route != allRoutes || stats[1].Route != "/api/v1/users" {
		t.Fatalf("stats = %+v", stats)
	}
	all, users := stats[0], stats[1]
	if all.Requests != 101 || !near(all.QPS, 10.1) {
		t.Fatalf("all = %+v", all)
	}
	if !near(users.Rate4xx, 1) || !near(users.Rate5xx, 1) {
		t.Fatalf("users rates = %+v", users)
	}
	// 100 个请求中 99 个为 3ms，P50 和 P99 都落在 (2,5] 桶内
	if users.P50 <= 2 || users.P50 > 5 || users.P99 <= 2 || users.P99 > 5 {
		t.Fatalf("users quantiles p50=%v p99=%v", users.P50, users.P99)
	}
	slow := newRouteStats()
	for i := 0; i < 10; i++ {
		slow.observe(200, 800)
	}
	// 命中 (500,1000] 桶时按实际最大值 800 封顶
	if p99 := slow.quantile(0.99); p99 <= 500 || p99 > 800 {
		t.Fatalf("slow p99 = %v", p99)
	}
	if again := h.Flush(start.Add(20 * time.Second)); len(again) != 1 || again[0].Requests != 0 {
		t.Fatalf("flush should reset stats: %+v", again)
	}
}

func TestHTTPRecorderLimitsRoutes(t *testing.T) {
	h := NewHTTPRecorder()
	for i := 0; i < maxRoutes+5; i++ {
		h.Observe("/r/"+strings.Repeat("x", i), 200, time.Millisecond)
	}
	stats := h.Flush(time.Now().Add(time.Second))
	if len(stats) != maxRoutes+2 {
		t.Fatalf("routes = %d, want %d plus _all and _other", len(stats), maxRoutes)
	}
	var other *RouteStat
	for i := range stats {
		if stats[i].Route == otherRoutes {
			other = &stats[i]
		}
	}
	if other == nil || other.Requests != 5 {
		t.Fatalf("other = %+v", other)
	}
}

func TestChooseStepAndAlign(t *testing.T) {
	cases := []struct {
		span, want time.Duration
	}{
		{15 * time.Minute, 15 * time.Second},
		{time.Hour, 15 * time.Second},
		{6 * time.Hour, 2 * time.Minute},
		{24 * time.Hour, 5 * time.Minute},
		{7 * 24 * time.Hour, time.Hour},
	}
	for _, c := range cases {
		if got := chooseStep(c.span, 15*time.Second); got != c.want {
			t.Errorf("chooseStep(%s) = %s, want %s", c.span, got, c.want)
		}
	}
	if got := chooseStep(15*time.Minute, time.Minute); got != time.Minute {
		t.Errorf("step should not be shorter than interval, got %s", got)
	}
	from, to := alignRange(time.UnixMilli(90_500), time.UnixMilli(150_001), time.Minute)
	if from.UnixMilli() != 60_000 || to.UnixMilli() != 180_000 {
		t.Fatalf("aligned = %d %d", from.UnixMilli(), to.UnixMilli())
	}
}

func diskSnapshot(at time.Time, values map[string]float64) Snapshot {
	var points []*Point
	for mount, v := range values {
		points = append(points, newPoint(tableDisk, mount).set("used_pct", v))
	}
	return Snapshot{Time: at, Points: points}
}

func TestAggregateSnapshots(t *testing.T) {
	base := time.UnixMilli(600_000)
	snaps := []Snapshot{
		diskSnapshot(base, map[string]float64{"/": 10, "/data": 50}),
		diskSnapshot(base.Add(30*time.Second), map[string]float64{"/": 20}),
		diskSnapshot(base.Add(2*time.Minute), map[string]float64{"/": 40}),
	}
	q := Query{Metric: LookupMetric("disk.used_pct"), From: base, To: base.Add(3 * time.Minute), Step: time.Minute}
	series := aggregateSnapshots(q, snaps)
	if len(series) != 2 || series[0].Name != "/" || series[1].Name != "/data" {
		t.Fatalf("series = %+v", series)
	}
	root := series[0].Data
	if len(root) != 3 || root[0].T != 600_000 || !near(*root[0].V, 15) || root[1].V != nil || !near(*root[2].V, 40) {
		t.Fatalf("root = %+v", root)
	}

	maxQ := q
	maxQ.Metric = &Metric{Key: "x", table: tableDisk, field: "used_pct", SeriesTag: "mount", agg: "MAX"}
	if got := aggregateSnapshots(maxQ, snaps)[0].Data[0].V; got == nil || !near(*got, 20) {
		t.Fatalf("max aggregate = %v", got)
	}

	b, err := json.Marshal(root[:2])
	if err != nil || string(b) != "[[600000,15],[660000,null]]" {
		t.Fatalf("json = %s, %v", b, err)
	}
}

func TestMetricValuesFilterAndSort(t *testing.T) {
	snap := Snapshot{Points: []*Point{
		newPoint(tableHTTP, "/api/v1/users").set("qps", 5),
		newPoint(tableHTTP, allRoutes).set("qps", 7),
		newPoint(tableCPUCore, "10").set("usage", 1),
		newPoint(tableCPUCore, "2").set("usage", 2),
		newPoint(tableCPUCore, "3"),
	}}
	if v := LookupMetric("http.qps").Values(snap); len(v) != 1 || *v[0].Value != 7 {
		t.Fatalf("http.qps = %+v", v)
	}
	cores := LookupMetric("cpu.core_usage").Values(snap)
	if len(cores) != 3 || cores[0].Series != "2" || cores[1].Series != "3" || cores[1].Value != nil || cores[2].Series != "10" {
		t.Fatalf("cores = %+v", cores)
	}
}

func TestParseProcTCP(t *testing.T) {
	data := `  sl  local_address rem_address   st tx_queue rx_queue
   0: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000
   1: 0100007F:1F90 0100007F:D3F2 01 00000000:00000000 00:00000000 00000000
   2: 0100007F:1F90 0100007F:D3F4 06 00000000:00000000 00:00000000 00000000
   3: 0100007F:1F90 0100007F:D3F6 08 00000000:00000000 00:00000000 00000000
   4: 0100007F:1F90 0100007F:D3F8 01 00000000:00000000 00:00000000 00000000
`
	c := parseProcTCP(strings.NewReader(data))
	if c != (tcpCount{established: 2, timeWait: 1, closeWait: 1, listen: 1, total: 5}) {
		t.Fatalf("count = %+v", c)
	}
}

func TestCPUUsage(t *testing.T) {
	prev := cpu.TimesStat{User: 100, System: 50, Idle: 800, Iowait: 50}
	cur := cpu.TimesStat{User: 130, System: 60, Idle: 850, Iowait: 60}
	if got := cpuUsage(prev, cur); !near(got, 40) {
		t.Fatalf("usage = %v, want 40", got)
	}
	if got := cpuUsage(cur, cur); !math.IsNaN(got) {
		t.Fatalf("usage without elapsed time = %v, want NaN", got)
	}
}

func TestTDStoreSQLHelpers(t *testing.T) {
	a := subTableName(tableDisk, "h1", []string{"/"})
	if a != subTableName(tableDisk, "h1", []string{"/"}) || a == subTableName(tableDisk, "h1", []string{"/data"}) ||
		!identPattern.MatchString(a) {
		t.Fatalf("sub table name = %q", a)
	}
	if got := quoteString(`it's \ ok`); got != `'it\'s \\ ok'` {
		t.Fatalf("quoteString = %s", got)
	}
	if got := truncate("监控abc", 4); got != "监" {
		t.Fatalf("truncate = %q", got)
	}
	if formatFloat(math.NaN()) != "NULL" || formatFloat(1.5) != "1.5" {
		t.Fatal("formatFloat")
	}
	if _, err := NewTDStore("root:taosdata@ws(127.0.0.1:6041)/", "bad-name", 30); err == nil {
		t.Fatal("database name with dash should be rejected")
	}
}

func TestNormalizeRule(t *testing.T) {
	r := model.AlertRule{
		Name: " 磁盘 ", Metric: "disk.used_pct", Series: " / ", Operator: ">", Threshold: 80,
		Severity: "warning", Receivers: "a@x.com, b@x.com；a@x.com",
	}
	if msg := NormalizeRule(&r); msg != "" {
		t.Fatal(msg)
	}
	if r.Name != "磁盘" || r.Series != "/" || r.Receivers != "a@x.com,b@x.com" {
		t.Fatalf("normalized = %+v", r)
	}
	bad := []model.AlertRule{
		{Name: "x", Metric: "nope", Operator: ">", Severity: "warning"},
		{Name: "x", Metric: "cpu.usage", Series: "0", Operator: ">", Severity: "warning"},
		{Name: "x", Metric: "cpu.usage", Operator: "!=", Severity: "warning"},
		{Name: "x", Metric: "cpu.usage", Operator: ">", Severity: "fatal"},
		{Name: "x", Metric: "cpu.usage", Operator: ">", Severity: "warning", ForSeconds: -1},
		{Name: "x", Metric: "cpu.usage", Operator: ">", Severity: "warning", Receivers: "not-mail"},
		{Name: "x", Metric: "cpu.usage", Operator: ">", Severity: "warning", Threshold: math.Inf(1)},
	}
	for i, b := range bad {
		if msg := NormalizeRule(&b); msg == "" {
			t.Errorf("case %d should be invalid: %+v", i, b)
		}
	}
}

func TestMigrateSeedsDefaultRulesOnce(t *testing.T) {
	db := newTestDB(t)
	var count int64
	db.Model(&model.AlertRule{}).Count(&count)
	if count != int64(len(DefaultRules())) {
		t.Fatalf("seeded %d rules", count)
	}
	for _, r := range DefaultRules() {
		if msg := NormalizeRule(&r); msg != "" {
			t.Errorf("default rule %q invalid: %s", r.Name, msg)
		}
	}
	db.Where("1 = 1").Delete(&model.AlertRule{})
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	db.Model(&model.AlertRule{}).Count(&count)
	if count != 0 {
		t.Fatalf("deleted default rules were recreated: %d", count)
	}
}

type fakeNotifier struct {
	mu   sync.Mutex
	sent []Notification
}

func (f *fakeNotifier) Notify(_ context.Context, n Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, n)
	return nil
}

func (f *fakeNotifier) kinds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, n := range f.sent {
		out = append(out, n.Kind)
	}
	return out
}

func cpuSnapshot(at time.Time, usage float64) Snapshot {
	return Snapshot{Time: at, Points: []*Point{newPoint(tableCPU).set("usage", usage)}}
}

func TestAlertEngineStateMachine(t *testing.T) {
	db := newTestDB(t)
	db.Where("1 = 1").Delete(&model.AlertRule{})
	rule := model.AlertRule{Name: "cpu", Metric: "cpu.usage", Operator: ">", Threshold: 90, ForSeconds: 60,
		Severity: "critical", RepeatMinutes: 5, Enabled: true}
	db.Create(&rule)

	notifier := &fakeNotifier{}
	e := newAlertEngine(db, zapNop(), time.Now)
	e.host = "h1"
	e.SetNotifier(notifier)
	e.start()

	t0 := time.Date(2026, 9, 27, 10, 0, 0, 0, time.Local)
	e.Evaluate(cpuSnapshot(t0, 95))
	e.Evaluate(cpuSnapshot(t0.Add(30*time.Second), 96))
	var events []model.AlertEvent
	db.Find(&events)
	if len(events) != 0 || e.FiringCount() != 0 {
		t.Fatalf("pending should not create events: %+v", events)
	}
	e.Evaluate(cpuSnapshot(t0.Add(60*time.Second), 97))
	if e.FiringCount() != 1 {
		t.Fatal("should fire after ForSeconds")
	}
	e.Evaluate(cpuSnapshot(t0.Add(3*time.Minute), 98))
	e.Evaluate(cpuSnapshot(t0.Add(6*time.Minute+time.Second), 99))
	e.Evaluate(cpuSnapshot(t0.Add(7*time.Minute), 10))

	e.stopWorker()
	if got := strings.Join(notifier.kinds(), ","); got != "firing,repeat,resolved" {
		t.Fatalf("notifications = %s", got)
	}
	db.Find(&events)
	if len(events) != 1 || events[0].Status != model.AlertStatusResolved || events[0].Value != 10 ||
		events[0].ResolvedAt == nil || events[0].NotifiedAt == nil || events[0].Series != "" {
		t.Fatalf("event = %+v", events)
	}
	if !strings.Contains(notifier.sent[0].Subject(), "[告警] cpu - h1") || !strings.Contains(notifier.sent[0].HTML(), "97.0%") {
		t.Fatalf("subject = %q html = %q", notifier.sent[0].Subject(), notifier.sent[0].HTML())
	}

	// 抖动：未达到持续时长就恢复，不产生事件
	e2 := newAlertEngine(db, zapNop(), time.Now)
	e2.Evaluate(cpuSnapshot(t0.Add(10*time.Minute), 95))
	e2.Evaluate(cpuSnapshot(t0.Add(10*time.Minute+30*time.Second), 50))
	db.Model(&model.AlertEvent{}).Find(&events)
	if len(events) != 1 {
		t.Fatalf("flapping created events: %d", len(events))
	}
}

func TestAlertEngineRestoreAndDisable(t *testing.T) {
	db := newTestDB(t)
	db.Where("1 = 1").Delete(&model.AlertRule{})
	rule := model.AlertRule{Name: "disk", Metric: "disk.used_pct", Operator: ">", Threshold: 80, Severity: "warning", Enabled: true}
	db.Create(&rule)
	t0 := time.Now()

	e := newAlertEngine(db, zapNop(), time.Now)
	e.Evaluate(diskSnapshot(t0, map[string]float64{"/": 90, "/data": 50}))
	if e.FiringCount() != 1 {
		t.Fatalf("firing = %d, want only /", e.FiringCount())
	}

	restored := newAlertEngine(db, zapNop(), time.Now)
	if err := restored.Restore(); err != nil || restored.FiringCount() != 1 {
		t.Fatalf("restore: %v, firing %d", err, restored.FiringCount())
	}
	restored.Evaluate(diskSnapshot(t0.Add(time.Minute), map[string]float64{"/": 91}))
	var count int64
	db.Model(&model.AlertEvent{}).Count(&count)
	if count != 1 {
		t.Fatalf("restored firing state should not create a new event, got %d", count)
	}

	db.Model(&rule).Update("enabled", false)
	restored.Evaluate(diskSnapshot(t0.Add(2*time.Minute), map[string]float64{"/": 92}))
	var ev model.AlertEvent
	db.First(&ev)
	if restored.FiringCount() != 0 || ev.Status != model.AlertStatusResolved {
		t.Fatalf("disabled rule should resolve silently: firing %d, event %+v", restored.FiringCount(), ev)
	}
}

func TestMonitorCollectAndMemorySeries(t *testing.T) {
	db := newTestDB(t)
	now := time.Now().Truncate(time.Minute)
	m := NewMonitor(Options{Enabled: true, Interval: 15 * time.Second, DB: db, Host: "test-host", Now: func() time.Time { return now }})
	m.SetGauge("online_users", func(context.Context) (float64, error) { return 3, nil })
	m.http.Observe("/api/v1/users", 200, 5*time.Millisecond)

	m.Collect()
	now = now.Add(15 * time.Second)
	snap := m.Collect()
	if len(snap.Points) < 5 {
		t.Fatalf("points = %d", len(snap.Points))
	}

	o := m.Overview()
	if !o.Enabled || o.Host != "test-host" || o.Store.Type != "memory" || o.Time != now.UnixMilli() {
		t.Fatalf("overview = %+v", o)
	}
	if v := o.Metrics["app.online_users"]; len(v) != 1 || *v[0].Value != 3 {
		t.Fatalf("online users = %+v", v)
	}
	// 两次真实采样只隔几毫秒，CPU 时间计数可能尚未前进，此时使用率为空
	if v := o.Metrics["cpu.usage"]; len(v) != 1 {
		t.Fatalf("cpu usage after two samples = %+v", v)
	}

	results, err := m.Series(context.Background(), []string{"cpu.usage", "app.online_users"}, now.Add(-15*time.Minute), now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[1].Source != "memory" || results[1].Step != 15 || len(results[1].Series) != 1 {
		t.Fatalf("results = %+v", results)
	}
	var found bool
	for _, s := range results[1].Series[0].Data {
		if s.V != nil && *s.V == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("online users series = %+v", results[1].Series[0].Data)
	}

	for _, bad := range [][]string{nil, {"cpu.usage; DROP"}} {
		if _, err := m.Series(context.Background(), bad, now.Add(-time.Hour), now); err == nil {
			t.Errorf("metrics %v should be rejected", bad)
		}
	}
	if _, err := m.Series(context.Background(), []string{"cpu.usage"}, now.Add(-40*24*time.Hour), now); err == nil {
		t.Error("span over 31 days should be rejected")
	}
}

type fakeStore struct {
	NoopStore
	mu      sync.Mutex
	initErr error
	written []Snapshot
}

func (s *fakeStore) Name() string { return "fake" }

func (s *fakeStore) Init(context.Context) error { return s.initErr }

func (s *fakeStore) Write(_ context.Context, _ string, snaps []Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, snaps...)
	return nil
}

func TestMonitorStopFlushesLastCollection(t *testing.T) {
	store := &fakeStore{}
	m := NewMonitor(Options{Enabled: true, Store: store, DB: newTestDB(t)})
	m.Start()
	m.Stop()
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.written) != 1 || len(store.written[0].Points) == 0 {
		t.Fatalf("written = %d snapshots", len(store.written))
	}
	if st := m.storeStatus(); !st.Ready || st.LastWriteAt == 0 {
		t.Fatalf("status = %+v", st)
	}
}

func TestMonitorStoreUnavailableDropsData(t *testing.T) {
	store := &fakeStore{initErr: errors.New("connection refused")}
	m := NewMonitor(Options{Enabled: true, Store: store, DB: newTestDB(t)})
	m.Start()
	m.Stop()
	st := m.Overview().Store
	if st.Ready || st.LastError != "connection refused" || st.Dropped == 0 {
		t.Fatalf("status = %+v", st)
	}
	snap := m.Collect()
	if v := LookupMetric("monitor.store_failures").Values(snap); len(v) != 1 || *v[0].Value < 1 {
		t.Fatalf("store failures = %+v", v)
	}
}

func TestMonitorDisabled(t *testing.T) {
	rec := NewHTTPRecorder()
	m := NewMonitor(Options{HTTP: rec})
	m.Start()
	m.Stop()
	if m.Overview().Enabled || rec.enabled.Load() {
		t.Fatal("disabled monitor should not record")
	}
	if _, err := m.Series(context.Background(), []string{"cpu.usage"}, time.Now().Add(-time.Hour), time.Now()); err == nil {
		t.Fatal("series should fail when disabled")
	}
}
