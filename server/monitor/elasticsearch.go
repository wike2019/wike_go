package monitor

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
)

const (
	defaultESPort = "9200"
	// maxESIndices 限制页面列出的索引数，按存储大小从大到小取前面的部分
	maxESIndices  = 100
	maxESResponse = 8 << 20
)

// ESProbe 为 Elasticsearch 监控用到的只读请求，便于测试替换
type ESProbe interface {
	Addr() string
	Root(ctx context.Context) (esRoot, error)
	Health(ctx context.Context) (esHealth, error)
	ClusterStats(ctx context.Context) (esClusterStats, error)
	// NodeStats 按节点 ID 返回各节点的统计
	NodeStats(ctx context.Context) (map[string]esNodeStats, error)
	// Indices 按存储大小从大到小返回索引，不含隐藏索引和系统索引
	Indices(ctx context.Context) ([]ESIndex, error)
}

type esRoot struct {
	Version struct {
		Number       string `json:"number"`
		Distribution string `json:"distribution"` // 只有 OpenSearch 返回，值为 opensearch
	} `json:"version"`
}

type esHealth struct {
	ClusterName         string  `json:"cluster_name"`
	Status              string  `json:"status"`
	Nodes               float64 `json:"number_of_nodes"`
	DataNodes           float64 `json:"number_of_data_nodes"`
	ActivePrimaryShards float64 `json:"active_primary_shards"`
	ActiveShards        float64 `json:"active_shards"`
	RelocatingShards    float64 `json:"relocating_shards"`
	InitializingShards  float64 `json:"initializing_shards"`
	UnassignedShards    float64 `json:"unassigned_shards"`
	PendingTasks        float64 `json:"number_of_pending_tasks"`
	ActiveShardsPercent float64 `json:"active_shards_percent_as_number"`
}

type esClusterStats struct {
	Indices struct {
		Count float64 `json:"count"`
		Docs  struct {
			Count float64 `json:"count"`
		} `json:"docs"`
		Store struct {
			SizeInBytes float64 `json:"size_in_bytes"`
		} `json:"store"`
	} `json:"indices"`
}

type esNodeStats struct {
	Name    string   `json:"name"`
	IP      string   `json:"ip"`
	Roles   []string `json:"roles"`
	Indices struct {
		Indexing struct {
			IndexTotal  float64 `json:"index_total"`
			IndexTimeMs float64 `json:"index_time_in_millis"`
		} `json:"indexing"`
		Search struct {
			QueryTotal  float64 `json:"query_total"`
			QueryTimeMs float64 `json:"query_time_in_millis"`
		} `json:"search"`
	} `json:"indices"`
	Process struct {
		CPU struct {
			Percent float64 `json:"percent"` // -1 表示未知
		} `json:"cpu"`
	} `json:"process"`
	JVM struct {
		UptimeMs float64 `json:"uptime_in_millis"`
		Mem      struct {
			HeapUsed float64 `json:"heap_used_in_bytes"`
			HeapMax  float64 `json:"heap_max_in_bytes"`
		} `json:"mem"`
		GC struct {
			Collectors map[string]struct {
				Count float64 `json:"collection_count"`
			} `json:"collectors"`
		} `json:"gc"`
	} `json:"jvm"`
	ThreadPool map[string]struct {
		Rejected float64 `json:"rejected"`
	} `json:"thread_pool"`
	FS struct {
		Total struct {
			Total     float64 `json:"total_in_bytes"`
			Available float64 `json:"available_in_bytes"`
		} `json:"total"`
	} `json:"fs"`
}

// esNodeStatsPath 只取用到的字段，thread_pool 在新版本中有几十个线程池
var esNodeStatsPath = "/_nodes/stats/jvm,process,fs,indices,thread_pool?filter_path=" + strings.Join([]string{
	"nodes.*.name", "nodes.*.ip", "nodes.*.roles",
	"nodes.*.indices.indexing.index_total", "nodes.*.indices.indexing.index_time_in_millis",
	"nodes.*.indices.search.query_total", "nodes.*.indices.search.query_time_in_millis",
	"nodes.*.process.cpu.percent", "nodes.*.jvm.uptime_in_millis",
	"nodes.*.jvm.mem.heap_used_in_bytes", "nodes.*.jvm.mem.heap_max_in_bytes",
	"nodes.*.jvm.gc.collectors.*.collection_count", "nodes.*.thread_pool.*.rejected",
	"nodes.*.fs.total.total_in_bytes", "nodes.*.fs.total.available_in_bytes",
}, ",")

type httpESProbe struct {
	client    *http.Client
	transport *http.Transport
	base      string
	addr      string
	auth      string // Authorization 头，未开启认证时为空
}

// OpenESProbe 按配置项 monitor.elasticsearch 创建探针，只解析地址不建立连接；未配置 address 时返回 nil
func OpenESProbe(cfg *viper.Viper) (ESProbe, io.Closer, error) {
	address := cfg.GetString("monitor.elasticsearch.address")
	if address == "" {
		return nil, nil, nil
	}
	base, err := serviceURL(address, defaultESPort)
	if err != nil {
		return nil, nil, err
	}
	var auth string
	if key := cfg.GetString("monitor.elasticsearch.api_key"); key != "" {
		auth = "ApiKey " + key
	} else if user := cfg.GetString("monitor.elasticsearch.username"); user != "" {
		auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+cfg.GetString("monitor.elasticsearch.password")))
	}
	// 不走环境变量中的代理，内网地址经代理转发通常不可达
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: gaugeTimeout}).DialContext,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: cfg.GetBool("monitor.elasticsearch.insecure_skip_verify")},
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     time.Minute,
	}
	p := &httpESProbe{
		client:    &http.Client{Transport: transport},
		transport: transport,
		base:      base.String(),
		addr:      base.Host,
		auth:      auth,
	}
	return p, p, nil
}

func (p *httpESProbe) Addr() string { return p.addr }

func (p *httpESProbe) Close() error {
	p.transport.CloseIdleConnections()
	return nil
}

func (p *httpESProbe) get(ctx context.Context, path string, out any) error {
	name, _, _ := strings.Cut(path, "?")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if p.auth != "" {
		req.Header.Set("Authorization", p.auth)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body := io.LimitReader(resp.Body, maxESResponse)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %d%s", name, resp.StatusCode, esErrorReason(body))
	}
	if err := json.NewDecoder(body).Decode(out); err != nil {
		return fmt.Errorf("GET %s: %w", name, err)
	}
	return nil
}

// esErrorReason 取出错误响应中的原因，如认证失败、缺少 monitor 权限；error 在部分版本中为字符串
func esErrorReason(r io.Reader) string {
	var resp struct {
		Error json.RawMessage `json:"error"`
	}
	if json.NewDecoder(r).Decode(&resp) != nil || len(resp.Error) == 0 {
		return ""
	}
	var detail struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(resp.Error, &detail) == nil && detail.Reason != "" {
		return ": " + detail.Reason
	}
	var s string
	if json.Unmarshal(resp.Error, &s) == nil && s != "" {
		return ": " + s
	}
	return ""
}

func (p *httpESProbe) Root(ctx context.Context) (esRoot, error) {
	var r esRoot
	return r, p.get(ctx, "/", &r)
}

func (p *httpESProbe) Health(ctx context.Context) (esHealth, error) {
	var h esHealth
	return h, p.get(ctx, "/_cluster/health", &h)
}

func (p *httpESProbe) ClusterStats(ctx context.Context) (esClusterStats, error) {
	var s esClusterStats
	return s, p.get(ctx, "/_cluster/stats?filter_path=indices.count,indices.docs.count,indices.store.size_in_bytes", &s)
}

func (p *httpESProbe) NodeStats(ctx context.Context) (map[string]esNodeStats, error) {
	var r struct {
		Nodes map[string]esNodeStats `json:"nodes"`
	}
	return r.Nodes, p.get(ctx, esNodeStatsPath, &r)
}

// Indices 的 _cat 接口数值均为字符串，关闭的索引没有文档数和大小
func (p *httpESProbe) Indices(ctx context.Context) ([]ESIndex, error) {
	var rows []map[string]*string
	if err := p.get(ctx, "/_cat/indices?format=json&bytes=b&s=store.size:desc&h=index,health,status,pri,rep,docs.count,store.size", &rows); err != nil {
		return nil, err
	}
	out := make([]ESIndex, len(rows))
	for i, row := range rows {
		str := func(k string) string {
			if v := row[k]; v != nil {
				return *v
			}
			return ""
		}
		num := func(k string) int64 {
			n, _ := strconv.ParseInt(str(k), 10, 64)
			return n
		}
		out[i] = ESIndex{
			Name: str("index"), Health: str("health"), Status: str("status"),
			Primaries: num("pri"), Replicas: num("rep"), Docs: num("docs.count"), StoreSize: num("store.size"),
		}
	}
	return out, nil
}

// ESNode 为节点的资源使用情况
type ESNode struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	IP            string   `json:"ip"`
	Roles         []string `json:"roles"`
	HeapUsed      int64    `json:"heapUsed"`
	HeapMax       int64    `json:"heapMax"`
	CPU           float64  `json:"cpu"` // ES 进程的 CPU 占比，-1 表示未知
	DiskTotal     int64    `json:"diskTotal"`
	DiskAvailable int64    `json:"diskAvailable"`
	Uptime        float64  `json:"uptime"` // 秒
}

// ESIndex 为索引的健康状态和大小
type ESIndex struct {
	Name      string `json:"name"`
	Health    string `json:"health"`
	Status    string `json:"status"` // open 或 close
	Primaries int64  `json:"primaries"`
	Replicas  int64  `json:"replicas"`
	Docs      int64  `json:"docs"`      // 主分片上的文档数，不含已删除和嵌套文档
	StoreSize int64  `json:"storeSize"` // 含副本
}

// ESInfo 为 Elasticsearch 集群的基本信息、节点和索引列表，随每次采集刷新
type ESInfo struct {
	Addr         string    `json:"addr"`
	Up           bool      `json:"up"`
	Error        string    `json:"error,omitempty"`
	StatsError   string    `json:"statsError,omitempty"` // 集群、节点或索引统计失败时对应指标暂缺，不影响可用性判断
	ClusterName  string    `json:"clusterName"`
	Version      string    `json:"version"`
	Distribution string    `json:"distribution"` // elasticsearch 或 opensearch
	Status       string    `json:"status"`       // green、yellow、red
	Nodes        []ESNode  `json:"nodes"`
	Indices      []ESIndex `json:"indices"`
	Truncated    bool      `json:"truncated"` // 索引超过 maxESIndices 个，只列出最大的部分
}

// esStatusLevels 把集群健康状态记为数值，便于画趋势和配置告警
var esStatusLevels = map[string]float64{"green": 0, "yellow": 1, "red": 2}

// 节点上单调递增的计数器，两次采样的差值除以间隔得到速率
const (
	esIndexTotal = iota
	esIndexTimeMs
	esQueryTotal
	esQueryTimeMs
	esRejected
	esOldGC
	esCounterCount
)

type esCounters [esCounterCount]float64

func (s esNodeStats) counters() esCounters {
	var c esCounters
	c[esIndexTotal] = s.Indices.Indexing.IndexTotal
	c[esIndexTimeMs] = s.Indices.Indexing.IndexTimeMs
	c[esQueryTotal] = s.Indices.Search.QueryTotal
	c[esQueryTimeMs] = s.Indices.Search.QueryTimeMs
	for _, pool := range s.ThreadPool {
		c[esRejected] += pool.Rejected
	}
	c[esOldGC] = s.JVM.GC.Collectors["old"].Count
	return c
}

type esCollector struct {
	probe ESProbe

	mu       sync.Mutex
	prev     map[string]esCounters // 按节点 ID
	prevTime time.Time
	info     ESInfo
}

func newESCollector(probe ESProbe) *esCollector {
	return &esCollector{probe: probe, info: ESInfo{Addr: probe.Addr()}}
}

func (c *esCollector) latest() ESInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// collect 以集群健康接口作为可用性检查，集群为红色时仍算可用；其他统计失败时只缺少对应字段
func (c *esCollector) collect(ctx context.Context, now time.Time) (*Point, error) {
	info := ESInfo{Addr: c.probe.Addr()}
	p := newPoint(tableES, info.Addr)
	start := time.Now()
	health, err := c.probe.Health(ctx)
	latency := float64(time.Since(start)) / float64(time.Millisecond)
	if err != nil {
		info.Error = err.Error()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.prev, c.prevTime = nil, time.Time{}
		c.info = info
		return p.set("up", 0), err
	}
	info.Up, info.ClusterName, info.Status = true, health.ClusterName, health.Status
	p.set("up", 100).set("latency_ms", latency)
	fillESHealth(p, health)

	var errs []string
	if root, err := c.probe.Root(ctx); err == nil {
		info.Version, info.Distribution = root.Version.Number, root.Version.Distribution
		if info.Distribution == "" {
			info.Distribution = "elasticsearch"
		}
	} else {
		errs = append(errs, err.Error())
	}
	if stats, err := c.probe.ClusterStats(ctx); err == nil {
		p.set("indices", stats.Indices.Count).set("docs", stats.Indices.Docs.Count).set("store_size", stats.Indices.Store.SizeInBytes)
	} else {
		errs = append(errs, err.Error())
	}
	if indices, err := c.probe.Indices(ctx); err == nil {
		if len(indices) > maxESIndices {
			indices, info.Truncated = indices[:maxESIndices], true
		}
		info.Indices = indices
	} else {
		errs = append(errs, err.Error())
	}
	nodes, nodesErr := c.probe.NodeStats(ctx)
	if nodesErr != nil {
		errs = append(errs, nodesErr.Error())
	}
	info.StatsError = strings.Join(errs, "；")

	c.mu.Lock()
	defer c.mu.Unlock()
	if nodesErr != nil {
		c.prev, c.prevTime = nil, time.Time{}
		c.info = info
		return p, nil
	}
	info.Nodes = fillESNodes(p, nodes)
	c.info = info
	cur := make(map[string]esCounters, len(nodes))
	for id, n := range nodes {
		cur[id] = n.counters()
	}
	if c.prev != nil {
		fillESRates(p, c.prev, cur, now.Sub(c.prevTime).Seconds())
	}
	c.prev, c.prevTime = cur, now
	return p, nil
}

func fillESHealth(p *Point, h esHealth) {
	if v, ok := esStatusLevels[h.Status]; ok {
		p.set("status", v)
	}
	p.set("nodes", h.Nodes).set("data_nodes", h.DataNodes).
		set("active_shards", h.ActiveShards).set("active_primary_shards", h.ActivePrimaryShards).
		set("active_shards_pct", h.ActiveShardsPercent).set("relocating_shards", h.RelocatingShards).
		set("initializing_shards", h.InitializingShards).set("unassigned_shards", h.UnassignedShards).
		set("pending_tasks", h.PendingTasks)
}

// fillESNodes 堆内存为全部节点之和；堆使用率、CPU 和磁盘使用率取最高的节点，单个节点吃紧就会影响整个集群
func fillESNodes(p *Point, stats map[string]esNodeStats) []ESNode {
	nodes := make([]ESNode, 0, len(stats))
	var heapUsed, heapMax float64
	heapPct, cpu, diskPct, uptime := -1.0, -1.0, -1.0, -1.0
	for id, s := range stats {
		mem, fs := s.JVM.Mem, s.FS.Total
		nodes = append(nodes, ESNode{
			ID: id, Name: s.Name, IP: s.IP, Roles: s.Roles,
			HeapUsed: int64(mem.HeapUsed), HeapMax: int64(mem.HeapMax), CPU: s.Process.CPU.Percent,
			DiskTotal: int64(fs.Total), DiskAvailable: int64(fs.Available), Uptime: s.JVM.UptimeMs / 1000,
		})
		heapUsed += mem.HeapUsed
		heapMax += mem.HeapMax
		if mem.HeapMax > 0 {
			heapPct = max(heapPct, mem.HeapUsed/mem.HeapMax*100)
		}
		cpu = max(cpu, s.Process.CPU.Percent)
		if fs.Total > 0 {
			diskPct = max(diskPct, (fs.Total-fs.Available)/fs.Total*100)
		}
		uptime = max(uptime, s.JVM.UptimeMs/1000)
	}
	slices.SortFunc(nodes, func(a, b ESNode) int { return strings.Compare(a.Name, b.Name) })
	if len(nodes) == 0 {
		return nodes
	}
	p.set("heap_used", heapUsed).set("heap_max", heapMax)
	for field, v := range map[string]float64{"heap_used_pct": heapPct, "cpu": cpu, "disk_used_pct": diskPct} {
		if v >= 0 {
			p.set(field, clampPercent(v))
		}
	}
	if uptime >= 0 {
		p.set("uptime", uptime)
	}
	return nodes
}

// fillESRates 按节点分别求差再汇总；节点重启后计数器变小，该节点本轮不计入，新加入的节点从下一轮开始计入
func fillESRates(p *Point, prev, cur map[string]esCounters, seconds float64) {
	if seconds <= 0 {
		return
	}
	var sum esCounters
	counted := 0
	for id, b := range cur {
		a, ok := prev[id]
		if !ok || esCounterReset(a, b) {
			continue
		}
		for i := range b {
			sum[i] += b[i] - a[i]
		}
		counted++
	}
	if counted == 0 {
		return
	}
	p.set("index_per_sec", sum[esIndexTotal]/seconds).
		set("search_per_sec", sum[esQueryTotal]/seconds).
		set("rejected_per_sec", sum[esRejected]/seconds).
		set("old_gc_per_min", sum[esOldGC]/seconds*60)
	// 延迟为分片级的平均耗时，窗口内没有请求时不出值
	if sum[esIndexTotal] > 0 {
		p.set("index_latency_ms", sum[esIndexTimeMs]/sum[esIndexTotal])
	}
	if sum[esQueryTotal] > 0 {
		p.set("search_latency_ms", sum[esQueryTimeMs]/sum[esQueryTotal])
	}
}

func esCounterReset(prev, cur esCounters) bool {
	for i := range cur {
		if cur[i] < prev[i] {
			return true
		}
	}
	return false
}
