package monitor

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// latencyBounds 为延迟直方图各桶的上界（毫秒），最后一个桶收集超过 60 秒的请求
var latencyBounds = []float64{1, 2, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000, 30000, 60000}

const (
	maxRoutes      = 200
	otherRoutes    = "_other"
	unmatchedRoute = "_unmatched"
)

type routeStats struct {
	count, c4xx, c5xx int64
	sumMs, maxMs      float64
	buckets           []int64
}

func newRouteStats() *routeStats {
	return &routeStats{buckets: make([]int64, len(latencyBounds)+1)}
}

func (s *routeStats) observe(status int, ms float64) {
	s.count++
	switch {
	case status >= 500:
		s.c5xx++
	case status >= 400:
		s.c4xx++
	}
	s.sumMs += ms
	s.maxMs = max(s.maxMs, ms)
	s.buckets[sort.SearchFloat64s(latencyBounds, ms)]++
}

// quantile 在命中的桶内线性插值，结果不超过实际最大值
func (s *routeStats) quantile(q float64) float64 {
	if s.count == 0 {
		return 0
	}
	rank := q * float64(s.count)
	var seen int64
	for i, n := range s.buckets {
		if n == 0 {
			continue
		}
		if float64(seen+n) >= rank {
			lower := 0.0
			if i > 0 {
				lower = latencyBounds[i-1]
			}
			upper := s.maxMs
			if i < len(latencyBounds) {
				upper = min(latencyBounds[i], s.maxMs)
			}
			return lower + (upper-lower)*(rank-float64(seen))/float64(n)
		}
		seen += n
	}
	return s.maxMs
}

// RouteStat 为一个路由模板在一个采集周期内的请求统计
type RouteStat struct {
	Route    string  `json:"route"`
	Requests int64   `json:"requests"`
	QPS      float64 `json:"qps"`
	AvgMs    float64 `json:"avgMs"`
	P50      float64 `json:"p50"`
	P95      float64 `json:"p95"`
	P99      float64 `json:"p99"`
	Rate4xx  float64 `json:"rate4xx"`
	Rate5xx  float64 `json:"rate5xx"`
}

// HTTPRecorder 统计各路由的请求量、状态码和延迟，每个采集周期由 Flush 取走并清零；
// 中间件需在依赖注入前注册，因此由 main 创建后同时交给 GlobalUse 和 Monitor
type HTTPRecorder struct {
	enabled atomic.Bool
	mu      sync.Mutex
	routes  map[string]*routeStats
	since   time.Time
}

func NewHTTPRecorder() *HTTPRecorder {
	return &HTTPRecorder{routes: make(map[string]*routeStats), since: time.Now()}
}

// Middleware 需注册在 recover 中间件之前，才能记录到 panic 转换成的 500
func (h *HTTPRecorder) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.enabled.Load() || c.IsWebsocket() {
			c.Next()
			return
		}
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = unmatchedRoute
		}
		h.Observe(route, c.Writer.Status(), time.Since(start))
	}
}

func (h *HTTPRecorder) Observe(route string, status int, d time.Duration) {
	ms := float64(d) / float64(time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.routes[route]
	if !ok {
		if len(h.routes) >= maxRoutes {
			route = otherRoutes
			s = h.routes[route]
		}
		if s == nil {
			s = newRouteStats()
			h.routes[route] = s
		}
	}
	s.observe(status, ms)
}

// Flush 返回上次 Flush 以来的统计并清零，第一项为汇总全部路由的 _all，其余按请求量倒序
func (h *HTTPRecorder) Flush(now time.Time) []RouteStat {
	h.mu.Lock()
	routes, since := h.routes, h.since
	h.routes, h.since = make(map[string]*routeStats), now
	h.mu.Unlock()

	seconds := now.Sub(since).Seconds()
	if seconds <= 0 {
		seconds = 1
	}
	total := newRouteStats()
	out := make([]RouteStat, 0, len(routes)+1)
	for route, s := range routes {
		out = append(out, s.stat(route, seconds))
		total.merge(s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests > out[j].Requests
		}
		return out[i].Route < out[j].Route
	})
	return append([]RouteStat{total.stat(allRoutes, seconds)}, out...)
}

func (s *routeStats) merge(o *routeStats) {
	s.count += o.count
	s.c4xx += o.c4xx
	s.c5xx += o.c5xx
	s.sumMs += o.sumMs
	s.maxMs = max(s.maxMs, o.maxMs)
	for i, n := range o.buckets {
		s.buckets[i] += n
	}
}

func (s *routeStats) stat(route string, seconds float64) RouteStat {
	st := RouteStat{Route: route, Requests: s.count, QPS: float64(s.count) / seconds}
	if s.count > 0 {
		n := float64(s.count)
		st.AvgMs = s.sumMs / n
		st.P50, st.P95, st.P99 = s.quantile(0.5), s.quantile(0.95), s.quantile(0.99)
		st.Rate4xx = float64(s.c4xx) / n * 100
		st.Rate5xx = float64(s.c5xx) / n * 100
	}
	return st
}
