package monitor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	defaultInterval  = 15 * time.Second
	minInterval      = 5 * time.Second
	flushInterval    = 5 * time.Second
	flushPoints      = 2000
	retryInitEvery   = 30 * time.Second
	gaugeTimeout     = 3 * time.Second
	writeTimeout     = 10 * time.Second
	queueSize        = 64
	warnEvery        = time.Minute
	defaultRingSpan  = time.Hour
	maxQueryMetrics  = 30
	maxQuerySpan     = 31 * 24 * time.Hour
	queryTimeout     = 15 * time.Second
	maxRoutesVisible = 10
)

// GaugeFunc 返回应用层指标的当前值，如在线用户数
type GaugeFunc func(ctx context.Context) (float64, error)

// Options 为 Monitor 的依赖，零值字段使用默认值
type Options struct {
	Enabled  bool
	Interval time.Duration
	Store    Store
	DB       *gorm.DB
	Logger   *zap.Logger
	HTTP     *HTTPRecorder
	Host     string
	Now      func() time.Time
}

// StoreStatus 为时序库的写入状态
type StoreStatus struct {
	Type        string `json:"type"`
	Ready       bool   `json:"ready"`
	LastError   string `json:"lastError"`
	LastErrorAt int64  `json:"lastErrorAt"`
	LastWriteAt int64  `json:"lastWriteAt"`
	Dropped     int64  `json:"dropped"` // 累计丢弃的数据点
}

// Overview 为监控概览，全部来自内存中的最新一次采集
type Overview struct {
	Enabled  bool                     `json:"enabled"`
	Host     string                   `json:"host"`
	Interval int64                    `json:"interval"`
	Time     int64                    `json:"time"`
	Info     HostInfo                 `json:"info"`
	Store    StoreStatus              `json:"store"`
	Metrics  map[string][]SeriesValue `json:"metrics"`
	Routes   []RouteStat              `json:"routes"`
	Redis    *RedisInfo               `json:"redis"`    // 未接入 Redis 时为 null
	Mysql    *MysqlInfo               `json:"mysql"`    // 未启用或未配置 mysql 时为 null
	Postgres *PostgresInfo            `json:"postgres"` // 未启用或未配置 monitor.postgres 时为 null
	Milvus   *MilvusInfo              `json:"milvus"`   // 未启用 milvus 或未配置 milvus.address 时为 null
	ES       *ESInfo                  `json:"es"`       // 未启用或未配置 monitor.elasticsearch 时为 null
	Firing   int                      `json:"firing"`
}

// Monitor 定时采集指标，写入内存环形缓冲和时序库，并驱动告警评估
type Monitor struct {
	enabled  bool
	interval time.Duration
	host     string
	store    Store
	logger   *zap.Logger
	http     *HTTPRecorder
	now      func() time.Time
	started  time.Time

	collector *collector
	ring      *ring
	alerts    *AlertEngine
	info      HostInfo

	gaugeMu sync.RWMutex
	gauges  map[string]GaugeFunc
	redis   *redisCollector
	mysql   *mysqlCollector
	pg      *postgresCollector
	milvus  *milvusCollector
	es      *esCollector

	routesMu sync.RWMutex
	routes   []RouteStat

	queue       chan Snapshot
	stop        chan struct{} // 停止采集
	stopWrite   chan struct{} // 采集停止后再停止写入，保证最后一次采集也能落库
	collectDone sync.WaitGroup
	writeDone   sync.WaitGroup
	stopOnce    sync.Once

	statusMu    sync.Mutex
	status      StoreStatus
	failures    atomic.Int64 // 本采集周期内的写入失败次数
	droppedWin  atomic.Int64 // 本采集周期内丢弃的数据点
	lastWarn    map[string]time.Time
	lastWarnMu  sync.Mutex
	storeReady  atomic.Bool
	lastInitTry time.Time
}

// New 读取 monitor 配置创建 Monitor，并随应用启动和停止
func New(cfg *viper.Viper, lc fx.Lifecycle, logger *zap.Logger, coreDb *kernel.CoreDb, rec *HTTPRecorder) *Monitor {
	interval := defaultInterval
	if s := cfg.GetString("monitor.interval"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil {
			panic("invalid monitor.interval: " + err.Error())
		}
		interval = d
	}
	opts := Options{
		Enabled:  cfg.GetBool("monitor.enabled"),
		Interval: interval,
		DB:       coreDb.DB,
		Logger:   logger,
		HTTP:     rec,
		Store:    NoopStore{},
	}
	if dsn := cfg.GetString("monitor.tdengine.dsn"); opts.Enabled && kernel.ComponentEnabled(cfg, "monitor.tdengine") && dsn != "" {
		database := cfg.GetString("monitor.tdengine.database")
		if database == "" {
			database = "wike_monitor"
		}
		keep := cfg.GetInt("monitor.tdengine.keep_days")
		if keep == 0 {
			keep = 30
		}
		store, err := NewTDStore(dsn, database, keep)
		if err != nil {
			panic("invalid monitor.tdengine: " + err.Error())
		}
		opts.Store = store
	}
	m := NewMonitor(opts)
	if err := Migrate(coreDb.DB); err != nil {
		panic("failed to migrate monitor tables: " + err.Error())
	}
	var closers []io.Closer
	if opts.Enabled && kernel.ComponentEnabled(cfg, "mysql") && cfg.GetString("mysql.host") != "" {
		probe, db, err := OpenMysqlProbe(kernel.MysqlDSN(cfg))
		if err != nil {
			panic("invalid mysql config: " + err.Error())
		}
		m.SetMysql(probe)
		closers = append(closers, db)
	}
	if dsn := PostgresDSN(cfg); opts.Enabled && kernel.ComponentEnabled(cfg, "monitor.postgres") && dsn != "" {
		probe, db, err := OpenPostgresProbe(dsn)
		if err != nil {
			panic("invalid monitor.postgres config: " + err.Error())
		}
		m.SetPostgres(probe)
		closers = append(closers, db)
	}
	if opts.Enabled && kernel.ComponentEnabled(cfg, "milvus") {
		probe, closer, err := OpenMilvusProbe(cfg)
		if err != nil {
			panic("invalid milvus config: " + err.Error())
		}
		if probe != nil {
			m.SetMilvus(probe)
			closers = append(closers, closer)
		}
	}
	if opts.Enabled && kernel.ComponentEnabled(cfg, "monitor.elasticsearch") {
		probe, closer, err := OpenESProbe(cfg)
		if err != nil {
			panic("invalid monitor.elasticsearch config: " + err.Error())
		}
		if probe != nil {
			m.SetES(probe)
			closers = append(closers, closer)
		}
	}
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			m.Start()
			return nil
		},
		OnStop: func(context.Context) error {
			m.Stop()
			var errs []error
			for _, c := range closers {
				errs = append(errs, c.Close())
			}
			return errors.Join(errs...)
		},
	})
	return m
}

func NewMonitor(o Options) *Monitor {
	if o.Interval <= 0 {
		o.Interval = defaultInterval
	}
	o.Interval = max(o.Interval, minInterval)
	if o.Store == nil {
		o.Store = NoopStore{}
	}
	if o.Logger == nil {
		o.Logger = zap.NewNop()
	}
	if o.HTTP == nil {
		o.HTTP = NewHTTPRecorder()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Host == "" {
		o.Host, _ = os.Hostname()
		if o.Host == "" {
			o.Host = "localhost"
		}
	}
	m := &Monitor{
		enabled:   o.Enabled,
		interval:  o.Interval,
		host:      o.Host,
		store:     o.Store,
		logger:    o.Logger,
		http:      o.HTTP,
		now:       o.Now,
		started:   o.Now(),
		ring:      newRing(int(defaultRingSpan / o.Interval)),
		gauges:    make(map[string]GaugeFunc),
		queue:     make(chan Snapshot, queueSize),
		stop:      make(chan struct{}),
		stopWrite: make(chan struct{}),
		lastWarn:  make(map[string]time.Time),
		status:    StoreStatus{Type: o.Store.Name()},
	}
	m.collector = newCollector(m.warn)
	m.alerts = newAlertEngine(o.DB, o.Logger, o.Now)
	m.alerts.host = o.Host
	m.http.enabled.Store(o.Enabled)
	return m
}

func (m *Monitor) Enabled() bool { return m.enabled }

func (m *Monitor) Host() string { return m.host }

func (m *Monitor) Interval() time.Duration { return m.interval }

func (m *Monitor) Alerts() *AlertEngine { return m.alerts }

// SetGauge 注册 app_stats 中某个字段的取值函数，field 需为 appFields 之一
func (m *Monitor) SetGauge(field string, fn GaugeFunc) {
	if _, ok := tableApp.index[field]; !ok || field == "store_failures" || field == "dropped_points" {
		panic("monitor: unknown gauge " + field)
	}
	m.gaugeMu.Lock()
	defer m.gaugeMu.Unlock()
	m.gauges[field] = fn
}

// SetRedis 接入需要监控的 Redis
func (m *Monitor) SetRedis(probe RedisProbe) {
	m.gaugeMu.Lock()
	defer m.gaugeMu.Unlock()
	m.redis = newRedisCollector(probe)
}

func (m *Monitor) redisSource() *redisCollector {
	m.gaugeMu.RLock()
	defer m.gaugeMu.RUnlock()
	return m.redis
}

// SetMysql 接入需要监控的 MySQL
func (m *Monitor) SetMysql(probe MysqlProbe) {
	m.gaugeMu.Lock()
	defer m.gaugeMu.Unlock()
	m.mysql = newMysqlCollector(probe)
}

func (m *Monitor) mysqlSource() *mysqlCollector {
	m.gaugeMu.RLock()
	defer m.gaugeMu.RUnlock()
	return m.mysql
}

// SetPostgres 接入需要监控的 PostgreSQL
func (m *Monitor) SetPostgres(probe PostgresProbe) {
	m.gaugeMu.Lock()
	defer m.gaugeMu.Unlock()
	m.pg = newPostgresCollector(probe)
}

func (m *Monitor) postgresSource() *postgresCollector {
	m.gaugeMu.RLock()
	defer m.gaugeMu.RUnlock()
	return m.pg
}

// SetMilvus 接入需要监控的 Milvus
func (m *Monitor) SetMilvus(probe MilvusProbe) {
	m.gaugeMu.Lock()
	defer m.gaugeMu.Unlock()
	m.milvus = newMilvusCollector(probe)
}

func (m *Monitor) milvusSource() *milvusCollector {
	m.gaugeMu.RLock()
	defer m.gaugeMu.RUnlock()
	return m.milvus
}

// SetES 接入需要监控的 Elasticsearch
func (m *Monitor) SetES(probe ESProbe) {
	m.gaugeMu.Lock()
	defer m.gaugeMu.Unlock()
	m.es = newESCollector(probe)
}

func (m *Monitor) esSource() *esCollector {
	m.gaugeMu.RLock()
	defer m.gaugeMu.RUnlock()
	return m.es
}

// SetNotifier 设置告警通知方式，未设置时只记录告警事件
func (m *Monitor) SetNotifier(n Notifier) {
	m.alerts.SetNotifier(n)
}

// Start 启动采集、写入和告警通知协程，未启用监控时不做任何事
func (m *Monitor) Start() {
	if !m.enabled {
		return
	}
	m.info = loadHostInfo(m.host, m.started)
	if err := m.alerts.Restore(); err != nil {
		m.logger.Warn("恢复告警状态失败", zap.Error(err))
	}
	m.alerts.start()
	m.collectDone.Add(1)
	m.writeDone.Add(1)
	go m.collectLoop()
	go m.writeLoop()
	m.logger.Info(fmt.Sprintf("server monitor started: interval %s, store %s", m.interval, m.store.Name()))
}

// Stop 停止采集，并把队列中剩余的数据写完
func (m *Monitor) Stop() {
	m.stopOnce.Do(func() {
		close(m.stop)
		m.collectDone.Wait()
		close(m.stopWrite)
		m.writeDone.Wait()
		m.alerts.stopWorker()
		if err := m.store.Close(); err != nil {
			m.logger.Warn("关闭时序库连接失败", zap.Error(err))
		}
	})
}

func (m *Monitor) collectLoop() {
	defer m.collectDone.Done()
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	m.Collect()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			m.Collect()
		}
	}
}

// Collect 执行一次采集：写入环形缓冲、加入写入队列并评估告警，返回本次快照
func (m *Monitor) Collect() Snapshot {
	now := m.now()
	points := m.collector.collect(now)
	routes := m.http.Flush(now)
	for _, r := range routes {
		points = append(points, newPoint(tableHTTP, r.Route).
			set("requests", float64(r.Requests)).set("qps", r.QPS).set("avg_ms", r.AvgMs).
			set("p50", r.P50).set("p95", r.P95).set("p99", r.P99).
			set("rate_4xx", r.Rate4xx).set("rate_5xx", r.Rate5xx))
	}
	points = append(points, m.collectGauges())
	if r := m.redisSource(); r != nil {
		ctx, cancel := context.WithTimeout(context.Background(), gaugeTimeout)
		p, err := r.collect(ctx, now)
		cancel()
		if err != nil {
			m.warn("redis", err)
		}
		points = append(points, p)
	}
	if c := m.mysqlSource(); c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), gaugeTimeout)
		p, err := c.collect(ctx, now)
		cancel()
		if err != nil {
			m.warn("mysql", err)
		}
		points = append(points, p)
	}
	if c := m.postgresSource(); c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), gaugeTimeout)
		p, err := c.collect(ctx, now)
		cancel()
		if err != nil {
			m.warn("postgres", err)
		}
		points = append(points, p)
	}
	if c := m.milvusSource(); c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), gaugeTimeout)
		p, err := c.collect(ctx, now)
		cancel()
		if err != nil {
			m.warn("milvus", err)
		}
		points = append(points, p)
	}
	if c := m.esSource(); c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), gaugeTimeout)
		p, err := c.collect(ctx, now)
		cancel()
		if err != nil {
			m.warn("elasticsearch", err)
		}
		points = append(points, p)
	}
	snap := Snapshot{Time: now, Points: points}

	m.routesMu.Lock()
	m.routes = routes
	m.routesMu.Unlock()
	m.ring.push(snap)
	select {
	case m.queue <- snap:
	default:
		m.drop(len(snap.Points), errors.New("写入队列已满"))
	}
	m.alerts.Evaluate(snap)
	return snap
}

func (m *Monitor) collectGauges() *Point {
	p := newPoint(tableApp)
	m.gaugeMu.RLock()
	gauges := make(map[string]GaugeFunc, len(m.gauges))
	for k, fn := range m.gauges {
		gauges[k] = fn
	}
	m.gaugeMu.RUnlock()
	for field, fn := range gauges {
		ctx, cancel := context.WithTimeout(context.Background(), gaugeTimeout)
		v, err := fn(ctx)
		cancel()
		if err != nil {
			m.warn("gauge "+field, err)
			continue
		}
		p.set(field, v)
	}
	p.set("store_failures", float64(m.failures.Swap(0)))
	p.set("dropped_points", float64(m.droppedWin.Swap(0)))
	return p
}

// writeLoop 独占时序库的初始化和写入，时序库不可达时不阻塞应用启动
func (m *Monitor) writeLoop() {
	defer m.writeDone.Done()
	m.initStore()
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	var batch []Snapshot
	size := 0
	flush := func() {
		if len(batch) > 0 {
			m.write(batch, size)
		}
		batch, size = nil, 0
	}
	for {
		select {
		case <-m.stopWrite:
			for {
				select {
				case s := <-m.queue:
					batch = append(batch, s)
					size += len(s.Points)
				default:
					flush()
					return
				}
			}
		case s := <-m.queue:
			batch = append(batch, s)
			if size += len(s.Points); size >= flushPoints {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (m *Monitor) write(batch []Snapshot, size int) {
	if !m.storeReady.Load() && !m.initStore() {
		m.drop(size, nil)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if err := m.store.Write(ctx, m.host, batch); err != nil {
		m.drop(size, err)
		return
	}
	m.statusMu.Lock()
	m.status.LastWriteAt = m.now().UnixMilli()
	m.statusMu.Unlock()
}

// initStore 建库建表，失败后至少间隔 retryInitEvery 再重试，返回时序库是否可用
func (m *Monitor) initStore() bool {
	if m.storeReady.Load() {
		return true
	}
	now := m.now()
	if !m.lastInitTry.IsZero() && now.Sub(m.lastInitTry) < retryInitEvery {
		return false
	}
	m.lastInitTry = now
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if err := m.store.Init(ctx); err != nil {
		m.recordError(err)
		m.failures.Add(1)
		m.warn("store", err)
		return false
	}
	m.storeReady.Store(true)
	m.statusMu.Lock()
	m.status.Ready = true
	m.statusMu.Unlock()
	return true
}

// drop 丢弃写不进时序库的数据，业务不受影响，近期数据仍可从内存查询
func (m *Monitor) drop(points int, err error) {
	m.droppedWin.Add(int64(points))
	m.failures.Add(1)
	m.statusMu.Lock()
	m.status.Dropped += int64(points)
	m.statusMu.Unlock()
	if err != nil {
		m.recordError(err)
		m.warn("store", err)
	}
}

func (m *Monitor) recordError(err error) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	m.status.LastError = err.Error()
	m.status.LastErrorAt = m.now().UnixMilli()
}

// warn 同一子系统每分钟最多记录一次，避免时序库宕机时刷屏
func (m *Monitor) warn(subsystem string, err error) {
	m.lastWarnMu.Lock()
	now := m.now()
	if last, ok := m.lastWarn[subsystem]; ok && now.Sub(last) < warnEvery {
		m.lastWarnMu.Unlock()
		return
	}
	m.lastWarn[subsystem] = now
	m.lastWarnMu.Unlock()
	m.logger.Warn("server monitor: "+subsystem, zap.Error(err))
}

func (m *Monitor) storeStatus() StoreStatus {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	s := m.status
	s.Ready = m.storeReady.Load()
	return s
}

// Overview 返回最新一次采集的全部指标
func (m *Monitor) Overview() Overview {
	o := Overview{
		Enabled:  m.enabled,
		Host:     m.host,
		Interval: int64(m.interval / time.Second),
		Info:     m.info,
		Store:    m.storeStatus(),
		Metrics:  make(map[string][]SeriesValue),
		Firing:   m.alerts.FiringCount(),
	}
	if r := m.redisSource(); r != nil {
		info := r.latest()
		o.Redis = &info
	}
	if c := m.mysqlSource(); c != nil {
		info := c.latest()
		o.Mysql = &info
	}
	if c := m.postgresSource(); c != nil {
		info := c.latest()
		o.Postgres = &info
	}
	if c := m.milvusSource(); c != nil {
		info := c.latest()
		o.Milvus = &info
	}
	if c := m.esSource(); c != nil {
		info := c.latest()
		o.ES = &info
	}
	snap, ok := m.ring.latest()
	if !ok {
		return o
	}
	o.Time = snap.Time.UnixMilli()
	for _, metric := range metricList {
		if values := metric.Values(snap); len(values) > 0 {
			o.Metrics[metric.Key] = values
		}
	}
	m.routesMu.RLock()
	defer m.routesMu.RUnlock()
	for _, r := range m.routes {
		if r.Route != allRoutes && r.Requests > 0 {
			o.Routes = append(o.Routes, r)
			if len(o.Routes) >= maxRoutesVisible {
				break
			}
		}
	}
	return o
}

// ErrInvalidQuery 表示查询参数不合法，信息可直接展示给用户
type ErrInvalidQuery string

func (e ErrInvalidQuery) Error() string { return string(e) }

// Series 查询多个指标在 [from, to) 内的趋势；时序库不可用且范围在内存缓冲内时改用内存数据
func (m *Monitor) Series(ctx context.Context, keys []string, from, to time.Time) ([]SeriesResult, error) {
	if !m.enabled {
		return nil, ErrInvalidQuery("服务器监控未启用")
	}
	if len(keys) == 0 || len(keys) > maxQueryMetrics {
		return nil, ErrInvalidQuery(fmt.Sprintf("指标数量需为1-%d个", maxQueryMetrics))
	}
	metrics := make([]*Metric, len(keys))
	for i, key := range keys {
		if metrics[i] = LookupMetric(key); metrics[i] == nil {
			return nil, ErrInvalidQuery("未知指标：" + key)
		}
	}
	span := to.Sub(from)
	if span < time.Minute || span > maxQuerySpan {
		return nil, ErrInvalidQuery("时间范围需为1分钟到31天")
	}
	step := chooseStep(span, m.interval)
	from, to = alignRange(from, to, step)
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	useMemory := !m.storeReady.Load()
	var snaps []Snapshot
	out := make([]SeriesResult, len(metrics))
	for i, metric := range metrics {
		q := Query{Metric: metric, Host: m.host, From: from, To: to, Step: step}
		res := SeriesResult{Metric: metric.Key, Step: int64(step / time.Second), Source: m.store.Name()}
		if !useMemory {
			series, err := m.store.Query(ctx, q)
			if err == nil {
				res.Series = series
				out[i] = res
				continue
			}
			if !errors.Is(err, ErrNoStore) {
				m.warn("query", err)
				if !m.coveredByRing(from) {
					return nil, fmt.Errorf("查询时序库失败：%w", err)
				}
			}
			useMemory = true
		}
		if snaps == nil {
			snaps = m.ring.between(from, to)
		}
		res.Source = "memory"
		res.Series = aggregateSnapshots(q, snaps)
		out[i] = res
	}
	return out, nil
}

// coveredByRing 判断内存缓冲是否覆盖了查询起点，覆盖时时序库查询失败可改用内存数据
func (m *Monitor) coveredByRing(from time.Time) bool {
	oldest, ok := m.ring.oldest()
	return ok && !oldest.After(from.Add(m.interval))
}
