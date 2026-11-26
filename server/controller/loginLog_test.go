package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/wike2019/server/model"
)

type loginLogPage struct {
	Data []model.LoginLog `json:"data"`
	Page struct {
		SumCount int `json:"sumCount"`
	} `json:"page"`
}

func getLoginLogs(t *testing.T, r *gin.Engine, token, query string) loginLogPage {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/login-logs?"+query, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var page loginLogPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("GET login-logs?%s invalid json %q", query, w.Body.String())
	}
	return page
}

func TestLoginLogRecordAndQuery(t *testing.T) {
	r, _ := newAuthRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	expectAuthCode(t, r, http.MethodPost, "/api/v1/users", admin, `{"username":"tom","password":"12345678","enabled":true}`, 200, "")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"admin","password":"bad"}`, 400, "用户名或密码错误")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"nobody","password":"123456"}`, 400, "用户名或密码错误")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":" ","password":""}`, 400, "请输入")
	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/2/enabled", admin, `{"enabled":false}`, 200, "已禁用")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"tom","password":"12345678"}`, 400, "已被禁用")

	// 参数不完整的请求不记录
	page := getLoginLogs(t, r, admin, "count=100")
	if page.Page.SumCount != 4 {
		t.Fatalf("total = %d, want 4: %+v", page.Page.SumCount, page.Data)
	}
	want := []struct {
		userID   uint
		username string
		success  bool
		message  string
	}{
		{2, "tom", false, "账号已被禁用"},
		{0, "nobody", false, "用户名或密码错误"},
		{1, "admin", false, "用户名或密码错误"},
		{1, "admin", true, "登录成功"},
	}
	for i, w := range want {
		got := page.Data[i]
		if got.UserID != w.userID || got.Username != w.username || got.Success != w.success || got.Message != w.message || got.IP == "" {
			t.Fatalf("log[%d] = %+v, want %+v", i, got, w)
		}
	}

	for query, want := range map[string]int{
		"username=adm":                    2,
		"success=true":                    1,
		"success=false":                   3,
		"username=admin&success=false":    1,
		"startTime=2000-01-01%2000:00:00": 4,
		"endTime=2000-01-01%2000:00:00":   0,
	} {
		if page := getLoginLogs(t, r, admin, query); page.Page.SumCount != want {
			t.Errorf("query %q total = %d, want %d", query, page.Page.SumCount, want)
		}
	}
	expectAuthCode(t, r, http.MethodGet, "/api/v1/login-logs?startTime=2026-01-01", admin, "", 400, "时间格式")
	expectAuthCode(t, r, http.MethodGet, "/api/v1/login-logs?success=maybe", admin, "", 400, "查询参数格式错误")

	if status, _ := authCall(t, r, http.MethodDelete, "/api/v1/login-logs/1", admin, ""); status != http.StatusNotFound {
		t.Fatalf("delete login log status = %d, want 404", status)
	}
}
