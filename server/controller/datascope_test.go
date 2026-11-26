package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/wike2019/server/model"
)

// operatorFromHeader 让测试通过请求头 X-User-Id 指定受数据权限约束的当前用户
func operatorFromHeader() gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, err := strconv.ParseUint(c.GetHeader("X-User-Id"), 10, 64); err == nil && id > 0 {
			c.Set(userIDKey, uint(id))
			c.Set(operatorKey, uint(id))
		}
		c.Next()
	}
}

func callAs(t *testing.T, r *gin.Engine, userID uint, method, url, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("X-User-Id", strconv.Itoa(int(userID)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%s %s invalid json %q", method, url, w.Body.String())
	}
	return resp
}

func visibleUsers(t *testing.T, r *gin.Engine, userID uint) []string {
	t.Helper()
	resp := callAs(t, r, userID, http.MethodGet, "/api/v1/users?count=100", "")
	raw, _ := json.Marshal(resp)
	var page userPage
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(page.Data))
	for _, u := range page.Data {
		names = append(names, u.Username)
	}
	if page.Page.SumCount != len(names) {
		t.Fatalf("sumCount = %d, want %d", page.Page.SumCount, len(names))
	}
	return names
}

// 部门结构：1 总公司 -> 2 研发部 -> 3 前端组；1 -> 4 市场部
// 用户：1 boss(总公司) 2 dev(研发部) 3 fed(前端组) 4 mkt(市场部) 5 dev2(研发部) 6 loner(无部门)
// 角色：1 运营 2 审计
func seedDataScope(t *testing.T, r *gin.Engine) {
	t.Helper()
	seedRBAC(t, r)
	for _, body := range []string{
		`{"name":"总公司"}`,
		`{"parentId":1,"name":"研发部"}`,
		`{"parentId":2,"name":"前端组"}`,
		`{"parentId":1,"name":"市场部"}`,
	} {
		expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", body), 200, "")
	}
	for _, u := range []struct{ name, depts string }{
		{"boss", "[1]"}, {"dev", "[2]"}, {"fed", "[3]"}, {"mkt", "[4]"}, {"dev2", "[2]"}, {"loner", "[]"},
	} {
		body := `{"username":"` + u.name + `","password":"12345678","deptIds":` + u.depts + `}`
		expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", body), 200, "")
	}
}

func setScope(t *testing.T, r *gin.Engine, roleID, body string) {
	t.Helper()
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/"+roleID+"/data-scope", body), 200, "")
}

func TestDataScopeFiltersUsers(t *testing.T) {
	r, _, _ := newServerRouter(t)
	seedDataScope(t, r)
	all := []string{"boss", "dev", "fed", "mkt", "dev2", "loner"}

	if got := visibleUsers(t, r, 0); !slices.Equal(got, all) {
		t.Fatalf("without operator = %v, want all", got)
	}
	if got := visibleUsers(t, r, 6); !slices.Equal(got, []string{"loner"}) {
		t.Fatalf("user without roles = %v, want only self", got)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/2/roles", `{"roleIds":[1]}`), 200, "")
	if got := visibleUsers(t, r, 2); !slices.Equal(got, []string{"dev"}) {
		t.Fatalf("new role default scope = %v, want self only", got)
	}

	cases := []struct {
		scope string
		want  []string
	}{
		{`{"dataScope":2}`, []string{"dev", "dev2"}},
		{`{"dataScope":3}`, []string{"dev", "fed", "dev2"}},
		{`{"dataScope":4}`, []string{"dev"}},
		{`{"dataScope":5,"deptIds":[4]}`, []string{"dev", "mkt"}},
		{`{"dataScope":1}`, all},
	}
	for _, tc := range cases {
		setScope(t, r, "1", tc.scope)
		if got := visibleUsers(t, r, 2); !slices.Equal(got, tc.want) {
			t.Fatalf("scope %s = %v, want %v", tc.scope, got, tc.want)
		}
	}

	setScope(t, r, "1", `{"dataScope":4}`)
	setScope(t, r, "2", `{"dataScope":5,"deptIds":[3]}`)
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/2/roles", `{"roleIds":[1,2]}`), 200, "")
	if got := visibleUsers(t, r, 2); !slices.Equal(got, []string{"dev", "fed"}) {
		t.Fatalf("multiple roles should be merged, got %v", got)
	}

	expectCode(t, callAs(t, r, 2, http.MethodPut, "/api/v1/users/4/enabled", `{"enabled":false}`), 404, "用户不存在")
	expectCode(t, callAs(t, r, 2, http.MethodDelete, "/api/v1/users/1", ""), 404, "用户不存在")
	expectCode(t, callAs(t, r, 2, http.MethodPut, "/api/v1/users/3/enabled", `{"enabled":false}`), 200, "")
}

func visibleDicts(t *testing.T, r *gin.Engine, userID uint) []string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/dictionaries", nil)
	req.Header.Set("X-User-Id", strconv.Itoa(int(userID)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var dicts []model.Dictionary
	if err := json.Unmarshal(w.Body.Bytes(), &dicts); err != nil {
		t.Fatalf("dictionaries invalid json %q", w.Body.String())
	}
	types := make([]string, 0, len(dicts))
	for _, d := range dicts {
		types = append(types, d.Type)
	}
	return types
}

func TestDataScopeFiltersDictionaries(t *testing.T) {
	r, db, _ := newServerRouter(t)
	seedDataScope(t, r)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionaries", `{"name":"管理员","type":"admin_dict","enabled":true}`), 200, "")
	for _, u := range []struct {
		id  uint
		typ string
	}{{2, "dev_dict"}, {3, "fed_dict"}, {4, "mkt_dict"}, {5, "dev2_dict"}} {
		body := `{"name":"` + u.typ + `","type":"` + u.typ + `","enabled":true,"createdBy":99}`
		expectCode(t, callAs(t, r, u.id, http.MethodPost, "/api/v1/dictionaries", body), 200, "")
	}
	all := []string{"admin_dict", "dev_dict", "fed_dict", "mkt_dict", "dev2_dict"}
	if got := visibleDicts(t, r, 0); !slices.Equal(got, all) {
		t.Fatalf("without operator = %v, want all", got)
	}
	if got := visibleDicts(t, r, 2); !slices.Equal(got, []string{"dev_dict"}) {
		t.Fatalf("user without roles = %v, want only own", got)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/2/roles", `{"roleIds":[1]}`), 200, "")
	cases := []struct {
		scope string
		want  []string
	}{
		{`{"dataScope":2}`, []string{"dev_dict", "dev2_dict"}},
		{`{"dataScope":3}`, []string{"dev_dict", "fed_dict", "dev2_dict"}},
		{`{"dataScope":4}`, []string{"dev_dict"}},
		{`{"dataScope":5,"deptIds":[4]}`, []string{"dev_dict", "mkt_dict"}},
		{`{"dataScope":1}`, all},
	}
	for _, tc := range cases {
		setScope(t, r, "1", tc.scope)
		if got := visibleDicts(t, r, 2); !slices.Equal(got, tc.want) {
			t.Fatalf("scope %s = %v, want %v", tc.scope, got, tc.want)
		}
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"a","value":"a","enabled":true}`), 200, "")
	setScope(t, r, "1", `{"dataScope":4}`)
	for _, req := range []struct{ method, url, body string }{
		{http.MethodGet, "/api/v1/dictionaries/options/admin_dict", ""},
		{http.MethodGet, "/api/v1/dictionaries/1/details", ""},
		{http.MethodGet, "/api/v1/dictionaries/1/export", ""},
		{http.MethodPut, "/api/v1/dictionaries/1", `{"name":"x","type":"admin_dict"}`},
		{http.MethodDelete, "/api/v1/dictionaries/1", ""},
		{http.MethodPost, "/api/v1/dictionary-details", `{"dictionaryId":1,"label":"b","value":"b"}`},
	} {
		expectCode(t, callAs(t, r, 2, req.method, req.url, req.body), 404, "字典不存在")
	}
	expectCode(t, callAs(t, r, 2, http.MethodPut, "/api/v1/dictionary-details/1", `{"label":"x","value":"x"}`), 404, "字典项不存在")
	expectCode(t, callAs(t, r, 2, http.MethodDelete, "/api/v1/dictionary-details/1", ""), 404, "字典项不存在")

	expectCode(t, callAs(t, r, 2, http.MethodPut, "/api/v1/dictionaries/2", `{"name":"改名","type":"dev_dict","enabled":true,"createdBy":1}`), 200, "")
	var own model.Dictionary
	db.First(&own, 2)
	if own.Name != "改名" || own.CreatedBy != 2 {
		t.Fatalf("editing should keep creator, got %+v", own)
	}
}

func TestRoleDataScope(t *testing.T) {
	r, db, _ := newServerRouter(t)
	seedDataScope(t, r)

	scope := getJSON[model.RoleDataScope](t, r, "/api/v1/roles/1/data-scope")
	if scope.DataScope != model.DataScopeSelf || scope.DeptIDs == nil || len(scope.DeptIDs) != 0 {
		t.Fatalf("default scope = %+v", scope)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/data-scope", `{"dataScope":0}`), 400, "范围无效")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/data-scope", `{"dataScope":6}`), 400, "范围无效")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/data-scope", `{"dataScope":5}`), 400, "至少选择一个部门")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1/data-scope", `{"dataScope":5,"deptIds":[2,99]}`), 400, "部分部门不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/99/data-scope", `{"dataScope":1}`), 404, "角色不存在")

	setScope(t, r, "1", `{"dataScope":5,"deptIds":[4,2,2]}`)
	scope = getJSON[model.RoleDataScope](t, r, "/api/v1/roles/1/data-scope")
	if scope.DataScope != model.DataScopeCustom || !slices.Equal(scope.DeptIDs, []uint{2, 4}) {
		t.Fatalf("custom scope = %+v", scope)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/roles/1", `{"name":"运营","remark":"x","dataScope":1}`), 200, "")
	if roles := getJSON[[]model.Role](t, r, "/api/v1/roles"); roles[0].DataScope != model.DataScopeCustom {
		t.Fatalf("editing role should keep data scope, got %+v", roles[0])
	}

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/depts/4", ""), 200, "")
	if scope = getJSON[model.RoleDataScope](t, r, "/api/v1/roles/1/data-scope"); !slices.Equal(scope.DeptIDs, []uint{2}) {
		t.Fatalf("deleted dept still in scope: %+v", scope)
	}

	setScope(t, r, "1", `{"dataScope":3,"deptIds":[2]}`)
	if scope = getJSON[model.RoleDataScope](t, r, "/api/v1/roles/1/data-scope"); scope.DataScope != model.DataScopeDeptAndChild || len(scope.DeptIDs) != 0 {
		t.Fatalf("non-custom scope should clear depts: %+v", scope)
	}

	setScope(t, r, "1", `{"dataScope":5,"deptIds":[2]}`)
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/roles/1", ""), 200, "")
	var left int64
	db.Model(&model.RoleDept{}).Count(&left)
	if left != 0 {
		t.Fatalf("role_depts left = %d, want 0", left)
	}
}
