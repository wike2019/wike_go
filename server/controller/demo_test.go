package controller

import (
	"net/http"
	"testing"

	"github.com/spf13/viper"
)

// enableDemoMode 开启 demo 只读模式，测试结束后恢复
func enableDemoMode(t *testing.T) {
	t.Helper()
	viper.Set("demo", true)
	t.Cleanup(func() { viper.Set("demo", false) })
}

func TestDemoModeRejectsWrites(t *testing.T) {
	r, _ := newAuthRouter(t)
	enableDemoMode(t)
	token := login(t, r, "admin", testAdminPassword)
	cases := []struct{ method, url, body string }{
		{http.MethodPost, "/api/v1/users", `{"username":"demo_new","password":"Demo123456!"}`},
		{http.MethodPut, "/api/v1/users/1", `{"nickname":"x"}`},
		{http.MethodPut, "/api/v1/users/1/password", `{"password":"Demo123456!"}`},
		{http.MethodDelete, "/api/v1/users/1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.url, func(t *testing.T) {
			code, resp := authCall(t, r, tc.method, tc.url, token, tc.body)
			if code != http.StatusForbidden {
				t.Fatalf("demo 模式下写请求应返回 403，得到 %d", code)
			}
			if resp["msg"] != "demo不允许修改" {
				t.Fatalf("提示应为 demo不允许修改，得到 %v", resp["msg"])
			}
		})
	}
}

func TestDemoModeKeepsReadsAndSession(t *testing.T) {
	r, _ := newAuthRouter(t)
	enableDemoMode(t)
	token := login(t, r, "admin", testAdminPassword)
	if code, _ := authCall(t, r, http.MethodGet, "/api/v1/auth/profile", token, ""); code != http.StatusOK {
		t.Fatalf("demo 模式下读请求应放行，得到 %d", code)
	}
	if code, _ := authCall(t, r, http.MethodPost, "/api/v1/auth/logout", token, ""); code != http.StatusOK {
		t.Fatalf("demo 模式下应允许退出登录，得到 %d", code)
	}
}

func TestDemoModeKeepsUnauthorized(t *testing.T) {
	r, _ := newAuthRouter(t)
	enableDemoMode(t)
	if code, _ := authCall(t, r, http.MethodPost, "/api/v1/users", "bad-token", "{}"); code != http.StatusUnauthorized {
		t.Fatalf("无效会话应先返回 401，得到 %d", code)
	}
}

func TestDemoModeOffAllowsWrites(t *testing.T) {
	r, _ := newAuthRouter(t)
	token := login(t, r, "admin", testAdminPassword)
	_, resp := authCall(t, r, http.MethodPost, "/api/v1/users", token, `{"username":"normal_user","password":"Normal123456!"}`)
	if resp["msg"] == "demo不允许修改" {
		t.Fatal("未开启 demo 模式时不应拒绝写请求")
	}
}
