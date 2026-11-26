package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/jwt"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/geoip"
	"github.com/wike2019/server/model"
)

const testAdminPassword = "TestAdmin123!"

func newAuthRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	r, db, _ := newAuthRouterWithRedis(t)
	return r, db
}

func newAuthRouterWithRedis(t *testing.T) (*gin.Engine, *gorm.DB, *miniredis.Miniredis) {
	t.Helper()
	t.Setenv("WIKE_ADMIN_PASSWORD", testAdminPassword)
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "auth.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	core := &kernel.CoreDb{DB: db}
	cfg := viper.New()
	cfg.Set("jwt_secret", "test-secret")
	mr := miniredis.RunT(t)
	session := auth.NewSession(redis.NewClient(&redis.Options{Addr: mr.Addr()}), cfg)

	g := kernel.God()
	g.Zap = zap.NewNop()
	authCtl := NewAuthController(core, g, session, &geoip.Locator{}, zap.NewNop())
	r := gin.New()
	r.Use(kernel.LimitBodySize(1<<20), kernel.CustomRecover(g), authCtl.authenticate)
	r.GET("/api/v1/health", func(c *gin.Context) { c.String(200, "ok") })
	kernel.BuildController(r, authCtl, g)
	kernel.BuildController(r, NewUserController(core), g)
	kernel.BuildController(r, NewLoginLogController(core), g)
	return r, db, mr
}

func authCall(t *testing.T, r *gin.Engine, method, url, token, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp
}

func login(t *testing.T, r *gin.Engine, username, password string) string {
	t.Helper()
	_, resp := authCall(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"`+username+`","password":"`+password+`"}`)
	token, _ := resp["token"].(string)
	if token == "" {
		t.Fatalf("login %s failed: %v", username, resp)
	}
	return token
}

func expectUnauthorized(t *testing.T, r *gin.Engine, token, msgPart string) {
	t.Helper()
	status, resp := authCall(t, r, http.MethodGet, "/api/v1/auth/profile", token, "")
	if status != http.StatusUnauthorized || !strings.Contains(resp["msg"].(string), msgPart) {
		t.Fatalf("status = %d, resp = %v, want 401 containing %q", status, resp, msgPart)
	}
}

func expectAuthCode(t *testing.T, r *gin.Engine, method, url, token, body string, code float64, msgPart string) {
	t.Helper()
	status, resp := authCall(t, r, method, url, token, body)
	if status != http.StatusOK || resp["code"] != code {
		t.Fatalf("%s %s status = %d, resp = %v, want code %v", method, url, status, resp, code)
	}
	if msgPart != "" && !strings.Contains(resp["msg"].(string), msgPart) {
		t.Fatalf("msg = %q, want contains %q", resp["msg"], msgPart)
	}
}

func TestSeedAdmin(t *testing.T) {
	_, db := newAuthRouter(t)
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	var users []model.User
	if err := db.Find(&users).Error; err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Username != "admin" || !users[0].IsAdmin || !users[0].Enabled {
		t.Fatalf("users = %+v", users)
	}

	// 已有普通用户但没有超级管理员时仍需创建 admin
	if err := db.Exec("DELETE FROM users").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Username: "wike", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	var admin model.User
	if err := db.Where("username = ? AND is_admin = ?", "admin", true).First(&admin).Error; err != nil {
		t.Fatalf("admin not created: %v", err)
	}

	// Never promote a pre-existing account just because its name is admin.
	if err := db.Model(&admin).Updates(map[string]any{"is_admin": false, "enabled": false}).Error; err != nil {
		t.Fatal(err)
	}
	if err := seedAdmin(db); err == nil {
		t.Fatal("existing ordinary admin account must not be promoted")
	}
	var promoted model.User
	if err := db.First(&promoted, admin.ID).Error; err != nil || promoted.IsAdmin || promoted.Enabled {
		t.Fatalf("admin not promoted: %+v, %v", promoted, err)
	}
	var total int64
	db.Model(&model.User{}).Count(&total)
	if total != 2 {
		t.Fatalf("users = %d, want 2", total)
	}
}

func TestLoginRequired(t *testing.T) {
	r, _ := newAuthRouter(t)
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/health", "", ""); status != http.StatusOK {
		t.Fatalf("health status = %d", status)
	}
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/users", "", ""); status != http.StatusUnauthorized {
		t.Fatalf("users without token status = %d", status)
	}
	expectUnauthorized(t, r, "not-a-jwt", "登录已失效")

	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"admin","password":"bad"}`, 400, "用户名或密码错误")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"nobody","password":"123456"}`, 400, "用户名或密码错误")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":" ","password":""}`, 400, "请输入")

	token := login(t, r, "admin", testAdminPassword)
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/users", token, ""); status != http.StatusOK {
		t.Fatalf("users with token status = %d", status)
	}
	_, profile := authCall(t, r, http.MethodGet, "/api/v1/auth/profile", token, "")
	if user := profile["user"].(map[string]any); user["username"] != "admin" || user["isAdmin"] != true {
		t.Fatalf("profile = %v", profile)
	}
}

// forgeToken 绕过登录直接签发 admin（ID 为 1）的 token，会话ID是伪造的
func forgeToken(t *testing.T, secret string, ttl time.Duration) string {
	t.Helper()
	token, err := jwt.Create(struct {
		UserID    uint   `json:"uid"`
		SessionID string `json:"sid"`
	}{UserID: 1, SessionID: "forged"}, ttl, secret, "wike_admin")
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestTokenAccessToApis(t *testing.T) {
	r, _ := newAuthRouter(t)
	kicked := login(t, r, "admin", testAdminPassword)
	admin := login(t, r, "admin", testAdminPassword)
	for _, name := range []string{"tom", "jerry"} {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/users", admin, `{"username":"`+name+`","password":"12345678","enabled":true}`, 200, "")
	}
	tom := login(t, r, "tom", "12345678")
	loggedOut := login(t, r, "jerry", "12345678")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/logout", loggedOut, "", 200, "已退出")

	apis := []string{"/api/v1/users", "/api/v1/login-logs", "/api/v1/auth/profile"}
	cases := []struct {
		name   string
		token  string
		status int
		msg    string
	}{
		{"超级管理员token", admin, http.StatusOK, ""},
		{"普通用户token", tom, http.StatusOK, ""},
		{"缺少token", "", http.StatusUnauthorized, "登录已失效"},
		{"格式错误", "not-a-jwt", http.StatusUnauthorized, "登录已失效"},
		{"签名密钥不对", forgeToken(t, "wrong-secret", time.Hour), http.StatusUnauthorized, "登录已失效"},
		// admin 在 Redis 中有会话，若过期未被识别会因会话ID不符返回「其他地方登录」
		{"已过期", forgeToken(t, "test-secret", -time.Hour), http.StatusUnauthorized, "登录已失效"},
		{"被新登录顶替", kicked, http.StatusUnauthorized, "其他地方登录"},
		{"已退出登录", loggedOut, http.StatusUnauthorized, "登录已失效"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if status, _ := authCall(t, r, http.MethodGet, "/api/v1/health", tc.token, ""); status != http.StatusOK {
				t.Fatalf("public api status = %d, want 200", status)
			}
			for _, api := range apis {
				status, resp := authCall(t, r, http.MethodGet, api, tc.token, "")
				expected := tc.status
				if tc.name == "普通用户token" && api != "/api/v1/auth/profile" {
					expected = http.StatusForbidden
				}
				if status != expected {
					t.Fatalf("GET %s status = %d, want %d, resp = %v", api, status, tc.status, resp)
				}
				if msg, _ := resp["msg"].(string); tc.msg != "" && !strings.Contains(msg, tc.msg) {
					t.Fatalf("GET %s msg = %q, want contains %q", api, msg, tc.msg)
				}
			}
		})
	}
}

func TestReloginKicksOldSession(t *testing.T) {
	r, _ := newAuthRouter(t)
	first := login(t, r, "admin", testAdminPassword)
	second := login(t, r, "admin", testAdminPassword)
	expectUnauthorized(t, r, first, "其他地方登录")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/logout", second, "", 200, "已退出")
	expectUnauthorized(t, r, second, "登录已失效")
}

func TestDisabledUserIsLoggedOut(t *testing.T) {
	r, _ := newAuthRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	expectAuthCode(t, r, http.MethodPost, "/api/v1/users", admin, `{"username":"tom","password":"12345678","enabled":true}`, 200, "")
	tom := login(t, r, "tom", "12345678")

	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/2/enabled", admin, `{"enabled":false}`, 200, "已禁用")
	expectUnauthorized(t, r, tom, "已被禁用")
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"tom","password":"12345678"}`, 400, "已被禁用")
}

func TestAdminCannotBeDeletedOrDisabled(t *testing.T) {
	r, _ := newAuthRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/users/1", admin, "", 400, "超级管理员不能删除")
	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/1/enabled", admin, `{"enabled":false}`, 400, "超级管理员不能禁用")
	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/1", admin, `{"username":"admin","enabled":false}`, 400, "超级管理员不能禁用")
	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/1", admin, `{"username":"admin","nickname":"老板","enabled":true}`, 200, "")
}

func TestProfileMergesRolePermissions(t *testing.T) {
	r, db := newAuthRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	expectAuthCode(t, r, http.MethodPost, "/api/v1/users", admin, `{"username":"tom","password":"12345678","enabled":true}`, 200, "")
	for _, row := range []any{
		&[]model.UserRole{{UserID: 2, RoleID: 1}, {UserID: 2, RoleID: 2}},
		&[]model.RoleMenu{{RoleID: 1, MenuID: 1}, {RoleID: 1, MenuID: 2}, {RoleID: 2, MenuID: 2}, {RoleID: 3, MenuID: 9}},
		&[]model.RoleButton{{RoleID: 1, MenuID: 2, Button: "add"}, {RoleID: 2, MenuID: 2, Button: "add"}, {RoleID: 2, MenuID: 2, Button: "edit"}},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	req.Header.Set("Authorization", "Bearer "+login(t, r, "tom", "12345678"))
	r.ServeHTTP(w, req)
	var profile profileResult
	if err := json.Unmarshal(w.Body.Bytes(), &profile); err != nil {
		t.Fatalf("invalid profile %q", w.Body.String())
	}
	if profile.User.IsAdmin || !slices.Equal(profile.User.RoleIDs, []uint{1, 2}) {
		t.Fatalf("user = %+v", profile.User)
	}
	if !slices.Equal(profile.Permission.MenuIDs, []uint{1, 2}) || !slices.Equal(profile.Permission.Buttons[2], []string{"add", "edit"}) {
		t.Fatalf("permission = %+v", profile.Permission)
	}
}
