package controller

import (
	"net/http"
	"slices"
	"testing"

	"github.com/wike2019/wike_core/utils"

	"github.com/wike2019/server/model"
)

type userPage struct {
	Data []model.User `json:"data"`
	Page struct {
		SumCount int `json:"sumCount"`
	} `json:"page"`
	Code int `json:"code"`
}

func TestDeptCRUD(t *testing.T) {
	r, _, _ := newServerRouter(t)
	if depts := getJSON[[]model.Dept](t, r, "/api/v1/depts/tree"); depts == nil || len(depts) != 0 {
		t.Fatalf("empty tree = %v, want []", depts)
	}

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"name":"总公司"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"parentId":1,"name":"研发部","sort":1}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"parentId":1,"name":" 研发部 "}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"name":"  "}`), 400, "不能为空")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"parentId":99,"name":"x"}`), 400, "上级部门不存在")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/depts/1", `{"parentId":2,"name":"总公司"}`), 400, "子部门设为上级")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/depts/99", `{"name":"x"}`), 404, "部门不存在")

	tree := getJSON[[]model.Dept](t, r, "/api/v1/depts/tree")
	if len(tree) != 1 || len(tree[0].Children) != 1 || tree[0].Children[0].Name != "研发部" {
		t.Fatalf("tree = %+v", tree)
	}

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/depts/1", ""), 400, "请先删除子部门")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/depts/2", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/depts/2", ""), 404, "部门不存在")
}

func TestUserCRUD(t *testing.T) {
	r, db, _ := newServerRouter(t)
	seedRBAC(t, r)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"name":"总公司"}`), 200, "")

	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users",
		`{"username":"admin","password":"12345678","nickname":"管理员","phone":"17611111111","email":"a@qq.com","enabled":true,"roleIds":[1,2],"deptIds":[1]}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"tom","password":"12345678"}`), 200, "")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"admin","password":"12345678"}`), 400, "已存在")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"a b","password":"12345678"}`), 400, "用户名")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"jerry","password":"123"}`), 400, "密码需为")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"jerry","password":"12345678","phone":"123"}`), 400, "手机号")
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"jerry","password":"12345678","roleIds":[99]}`), 400, "部分角色不存在")

	page := getJSON[userPage](t, r, "/api/v1/users?orderKey=id&desc=true")
	if page.Code != 200 || page.Page.SumCount != 2 || page.Data[0].Username != "tom" {
		t.Fatalf("page = %+v", page)
	}
	admin := page.Data[1]
	if !slices.Equal(admin.RoleIDs, []uint{1, 2}) || !slices.Equal(admin.DeptIDs, []uint{1}) || !admin.Enabled {
		t.Fatalf("admin = %+v", admin)
	}
	if page.Data[0].RoleIDs == nil || page.Data[0].DeptIDs == nil {
		t.Fatalf("empty relations should be [], got %+v", page.Data[0])
	}
	if page = getJSON[userPage](t, r, "/api/v1/users?nickname=%E7%AE%A1%E7%90%86"); page.Page.SumCount != 1 {
		t.Fatalf("nickname filter = %+v", page)
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/1",
		`{"username":"admin","nickname":"Mr","enabled":true,"roleIds":[2],"deptIds":[]}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/1/enabled", `{"enabled":false}`), 200, "已禁用")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/2/roles", `{"roleIds":[1]}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/2/depts", `{"deptIds":[1]}`), 200, "")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/99/roles", `{"roleIds":[1]}`), 404, "用户不存在")

	page = getJSON[userPage](t, r, "/api/v1/users")
	if u := page.Data[0]; u.Nickname != "Mr" || u.Enabled || !slices.Equal(u.RoleIDs, []uint{2}) || len(u.DeptIDs) != 0 {
		t.Fatalf("updated admin = %+v", u)
	}
	if u := page.Data[1]; !slices.Equal(u.RoleIDs, []uint{1}) || !slices.Equal(u.DeptIDs, []uint{1}) {
		t.Fatalf("updated tom = %+v", u)
	}

	var stored model.User
	db.First(&stored, 1)
	if !utils.PasswordVerify("12345678", stored.Password) {
		t.Fatal("editing user should keep password")
	}
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/1/password", `{"password":"abc"}`), 400, "密码需为")
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/users/1/password", `{"password":"newpass1"}`), 200, "")
	db.First(&stored, 1)
	if !utils.PasswordVerify("newpass1", stored.Password) {
		t.Fatal("password not reset")
	}

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/roles/1", ""), 200, "")
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/users/1", ""), 200, "")
	var links int64
	db.Model(&model.UserRole{}).Count(&links)
	if links != 0 {
		t.Fatalf("user_roles left = %d, want 0", links)
	}
}

func TestDeptUsers(t *testing.T) {
	r, _, _ := newServerRouter(t)
	expectCode(t, call(t, r, http.MethodPost, "/api/v1/depts", `{"name":"总公司"}`), 200, "")
	for _, name := range []string{"user1", "user2", "user3"} {
		expectCode(t, call(t, r, http.MethodPost, "/api/v1/users", `{"username":"`+name+`","password":"12345678"}`), 200, "")
	}

	expectCode(t, call(t, r, http.MethodPut, "/api/v1/depts/1/users", `{"userIds":[3,1,1]}`), 200, "")
	if ids := getJSON[[]uint](t, r, "/api/v1/depts/1/users"); !slices.Equal(ids, []uint{1, 3}) {
		t.Fatalf("dept users = %v", ids)
	}
	expectCode(t, call(t, r, http.MethodPut, "/api/v1/depts/1/users", `{"userIds":[2,99]}`), 400, "部分用户不存在")

	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/users/3", ""), 200, "")
	if ids := getJSON[[]uint](t, r, "/api/v1/depts/1/users"); !slices.Equal(ids, []uint{1}) {
		t.Fatalf("deleted user still in dept: %v", ids)
	}
	expectCode(t, call(t, r, http.MethodDelete, "/api/v1/depts/1", ""), 200, "")
	if page := getJSON[userPage](t, r, "/api/v1/users"); len(page.Data[0].DeptIDs) != 0 {
		t.Fatalf("deleted dept still linked: %+v", page.Data[0])
	}
}
