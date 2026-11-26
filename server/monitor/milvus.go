package monitor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
)

const (
	defaultMilvusPort        = "19530"
	defaultMilvusMetricsPort = "9091"
	defaultMilvusDatabase    = "default"
	// maxMilvusCollections 限制每轮查询行数和加载状态的集合数，每个集合需要两次请求
	maxMilvusCollections = 100
	maxMilvusResponse    = 8 << 20
	maxMilvusMetrics     = 64 << 20
)

// MilvusProbe 为 Milvus 监控用到的请求，便于测试替换
type MilvusProbe interface {
	Addr() string
	MetricsAddr() string
	// Database 为配置的库，同时用于可用性检查
	Database() string
	Databases(ctx context.Context) ([]string, error)
	Collections(ctx context.Context, db string) ([]string, error)
	Collection(ctx context.Context, db, name string) (MilvusCollection, error)
	// Metrics 返回 Prometheus 文本格式的指标
	Metrics(ctx context.Context) (io.ReadCloser, error)
}

// MilvusCollection 为集合的行数和加载状态
type MilvusCollection struct {
	Database     string `json:"database"`
	Name         string `json:"name"`
	Rows         int64  `json:"rows"`      // Milvus 只统计已 flush 的数据，刚写入的行不计入
	LoadState    string `json:"loadState"` // LoadStateLoaded、LoadStateLoading、LoadStateNotLoad
	LoadProgress int64  `json:"loadProgress"`
	Error        string `json:"error,omitempty"`
}

type httpMilvusProbe struct {
	client      *http.Client
	transport   *http.Transport
	base        string
	addr        string
	metricsURL  string
	metricsAddr string
	token       string
	database    string
}

// OpenMilvusProbe 按配置项 milvus 和 monitor.milvus 创建探针，只解析地址不建立连接；未配置 milvus.address 时返回 nil
func OpenMilvusProbe(cfg *viper.Viper) (MilvusProbe, io.Closer, error) {
	address := cfg.GetString("milvus.address")
	if address == "" {
		return nil, nil, nil
	}
	base, err := serviceURL(address, defaultMilvusPort)
	if err != nil {
		return nil, nil, err
	}
	metricsAddress := cfg.GetString("monitor.milvus.metrics_address")
	if metricsAddress == "" {
		metricsAddress = net.JoinHostPort(base.Hostname(), defaultMilvusMetricsPort)
	}
	metrics, err := serviceURL(metricsAddress, defaultMilvusMetricsPort)
	if err != nil {
		return nil, nil, err
	}
	metrics.Path = "/metrics"
	database := cfg.GetString("milvus.database")
	if database == "" {
		database = defaultMilvusDatabase
	}
	var token string
	if user := cfg.GetString("milvus.username"); user != "" {
		token = user + ":" + cfg.GetString("milvus.password")
	}
	// 不走环境变量中的代理，内网地址经代理转发通常不可达
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: gaugeTimeout}).DialContext,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     time.Minute,
	}
	p := &httpMilvusProbe{
		client:      &http.Client{Transport: transport},
		transport:   transport,
		base:        base.String(),
		addr:        base.Host,
		metricsURL:  metrics.String(),
		metricsAddr: metrics.Host,
		token:       token,
		database:    database,
	}
	return p, p, nil
}

// serviceURL 接受 host:port 或完整 URL，缺少端口时补上默认端口
func serviceURL(address, defaultPort string) (*url.URL, error) {
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("地址缺少主机：%s", address)
	}
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), defaultPort)
	}
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	return u, nil
}

func (p *httpMilvusProbe) Addr() string { return p.addr }

func (p *httpMilvusProbe) MetricsAddr() string { return p.metricsAddr }

func (p *httpMilvusProbe) Database() string { return p.database }

func (p *httpMilvusProbe) Close() error {
	p.transport.CloseIdleConnections()
	return nil
}

// call 调用 REST v2 接口；失败时 HTTP 状态码通常仍为 200，由响应中非 0 的 code 表示
func (p *httpMilvusProbe) call(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	var r struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxMilvusResponse)).Decode(&r); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if r.Code != 0 && r.Code != http.StatusOK {
		return fmt.Errorf("%s: %s (code %d)", path, r.Message, r.Code)
	}
	if out == nil || len(r.Data) == 0 || string(r.Data) == "null" {
		return nil
	}
	return json.Unmarshal(r.Data, out)
}

func (p *httpMilvusProbe) Databases(ctx context.Context) ([]string, error) {
	var dbs []string
	err := p.call(ctx, "/v2/vectordb/databases/list", struct{}{}, &dbs)
	return dbs, err
}

func (p *httpMilvusProbe) Collections(ctx context.Context, db string) ([]string, error) {
	var names []string
	err := p.call(ctx, "/v2/vectordb/collections/list", map[string]string{"dbName": db}, &names)
	return names, err
}

func (p *httpMilvusProbe) Collection(ctx context.Context, db, name string) (MilvusCollection, error) {
	c := MilvusCollection{Database: db, Name: name}
	body := map[string]string{"dbName": db, "collectionName": name}
	var stats struct {
		RowCount int64 `json:"rowCount"`
	}
	if err := p.call(ctx, "/v2/vectordb/collections/get_stats", body, &stats); err != nil {
		return c, err
	}
	var load struct {
		LoadState    string `json:"loadState"`
		LoadProgress int64  `json:"loadProgress"`
	}
	if err := p.call(ctx, "/v2/vectordb/collections/get_load_state", body, &load); err != nil {
		return c, err
	}
	c.Rows, c.LoadState, c.LoadProgress = stats.RowCount, load.LoadState, load.LoadProgress
	return c, nil
}

func (p *httpMilvusProbe) Metrics(ctx context.Context) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.metricsURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET /metrics: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// MilvusInfo 为 Milvus 的基本信息和集合列表，随每次采集刷新
type MilvusInfo struct {
	Addr         string             `json:"addr"`
	MetricsAddr  string             `json:"metricsAddr"`
	Database     string             `json:"database"`
	Up           bool               `json:"up"`
	Error        string             `json:"error,omitempty"`
	MetricsError string             `json:"metricsError,omitempty"` // 指标端口不可用时缺少吞吐、延迟和资源指标，不影响可用性判断
	Version      string             `json:"version"`
	Databases    []string           `json:"databases"`
	Collections  []MilvusCollection `json:"collections"`
	Truncated    bool               `json:"truncated"` // 集合超过 maxMilvusCollections 个，只列出前面的部分
}

type milvusCollector struct {
	probe MilvusProbe

	mu       sync.Mutex
	prev     map[string]float64
	prevTime time.Time
	info     MilvusInfo
}

func newMilvusCollector(probe MilvusProbe) *milvusCollector {
	return &milvusCollector{probe: probe, info: MilvusInfo{Addr: probe.Addr(), MetricsAddr: probe.MetricsAddr(), Database: probe.Database()}}
}

func (c *milvusCollector) latest() MilvusInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// collect 以列出配置库的集合作为可用性检查；/metrics 不可用时只缺少对应字段，不记为不可用
func (c *milvusCollector) collect(ctx context.Context, now time.Time) (*Point, error) {
	info := MilvusInfo{Addr: c.probe.Addr(), MetricsAddr: c.probe.MetricsAddr(), Database: c.probe.Database()}
	p := newPoint(tableMilvus, info.Addr)
	start := time.Now()
	names, err := c.probe.Collections(ctx, info.Database)
	latency := float64(time.Since(start)) / float64(time.Millisecond)
	if err != nil {
		info.Error = err.Error()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.prev, c.prevTime = nil, time.Time{}
		c.info = info
		return p.set("up", 0), err
	}
	info.Up = true
	p.set("up", 100).set("latency_ms", latency)
	c.collectCollections(ctx, p, &info, names)

	var cur map[string]float64
	var gauges map[string]float64
	body, err := c.probe.Metrics(ctx)
	if err == nil {
		cur, gauges, info.Version, err = parseMilvusMetrics(body)
		body.Close()
	}
	if err != nil {
		info.MetricsError = err.Error()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.info = info
	if err != nil {
		c.prev, c.prevTime = nil, time.Time{}
		return p, nil
	}
	if v, ok := gauges["rss"]; ok {
		p.set("rss", v)
	}
	if v, ok := gauges["start_time"]; ok && v > 0 {
		p.set("uptime", max(0, float64(now.Unix())-v))
	}
	if c.prev != nil {
		fillMilvusRates(p, c.prev, cur, now.Sub(c.prevTime).Seconds())
	}
	c.prev, c.prevTime = cur, now
	return p, nil
}

// collectCollections 列出全部库的集合；旧版本没有 databases/list 接口时只统计配置的库
func (c *milvusCollector) collectCollections(ctx context.Context, p *Point, info *MilvusInfo, names []string) {
	dbs, err := c.probe.Databases(ctx)
	if err != nil || len(dbs) == 0 {
		dbs = []string{info.Database}
	} else if !slices.Contains(dbs, info.Database) {
		dbs = append(dbs, info.Database)
	}
	info.Databases = dbs
	var all []MilvusCollection
	complete := true
	for _, db := range dbs {
		list := names
		if db != info.Database {
			if list, err = c.probe.Collections(ctx, db); err != nil {
				complete = false
				continue
			}
		}
		slices.Sort(list)
		for _, name := range list {
			all = append(all, MilvusCollection{Database: db, Name: name})
		}
	}
	p.set("databases", float64(len(dbs)))
	if complete {
		p.set("collections", float64(len(all)))
	}
	if len(all) > maxMilvusCollections {
		all, info.Truncated = all[:maxMilvusCollections], true
	}
	var rows, loaded float64
	for i, col := range all {
		detail, err := c.probe.Collection(ctx, col.Database, col.Name)
		if err != nil {
			complete = false
			all[i].Error = err.Error()
			continue
		}
		all[i] = detail
		rows += float64(detail.Rows)
		if detail.LoadState == "LoadStateLoaded" {
			loaded++
		}
	}
	info.Collections = all
	// 部分集合查询失败时不出值，避免趋势图上出现假的下跌
	if complete && !info.Truncated {
		p.set("rows", rows).set("loaded_collections", loaded)
	}
}

// parseMilvusMetrics 汇总 Prometheus 文本格式中用到的指标，同名的多条序列求和；
// 返回单调递增的计数器（两次采样的差值除以间隔得到速率）、瞬时值和版本号
func parseMilvusMetrics(r io.Reader) (counters, gauges map[string]float64, version string, err error) {
	counters = make(map[string]float64)
	gauges = make(map[string]float64, 2)
	add := func(key string, v float64) { counters[key] += v }
	scanner := bufio.NewScanner(io.LimitReader(r, maxMilvusMetrics))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "milvus_") && !strings.HasPrefix(line, "process_") {
			continue
		}
		name, labels, v, ok := parsePromLine(line)
		if !ok {
			continue
		}
		switch name {
		case "milvus_proxy_req_count":
			// 每个请求先计入 total，结束时再计入 success、fail 等状态
			switch labels["status"] {
			case "total":
				switch labels["function_name"] {
				case "Search", "HybridSearch":
					add("search_req", v)
				case "Query":
					add("query_req", v)
				case "Insert", "Upsert", "Delete":
					add("write_req", v)
				}
			case "fail", "rejected":
				add("fail_req", v)
			}
		case "milvus_proxy_search_vectors_count":
			add("search_vectors", v)
		case "milvus_proxy_insert_vectors_count", "milvus_proxy_upsert_vectors_count":
			add("insert_vectors", v)
		case "milvus_proxy_sq_latency_sum", "milvus_proxy_sq_latency_count":
			kind := ""
			switch labels["query_type"] {
			case "search", "hybrid_search":
				kind = "search"
			case "query":
				kind = "query"
			}
			if kind != "" {
				add(kind+"_lat"+name[strings.LastIndexByte(name, '_'):], v)
			}
		case "milvus_proxy_mutation_latency_sum", "milvus_proxy_mutation_latency_count":
			add("mutation_lat"+name[strings.LastIndexByte(name, '_'):], v)
		case "milvus_proxy_receive_bytes_count":
			add("net_in", v)
		case "milvus_proxy_send_bytes_count":
			add("net_out", v)
		case "process_cpu_seconds_total":
			add("cpu_seconds", v)
		case "process_resident_memory_bytes":
			gauges["rss"] = v
		case "process_start_time_seconds":
			gauges["start_time"] = v
		case "milvus_build_info":
			version = labels["version"]
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, "", err
	}
	if len(counters) == 0 && len(gauges) == 0 {
		return nil, nil, "", errors.New("/metrics 中没有 Milvus 指标，请确认 monitor.milvus.metrics_address 指向 Milvus 的 9091 端口")
	}
	return counters, gauges, version, nil
}

// parsePromLine 解析 `name{k="v",...} value [timestamp]` 格式的一行
func parsePromLine(line string) (string, map[string]string, float64, bool) {
	i := strings.IndexAny(line, "{ ")
	if i <= 0 {
		return "", nil, 0, false
	}
	name, rest := line[:i], line[i:]
	var labels map[string]string
	if rest[0] == '{' {
		var ok bool
		if labels, rest, ok = parsePromLabels(rest[1:]); !ok {
			return "", nil, 0, false
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", nil, 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "", nil, 0, false
	}
	return name, labels, v, true
}

// parsePromLabels 解析到右花括号为止，标签值中的 \\、\" 和 \n 按转义处理
func parsePromLabels(s string) (map[string]string, string, bool) {
	labels := make(map[string]string)
	for {
		s = strings.TrimLeft(s, " ,")
		if s == "" {
			return nil, "", false
		}
		if s[0] == '}' {
			return labels, s[1:], true
		}
		eq := strings.IndexByte(s, '=')
		if eq <= 0 || eq+1 >= len(s) || s[eq+1] != '"' {
			return nil, "", false
		}
		key := strings.TrimSpace(s[:eq])
		s = s[eq+2:]
		var sb strings.Builder
		end := -1
		for i := 0; i < len(s) && end < 0; i++ {
			switch c := s[i]; {
			case c == '\\' && i+1 < len(s):
				i++
				if s[i] == 'n' {
					sb.WriteByte('\n')
				} else {
					sb.WriteByte(s[i])
				}
			case c == '"':
				end = i
			default:
				sb.WriteByte(c)
			}
		}
		if end < 0 {
			return nil, "", false
		}
		labels[key] = sb.String()
		s = s[end+1:]
	}
}

// fillMilvusRates 计数器变小说明 Milvus 重启过，该字段本轮不出值
func fillMilvusRates(p *Point, prev, cur map[string]float64, seconds float64) {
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
		"search_qps":             "search_req",
		"query_qps":              "query_req",
		"write_qps":              "write_req",
		"fail_per_sec":           "fail_req",
		"search_vectors_per_sec": "search_vectors",
		"insert_vectors_per_sec": "insert_vectors",
		"net_in_bps":             "net_in",
		"net_out_bps":            "net_out",
	} {
		if d, ok := delta(key); ok {
			p.set(field, d/seconds)
		}
	}
	if d, ok := delta("cpu_seconds"); ok {
		p.set("cpu", d/seconds*100)
	}
	// 延迟直方图以毫秒为单位，窗口内没有请求时不出值
	for field, prefix := range map[string]string{
		"search_latency_ms":   "search_lat",
		"query_latency_ms":    "query_lat",
		"mutation_latency_ms": "mutation_lat",
	} {
		sum, ok1 := delta(prefix + "_sum")
		count, ok2 := delta(prefix + "_count")
		if ok1 && ok2 && count > 0 {
			p.set(field, sum/count)
		}
	}
}
