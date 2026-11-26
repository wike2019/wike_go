package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/wike2019/server/model"
)

// Timeout 为一次调用的总时长上限，ctx 更早结束时以 ctx 为准
var Timeout = 60 * time.Second

// maxResponseSize 限制响应体大小，批量生成向量时响应较大
const maxResponseSize = 64 << 20

var client = &http.Client{}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Parts 不为空时按图文混合内容发送，忽略 Content
	Parts []ContentPart `json:"-"`
}

// ContentPart 为 OpenAI 多模态消息的一段内容，Type 为 text 或 image_url
type ContentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ImageURL 的 URL 可以是 http(s) 地址，也可以是 data:image/png;base64,... 形式的内联图片
type ImageURL struct {
	URL string `json:"url"`
}

func (m Message) MarshalJSON() ([]byte, error) {
	if len(m.Parts) == 0 {
		return json.Marshal(struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{m.Role, m.Content})
	}
	return json.Marshal(struct {
		Role    string        `json:"role"`
		Content []ContentPart `json:"content"`
	}{m.Role, m.Parts})
}

// Describe 调用视觉模型的 /chat/completions，让模型按 prompt 描述一张图片
func Describe(ctx context.Context, cfg model.AIModelConfig, prompt, imageURL string) (string, error) {
	if !cfg.Configured() {
		return "", errors.New("未配置视觉模型")
	}
	msg := Message{Role: "user", Parts: []ContentPart{
		{Type: "image_url", ImageURL: &ImageURL{URL: imageURL}},
		{Type: "text", Text: prompt},
	}}
	return Chat(ctx, cfg, []Message{msg})
}

// RerankResult 的 Index 为文档在输入中的下标，Score 越大越相关
type RerankResult struct {
	Index int     `json:"index"`
	Score float64 `json:"score"`
}

// dashscopeRerankPath 为阿里云百炼的原生重排序接口路径，它没有兼容 OpenAI 的重排序地址；
// 公共域名和业务空间专属域名（*.maas.aliyuncs.com）都使用这个路径
const dashscopeRerankPath = "/api/v1/services/rerank/text-rerank/text-rerank"

// Rerank 按相关度从高到低返回 topN 个结果。接口地址为百炼原生重排序接口（或填百炼的兼容地址，自动换成原生接口）时
// 使用百炼的请求格式，否则向 BaseURL/rerank 发送 Jina、Cohere、vLLM、TEI 通用的格式；地址已以 /rerank 或 /reranks 结尾时直接使用
func Rerank(ctx context.Context, cfg model.AIModelConfig, query string, documents []string, topN int) ([]RerankResult, error) {
	if !cfg.Configured() {
		return nil, errors.New("未配置重排序模型")
	}
	if len(documents) == 0 {
		return nil, nil
	}
	if topN <= 0 || topN > len(documents) {
		topN = len(documents)
	}
	var body map[string]any
	endpoint := rerankEndpoint(cfg.BaseURL)
	if strings.Contains(endpoint, "/services/rerank/") {
		body = map[string]any{
			"model":      cfg.Model,
			"input":      map[string]any{"query": query, "documents": documents},
			"parameters": map[string]any{"top_n": topN, "return_documents": false},
		}
	} else {
		body = map[string]any{"model": cfg.Model, "query": query, "documents": documents, "top_n": topN, "return_documents": false}
	}
	type item struct {
		Index          int      `json:"index"`
		RelevanceScore *float64 `json:"relevance_score"`
		Score          *float64 `json:"score"`
	}
	var resp struct {
		Results []item `json:"results"`
		Output  struct {
			Results []item `json:"results"`
		} `json:"output"`
	}
	full := cfg
	full.BaseURL = endpoint
	if err := post(ctx, full, "", body, &resp); err != nil {
		return nil, err
	}
	items := resp.Results
	if len(items) == 0 {
		items = resp.Output.Results
	}
	out := make([]RerankResult, 0, len(items))
	seen := make(map[int]bool, len(items))
	for _, it := range items {
		score := it.RelevanceScore
		if score == nil {
			score = it.Score
		}
		if it.Index < 0 || it.Index >= len(documents) || seen[it.Index] || score == nil {
			return nil, errors.New("重排序模型返回的数据无效")
		}
		seen[it.Index] = true
		out = append(out, RerankResult{Index: it.Index, Score: *score})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
}

func rerankEndpoint(base string) string {
	lower := strings.ToLower(base)
	switch {
	case strings.Contains(lower, "/services/rerank/"), strings.HasSuffix(lower, "/rerank"), strings.HasSuffix(lower, "/reranks"):
		return base
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".aliyuncs.com") {
		return u.Scheme + "://" + u.Host + dashscopeRerankPath
	}
	return base + "/rerank"
}

// EmbedBatch 按 batch 条一组调用 Embed，适合一次生成大量向量；百炼等服务限制单次输入条数
func EmbedBatch(ctx context.Context, cfg model.AIEmbeddingConfig, inputs []string, batch int) ([][]float32, error) {
	if batch <= 0 {
		batch = 10
	}
	out := make([][]float32, 0, len(inputs))
	for start := 0; start < len(inputs); start += batch {
		end := min(start+batch, len(inputs))
		vectors, err := Embed(ctx, cfg, inputs[start:end])
		if err != nil {
			return nil, err
		}
		if len(out) > 0 && len(vectors[0]) != len(out[0]) {
			return nil, errors.New("模型返回的向量维度不一致")
		}
		out = append(out, vectors...)
	}
	return out, nil
}

// Chat 调用查询模型的 /chat/completions，返回第一条回复的内容
func Chat(ctx context.Context, cfg model.AIModelConfig, messages []Message) (string, error) {
	if !cfg.Configured() {
		return "", errors.New("未配置查询模型")
	}
	var resp struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
	}
	if err := post(ctx, cfg, "/chat/completions", map[string]any{"model": cfg.Model, "messages": messages}, &resp); err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("模型未返回任何回复")
	}
	return resp.Choices[0].Message.Content, nil
}

// Embed 调用嵌入模型的 /embeddings，按输入顺序返回向量
func Embed(ctx context.Context, cfg model.AIEmbeddingConfig, inputs []string) ([][]float32, error) {
	if !cfg.Configured() {
		return nil, errors.New("未配置嵌入模型")
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	body := map[string]any{"model": cfg.Model, "input": inputs}
	if cfg.Dimensions > 0 {
		body["dimensions"] = cfg.Dimensions
	}
	var resp struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := post(ctx, cfg.AIModelConfig, "/embeddings", body, &resp); err != nil {
		return nil, err
	}
	if len(resp.Data) != len(inputs) {
		return nil, fmt.Errorf("模型返回的向量数量（%d）与输入数量（%d）不一致", len(resp.Data), len(inputs))
	}
	vectors := make([][]float32, len(inputs))
	for _, d := range resp.Data {
		if d.Index < 0 || d.Index >= len(inputs) || vectors[d.Index] != nil || len(d.Embedding) == 0 {
			return nil, errors.New("模型返回的向量数据无效")
		}
		if len(d.Embedding) != len(resp.Data[0].Embedding) {
			return nil, errors.New("模型返回的向量维度不一致")
		}
		vectors[d.Index] = d.Embedding
	}
	if cfg.Dimensions > 0 && len(vectors[0]) != cfg.Dimensions {
		return nil, fmt.Errorf("模型返回的向量维度为%d，与配置的%d不一致", len(vectors[0]), cfg.Dimensions)
	}
	return vectors, nil
}

func post(ctx context.Context, cfg model.AIModelConfig, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("接口地址无效：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("请求模型服务超时")
		}
		return fmt.Errorf("请求模型服务失败：%w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return fmt.Errorf("读取模型服务响应失败：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("模型服务返回 %s：%s", resp.Status, errorMessage(data))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("模型服务响应格式错误，请确认接口地址兼容 OpenAI：%s", snippet(string(data)))
	}
	return nil
}

// errorMessage 提取 OpenAI 风格的错误信息 {"error":{"message":...}}，也兼容 {"error":"..."} 和 {"message":"..."}
func errorMessage(data []byte) string {
	var body struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(data, &body) == nil {
		var detail struct {
			Message string `json:"message"`
		}
		var text string
		switch {
		case json.Unmarshal(body.Error, &detail) == nil && detail.Message != "":
			return snippet(detail.Message)
		case json.Unmarshal(body.Error, &text) == nil && text != "":
			return snippet(text)
		case body.Message != "":
			return snippet(body.Message)
		}
	}
	return snippet(string(data))
}

func snippet(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
