package ctl

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func newTestContext(method, target string, body io.Reader) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, body)
	return c, w
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("invalid json response %q: %v", w.Body.String(), err)
	}
	return m
}

func expectStatusError(t *testing.T, code int, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		se, ok := r.(StatusError)
		if !ok {
			t.Fatalf("expected StatusError panic, got %v", r)
		}
		if se.Code != code {
			t.Fatalf("StatusError code = %d, want %d", se.Code, code)
		}
	}()
	fn()
}

func TestPageInit(t *testing.T) {
	tests := []struct {
		name                string
		query               string
		page, count, offset int
	}{
		{"defaults", "/", 1, 10, 0},
		{"custom", "/?page=3&count=20", 3, 20, 40},
		{"zero values fall back", "/?page=0&count=0", 1, 10, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newTestContext("GET", tt.query, nil)
			r := &Controller{Context: c}
			r.PageInit()
			if r.CurPage != tt.page || r.Count != tt.count || r.Offset != tt.offset {
				t.Fatalf("page=%d count=%d offset=%d", r.CurPage, r.Count, r.Offset)
			}
		})
	}
}

func TestPageInitInvalid(t *testing.T) {
	c, _ := newTestContext("GET", "/?page=abc", nil)
	expectStatusError(t, 400, func() { (&Controller{Context: c}).PageInit() })

	c, _ = newTestContext("GET", "/?count=abc", nil)
	expectStatusError(t, 400, func() { (&Controller{Context: c}).PageInit() })
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestSetContext(t *testing.T) {
	c, _ := newTestContext("POST", "/", strings.NewReader(`{"a":1}`))
	base := &Controller{}
	clone := base.SetContext(c)
	if clone == base {
		t.Fatal("SetContext should return a new controller")
	}
	if string(clone.Data) != `{"a":1}` || clone.Context != c {
		t.Fatalf("clone = %+v", clone)
	}

	c, _ = newTestContext("POST", "/", errReader{})
	expectStatusError(t, 400, func() { base.SetContext(c) })
}

func TestOK(t *testing.T) {
	c, w := newTestContext("GET", "/", nil)
	(&Controller{Context: c}).OK(gin.H{"a": 1})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if body := decodeBody(t, w); body["a"] != 1.0 {
		t.Fatalf("body = %v", body)
	}
}

func TestOKWithMsg(t *testing.T) {
	c, w := newTestContext("GET", "/", nil)
	c.Set("trace_id", "t-1")
	(&Controller{Context: c}).OKWithMsg("done")
	body := decodeBody(t, w)
	if body["msg"] != "done" || body["traceId"] != "t-1" || body["code"] != float64(Success) {
		t.Fatalf("body = %v", body)
	}
}

func TestOKWithList(t *testing.T) {
	c, w := newTestContext("GET", "/", nil)
	c.Set("trace_id", "t-2")
	r := &Controller{Context: c, Page: Page{CurPage: 2, Count: 5}}
	r.FormatTotal(12)
	r.OKWithList([]int{1, 2})
	body := decodeBody(t, w)
	page := body["page"].(map[string]interface{})
	if page["sumPage"] != 3.0 || page["sumCount"] != 12.0 || page["page"] != 2.0 {
		t.Fatalf("page = %v", page)
	}
	if len(body["data"].([]interface{})) != 2 || body["traceId"] != "t-2" {
		t.Fatalf("body = %v", body)
	}
}

func TestFailed(t *testing.T) {
	c, w := newTestContext("GET", "/", nil)
	c.Set("trace_id", "t-3")
	(&Controller{Context: c}).Failed(ParamError, "name required")
	if !c.IsAborted() {
		t.Fatal("expected aborted context")
	}
	body := decodeBody(t, w)
	if body["msg"] != "参数错误: name required" || body["code"] != 400.0 || body["trace_id"] != "t-3" {
		t.Fatalf("body = %v", body)
	}
	if c.GetInt("error_code") != 400 || c.GetString("error_msg") != "name required" {
		t.Fatalf("error context not set: %v %v", c.GetInt("error_code"), c.GetString("error_msg"))
	}
}

func TestFailedWithSuccessCode(t *testing.T) {
	c, _ := newTestContext("GET", "/", nil)
	(&Controller{Context: c}).Failed(Success, "ok")
	if _, exists := c.Get("error_code"); exists {
		t.Fatal("error_code should not be set for Success")
	}
}

func TestIsExist(t *testing.T) {
	r := &Controller{}
	if r.IsExist(gorm.ErrRecordNotFound) {
		t.Fatal("ErrRecordNotFound should not exist")
	}
	if !r.IsExist(nil) || !r.IsExist(errors.New("other")) {
		t.Fatal("other errors should be treated as existing")
	}
}

func TestError(t *testing.T) {
	Error(nil, 500)
	expectStatusError(t, 403, func() { Error(errors.New("forbidden"), 403) })
}

func TestFormatTotal(t *testing.T) {
	p := &Page{Count: 10}
	p.FormatTotal(25)
	if p.SumCount != 25 || p.SumPage != 3 {
		t.Fatalf("page = %+v", p)
	}
	p = &Page{}
	p.FormatTotal(25)
	if p.SumPage != 1 {
		t.Fatalf("page without count = %+v", p)
	}
}
