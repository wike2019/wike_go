package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	defaultHTTPTimeout = 10
	maxHTTPResponse    = 1 << 20
	maxHTTPRedirects   = 3
)

var errBlockedAddr = errors.New("目标地址属于内网、本机或保留地址，已被拦截；如确需访问请在配置 workflow.http_allow_hosts 中放行")

// httpRunner 执行 HTTP 节点。每次建立连接前都检查实际解析出的 IP，防止借助 DNS 或跳转访问内网；
// allowHosts 中的主机名、IP 或网段不受此限制
type httpRunner struct {
	allowNames []string
	allowNets  []netip.Prefix
	client     *http.Client
}

func newHTTPRunner(allowHosts []string) *httpRunner {
	r := &httpRunner{}
	for _, h := range allowHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if p, err := netip.ParsePrefix(h); err == nil {
			r.allowNets = append(r.allowNets, p)
		} else if a, err := netip.ParseAddr(h); err == nil {
			r.allowNets = append(r.allowNets, netip.PrefixFrom(a, a.BitLen()))
		} else {
			r.allowNames = append(r.allowNames, h)
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			allowName := slices.Contains(r.allowNames, strings.ToLower(host))
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if allowName || r.allowedIP(ip.Unmap()) {
					return dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
				}
			}
			return nil, errBlockedAddr
		},
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: maxHTTPTimeout * time.Second,
	}
	r.client = &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxHTTPRedirects {
			return errors.New("跳转次数过多")
		}
		return nil
	}}
	return r
}

func (r *httpRunner) allowedIP(ip netip.Addr) bool {
	for _, p := range r.allowNets {
		if p.Contains(ip) {
			return true
		}
	}
	return isPublicIP(ip)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func isPublicIP(ip netip.Addr) bool {
	return ip.IsValid() && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsUnspecified() && !ip.IsMulticast() && !ip.IsInterfaceLocalMulticast() && !cgnat.Contains(ip)
}

// fillTemplate 把 {{name}} 替换为表单字段或流程变量的值；escape 用于 URL 中的取值
func fillTemplate(s string, env map[string]any, escape bool) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "{{")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "}}")
		if j < 0 {
			break
		}
		b.WriteString(s[:i])
		key := strings.TrimSpace(s[i+2 : i+j])
		var val string
		switch v := env[key].(type) {
		case nil:
		case string:
			val = v
		case float64:
			val = formatNumber(v)
		default:
			raw, _ := json.Marshal(v)
			val = string(raw)
		}
		if escape {
			val = url.QueryEscape(val)
		}
		b.WriteString(val)
		s = s[i+j+2:]
	}
	b.WriteString(s)
	return b.String()
}

// Do 发起请求，返回写入流程变量的结果：status 为状态码，ok 表示 2xx，body 为解析后的 JSON 或文本
func (r *httpRunner) Do(ctx context.Context, props NodeProps, env map[string]any) (map[string]any, error) {
	timeout := props.TimeoutSec
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	var body io.Reader
	method := strings.ToUpper(props.Method)
	if method != http.MethodGet && props.Body != "" {
		body = strings.NewReader(fillTemplate(props.Body, env, false))
	}
	req, err := http.NewRequestWithContext(ctx, method, fillTemplate(strings.TrimSpace(props.URL), env, true), body)
	if err != nil {
		return nil, fmt.Errorf("请求地址无效：%w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "wike-workflow/1.0")
	for _, h := range props.Headers {
		req.Header.Set(h.Key, fillTemplate(h.Value, env, false))
	}
	resp, err := r.client.Do(req)
	if err != nil {
		if errors.Is(err, errBlockedAddr) {
			return nil, errBlockedAddr
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("请求超时（%d秒）", timeout)
		}
		return nil, fmt.Errorf("请求失败：%s", firstLine(err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponse+1))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败：%w", err)
	}
	if len(raw) > maxHTTPResponse {
		return nil, errors.New("响应超过 1MB")
	}
	var parsed any
	if json.Unmarshal(raw, &parsed) != nil {
		parsed = string(raw)
	}
	return map[string]any{"status": float64(resp.StatusCode), "ok": resp.StatusCode >= 200 && resp.StatusCode < 300, "body": parsed}, nil
}
