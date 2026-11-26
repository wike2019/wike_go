package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wike2019/server/model"
)

// StreamTimeout 为调用方未设置截止时间时，一次流式回复的默认上限
const StreamTimeout = 5 * time.Minute

// Delta 是模型流式输出的一小段。思考模型和普通模型分别填写 Reasoning、Content
type Delta struct {
	Content   string
	Reasoning string
	Finished  bool
}

// Stream 调用查询模型的 /chat/completions（stream=true），按输出顺序回调 emit。
// 兼容只返回一整段 JSON、而不是 SSE 的服务。ctx 取消或超时时停止读取。
func Stream(ctx context.Context, cfg model.AIModelConfig, messages []Message, emit func(Delta) error) error {
	if !cfg.Configured() {
		return errors.New("未配置查询模型")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, StreamTimeout)
		defer cancel()
	}
	raw, err := json.Marshal(map[string]any{"model": cfg.Model, "messages": messages, "stream": true})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("接口地址无效：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return context.DeadlineExceeded
		}
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		return fmt.Errorf("请求模型服务失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if readErr != nil {
			return fmt.Errorf("读取模型服务响应失败：%w", readErr)
		}
		return fmt.Errorf("模型服务返回 %s：%s", resp.Status, errorMessage(data))
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if readErr != nil {
			return fmt.Errorf("读取模型服务响应失败：%w", readErr)
		}
		delta, parseErr := parseStreamDelta(data)
		if parseErr != nil {
			return parseErr
		}
		if delta.Content == "" && delta.Reasoning == "" {
			return errors.New("模型未返回任何回复")
		}
		return emit(delta)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	finished := false
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := strings.TrimSpace(scanner.Text())
		payload, ok := streamPayload(line)
		if !ok {
			continue
		}
		if payload == "[DONE]" {
			return nil
		}
		delta, parseErr := parseStreamDelta([]byte(payload))
		if parseErr != nil {
			return parseErr
		}
		finished = finished || delta.Finished
		if delta.Content == "" && delta.Reasoning == "" {
			continue
		}
		if err := emit(delta); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return fmt.Errorf("读取模型服务响应失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !finished {
		return errors.New("模型响应提前结束，未收到完成标记")
	}
	return nil
}

// streamPayload 取出一行 SSE 的 data，也接受服务端直接写来的一行 JSON
func streamPayload(line string) (string, bool) {
	switch {
	case line == "" || strings.HasPrefix(line, ":"):
		return "", false
	case strings.HasPrefix(line, "data:"):
		return strings.TrimSpace(strings.TrimPrefix(line, "data:")), true
	case strings.HasPrefix(line, "{"):
		return line, true
	default:
		return "", false
	}
}

func parseStreamDelta(raw []byte) (Delta, error) {
	var chunk struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			FinishReason *string `json:"finish_reason"`
			Delta        struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
			} `json:"delta"`
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &chunk); err != nil {
		return Delta{}, fmt.Errorf("模型服务响应格式错误：%s", snippet(string(raw)))
	}
	if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
		return Delta{}, errors.New(errorMessage(raw))
	}
	if len(chunk.Choices) == 0 {
		return Delta{}, nil
	}
	choice := chunk.Choices[0]
	delta := Delta{Content: choice.Delta.Content, Reasoning: choice.Delta.ReasoningContent, Finished: choice.FinishReason != nil && *choice.FinishReason != ""}
	if delta.Reasoning == "" {
		delta.Reasoning = choice.Delta.Reasoning
	}
	if delta.Content == "" {
		delta.Content = choice.Message.Content
	}
	if delta.Reasoning == "" {
		delta.Reasoning = choice.Message.ReasoningContent
	}
	return delta, nil
}
