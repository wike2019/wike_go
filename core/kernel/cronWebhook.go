package kernel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// WebhookMethods 为 Webhook 任务可选的请求方法
var WebhookMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

func ValidWebhookMethod(method string) bool {
	return slices.Contains(WebhookMethods, method)
}

// ValidWebhookURL 只接受带主机名的 http、https 地址
func ValidWebhookURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ParseWebhookHeaders 解析每行一个的「Name: Value」请求头，忽略空行
func ParseWebhookHeaders(text string) (http.Header, error) {
	header := http.Header{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.ContainsAny(name, " \t") {
			return nil, fmt.Errorf("第 %d 行请求头格式应为 Name: Value", i+1)
		}
		header.Add(name, strings.TrimSpace(value))
	}
	return header, nil
}

// RunWebhook 发送请求并返回响应状态行和响应体，响应体超过 MaxScriptOutput 的部分丢弃；
// 有请求体且未指定 Content-Type 时按 JSON 发送。timeout 不大于 0 时不限时，超时或状态码非 2xx 时返回错误
func RunWebhook(method, rawURL, headers, body string, timeout time.Duration) (string, error) {
	if !ValidWebhookMethod(method) {
		return "", fmt.Errorf("不支持的请求方法 %q", method)
	}
	if !ValidWebhookURL(rawURL) {
		return "", fmt.Errorf("无效的请求地址 %q", rawURL)
	}
	header, err := ParseWebhookHeaders(headers)
	if err != nil {
		return "", err
	}

	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var reqBody io.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reqBody)
	if err != nil {
		return "", err
	}
	req.Header = header
	if body != "" && header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("请求超时（超过 %s）", timeout)
		}
		return "", err
	}
	defer resp.Body.Close()
	out := &limitedBuffer{limit: MaxScriptOutput}
	_, err = io.Copy(out, io.LimitReader(resp.Body, MaxScriptOutput+1))
	output := resp.Proto + " " + resp.Status
	if respBody := out.String(); respBody != "" {
		output += "\n\n" + respBody
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return output, fmt.Errorf("请求超时（超过 %s）", timeout)
	case err != nil:
		return output, fmt.Errorf("读取响应失败：%w", err)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return output, fmt.Errorf("响应状态码 %d", resp.StatusCode)
	}
	return output, nil
}
