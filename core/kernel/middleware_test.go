package kernel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/func/rateLimiter"
)

func serve(r *gin.Engine, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestReject(t *testing.T) {
	god := God()
	r := gin.New()
	r.Use(Reject(god))
	r.GET("/", func(c *gin.Context) { c.String(200, "ok") })

	if w := serve(r, httptest.NewRequest("GET", "/", nil)); w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("normal request: %d %s", w.Code, w.Body.String())
	}

	god.Reject = true
	w := serve(r, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusServiceUnavailable || decodeJSON(t, w)["code"] != 503.0 {
		t.Fatalf("rejected request: %d %s", w.Code, w.Body.String())
	}
}

func TestAddTrace(t *testing.T) {
	r := gin.New()
	r.Use(AddTrace())
	r.GET("/", func(c *gin.Context) { c.String(200, c.GetString("trace_id")) })

	w := serve(r, httptest.NewRequest("GET", "/?trace_id=q-1", nil))
	if w.Body.String() != "q-1" {
		t.Fatalf("query trace id = %q", w.Body.String())
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("trace_id", "h-1")
	if w := serve(r, req); w.Body.String() != "h-1" {
		t.Fatalf("header trace id = %q", w.Body.String())
	}

	req = httptest.NewRequest("GET", "/?trace_id=q-2", nil)
	req.Header.Set("trace_id", "h-2")
	if w := serve(r, req); w.Body.String() != "q-2" {
		t.Fatalf("query should win over header, got %q", w.Body.String())
	}

	if w := serve(r, httptest.NewRequest("GET", "/", nil)); len(w.Body.String()) != 36 {
		t.Fatalf("generated trace id = %q", w.Body.String())
	}

	w = serve(r, httptest.NewRequest("GET", "/?__check__=check", nil))
	if body := decodeJSON(t, w); body["message"] != "非法数据" || body["trace_id"] != "0" {
		t.Fatalf("check without trace id: %v", body)
	}

	if w := serve(r, httptest.NewRequest("GET", "/?__check__=check&trace_id=ok", nil)); w.Body.String() != "ok" {
		t.Fatalf("check with trace id = %q", w.Body.String())
	}
}

func TestAccessLog(t *testing.T) {
	god, logs := newObservedCore()
	r := gin.New()
	r.Use(AccessLog(god))
	r.POST("/api", func(c *gin.Context) {
		body, _ := c.GetRawData()
		c.Set("error_code", 7)
		c.Set("error_msg", "bad thing")
		c.String(201, string(body))
	})

	w := serve(r, httptest.NewRequest("POST", "/api?a=1", strings.NewReader("payload")))
	if w.Code != 201 || w.Body.String() != "payload" {
		t.Fatalf("body should be readable by handler: %d %q", w.Code, w.Body.String())
	}
	entries := logs.FilterMessage("接口访问日志").All()
	if len(entries) != 1 {
		t.Fatalf("expected 1 access log, got %d", len(entries))
	}
	fields := entries[0].ContextMap()
	if fields["path"] != "/api?a=1" || fields["method"] != "POST" || fields["status_code"] != int64(201) ||
		fields["request_body_size"] != int64(7) || fields["error_code"] != int64(7) || fields["error_msg"] != "bad thing" {
		t.Fatalf("unexpected fields: %v", fields)
	}

	serve(r, httptest.NewRequest("POST", "/api?log=false", nil))
	if logs.Len() != 1 {
		t.Fatalf("log=false should skip logging, got %d entries", logs.Len())
	}

	req := httptest.NewRequest("POST", "/api", nil)
	req.Body = nil
	serve(r, req)
	if logs.Len() != 2 {
		t.Fatalf("nil body request should still be logged, got %d entries", logs.Len())
	}
}

func TestCORSMiddleware(t *testing.T) {
	r := gin.New()
	r.Use(CORSMiddleware())
	r.GET("/", func(c *gin.Context) { c.String(200, "ok") })
	r.OPTIONS("/", func(c *gin.Context) { c.String(200, "should not reach") })

	w := serve(r, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "*" ||
		!strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), "DELETE") {
		t.Fatalf("GET: %d %v", w.Code, w.Header())
	}

	w = serve(r, httptest.NewRequest("OPTIONS", "/", nil))
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("OPTIONS: %d %q", w.Code, w.Body.String())
	}
}

func TestCustomRecover(t *testing.T) {
	god, logs := newObservedCore()
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("trace_id", "tr"); c.Next() }, CustomRecover(god))
	r.GET("/status", func(c *gin.Context) { ctl.Error(errors.New("bad input"), 422) })
	r.GET("/error", func(c *gin.Context) { panic(errors.New("boom")) })
	r.GET("/string", func(c *gin.Context) { panic("string boom") })
	r.GET("/ok", func(c *gin.Context) { c.String(200, "ok") })

	w := serve(r, httptest.NewRequest("GET", "/status", nil))
	body := decodeJSON(t, w)
	if w.Code != 422 || body["message"] != "bad input" || body["trace_id"] != "tr" {
		t.Fatalf("status error: %d %v", w.Code, body)
	}
	if logs.FilterMessage("主动抛出的错误").Len() != 1 {
		t.Fatal("expected warn log for status error")
	}

	w = serve(r, httptest.NewRequest("GET", "/error", nil))
	body = decodeJSON(t, w)
	if w.Code != 500 || body["message"] != "Internal Server Error" || body["trace_id"] != "tr" {
		t.Fatalf("generic error: %d %v", w.Code, body)
	}
	if logs.FilterMessage("接口错误").Len() != 1 {
		t.Fatal("expected error log for panic")
	}

	w = serve(r, httptest.NewRequest("GET", "/string", nil))
	if w.Code != 500 || decodeJSON(t, w)["message"] != "Internal Server Error" {
		t.Fatalf("non-error panic: %d %s", w.Code, w.Body.String())
	}
	errLogs := logs.FilterMessage("接口错误").All()
	if len(errLogs) != 2 || errLogs[1].ContextMap()["error"] != "string boom" {
		t.Fatalf("expected error log for non-error panic, got %v", errLogs)
	}

	if w := serve(r, httptest.NewRequest("GET", "/ok", nil)); w.Code != 200 {
		t.Fatalf("normal request: %d", w.Code)
	}
}

func TestLimitBodySize(t *testing.T) {
	r := gin.New()
	r.Use(LimitBodySize(5))
	r.POST("/", func(c *gin.Context) { c.String(200, "ok") })

	req := httptest.NewRequest("POST", "/", strings.NewReader("123"))
	req.Header.Set("Content-Length", "3")
	if w := serve(r, req); w.Code != 200 {
		t.Fatalf("small body: %d", w.Code)
	}

	req = httptest.NewRequest("POST", "/", strings.NewReader("1234567890"))
	req.Header.Set("Content-Length", "10")
	w := serve(r, req)
	if w.Code != http.StatusRequestEntityTooLarge || decodeJSON(t, w)["error"] != "请求体内容太长" {
		t.Fatalf("large body: %d %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest("POST", "/", strings.NewReader("1234567890"))
	req.Header.Set("Content-Length", "not-a-number")
	if w := serve(r, req); w.Code != 413 {
		t.Fatalf("actual ContentLength must still be enforced: %d", w.Code)
	}
}

func TestStreamingBodyLimitSurvivesAccessLogging(t *testing.T) {
	god, _ := newObservedCore()
	r := gin.New()
	r.Use(LimitBodySize(5), CustomRecover(god), AccessLog(god))
	reached := false
	r.POST("/", func(c *gin.Context) {
		reached = true
		request := (&ctl.Controller{}).SetContext(c)
		c.String(200, string(request.Data))
	})
	req := httptest.NewRequest("POST", "/", strings.NewReader("123456"))
	req.ContentLength = -1
	if w := serve(r, req); w.Code != 413 || reached {
		t.Fatalf("unbounded/truncated streaming request: status=%d reached=%v", w.Code, reached)
	}
	req = httptest.NewRequest("POST", "/", strings.NewReader("12345"))
	req.ContentLength = -1
	if w := serve(r, req); w.Code != 200 || w.Body.String() != "12345" {
		t.Fatalf("exact limit should be accepted: %d %q", w.Code, w.Body.String())
	}
}

func TestTimeoutMiddleware(t *testing.T) {
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("trace_id", "to"); c.Next() }, TimeoutMiddleware(50*time.Millisecond))
	r.GET("/fast", func(c *gin.Context) { c.String(200, "fast") })
	r.GET("/slow", func(c *gin.Context) {
		time.Sleep(200 * time.Millisecond)
		c.String(200, "slow")
	})

	if w := serve(r, httptest.NewRequest("GET", "/fast", nil)); w.Code != 200 || w.Body.String() != "fast" {
		t.Fatalf("fast: %d %q", w.Code, w.Body.String())
	}

	w := serve(r, httptest.NewRequest("GET", "/slow", nil))
	body := decodeJSON(t, w)
	if w.Code != http.StatusGatewayTimeout || body["msg"] != "系统超时了" || body["trace_id"] != "to" {
		t.Fatalf("slow: %d %v", w.Code, body)
	}
	time.Sleep(200 * time.Millisecond)
}

func TestRoot(t *testing.T) {
	r := gin.New()
	r.GET("/", Root(), func(c *gin.Context) { c.String(200, c.GetString("role")) })
	if w := serve(r, httptest.NewRequest("GET", "/", nil)); w.Body.String() != "root" {
		t.Fatalf("role = %q", w.Body.String())
	}
}

func TestRateLimiter(t *testing.T) {
	r := gin.New()
	r.Use(RateLimiter(rateLimiter.NewRateLimiterCache(10), 0.001, 2))
	r.GET("/", func(c *gin.Context) { c.String(200, "ok") })

	newReq := func(ip string) *http.Request {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = ip + ":1234"
		return req
	}
	for i := 0; i < 2; i++ {
		if w := serve(r, newReq("10.0.0.1")); w.Code != 200 {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
	w := serve(r, newReq("10.0.0.1"))
	if w.Code != http.StatusTooManyRequests || decodeJSON(t, w)["error"] != "请求太频繁了" {
		t.Fatalf("limited request: %d %s", w.Code, w.Body.String())
	}
	if w := serve(r, newReq("10.0.0.2")); w.Code != 200 {
		t.Fatalf("other ip should not be limited: %d", w.Code)
	}
}
