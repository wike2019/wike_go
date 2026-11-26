package kernel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func newSPATestHandler() http.Handler {
	r := gin.New()
	// 模拟全局鉴权：前端静态文件不应经过它
	r.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401})
		}
	})
	r.GET("/api/v1/health", func(c *gin.Context) { c.String(200, "ok") })
	r.NoRoute(func(c *gin.Context) { c.JSON(http.StatusNotFound, gin.H{"code": 404}) })
	fsys := fstest.MapFS{
		"index.html":         {Data: []byte("<html>app</html>")},
		"favicon.svg":        {Data: []byte("<svg/>")},
		"assets/app-abc1.js": {Data: []byte("console.log(1)")},
	}
	return SPAHandler(r, fsys)
}

func spaGet(h http.Handler, method, target string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestSPAHandlerServesIndex(t *testing.T) {
	h := newSPATestHandler()
	for _, target := range []string{"/", "/index.html", "/login", "/system/user"} {
		w := spaGet(h, http.MethodGet, target, nil)
		if w.Code != 200 || w.Body.String() != "<html>app</html>" {
			t.Fatalf("%s: %d %q", target, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s Cache-Control = %q", target, got)
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
			t.Fatalf("%s Content-Type = %q", target, got)
		}
	}

	etag := spaGet(h, http.MethodGet, "/", nil).Header().Get("ETag")
	if w := spaGet(h, http.MethodGet, "/", map[string]string{"If-None-Match": etag}); w.Code != http.StatusNotModified {
		t.Fatalf("revalidate index: %d", w.Code)
	}
	if w := spaGet(h, http.MethodHead, "/", nil); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatalf("HEAD /: %d %q", w.Code, w.Body.String())
	}
}

func TestSPAHandlerStaticFiles(t *testing.T) {
	h := newSPATestHandler()
	w := spaGet(h, http.MethodGet, "/assets/app-abc1.js", nil)
	if w.Code != 200 || w.Body.String() != "console.log(1)" {
		t.Fatalf("asset: %d %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Fatalf("asset Cache-Control = %q", got)
	}
	if got := w.Header().Get("Content-Type"); !strings.Contains(got, "javascript") {
		t.Fatalf("asset Content-Type = %q", got)
	}

	if w := spaGet(h, http.MethodGet, "/favicon.svg", nil); w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("favicon: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, target := range []string{"/assets/app-old.js", "/../index.css"} {
		if w := spaGet(h, http.MethodGet, target, nil); w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %q", target, w.Code, w.Body.String())
		}
	}
	if w := spaGet(h, http.MethodGet, "/assets", nil); w.Body.String() != "<html>app</html>" {
		t.Fatalf("directory should fall back to index: %d %q", w.Code, w.Body.String())
	}
}

func TestSPAHandlerKeepsAPI(t *testing.T) {
	h := newSPATestHandler()
	if w := spaGet(h, http.MethodGet, "/api/v1/health", map[string]string{"Authorization": "x"}); w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("health: %d %q", w.Code, w.Body.String())
	}
	if w := spaGet(h, http.MethodGet, "/api/v1/health", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("api must still pass through gin middleware: %d", w.Code)
	}
	for _, target := range []string{"/api/v1/missing", "/api"} {
		w := spaGet(h, http.MethodGet, target, map[string]string{"Authorization": "x"})
		if w.Code != http.StatusNotFound || !strings.Contains(w.Header().Get("Content-Type"), "json") {
			t.Fatalf("%s: %d %q %q", target, w.Code, w.Header().Get("Content-Type"), w.Body.String())
		}
	}
	if w := spaGet(h, http.MethodPost, "/login", map[string]string{"Authorization": "x"}); w.Code != http.StatusNotFound {
		t.Fatalf("POST outside api should go to gin: %d %q", w.Code, w.Body.String())
	}
}

func TestSPAHandlerNil(t *testing.T) {
	api := http.NotFoundHandler()
	if h := SPAHandler(api, nil); h == nil {
		t.Fatal("nil fs should return api handler")
	}
	if w := spaGet(SPAHandler(api, fstest.MapFS{}), http.MethodGet, "/", nil); w.Code != http.StatusNotFound {
		t.Fatalf("fs without index.html should not serve SPA: %d", w.Code)
	}
}
