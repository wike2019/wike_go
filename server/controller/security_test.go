package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/server/mailer/mailertest"
	"github.com/wike2019/server/model"
	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"
	"github.com/wike2019/wike_core/utils"
	"gorm.io/gorm"
)

func secureRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	r, db := newAuthRouter(t)
	core, g := &kernel.CoreDb{DB: db}, kernel.God()
	for _, ctrl := range []kernel.Controller{NewRoleController(core), NewMenuController(core), NewApiController(core, g), NewSettingController(core), NewDeptController(core)} {
		kernel.BuildController(r, ctrl, g)
	}
	var routes []kernel.ApiRoute
	for _, route := range r.Routes() {
		routes = append(routes, kernel.ApiRoute{Method: route.Method, Path: route.Path})
	}
	if _, err := g.SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	return r, db
}

func createSecurityUser(t *testing.T, db *gorm.DB, name string) model.User {
	t.Helper()
	hash, err := utils.PasswordHash("UserPassword123!")
	if err != nil {
		t.Fatal(err)
	}
	u := model.User{Username: name, Password: hash, Enabled: true}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func grantSecurityAPI(t *testing.T, db *gorm.DB, roleID uint, method, path string) {
	t.Helper()
	var api coreModel.Api
	if err := db.Where("method = ? AND path = ?", method, path).First(&api).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.RoleApi{RoleID: roleID, ApiID: api.ID}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestAuthorizationUsesMethodAndRouteAndRevokesImmediately(t *testing.T) {
	r, db := secureRouter(t)
	u := createSecurityUser(t, db, "reader")
	token := login(t, r, u.Username, "UserPassword123!")
	for _, path := range []string{"/api/v1/users", "/api/v1/roles", "/api/v1/settings/mail"} {
		if status, _ := authCall(t, r, http.MethodGet, path, token, ""); status != 403 {
			t.Fatalf("ungranted %s: %d", path, status)
		}
	}
	role := model.Role{Name: "reader", DataScope: model.DataScopeSelf}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserRole{UserID: u.ID, RoleID: role.ID}).Error; err != nil {
		t.Fatal(err)
	}
	grantSecurityAPI(t, db, role.ID, http.MethodGet, "/api/v1/users")
	status, page := authCall(t, r, http.MethodGet, "/api/v1/users", token, "")
	if status != 200 || len(page["data"].([]any)) != 1 {
		t.Fatalf("authorized scope: %d %v", status, page)
	}
	if status, _ := authCall(t, r, http.MethodPost, "/api/v1/users", token, `{}`); status != 403 {
		t.Fatalf("method bypass: %d", status)
	}
	grantSecurityAPI(t, db, role.ID, http.MethodPut, "/api/v1/users/:id/password")
	url := fmt.Sprintf("/api/v1/users/%d/password", u.ID)
	expectAuthCode(t, r, http.MethodPut, url, token, `{"password":"ChangedPassword123!"}`, 200, "")
	expectUnauthorized(t, r, token, "登录已失效")
	token = login(t, r, u.Username, "ChangedPassword123!")
	if err := db.Where("role_id = ?", role.ID).Delete(&model.RoleApi{}).Error; err != nil {
		t.Fatal(err)
	}
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/users", token, ""); status != 403 {
		t.Fatalf("revoked grant: %d", status)
	}
}

func TestOrdinaryEditorCannotEscalateOrResetAdministrator(t *testing.T) {
	r, db := secureRouter(t)
	u := createSecurityUser(t, db, "editor")
	role := model.Role{Name: "editor", DataScope: model.DataScopeAll}
	if err := db.Create(&role).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.UserRole{UserID: u.ID, RoleID: role.ID}).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/users/:id", "/api/v1/users/:id/password", "/api/v1/users/:id/roles", "/api/v1/users/:id/depts", "/api/v1/roles/:id/data-scope"} {
		grantSecurityAPI(t, db, role.ID, http.MethodPut, path)
	}
	other := model.Role{Name: "higher", DataScope: model.DataScopeAll}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	token := login(t, r, u.Username, "UserPassword123!")
	for _, req := range []struct{ path, body string }{
		{fmt.Sprintf("/api/v1/users/%d/roles", u.ID), fmt.Sprintf(`{"roleIds":[%d]}`, other.ID)},
		{fmt.Sprintf("/api/v1/users/%d", u.ID), fmt.Sprintf(`{"username":"editor","enabled":true,"roleIds":[%d]}`, other.ID)},
		{"/api/v1/users/1/password", `{"password":"NewAdminPassword123!"}`},
		{fmt.Sprintf("/api/v1/roles/%d/data-scope", role.ID), `{"dataScope":1}`},
	} {
		if status, body := authCall(t, r, http.MethodPut, req.path, token, req.body); status != 403 {
			t.Fatalf("escalation %s: %d %v", req.path, status, body)
		}
	}
	// Editing ordinary fields while retaining current relations remains possible.
	expectAuthCode(t, r, http.MethodPut, fmt.Sprintf("/api/v1/users/%d", u.ID), token,
		fmt.Sprintf(`{"username":"editor","enabled":true,"nickname":"edited","roleIds":[%d]}`, role.ID), 200, "")
	login(t, r, "admin", testAdminPassword)
}

func TestPasswordResetAndDisableInvalidateSessions(t *testing.T) {
	r, db := secureRouter(t)
	u := createSecurityUser(t, db, "victim")
	token := login(t, r, u.Username, "UserPassword123!")
	admin := login(t, r, "admin", testAdminPassword)
	expectAuthCode(t, r, http.MethodPut, fmt.Sprintf("/api/v1/users/%d/password", u.ID), admin, `{"password":"ChangedPassword123!"}`, 200, "")
	expectUnauthorized(t, r, token, "登录已失效")
	token = login(t, r, u.Username, "ChangedPassword123!")
	url := fmt.Sprintf("/api/v1/users/%d/enabled", u.ID)
	expectAuthCode(t, r, http.MethodPut, url, admin, `{"enabled":false}`, 200, "")
	expectAuthCode(t, r, http.MethodPut, url, admin, `{"enabled":true}`, 200, "")
	expectUnauthorized(t, r, token, "登录已失效")
}

func TestBootstrapPassword(t *testing.T) {
	_, db := newAuthRouter(t)
	if err := db.Exec("DELETE FROM users").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIKE_ADMIN_PASSWORD", "123456")
	if err := seedAdmin(db); err == nil {
		t.Fatal("weak explicit bootstrap secret accepted")
	}
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err == nil {
		t.Fatal("missing bootstrap secret accepted")
	}
	var count int64
	db.Model(&model.User{}).Count(&count)
	if count != 0 {
		t.Fatal("administrator created despite invalid bootstrap password")
	}
	t.Setenv("WIKE_ADMIN_PASSWORD", testAdminPassword)
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	var admin model.User
	if err := db.Where("username = ? AND is_admin = ?", "admin", true).First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if !utils.PasswordVerify(testAdminPassword, admin.Password) {
		t.Fatal("administrator must use the supplied password")
	}
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err != nil {
		t.Fatalf("existing safe account should not require bootstrap secret: %v", err)
	}
}

func TestBootstrapRequiresLegacyDefaultRotation(t *testing.T) {
	_, db := newAuthRouter(t)
	hash, err := utils.PasswordHash(defaultAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.User{}).Where("username = ?", "admin").Update("password", hash).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIKE_ADMIN_PASSWORD", "")
	if err := seedAdmin(db); err == nil {
		t.Fatal("legacy default password must prevent startup without a replacement")
	}
	var kept model.User
	if err := db.Where("username = ?", "admin").First(&kept).Error; err != nil || kept.Password != hash {
		t.Fatalf("default password must be kept without WIKE_ADMIN_PASSWORD: %v", err)
	}
	t.Setenv("WIKE_ADMIN_PASSWORD", testAdminPassword)
	if err := seedAdmin(db); err != nil {
		t.Fatal(err)
	}
	var admin model.User
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if !utils.PasswordVerify(testAdminPassword, admin.Password) || admin.SessionVersion != 1 {
		t.Fatal("legacy account was not rotated atomically")
	}
}

func TestLoginRateLimit(t *testing.T) {
	r, _ := newAuthRouter(t)
	body := `{"username":"admin","password":"incorrect"}`
	for i := 0; i < 3; i++ {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", body, 400, "用户名或密码错误")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 429 || !strings.Contains(w.Body.String(), "限制1小时") {
		t.Fatalf("ban after 3 failures: %d %s", w.Code, w.Body.String())
	}
	if retry, _ := strconv.Atoi(w.Header().Get("Retry-After")); retry <= 0 || retry > 3600 {
		t.Fatalf("Retry-After = %q", w.Header().Get("Retry-After"))
	}
	status, resp := authCall(t, r, http.MethodPost, "/api/v1/auth/login", "", body)
	status, resp = authCall(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"admin","password":"`+testAdminPassword+`"}`)
	if status != 429 {
		t.Fatalf("correct password during ban: %d %v", status, resp)
	}
}

func TestLoginSuccessClearsFailureCount(t *testing.T) {
	r, _ := newAuthRouter(t)
	for i := 0; i < 2; i++ {
		expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"admin","password":"incorrect"}`, 400, "用户名或密码错误")
	}
	if token := login(t, r, "admin", testAdminPassword); token == "" {
		t.Fatal("expected login after two failures")
	}
	expectAuthCode(t, r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"admin","password":"incorrect"}`, 400, "用户名或密码错误")
}

func TestRequestAndPaginationLimits(t *testing.T) {
	r, _ := newAuthRouter(t)
	admin := login(t, r, "admin", testAdminPassword)
	for _, query := range []string{"count=-1", "page=-1", "count=101", "page=9223372036854775807&count=100"} {
		if status, _ := authCall(t, r, http.MethodGet, "/api/v1/users?"+query, admin, ""); status != 400 {
			t.Fatalf("invalid %s: %d", query, status)
		}
	}
	for _, length := range []int64{-1, (1 << 20) + 1} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
		req.ContentLength = length
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 413 {
			t.Fatalf("body limit for length %d: %d", length, w.Code)
		}
	}
}

func TestMailCredentialsBoundToDestination(t *testing.T) {
	r, db := secureRouter(t)
	sink := mailertest.NewServer(t, "PLAIN")
	saved := model.MailConfig{Host: "original.example.invalid", Port: 465, Encryption: model.MailEncryptionSSL, From: "a@example.com", Password: "synthetic-secret"}
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Setting{Key: model.SettingMail, Value: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
	admin := login(t, r, "admin", testAdminPassword)
	body := fmt.Sprintf(`{"host":"%s","port":%d,"encryption":"none","from":"a@example.com","to":"b@example.com"}`, sink.Host, sink.Port)
	for _, req := range []struct{ method, path string }{{http.MethodPost, "/api/v1/settings/mail/test"}, {http.MethodPut, "/api/v1/settings/mail"}} {
		expectAuthCode(t, r, req.method, req.path, admin, body, 400, "重新输入")
	}
	if len(sink.Messages()) != 0 {
		t.Fatal("saved credential sent to changed destination")
	}
}

func TestCombinedPermissionSaveIsAtomic(t *testing.T) {
	r, db, _ := newServerRouter(t)
	seedRBAC(t, r)
	var api coreModel.Api
	if err := db.First(&api).Error; err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"menuIds":[2],"buttons":{"2":["add"]},"apiIds":[%d]}`, api.ID)
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", body), 200, "")
	// Force failure at the last stage of the transaction, after menus/APIs were changed.
	if err := db.Exec("CREATE TRIGGER reject_button BEFORE INSERT ON role_buttons BEGIN SELECT RAISE(ABORT, 'test rollback'); END").Error; err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected storage failure")
			}
		}()
		call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[2,4],"buttons":{"2":["edit"]},"apiIds":[]}`)
	}()
	perm := permissionsOf(t, r, "1")
	if !sameIDs(perm.MenuIDs, []uint{1, 2}) || len(perm.Buttons[2]) != 1 || perm.Buttons[2][0] != "add" {
		t.Fatalf("partial menu write: %+v", perm)
	}
	var links []model.RoleApi
	if err := db.Where("role_id = ?", 1).Find(&links).Error; err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].ApiID != api.ID {
		t.Fatalf("partial API write: %+v", links)
	}
}
