package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

func newMenuRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "menu.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	kernel.BuildController(r, NewMenuController(&kernel.CoreDb{DB: db}), nil)
	return r
}

func call(t *testing.T, r *gin.Engine, method, url, body string) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s status = %d, body = %s", method, url, w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%s %s invalid json %q", method, url, w.Body.String())
	}
	return resp
}

func tree(t *testing.T, r *gin.Engine) []*model.Menu {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/menus/tree", nil))
	var menus []*model.Menu
	if err := json.Unmarshal(w.Body.Bytes(), &menus); err != nil {
		t.Fatalf("tree response %q is not an array", w.Body.String())
	}
	return menus
}

func menuBody(parentID int, name, title string, sort int) string {
	return `{"parentId":` + itoa(parentID) + `,"name":"` + name + `","path":"` + name +
		`","component":"views/routerHolder.vue","hidden":false,"sort":` + itoa(sort) +
		`,"meta":{"title":"` + title + `","icon":"Lock"},"buttons":[{"name":"add","desc":"新增"}]}`
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func expectCode(t *testing.T, resp map[string]any, code float64, msgPart string) {
	t.Helper()
	if resp["code"] != code {
		t.Fatalf("code = %v, want %v, resp = %v", resp["code"], code, resp)
	}
	if msgPart != "" && !strings.Contains(resp["msg"].(string), msgPart) {
		t.Fatalf("msg = %q, want contains %q", resp["msg"], msgPart)
	}
}

func TestMenuTreeEmptyIsArray(t *testing.T) {
	r := newMenuRouter(t)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/menus/tree", nil))
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty tree = %q, want []", w.Body.String())
	}
}

func TestMenuCRUD(t *testing.T) {
	r := newMenuRouter(t)

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", menuBody(0, "permission", "权限管理", 2)), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", menuBody(0, "dashboard", "仪表盘", 1)), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", menuBody(1, "menu", "菜单管理", 1)), 200, "")

	menus := tree(t, r)
	if len(menus) != 2 || menus[0].Name != "dashboard" || menus[1].Name != "permission" {
		t.Fatalf("roots not sorted by sort: %+v", menus)
	}
	perm := menus[1]
	if len(perm.Children) != 1 || perm.Children[0].Name != "menu" || perm.Children[0].Meta.Title != "菜单管理" {
		t.Fatalf("children = %+v", perm.Children)
	}
	if len(perm.Buttons) != 1 || perm.Buttons[0].Desc != "新增" {
		t.Fatalf("buttons = %+v", perm.Buttons)
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", menuBody(0, "menu", "重复", 0)), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", menuBody(99, "orphan", "孤儿", 0)), 400, "父菜单不存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", menuBody(0, "1bad", "非法", 0)), 400, "路由Name")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/menus", `not json`), 400, "请求体")

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/1", menuBody(3, "permission", "权限管理", 2)), 400, "子菜单设为父节点")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/1", menuBody(0, "permission", "权限", 0)), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/1", menuBody(0, "dashboard", "权限", 0)), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/99", menuBody(0, "x", "x", 0)), 404, "菜单不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/menus/abc", menuBody(0, "x", "x", 0)), 400, "菜单ID无效")

	menus = tree(t, r)
	if menus[0].Name != "permission" || menus[0].Meta.Title != "权限" || menus[0].Sort != 0 {
		t.Fatalf("update not applied: %+v", menus[0])
	}

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/menus/1", ""), 400, "请先删除子菜单")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/menus/3", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/menus/1", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/menus/1", ""), 404, "菜单不存在")

	if menus = tree(t, r); len(menus) != 1 || menus[0].Name != "dashboard" {
		t.Fatalf("after delete = %+v", menus)
	}
}
