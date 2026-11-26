package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type operationLogPage struct {
	Data []model.OperationLog `json:"data"`
	Page struct {
		SumCount int `json:"sumCount"`
	} `json:"page"`
}

// newOperationLogRouter 通过请求头 X-Login-User 模拟已登录用户，未携带时视为未登录
func newOperationLogRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "oplog.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	core := &kernel.CoreDb{DB: db}
	g := kernel.God()
	g.Zap = zap.NewNop()
	logCtl := NewOperationLogController(core, g, zap.NewNop())

	r := gin.New()
	r.Use(kernel.LimitBodySize(1<<20), kernel.CustomRecover(g), func(c *gin.Context) {
		if id, err := strconv.ParseUint(c.GetHeader("X-Login-User"), 10, 64); err == nil && id > 0 {
			c.Set(userIDKey, uint(id))
		}
		c.Next()
	}, logCtl.record)
	r.POST("/api/v1/boom", func(*gin.Context) { panic("boom") })
	var routes []kernel.ApiRoute
	for _, ctrl := range []kernel.Controller{logCtl, NewDictionaryController(core), NewUserController(core)} {
		routes = append(routes, kernel.BuildController(r, ctrl, g)...)
	}
	if _, err := g.SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	for _, u := range []model.User{{Username: "admin", Nickname: "管理员", Enabled: true}, {Username: "tom", Enabled: true}} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	return r, db
}

func doAs(t *testing.T, r *gin.Engine, userID uint, method, url, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	if userID != 0 {
		req.Header.Set("X-Login-User", strconv.Itoa(int(userID)))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp
}

func getAs[T any](t *testing.T, r *gin.Engine, url string) T {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("X-Login-User", "1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("GET %s invalid json %q", url, w.Body.String())
	}
	return v
}

func TestOperationLogRecord(t *testing.T) {
	r, _ := newOperationLogRouter(t)

	_, resp := doAs(t, r, 1, http.MethodPost, "/api/v1/dictionaries", `{"name":"性别","type":"gender","enabled":true}`)
	expectCode(t, resp, 200, "")
	_, resp = doAs(t, r, 1, http.MethodPost, "/api/v1/dictionaries", `{"name":"","type":"empty"}`)
	expectCode(t, resp, 400, "字典名称不能为空")
	_, resp = doAs(t, r, 1, http.MethodPut, "/api/v1/users/2/password", `{"password":"Secret#123"}`)
	expectCode(t, resp, 200, "")
	if status, _ := doAs(t, r, 1, http.MethodPost, "/api/v1/boom", ""); status != http.StatusInternalServerError {
		t.Fatalf("panic status = %d, want 500", status)
	}
	// 只读请求和未登录请求不记录
	doAs(t, r, 1, http.MethodGet, "/api/v1/dictionaries", "")
	doAs(t, r, 0, http.MethodPost, "/api/v1/dictionaries", `{"name":"民族","type":"nation","enabled":true}`)

	page := getAs[operationLogPage](t, r, "/api/v1/operation-logs?count=100")
	if page.Page.SumCount != 4 || len(page.Data) != 4 {
		t.Fatalf("logs = %+v", page)
	}
	boom, reset, invalid, created := page.Data[0], page.Data[1], page.Data[2], page.Data[3]
	if created.Username != "admin" || created.Nickname != "管理员" || created.Method != http.MethodPost ||
		created.Path != "/api/v1/dictionaries" || created.ApiGroup != "字典管理" || created.ApiDesc != "新增字典" ||
		created.Status != 200 || created.ErrorMsg != "" || created.Request != "" || created.Response != "" {
		t.Fatalf("created log = %+v", created)
	}
	if invalid.Status != 400 || !strings.Contains(invalid.ErrorMsg, "字典名称不能为空") {
		t.Fatalf("invalid log = %+v", invalid)
	}
	if boom.Status != 500 || boom.ErrorMsg != "boom" || boom.ApiDesc != "" {
		t.Fatalf("panic log = %+v", boom)
	}

	detail := getAs[model.OperationLog](t, r, fmt.Sprintf("/api/v1/operation-logs/%d", reset.ID))
	if detail.ApiDesc != "重置用户密码" || detail.Path != "/api/v1/users/2/password" ||
		strings.Contains(detail.Request, "Secret#123") || !strings.Contains(detail.Request, maskedLogValue) ||
		!strings.Contains(detail.Response, "密码已重置") {
		t.Fatalf("reset detail = %+v", detail)
	}
}

func TestOperationLogQuery(t *testing.T) {
	r, _ := newOperationLogRouter(t)
	doAs(t, r, 1, http.MethodPost, "/api/v1/dictionaries", `{"name":"性别","type":"gender","enabled":true}`)
	doAs(t, r, 1, http.MethodPost, "/api/v1/dictionaries", `{"name":"","type":"empty"}`)
	doAs(t, r, 2, http.MethodPut, "/api/v1/users/1/password", `{"password":"Secret#123"}`)

	now := time.Now()
	past := url.QueryEscape(now.Add(-time.Hour).Format(logTimeLayout))
	future := url.QueryEscape(now.Add(time.Hour).Format(logTimeLayout))
	for query, want := range map[string]int{
		"":                            3,
		"status=400":                  1,
		"method=PUT":                  1,
		"path=dictionaries":           2,
		"operator=%E7%AE%A1%E7%90%86": 2, // 管理
		"operator=tom":                1,
		"startTime=" + future:         0,
		"startTime=" + past + "&endTime=" + future: 3,
	} {
		if page := getAs[operationLogPage](t, r, "/api/v1/operation-logs?"+query); page.Page.SumCount != want {
			t.Fatalf("query %q count = %d, want %d", query, page.Page.SumCount, want)
		}
	}
	resp := getAs[map[string]any](t, r, "/api/v1/operation-logs?startTime=2026-01-01")
	expectCode(t, resp, 400, "时间格式")

	resp = getAs[map[string]any](t, r, "/api/v1/operation-logs/999")
	expectCode(t, resp, 404, "操作日志不存在")
}

func TestFormatLogBody(t *testing.T) {
	got := formatLogBody([]byte(`{"user":{"Password":"a","name":"n"},"list":[{"accessToken":"t"}],"big":12345678901234567890}`))
	if strings.Contains(got, `"a"`) || strings.Contains(got, `"t"`) || !strings.Contains(got, `"name":"n"`) ||
		!strings.Contains(got, "12345678901234567890") {
		t.Fatalf("masked = %s", got)
	}
	if got := formatLogBody([]byte("plain text")); got != "plain text" {
		t.Fatalf("plain = %q", got)
	}
	long := strings.Repeat("中", maxLogBodyLen)
	if got := formatLogBody([]byte(long)); len(got) > maxLogBodyLen+len("...(已截断)") || !strings.HasSuffix(got, "...(已截断)") {
		t.Fatalf("truncated len = %d", len(got))
	}
}

func TestOperationLogSkipsDownloadBody(t *testing.T) {
	r, db := newOperationLogRouter(t)
	r.POST("/api/v1/download", func(c *gin.Context) {
		c.Header("Content-Disposition", `attachment; filename="a.xlsx"`)
		c.Data(http.StatusOK, xlsxContentType, []byte("PK\x03\x04binary"))
	})
	if status, _ := doAs(t, r, 1, http.MethodPost, "/api/v1/download", `{"params":{}}`); status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	var log model.OperationLog
	if err := db.Last(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Response != downloadLogBody || log.Request != `{"params":{}}` {
		t.Fatalf("download log = %+v", log)
	}
}

func TestOperationLogSkipsStreamBody(t *testing.T) {
	r, db := newOperationLogRouter(t)
	r.POST("/api/v1/stream", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/event-stream", []byte("event: delta\ndata: {\"content\":\"secret answer\"}\n\n"))
	})
	if status, _ := doAs(t, r, 1, http.MethodPost, "/api/v1/stream", `{"content":"你好"}`); status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	var log model.OperationLog
	if err := db.Last(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Response != streamLogBody || !strings.Contains(log.Request, "你好") || strings.Contains(log.Response, "secret") {
		t.Fatalf("stream log = %+v", log)
	}
}

func TestLogBodyRecorderUnwrap(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	rec := &logBodyRecorder{ResponseWriter: c.Writer}
	if rec.Unwrap() != c.Writer {
		t.Fatal("unwrap should expose the gin writer")
	}
	if _, err := rec.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	rec.Flush()
	if rec.body.String() != "hello" || w.Body.String() != "hello" {
		t.Fatalf("body = %q / %q", rec.body.String(), w.Body.String())
	}
}

func TestOperationLogRejectsOversizedStream(t *testing.T) {
	r, _ := newOperationLogRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dictionaries", strings.NewReader(`{"name":"x","type":"x"}`+strings.Repeat(" ", 1<<20)))
	req.ContentLength = -1
	req.Header.Set("X-Login-User", "1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("operation logging must preserve the body limit: %d %s", w.Code, w.Body.String())
	}
}
