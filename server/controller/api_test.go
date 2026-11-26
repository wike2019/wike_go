package controller

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"

	"github.com/wike2019/server/model"
)

type apiPage struct {
	Data []coreModel.Api `json:"data"`
	Page struct {
		SumPage  int `json:"sumPage"`
		SumCount int `json:"sumCount"`
		CurPage  int `json:"page"`
		Count    int `json:"count"`
	} `json:"page"`
	Code int `json:"code"`
}

func findApi(t *testing.T, apis []coreModel.Api, method, path string) coreModel.Api {
	t.Helper()
	for _, api := range apis {
		if api.Method == method && api.Path == path {
			return api
		}
	}
	t.Fatalf("api %s %s not found in %+v", method, path, apis)
	return coreModel.Api{}
}

func TestApiListAndGroups(t *testing.T) {
	r, _, _ := newServerRouter(t)

	all := getJSON[[]coreModel.Api](t, r, "/api/v1/apis/all")
	if len(all) != len(r.Routes()) {
		t.Fatalf("API registry has %d entries for %d routes", len(all), len(r.Routes()))
	}
	for _, route := range r.Routes() {
		findApi(t, all, route.Method, route.Path)
	}
	if api := findApi(t, all, http.MethodPut, "/api/v1/menus/:id/roles"); api.Group != "菜单管理" || api.Description != "设置可访问菜单的角色" {
		t.Fatalf("menu api = %+v", api)
	}
	if api := findApi(t, all, http.MethodGet, "/api/v1/apis"); api.Group != "API管理" {
		t.Fatalf("api group = %+v", api)
	}

	groups := getJSON[[]string](t, r, "/api/v1/apis/groups")
	slices.Sort(groups)
	if !slices.Equal(groups, []string{"API管理", "字典管理", "字典项管理", "用户管理", "系统配置", "菜单管理", "角色管理", "部门管理"}) {
		t.Fatalf("groups = %v", groups)
	}

	page := getJSON[apiPage](t, r, "/api/v1/apis")
	if page.Code != 200 || len(page.Data) != 10 || page.Page.SumCount != len(all) || page.Page.SumPage != (len(all)+9)/10 || page.Page.CurPage != 1 {
		t.Fatalf("default page = %+v", page)
	}

	page = getJSON[apiPage](t, r, "/api/v1/apis?group=API%E7%AE%A1%E7%90%86&count=100")
	if page.Page.SumCount != 5 {
		t.Fatalf("group filter = %+v", page)
	}
	page = getJSON[apiPage](t, r, "/api/v1/apis?method=PUT&path=roles&count=100")
	if page.Page.SumCount != 7 {
		t.Fatalf("method+path filter = %+v", page)
	}
	page = getJSON[apiPage](t, r, "/api/v1/apis?description=%E8%A7%92%E8%89%B2&count=100")
	for _, api := range page.Data {
		if !slices.Contains([]rune(api.Description), '角') {
			t.Fatalf("description filter returned %+v", api)
		}
	}

	page = getJSON[apiPage](t, r, "/api/v1/apis?orderKey=path&desc=true&count=100")
	if !slices.IsSortedFunc(page.Data, func(a, b coreModel.Api) int {
		if a.Path > b.Path {
			return -1
		}
		if a.Path < b.Path {
			return 1
		}
		return 0
	}) {
		t.Fatalf("not sorted by path desc: %+v", page.Data)
	}
	page = getJSON[apiPage](t, r, "/api/v1/apis?orderKey=id;drop&count=3")
	if len(page.Data) != 3 || page.Data[0].ID != 1 {
		t.Fatalf("unknown orderKey should fall back to id: %+v", page.Data)
	}
}

func TestApiPaginationFixedRows(t *testing.T) {
	r, db, _ := newServerRouter(t)
	if err := db.Where("1 = 1").Delete(&coreModel.Api{}).Error; err != nil {
		t.Fatal(err)
	}
	rows := make([]coreModel.Api, 23)
	for i := range rows {
		rows[i] = coreModel.Api{ID: uint(100 + i), Method: "GET", Path: fmt.Sprintf("/fixture/%d", i), Group: "fixture"}
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ page, count, length, first int }{{1, 10, 10, 100}, {2, 10, 10, 110}, {3, 10, 3, 120}, {4, 10, 0, 0}, {2, 7, 7, 107}} {
		got := getJSON[apiPage](t, r, fmt.Sprintf("/api/v1/apis?page=%d&count=%d", tc.page, tc.count))
		if got.Page.SumCount != 23 || got.Page.SumPage != (23+tc.count-1)/tc.count || len(got.Data) != tc.length || (tc.length > 0 && got.Data[0].ID != uint(tc.first)) {
			t.Fatalf("page %+v: %+v", tc, got)
		}
	}
}

func TestApiRoles(t *testing.T) {
	r, db, g := newServerRouter(t)
	seedRBAC(t, r)

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/apis/1/roles", `{"roleIds":[1,2,1]}`), 200, "")
	if roleIDs := getJSON[[]uint](t, r, "/api/v1/apis/1/roles"); !slices.Equal(roleIDs, []uint{1, 2}) {
		t.Fatalf("api roles = %v", roleIDs)
	}
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/apis/1/roles", `{"roleIds":[2,99]}`), 400, "部分角色不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/apis/999/roles", `{"roleIds":[1]}`), 404, "API不存在")
	expectCode(t, call(t, r, http.MethodGet, "/api/v1/apis/abc/roles", ""), 400, "APIID无效")

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/apis", `{"apiIds":[3,2,3]}`), 200, "")
	if apiIDs := getJSON[[]uint](t, r, "/api/v1/roles/1/apis"); !slices.Equal(apiIDs, []uint{2, 3}) {
		t.Fatalf("role apis = %v", apiIDs)
	}
	if roleIDs := getJSON[[]uint](t, r, "/api/v1/apis/1/roles"); !slices.Equal(roleIDs, []uint{2}) {
		t.Fatalf("saving role apis should replace old grants: %v", roleIDs)
	}
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/apis", `{"apiIds":[2,999]}`), 400, "部分API不存在")
	expectCode(t, call(t, r, http.MethodGet, "/api/v1/roles/99/apis", ""), 404, "角色不存在")

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/roles/2", ""), 200, "")
	if roleIDs := getJSON[[]uint](t, r, "/api/v1/apis/1/roles"); len(roleIDs) != 0 {
		t.Fatalf("deleted role still granted: %v", roleIDs)
	}

	// 模拟下线 ID 为 3 的接口后重启同步，授权应一并清理
	var apis []coreModel.Api
	if err := db.Order("id").Find(&apis).Error; err != nil {
		t.Fatal(err)
	}
	var routes []kernel.ApiRoute
	for _, api := range apis {
		if api.ID != 3 {
			routes = append(routes, kernel.ApiRoute{Method: api.Method, Path: api.Path, Group: api.Group, Description: api.Description})
		}
	}
	if result, err := g.SyncApis(db, routes); err != nil || result.Removed != 1 {
		t.Fatalf("sync = %+v, %v", result, err)
	}
	if apiIDs := getJSON[[]uint](t, r, "/api/v1/roles/1/apis"); !slices.Equal(apiIDs, []uint{2}) {
		t.Fatalf("removed api still granted: %v", apiIDs)
	}
	var orphans int64
	if err := db.Model(&model.RoleApi{}).Where("api_id = ?", 3).Count(&orphans).Error; err != nil || orphans != 0 {
		t.Fatalf("orphans = %d, %v", orphans, err)
	}
}
