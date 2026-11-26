package knowledge

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
)

// textDoc 为 ES 中的一个切片
type textDoc struct {
	ChunkID       uint              `json:"chunk_id"`
	KbID          uint              `json:"kb_id"`
	DocID         uint              `json:"doc_id"`
	Version       int               `json:"version"`
	ChunkType     string            `json:"chunk_type"`
	DocTitle      string            `json:"doc_title"`
	TitlePath     string            `json:"title_path"`
	Content       string            `json:"content"`
	Tags          []string          `json:"tags"`
	Category      string            `json:"category,omitempty"`
	AppliesTo     string            `json:"applies_to,omitempty"`
	EffectiveDate string            `json:"effective_date,omitempty"`
	Custom        map[string]string `json:"custom,omitempty"`
}

// esClient 通过 HTTP 接口读写 Elasticsearch；索引名为别名，实际索引带 _v1 后缀，便于以后重建映射
type esClient struct {
	base   string
	auth   func(*http.Request)
	alias  string
	client *http.Client

	mu      sync.Mutex
	ensured bool
}

func newESClient(cfg *viper.Viper, alias string) *esClient {
	if cfg == nil || !kernel.ComponentEnabled(cfg, "elasticsearch") || cfg.GetString("elasticsearch.address") == "" {
		return nil
	}
	address := strings.TrimRight(cfg.GetString("elasticsearch.address"), "/")
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	transport := &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 8}
	if cfg.GetBool("elasticsearch.insecure_skip_verify") {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	c := &esClient{
		base:   address,
		alias:  alias,
		client: &http.Client{Timeout: 30 * time.Second, Transport: transport},
		auth:   func(*http.Request) {},
	}
	if key := cfg.GetString("elasticsearch.api_key"); key != "" {
		c.auth = func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+key) }
	} else if user := cfg.GetString("elasticsearch.username"); user != "" {
		pass := cfg.GetString("elasticsearch.password")
		c.auth = func(r *http.Request) { r.SetBasicAuth(user, pass) }
	}
	return c
}

func (c *esClient) do(ctx context.Context, method, path, contentType string, body []byte, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	c.auth(req)
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("连接 Elasticsearch 失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("读取 Elasticsearch 响应失败：%w", err)
	}
	if resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound && method == http.MethodHead {
			return resp.StatusCode, nil
		}
		return resp.StatusCode, fmt.Errorf("Elasticsearch %s %s 返回 HTTP %d：%s", method, path, resp.StatusCode, esError(data))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("Elasticsearch 响应格式错误：%s", truncate(string(data), 200))
		}
	}
	return resp.StatusCode, nil
}

func (c *esClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return err
		}
	}
	_, err := c.do(ctx, method, path, "application/json", raw, out)
	return err
}

func esError(data []byte) string {
	var r struct {
		Error struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &r) == nil && r.Error.Reason != "" {
		return r.Error.Type + "：" + truncate(r.Error.Reason, 200)
	}
	return truncate(string(data), 200)
}

// ensureIndex 别名不存在时创建索引，正文用 IK 分词：写入 ik_max_word 细粒度、查询 ik_smart 粗粒度
func (c *esClient) ensureIndex(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ensured {
		return nil
	}
	status, err := c.do(ctx, http.MethodHead, "/"+c.alias, "", nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		ik := func() map[string]any {
			return map[string]any{"type": "text", "analyzer": "ik_max_word", "search_analyzer": "ik_smart"}
		}
		title := ik()
		title["fields"] = map[string]any{"keyword": map[string]any{"type": "keyword", "ignore_above": 256}}
		body := map[string]any{
			"settings": map[string]any{"number_of_shards": 1, "number_of_replicas": 0},
			"aliases":  map[string]any{c.alias: map[string]any{}},
			"mappings": map[string]any{
				"dynamic": "strict",
				"properties": map[string]any{
					"chunk_id":       map[string]any{"type": "long"},
					"kb_id":          map[string]any{"type": "long"},
					"doc_id":         map[string]any{"type": "long"},
					"version":        map[string]any{"type": "long"},
					"chunk_type":     map[string]any{"type": "keyword"},
					"doc_title":      title,
					"title_path":     ik(),
					"content":        ik(),
					"tags":           map[string]any{"type": "keyword", "fields": map[string]any{"text": ik()}},
					"category":       map[string]any{"type": "keyword"},
					"applies_to":     map[string]any{"type": "keyword"},
					"effective_date": map[string]any{"type": "date", "format": "yyyy-MM-dd"},
					"custom":         map[string]any{"type": "flattened"},
				},
			},
		}
		err := c.doJSON(ctx, http.MethodPut, "/"+c.alias+"_v1", body, nil)
		if err != nil && !strings.Contains(err.Error(), "resource_already_exists_exception") {
			if strings.Contains(err.Error(), "ik_max_word") {
				return errors.New("Elasticsearch 未安装 IK 分词插件（analysis-ik），无法创建知识库索引")
			}
			return err
		}
	}
	c.ensured = true
	return nil
}

// bulkIndex 按切片 ID 写入，重复写入会覆盖，便于失败后重试
func (c *esClient) bulkIndex(ctx context.Context, docs []textDoc) error {
	if len(docs) == 0 {
		return nil
	}
	if err := c.ensureIndex(ctx); err != nil {
		return err
	}
	for start := 0; start < len(docs); start += 200 {
		var buf bytes.Buffer
		for _, d := range docs[start:min(start+200, len(docs))] {
			if d.Tags == nil {
				d.Tags = []string{}
			}
			action, _ := json.Marshal(map[string]any{"index": map[string]any{"_id": strconv.FormatUint(uint64(d.ChunkID), 10)}})
			doc, err := json.Marshal(d)
			if err != nil {
				return err
			}
			buf.Write(action)
			buf.WriteByte('\n')
			buf.Write(doc)
			buf.WriteByte('\n')
		}
		var r struct {
			Errors bool `json:"errors"`
			Items  []map[string]struct {
				Error *struct {
					Reason string `json:"reason"`
				} `json:"error"`
			} `json:"items"`
		}
		if _, err := c.do(ctx, http.MethodPost, "/"+c.alias+"/_bulk?refresh=wait_for", "application/x-ndjson", buf.Bytes(), &r); err != nil {
			return err
		}
		if r.Errors {
			for _, item := range r.Items {
				for _, res := range item {
					if res.Error != nil {
						return fmt.Errorf("写入 Elasticsearch 失败：%s", truncate(res.Error.Reason, 200))
					}
				}
			}
			return errors.New("写入 Elasticsearch 失败")
		}
	}
	return nil
}

func (c *esClient) deleteWhere(ctx context.Context, filter []map[string]any) error {
	if err := c.ensureIndex(ctx); err != nil {
		return err
	}
	body := map[string]any{"query": map[string]any{"bool": map[string]any{"filter": filter}}}
	return c.doJSON(ctx, http.MethodPost, "/"+c.alias+"/_delete_by_query?conflicts=proceed&refresh=true", body, nil)
}

type textHit struct {
	ChunkID uint
	Score   float64
}

// search 用 BM25 检索，minMatch 为查询词最少命中比例（百分比）
func (c *esClient) search(ctx context.Context, query string, filter []map[string]any, limit, minMatch int) ([]textHit, error) {
	if err := c.ensureIndex(ctx); err != nil {
		return nil, err
	}
	body := map[string]any{
		"size":    limit,
		"_source": []string{"chunk_id"},
		"query": map[string]any{"bool": map[string]any{
			"must": []map[string]any{{"multi_match": map[string]any{
				"query":                query,
				"fields":               []string{"content", "title_path^2", "doc_title^2", "tags.text^2"},
				"minimum_should_match": strconv.Itoa(minMatch) + "%",
			}}},
			"filter": filter,
		}},
	}
	var r struct {
		Hits struct {
			Hits []struct {
				Score  float64 `json:"_score"`
				Source struct {
					ChunkID uint `json:"chunk_id"`
				} `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/"+c.alias+"/_search", body, &r); err != nil {
		return nil, err
	}
	out := make([]textHit, 0, len(r.Hits.Hits))
	for _, h := range r.Hits.Hits {
		out = append(out, textHit{ChunkID: h.Source.ChunkID, Score: h.Score})
	}
	return out, nil
}
