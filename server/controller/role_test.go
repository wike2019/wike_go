package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

func newRBACRouter(t *testing.T) *gin.Engine {
	r, _, _ := newServerRouter(t)
	return r
}

// newServerRouter 按 main.go 的方式挂载全部控制器并同步 API 表
func newServerRouter(t *testing.T) (*gin.Engine, *gorm.DB, *kernel.GCore) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "rbac.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	core := &kernel.CoreDb{DB: db}
	g := kernel.God()
	r := gin.New()
	r.Use(operatorFromHeader())
	var routes []kernel.ApiRoute
	for _, ctrl := range []kernel.Controller{
		NewMenuController(core), NewRoleController(core), NewApiController(core, g),
		NewDeptController(core), NewUserController(core),
		NewDictionaryController(core), NewDictionaryDetailController(core), NewSettingController(core),
	} {
		routes = append(routes, kernel.BuildController(r, ctrl, g)...)
	}
	if _, err := g.SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	return r, db, g
}

func getJSON[T any](t *testing.T, r *gin.Engine, url string) T {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("GET %s invalid json %q", url, w.Body.String())
	}
	return v
}

func permissionsOf(t *testing.T, r *gin.Engine, roleID string) model.RolePermission {
	t.Helper()
	perm := getJSON[model.RolePermission](t, r, "/api/v1/roles/"+roleID+"/permissions")
	slices.Sort(perm.MenuIDs)
	return perm
}

// 菜单结构：1 permission -> 2 menu(add, edit) -> 3 detail；4 dashboard
func seedRBAC(t *testing.T, r *gin.Engine) {
	t.Helper()
	for _, body := range []string{
		menuBody(0, "permission", "权限管理", 1),
		`{"parentId":1,"name":"menu","path":"menu","component":"c","meta":{"title":"菜单管理"},"buttons":[{"name":"add"},{"name":"edit"}]}`,
		menuBody(2, "detail", "详情", 1),
		menuBody(0, "dashboard", "仪表盘", 0),
	} {
		expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", body), 200, "")
	}
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/roles", `{"name":"运营","remark":"r"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/roles", `{"name":"审计"}`), 200, "")
}

func TestRoleCRUD(t *testing.T) {
	r := newRBACRouter(t)
	if roles := getJSON[[]model.Role](t, r, "/api/v1/roles"); roles == nil || len(roles) != 0 {
		t.Fatalf("empty roles = %v, want []", roles)
	}
	seedRBAC(t, r)

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/roles", `{"name":" 运营 "}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/roles", `{"name":"  "}`), 400, "不能为空")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1", `{"name":"审计"}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1", `{"name":"运营2","remark":"new"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/99", `{"name":"x"}`), 404, "角色不存在")

	roles := getJSON[[]model.Role](t, r, "/api/v1/roles")
	if len(roles) != 2 || roles[0].Name != "运营2" || roles[0].Remark != "new" {
		t.Fatalf("roles = %+v", roles)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[2],"buttons":{"2":["add"]}}`), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/roles/1", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/roles/1", ""), 404, "角色不存在")
	if roleIDs := getJSON[[]uint](t, r, "/api/v1/menus/2/roles"); len(roleIDs) != 0 {
		t.Fatalf("deleted role still assigned: %v", roleIDs)
	}
}

func TestRolePermissions(t *testing.T) {
	r := newRBACRouter(t)
	seedRBAC(t, r)

	perm := permissionsOf(t, r, "1")
	if len(perm.MenuIDs) != 0 || len(perm.Buttons) != 0 {
		t.Fatalf("initial permission = %+v", perm)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[3],"buttons":{"2":["edit","add","add"]}}`), 200, "")
	perm = permissionsOf(t, r, "1")
	if !slices.Equal(perm.MenuIDs, []uint{1, 2, 3}) {
		t.Fatalf("ancestors not granted: %v", perm.MenuIDs)
	}
	if !slices.Equal(perm.Buttons[2], []string{"add", "edit"}) {
		t.Fatalf("buttons = %v", perm.Buttons)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[4],"buttons":{"2":["add"]}}`), 400, "请先勾选菜单")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[2],"buttons":{"2":["export"]}}`), 400, "没有按钮")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[99]}`), 400, "不存在")
	expectCode(t, call(t, r, http.MethodGet, "/api/v1/roles/99/permissions", ""), 404, "角色不存在")

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[4],"buttons":{}}`), 200, "")
	if perm = permissionsOf(t, r, "1"); !slices.Equal(perm.MenuIDs, []uint{4}) || len(perm.Buttons) != 0 {
		t.Fatalf("permission not replaced: %+v", perm)
	}
}

func TestMenuRoles(t *testing.T) {
	r := newRBACRouter(t)
	seedRBAC(t, r)

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/2/roles", `{"roleIds":[1,2]}`), 200, "")
	if roleIDs := getJSON[[]uint](t, r, "/api/v1/menus/2/roles"); !slices.Equal(roleIDs, []uint{1, 2}) {
		t.Fatalf("menu roles = %v", roleIDs)
	}
	if perm := permissionsOf(t, r, "1"); !slices.Equal(perm.MenuIDs, []uint{1, 2}) {
		t.Fatalf("assigning child should grant parent: %v", perm.MenuIDs)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[3],"buttons":{"2":["add","edit"]}}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/1/roles", `{"roleIds":[2]}`), 200, "")
	if perm := permissionsOf(t, r, "1"); len(perm.MenuIDs) != 0 || len(perm.Buttons) != 0 {
		t.Fatalf("removing parent should revoke subtree: %+v", perm)
	}
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/1/roles", `{"roleIds":[2,99]}`), 400, "部分角色不存在")

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/permissions", `{"menuIds":[2],"buttons":{"2":["add","edit"]}}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/2",
		`{"parentId":1,"name":"menu","path":"menu","component":"c","meta":{"title":"菜单管理"},"buttons":[{"name":"edit"}]}`), 200, "")
	if perm := permissionsOf(t, r, "1"); !slices.Equal(perm.Buttons[2], []string{"edit"}) {
		t.Fatalf("removed button should be revoked: %v", perm.Buttons)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/2",
		`{"parentId":4,"name":"menu","path":"menu","component":"c","meta":{"title":"菜单管理"},"buttons":[{"name":"edit"}]}`), 200, "")
	if perm := permissionsOf(t, r, "1"); !slices.Contains(perm.MenuIDs, 4) {
		t.Fatalf("moving menu should grant new parent: %v", perm.MenuIDs)
	}

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/menus/3", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/menus/2", ""), 200, "")
	if perm := permissionsOf(t, r, "1"); slices.Contains(perm.MenuIDs, 2) || len(perm.Buttons) != 0 {
		t.Fatalf("deleted menu still granted: %+v", perm)
	}
}
