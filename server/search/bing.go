package search

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxResults   = 5
	maxQueryRune = 120
	maxSnippet   = 180
	maxTitle     = 120
)

// BingSearchURL 是必应 RSS 搜索地址。www.bing.com 在国内会跳到 cn.bing.com
var BingSearchURL = "https://cn.bing.com/search"

// Result 是一条网页搜索结果
type Result struct {
	Title   string
	URL     string
	Snippet string
}

// Query 用必应 RSS 搜索，只跟随必应自己的跳转
func Query(ctx context.Context, query string) ([]Result, error) {
	query = strings.Join(strings.Fields(query), " ")
	if r := []rune(query); len(r) > maxQueryRune {
		query = string(r[:maxQueryRune])
	}
	if query == "" {
		return nil, errors.New("搜索内容为空")
	}
	endpoint, err := url.Parse(BingSearchURL)
	if err != nil || endpoint.Host == "" {
		return nil, errors.New("搜索地址无效")
	}
	q := endpoint.Query()
	q.Set("q", query)
	q.Set("format", "rss")
	q.Set("count", "5")
	endpoint.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")
	resp, err := bingClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("联网搜索超时")
		}
		return nil, fmt.Errorf("联网搜索失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("联网搜索失败：%s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取搜索结果失败：%w", err)
	}
	results, err := parseBingRSS(raw)
	if err != nil {
		return nil, err
	}
	return results, nil
}

var bingClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("搜索服务重定向过多")
	}
	switch strings.ToLower(req.URL.Hostname()) {
	case "bing.com", "www.bing.com", "cn.bing.com":
		return nil
	default:
		return errors.New("搜索服务重定向到了意外地址")
	}
}}

type rssDoc struct {
	Items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
	} `xml:"channel>item"`
}

func parseBingRSS(raw []byte) ([]Result, error) {
	var doc rssDoc
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, errors.New("搜索结果格式错误")
	}
	out := make([]Result, 0, maxResults)
	seen := map[string]bool{}
	for _, item := range doc.Items {
		link := strings.TrimSpace(item.Link)
		u, err := url.Parse(link)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || seen[link] {
			continue
		}
		seen[link] = true
		title := clip(stripTags(item.Title), maxTitle)
		if title == "" {
			title = u.Host
		}
		out = append(out, Result{Title: title, URL: link, Snippet: clip(stripTags(item.Description), maxSnippet)})
		if len(out) == maxResults {
			break
		}
	}
	return out, nil
}

func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
