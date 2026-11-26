package kernel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wike2019/wike_core/model"
	"gorm.io/gorm"
)

type routerCtl struct{}

func (*routerCtl) Path() string      { return "/api/v1/demo" }
func (*routerCtl) GroupName() string { return "演示" }
func (*routerCtl) Build(r *Router, _ *GCore) {
	ok := func(c *gin.Context) { c.String(200, c.FullPath()) }
	r.GET("", "列表", ok).
		POST("", "新增", ok).
		PUT("/:id", "编辑", ok).
		PATCH("/:id", "局部更新", ok).
		DELETE("/:id", "删除", ok)
	sub := r.Group("/sub", func(c *gin.Context) { c.Header("X-Sub", "1") })
	sub.Use(func(c *gin.Context) { c.Header("X-Use", "1") })
	sub.GET("/items/", "子组列表", ok)
}

func TestBuildController(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	routes := BuildController(engine, &routerCtl{}, nil)

	want := []ApiRoute{
		{http.MethodGet, "/api/v1/demo", "演示", "列表"},
		{http.MethodPost, "/api/v1/demo", "演示", "新增"},
		{http.MethodPut, "/api/v1/demo/:id", "演示", "编辑"},
		{http.MethodPatch, "/api/v1/demo/:id", "演示", "局部更新"},
		{http.MethodDelete, "/api/v1/demo/:id", "演示", "删除"},
		{http.MethodGet, "/api/v1/demo/sub/items/", "演示", "子组列表"},
	}
	if !slices.Equal(routes, want) {
		t.Fatalf("routes = %+v", routes)
	}

	// 记录的路径必须与 gin 实际注册的路径一致
	registered := map[string]bool{}
	for _, info := range engine.Routes() {
		registered[apiKey(info.Method, info.Path)] = true
	}
	for _, route := range routes {
		if !registered[apiKey(route.Method, route.Path)] {
			t.Fatalf("%s %s not registered in gin", route.Method, route.Path)
		}
	}

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/demo/sub/items/", nil))
	if w.Code != 200 || w.Header().Get("X-Sub") != "1" || w.Header().Get("X-Use") != "1" {
		t.Fatalf("sub group middleware not applied: %d %v", w.Code, w.Header())
	}
}

func TestJoinPaths(t *testing.T) {
	cases := [][3]string{
		{"/a", "", "/a"},
		{"/a", "/", "/a/"},
		{"/a/", "b", "/a/b"},
		{"/a", "/b/", "/a/b/"},
	}
	for _, c := range cases {
		if got := joinPaths(c[0], c[1]); got != c[2] {
			t.Fatalf("joinPaths(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func listApis(t *testing.T, db *gorm.DB) []model.Api {
	t.Helper()
	var apis []model.Api
	if err := db.Order("id").Find(&apis).Error; err != nil {
		t.Fatal(err)
	}
	return apis
}

func TestSyncApis(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb().DB
	god := God()
	var removedIDs []uint
	god.OnApiRemoved(func(tx *gorm.DB, ids []uint) error {
		removedIDs = append(removedIDs, ids...)
		return nil
	})

	routes := []ApiRoute{
		{http.MethodGet, "/a", "A组", "查A"},
		{http.MethodPost, "/a", "A组", "增A"},
		{http.MethodGet, "/b", "B组", "查B"},
	}
	result, err := god.SyncApis(db, routes)
	if err != nil || result != (ApiSyncResult{Created: 3}) {
		t.Fatalf("first sync = %+v, %v", result, err)
	}
	first := listApis(t, db)
	if len(first) != 3 || first[1].Method != http.MethodPost || first[1].Description != "增A" || first[2].Group != "B组" {
		t.Fatalf("apis = %+v", first)
	}

	if result, err = god.SyncApis(db, routes); err != nil || result != (ApiSyncResult{}) {
		t.Fatalf("idempotent sync = %+v, %v", result, err)
	}

	routes = []ApiRoute{
		{http.MethodGet, "/a", "A组", "查询A"},
		{http.MethodGet, "/b", "C组", "查B"},
		{http.MethodDelete, "/b", "C组", "删B"},
	}
	result, err = god.SyncApis(db, routes)
	if err != nil || result != (ApiSyncResult{Created: 1, Updated: 2, Removed: 1}) {
		t.Fatalf("changed sync = %+v, %v", result, err)
	}
	if !slices.Equal(removedIDs, []uint{first[1].ID}) {
		t.Fatalf("hook got %v, want [%d]", removedIDs, first[1].ID)
	}
	apis := listApis(t, db)
	if len(apis) != 3 || apis[0].ID != first[0].ID || apis[0].Description != "查询A" ||
		apis[1].ID != first[2].ID || apis[1].Group != "C组" || apis[2].Method != http.MethodDelete {
		t.Fatalf("apis after change = %+v", apis)
	}

	if _, err = god.SyncApis(db, append(routes, routes[0])); err == nil {
		t.Fatal("duplicate routes should fail")
	}

	hookErr := errors.New("hook failed")
	god.OnApiRemoved(func(*gorm.DB, []uint) error { return hookErr })
	if _, err = god.SyncApis(db, routes[:1]); !errors.Is(err, hookErr) {
		t.Fatalf("hook error = %v", err)
	}
	if got := listApis(t, db); len(got) != 3 {
		t.Fatalf("failed sync should roll back, apis = %+v", got)
	}
}
