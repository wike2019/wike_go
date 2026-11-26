package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
)

// vectorRow 为 Milvus 中的一个切片；元数据字段用于检索时过滤
type vectorRow struct {
	ChunkID       uint              `json:"chunk_id"`
	KbID          uint              `json:"kb_id"`
	DocID         uint              `json:"doc_id"`
	Version       int               `json:"version"`
	ChunkType     string            `json:"chunk_type"`
	Tags          []string          `json:"tags"`
	Category      string            `json:"category"`
	AppliesTo     string            `json:"applies_to"`
	EffectiveDate int64             `json:"effective_date"`
	Custom        map[string]string `json:"custom"`
	Vector        []float32         `json:"vector"`
}

type vectorHit struct {
	ChunkID uint
	Score   float64
}

// milvusClient 通过 Milvus 的 RESTful v2 接口读写；每种向量维度一个集合，kb_id 为分区键
type milvusClient struct {
	base     string
	token    string
	database string
	prefix   string
	client   *http.Client

	mu      sync.Mutex
	ensured map[int]bool
}

func newMilvusClient(cfg *viper.Viper, prefix string) (*milvusClient, error) {
	if cfg == nil || !kernel.ComponentEnabled(cfg, "milvus") || cfg.GetString("milvus.address") == "" {
		return nil, nil
	}
	address := cfg.GetString("milvus.address")
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("milvus.address 格式错误：%s", cfg.GetString("milvus.address"))
	}
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), "19530")
	}
	c := &milvusClient{
		base:     strings.TrimRight(u.String(), "/"),
		database: cfg.GetString("milvus.database"),
		prefix:   prefix,
		client:   &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 8}},
		ensured:  map[int]bool{},
	}
	if c.database == "" {
		c.database = "default"
	}
	if user := cfg.GetString("milvus.username"); user != "" {
		c.token = user + ":" + cfg.GetString("milvus.password")
	}
	return c, nil
}

func (c *milvusClient) collection(dim int) string {
	return fmt.Sprintf("%s_d%d", c.prefix, dim)
}

func (c *milvusClient) call(ctx context.Context, path string, body map[string]any, out any) error {
	body["dbName"] = c.database
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 Milvus 失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return fmt.Errorf("读取 Milvus 响应失败：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Milvus %s 返回 HTTP %d：%s", path, resp.StatusCode, truncate(string(data), 200))
	}
	var r struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("Milvus 响应格式错误：%s", truncate(string(data), 200))
	}
	if r.Code != 0 && r.Code != 200 {
		return fmt.Errorf("Milvus %s 失败：%s（%d）", path, r.Message, r.Code)
	}
	if out != nil && len(r.Data) > 0 {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}

// ensureCollection 集合不存在时创建并加载
func (c *milvusClient) ensureCollection(ctx context.Context, dim int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ensured[dim] {
		return nil
	}
	name := c.collection(dim)
	var has struct {
		Has bool `json:"has"`
	}
	if err := c.call(ctx, "/v2/vectordb/collections/has", map[string]any{"collectionName": name}, &has); err != nil {
		return err
	}
	if !has.Has {
		varchar := func(field string, maxLen int) map[string]any {
			return map[string]any{"fieldName": field, "dataType": "VarChar", "elementTypeParams": map[string]any{"max_length": maxLen}}
		}
		schema := map[string]any{
			"autoId":             false,
			"enableDynamicField": false,
			"fields": []map[string]any{
				{"fieldName": "chunk_id", "dataType": "Int64", "isPrimary": true},
				{"fieldName": "kb_id", "dataType": "Int64", "isPartitionKey": true},
				{"fieldName": "doc_id", "dataType": "Int64"},
				{"fieldName": "version", "dataType": "Int64"},
				varchar("chunk_type", 16),
				{"fieldName": "tags", "dataType": "Array", "elementDataType": "VarChar",
					"elementTypeParams": map[string]any{"max_capacity": maxTags, "max_length": 256}},
				varchar("category", 512),
				varchar("applies_to", 512),
				{"fieldName": "effective_date", "dataType": "Int64"},
				{"fieldName": "custom", "dataType": "JSON"},
				{"fieldName": "vector", "dataType": "FloatVector", "elementTypeParams": map[string]any{"dim": strconv.Itoa(dim)}},
			},
		}
		body := map[string]any{
			"collectionName": name,
			"schema":         schema,
			"indexParams": []map[string]any{
				{"fieldName": "vector", "indexName": "vector", "metricType": "COSINE", "indexType": "AUTOINDEX"},
			},
		}
		if err := c.call(ctx, "/v2/vectordb/collections/create", body, nil); err != nil {
			return err
		}
	}
	if err := c.call(ctx, "/v2/vectordb/collections/load", map[string]any{"collectionName": name}, nil); err != nil {
		return err
	}
	c.ensured[dim] = true
	return nil
}

func (c *milvusClient) upsert(ctx context.Context, dim int, rows []vectorRow) error {
	if len(rows) == 0 {
		return nil
	}
	if err := c.ensureCollection(ctx, dim); err != nil {
		return err
	}
	for start := 0; start < len(rows); start += 200 {
		batch := rows[start:min(start+200, len(rows))]
		for i := range batch {
			if batch[i].Tags == nil {
				batch[i].Tags = []string{}
			}
			if batch[i].Custom == nil {
				batch[i].Custom = map[string]string{}
			}
		}
		if err := c.call(ctx, "/v2/vectordb/entities/upsert", map[string]any{"collectionName": c.collection(dim), "data": batch}, nil); err != nil {
			return err
		}
	}
	return nil
}

// vectors 按切片 ID 读取已有向量，用于新版本复用未变化切片的向量
func (c *milvusClient) vectors(ctx context.Context, dim int, ids []uint) (map[uint][]float32, error) {
	out := make(map[uint][]float32, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	if err := c.ensureCollection(ctx, dim); err != nil {
		return nil, err
	}
	for start := 0; start < len(ids); start += 200 {
		batch := ids[start:min(start+200, len(ids))]
		var rows []struct {
			ChunkID uint      `json:"chunk_id"`
			Vector  []float32 `json:"vector"`
		}
		body := map[string]any{
			"collectionName": c.collection(dim),
			"filter":         "chunk_id in " + idList(batch),
			"outputFields":   []string{"chunk_id", "vector"},
			"limit":          len(batch),
		}
		if err := c.call(ctx, "/v2/vectordb/entities/query", body, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if len(r.Vector) == dim {
				out[r.ChunkID] = r.Vector
			}
		}
	}
	return out, nil
}

func (c *milvusClient) deleteWhere(ctx context.Context, dim int, filter string) error {
	if err := c.ensureCollection(ctx, dim); err != nil {
		return err
	}
	return c.call(ctx, "/v2/vectordb/entities/delete", map[string]any{"collectionName": c.collection(dim), "filter": filter}, nil)
}

// search 返回余弦相似度最高的 limit 个切片
func (c *milvusClient) search(ctx context.Context, dim int, vector []float32, filter string, limit int) ([]vectorHit, error) {
	if err := c.ensureCollection(ctx, dim); err != nil {
		return nil, err
	}
	body := map[string]any{
		"collectionName": c.collection(dim),
		"data":           [][]float32{vector},
		"annsField":      "vector",
		"filter":         filter,
		"limit":          limit,
		"outputFields":   []string{"chunk_id"},
		"searchParams":   map[string]any{"metricType": "COSINE"},
	}
	var rows []struct {
		ChunkID  json.Number `json:"chunk_id"`
		ID       json.Number `json:"id"`
		Distance float64     `json:"distance"`
	}
	if err := c.call(ctx, "/v2/vectordb/entities/search", body, &rows); err != nil {
		return nil, err
	}
	hits := make([]vectorHit, 0, len(rows))
	for _, r := range rows {
		idStr := r.ChunkID
		if idStr == "" {
			idStr = r.ID
		}
		id, err := strconv.ParseUint(idStr.String(), 10, 64)
		if err != nil {
			return nil, errors.New("Milvus 返回的切片 ID 无效")
		}
		hits = append(hits, vectorHit{ChunkID: uint(id), Score: r.Distance})
	}
	return hits, nil
}

func idList(ids []uint) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(uint64(id), 10)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// milvusString 把字符串转为 Milvus 过滤表达式中的字面量
func milvusString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}
