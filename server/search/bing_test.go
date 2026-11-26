package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sampleRSS = `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0"><channel>
<item><title>天气网 &amp; 预报</title><link>https://example.com/a</link><description>今天&lt;b&gt;晴&lt;/b&gt;，适合出门。</description></item>
<item><title>重复</title><link>https://example.com/a</link><description>忽略</description></item>
<item><title></title><link>javascript:alert(1)</link><description>忽略</description></item>
<item><title>第二条</title><link>https://news.example.com/b</link><description>摘要</description></item>
</channel></rss>`

func TestParseBingRSS(t *testing.T) {
	got, err := parseBingRSS([]byte(sampleRSS))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "天气网 & 预报" || got[0].Snippet != "今天晴，适合出门。" || got[1].URL != "https://news.example.com/b" {
		t.Fatalf("results = %+v", got)
	}
	if _, err := parseBingRSS([]byte("not xml")); err == nil {
		t.Fatal("invalid rss should fail")
	}
}

func TestQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "rss" || r.URL.Query().Get("q") == "" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(sampleRSS))
	}))
	t.Cleanup(srv.Close)
	old := BingSearchURL
	BingSearchURL = srv.URL
	t.Cleanup(func() { BingSearchURL = old })

	got, err := Query(context.Background(), "  今天天气  ")
	if err != nil || len(got) != 2 {
		t.Fatalf("err = %v, results = %+v", err, got)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1/secret", http.StatusFound)
	}))
	t.Cleanup(bad.Close)
	BingSearchURL = bad.URL
	if _, err := Query(context.Background(), "天气"); err == nil || !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("redirect err = %v", err)
	}
}
