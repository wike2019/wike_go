package monitor

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"time"
)

// Sample 为时间窗口的聚合值，序列化为 [毫秒时间戳, 值]，值为 null 表示该窗口无数据
type Sample struct {
	T int64
	V *float64
}

func (s Sample) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{s.T, s.V})
}

func (s *Sample) UnmarshalJSON(b []byte) error {
	var raw [2]*float64
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if raw[0] != nil {
		s.T = int64(*raw[0])
	}
	s.V = raw[1]
	return nil
}

// Series 为一条序列，Name 为 Metric.SeriesTag 对应的标签值，单序列指标为空
type Series struct {
	Name string   `json:"name"`
	Data []Sample `json:"data"`
}

// SeriesResult 为一个指标在查询时间范围内的全部序列
type SeriesResult struct {
	Metric string   `json:"metric"`
	Step   int64    `json:"step"`   // 聚合窗口，秒
	Source string   `json:"source"` // tdengine 或 memory
	Series []Series `json:"series"`
}

// Query 为一次时序查询，From/To 已对齐到 Step
type Query struct {
	Metric *Metric
	Host   string
	From   time.Time
	To     time.Time
	Step   time.Duration
}

// 聚合窗口候选值，按时间跨度选择使每条序列约有 targetPoints 个点的最小窗口
var stepChoices = []time.Duration{
	15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
	15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

const (
	targetPoints = 300
	maxSeries    = 64
)

// chooseStep 返回不小于采集周期的窗口：15 分钟、1 小时约为采集周期，24 小时为 5 分钟，7 天为 1 小时
func chooseStep(span, interval time.Duration) time.Duration {
	want := max(span/targetPoints, interval)
	for _, s := range stepChoices {
		if s >= want {
			return s
		}
	}
	return stepChoices[len(stepChoices)-1]
}

// alignRange 把起止时间对齐到窗口边界，保证与 TDengine INTERVAL 的窗口划分一致
func alignRange(from, to time.Time, step time.Duration) (time.Time, time.Time) {
	ms := step.Milliseconds()
	f := from.UnixMilli() / ms * ms
	t := (to.UnixMilli() + ms - 1) / ms * ms
	return time.UnixMilli(f), time.UnixMilli(t)
}

// aggregateSnapshots 在内存中按窗口聚合，语义与 TDengine 的 INTERVAL + FILL(NULL) 一致
func aggregateSnapshots(q Query, snaps []Snapshot) []Series {
	ms := q.Step.Milliseconds()
	windows := int((q.To.UnixMilli() - q.From.UnixMilli()) / ms)
	type acc struct {
		sum, max []float64
		n        []int
	}
	bySeries := make(map[string]*acc)
	for _, s := range snaps {
		w := int((s.Time.UnixMilli() - q.From.UnixMilli()) / ms)
		if w < 0 || w >= windows {
			continue
		}
		for _, sv := range q.Metric.Values(s) {
			if sv.Value == nil {
				continue
			}
			a := bySeries[sv.Series]
			if a == nil {
				if len(bySeries) >= maxSeries {
					continue
				}
				a = &acc{sum: make([]float64, windows), max: make([]float64, windows), n: make([]int, windows)}
				bySeries[sv.Series] = a
			}
			v := *sv.Value
			if a.n[w] == 0 || v > a.max[w] {
				a.max[w] = v
			}
			a.sum[w] += v
			a.n[w]++
		}
	}
	out := make([]Series, 0, len(bySeries))
	for name, a := range bySeries {
		data := make([]Sample, windows)
		for w := range data {
			data[w].T = q.From.UnixMilli() + int64(w)*ms
			if a.n[w] == 0 {
				continue
			}
			v := a.sum[w] / float64(a.n[w])
			if q.Metric.agg == "MAX" {
				v = a.max[w]
			}
			data[w].V = &v
		}
		out = append(out, Series{Name: name, Data: data})
	}
	sortSeries(out)
	return out
}

func sortSeries(s []Series) {
	sort.Slice(s, func(i, j int) bool { return seriesLess(s[i].Name, s[j].Name) })
}

// formatFloat 把数值格式化为 SQL 字面量，NaN 和无穷写为 NULL
func formatFloat(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "NULL"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}
