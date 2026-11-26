package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/geoip"
	"github.com/wike2019/server/model"
)

const testUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36"

type onlinePage struct {
	Code int          `json:"code"`
	Data []onlineUser `json:"data"`
	Page struct {
		SumCount int `json:"sumCount"`
	} `json:"page"`
}

func newOnlineRouter(t *testing.T) (*gin.Engine, *gorm.DB, *auth.Session) {
	t.Helper()
	t.Setenv("WIKE_ADMIN_PASSWORD", testAdminPassword)
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "online.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	core := &kernel.CoreDb{DB: db}
	cfg := viper.New()
	cfg.Set("jwt_secret", "test-secret")
	session := auth.NewSession(redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()}), cfg)
	locator, err := geoip.Open("../data/ip2region_v4.xdb")
	if err != nil {
		t.Fatal(err)
	}

	g := kernel.God()
	g.Zap = zap.NewNop()
	authCtl := NewAuthController(core, g, session, locator, zap.NewNop())
	r := gin.New()
	r.Use(kernel.CustomRecover(g), authCtl.authenticate)
	kernel.BuildController(r, authCtl, g)
	kernel.BuildController(r, NewUserController(core), g)
	kernel.BuildController(r, NewOnlineController(core, session, locator), g)
	var routes []kernel.ApiRoute
	for _, route := range r.Routes() {
		routes = append(routes, kernel.ApiRoute{Method: route.Method, Path: route.Path})
	}
	if _, err := g.SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	return r, db, session
}

// visit 以指定 IP 和浏览器访问一次接口，使会话登记为在线
func visit(t *testing.T, r *gin.Engine, token, ip string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", testUserAgent)
	req.RemoteAddr = ip + ":50000"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("visit status = %d, body = %s", w.Code, w.Body.String())
	}
}

func getOnline(t *testing.T, r *gin.Engine, token, query string) onlinePage {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/online-users?"+query, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var page onlinePage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || w.Code != http.StatusOK || page.Code != 200 {
		t.Fatalf("GET online-users?%s status = %d, body = %s", query, w.Code, w.Body.String())
	}
	return page
}

func kickBody(ids ...string) string {
	body, _ := json.Marshal(map[string][]string{"sessionIds": ids})
	return string(body)
}

func TestOnlineUsersListAndKick(t *testing.T) {
	r, db, session := newOnlineRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	for _, name := range []string{"tom", "jerry"} {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/users", admin, `{"username":"`+name+`","password":"12345678","enabled":true}`, 200, "")
	}
	dept := model.Dept{Name: "研发部门"}
	if err := db.Create(&dept).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserDept{UserID: 2, DeptID: dept.ID}).Error; err != nil {
		t.Fatal(err)
	}
	tom := login(t, r, "tom", "12345678")
	jerry := login(t, r, "jerry", "12345678")
	visit(t, r, tom, "49.77.52.47")
	visit(t, r, jerry, "192.168.3.8")

	page := getOnline(t, r, admin, "")
	if page.Page.SumCount != 3 || len(page.Data) != 3 {
		t.Fatalf("online = %+v, want 3 sessions", page)
	}
	if first := page.Data[0]; first.Username != "admin" || !first.Current {
		t.Fatalf("latest session = %+v, want admin's current session", first)
	}
	var tomRow onlineUser
	for _, row := range page.Data {
		if row.Username == "tom" {
			tomRow = row
		}
	}
	if tomRow.SessionID != session.SessionID(tom) || tomRow.IP != "49.77.52.47" || tomRow.Location != "江苏省 南京市" ||
		tomRow.Browser != "Chrome 139" || tomRow.OS != "Windows 10" || len(tomRow.DeptNames) != 1 || tomRow.DeptNames[0] != "研发部门" ||
		tomRow.Current || tomRow.LoginAt.IsZero() || tomRow.LastAccessAt.Before(tomRow.LoginAt) {
		t.Fatalf("tom row = %+v", tomRow)
	}

	for query, want := range map[string]int{
		"username=TO":         1,
		"ip=192.168":          1,
		"ip=49.77&username=j": 0,
		"count=2":             3,
	} {
		if got := getOnline(t, r, admin, query); got.Page.SumCount != want {
			t.Errorf("query %q total = %d, want %d", query, got.Page.SumCount, want)
		}
	}
	if got := getOnline(t, r, admin, "count=2&page=2"); len(got.Data) != 1 {
		t.Fatalf("page 2 = %+v, want 1 row", got.Data)
	}

	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", admin, kickBody(session.SessionID(admin)), 400, "不能强退当前会话")
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", admin, `{"sessionIds":[]}`, 400, "请选择")
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", admin, `bad`, 400, "请求体格式错误")
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", admin, kickBody("not-exist"), 404, "已下线")
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", admin, kickBody(session.SessionID(tom), session.SessionID(jerry), "not-exist"), 200, "已强退2个会话")
	expectUnauthorized(t, r, tom, "登录已失效")
	expectUnauthorized(t, r, jerry, "登录已失效")
	if page := getOnline(t, r, admin, ""); page.Page.SumCount != 1 {
		t.Fatalf("online after kick = %+v", page.Data)
	}
}

func TestOnlineUsersHideInvalidatedAccounts(t *testing.T) {
	r, _, _ := newOnlineRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	for _, name := range []string{"tom", "jerry"} {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/users", admin, `{"username":"`+name+`","password":"12345678","enabled":true}`, 200, "")
		visit(t, r, login(t, r, name, "12345678"), "203.0.113.5")
	}
	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/2/enabled", admin, `{"enabled":false}`, 200, "已禁用")
	expectAuthCode(t, r, http.MethodPut, "/api/v1/users/3/password", admin, `{"password":"87654321"}`, 200, "")
	if page := getOnline(t, r, admin, ""); page.Page.SumCount != 1 || page.Data[0].Username != "admin" {
		t.Fatalf("online = %+v, want only admin", page.Data)
	}
}

func TestOnlineUsersRespectPermissionAndDataScope(t *testing.T) {
	r, db, session := newOnlineRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	operator := createSecurityUser(t, db, "operator")
	peer := createSecurityUser(t, db, "peer")
	token := login(t, r, operator.Username, "UserPassword123!")
	peerToken := login(t, r, peer.Username, "UserPassword123!")
	visit(t, r, peerToken, "203.0.113.6")
	visit(t, r, admin, "203.0.113.7")

	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/online-users", token, ""); status != http.StatusForbidden {
		t.Fatalf("ungranted list status = %d", status)
	}
	role := model.Role{Name: "monitor", DataScope: model.DataScopeSelf}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserRole{UserID: operator.ID, RoleID: role.ID}).Error; err != nil {
		t.Fatal(err)
	}
	grantSecurityAPI(t, db, role.ID, http.MethodGet, "/api/v1/online-users")
	grantSecurityAPI(t, db, role.ID, http.MethodDelete, "/api/v1/online-users")

	// 仅本人：看不到也踢不掉其他人的会话
	page := getOnline(t, r, token, "")
	if page.Page.SumCount != 1 || page.Data[0].Username != "operator" {
		t.Fatalf("self scope online = %+v", page.Data)
	}
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", token, kickBody(session.SessionID(peerToken)), 404, "已下线")

	// 全部数据：能踢普通用户，但不能踢超级管理员
	if err := db.Model(&role).Update("data_scope", model.DataScopeAll).Error; err != nil {
		t.Fatal(err)
	}
	if page := getOnline(t, r, token, ""); page.Page.SumCount != 3 {
		t.Fatalf("all scope online = %+v", page.Data)
	}
	if status, resp := authCall(t, r, http.MethodDelete, "/api/v1/online-users", token, kickBody(session.SessionID(admin))); status != http.StatusForbidden {
		t.Fatalf("kick admin status = %d, resp = %v", status, resp)
	}
	expectAuthCode(t, r, http.MethodDelete, "/api/v1/online-users", token, kickBody(session.SessionID(peerToken)), 200, "已强退1个会话")
	expectUnauthorized(t, r, peerToken, "登录已失效")
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/auth/profile", admin, ""); status != http.StatusOK {
		t.Fatalf("admin session must survive, status = %d", status)
	}
}
