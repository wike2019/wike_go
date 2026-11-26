package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
	"github.com/wike2019/server/workflow"
)

// newWorkflowRouter 预置：1 超级管理员（admin），6 普通用户（部门 8），7 普通用户；启动时写入示例流程
func newWorkflowRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "core.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.User{ID: 1, Username: "admin", Nickname: "管理员", Enabled: true, IsAdmin: true})
	db.Create(&model.User{ID: 6, Username: "wike", Nickname: "wike", Enabled: true})
	db.Create(&model.User{ID: 7, Username: "other", Nickname: "其他", Enabled: true})
	db.Create(&model.Dept{ID: 8, Name: "总部"})
	db.Create(&model.UserDept{UserID: 6, DeptID: 8})
	db.Create(&model.Role{ID: 3, Name: "本部门", DataScope: model.DataScopeDept})
	db.Create(&model.UserRole{UserID: 7, RoleID: 3})
	coreDb := &kernel.CoreDb{DB: db}
	lc := fxtest.NewLifecycle(t)
	wf, err := workflow.NewService(coreDb, viper.New(), nil, lc)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		// X-User-Id 为 1 时模拟超级管理员（不设置 operatorKey）
		if c.GetHeader("X-User-Id") == "1" {
			c.Set(userIDKey, uint(1))
			c.Next()
			return
		}
		operatorFromHeader()(c)
	})
	for _, ctrl := range []kernel.Controller{NewWorkflowDesignController(wf, coreDb, nil), NewWorkflowController(wf, coreDb),
		NewWorkflowMonitorController(wf, coreDb)} {
		kernel.BuildController(r, ctrl, nil)
	}
	return r, db
}

func TestWorkflowSeedAndApproveViaAPI(t *testing.T) {
	r, db := newWorkflowRouter(t)
	var menus int64
	db.Model(&model.Menu{}).Where("name IN ?", []string{"workflow", "wfStart", "wfTodo", "wfMine", "wfDone", "wfDesign", "wfMonitor"}).Count(&menus)
	if menus != 7 {
		t.Fatalf("seeded menus = %d", menus)
	}
	var leave model.WfDefinition
	db.Where("seed_key = ?", "leave").First(&leave)
	if leave.Version != 1 || !leave.Enabled {
		t.Fatalf("leave demo = %+v", leave)
	}

	start := fmt.Sprintf(`{"definitionId":%d,"form":{"leaveType":"年假","days":2,"period":["2026-10-01","2026-10-02"],"reason":"回家"}}`, leave.ID)
	resp := callAs(t, r, 6, http.MethodPost, "/api/v1/workflow/instances", start)
	instID := uint(resp["id"].(float64))
	// 部门没有负责人，由超级管理员审批
	count := callAs(t, r, 1, http.MethodGet, "/api/v1/workflow/tasks/count", "")
	if count["count"] != float64(1) {
		t.Fatalf("admin todo count = %v", count)
	}
	expectCode(t, callAs(t, r, 7, http.MethodGet, fmt.Sprintf("/api/v1/workflow/instances/%d", instID), ""), 403, "无权")
	detail := callAs(t, r, 1, http.MethodGet, fmt.Sprintf("/api/v1/workflow/instances/%d", instID), "")
	myTasks := detail["myTasks"].([]any)
	if len(myTasks) != 1 {
		t.Fatalf("admin myTasks = %v", detail["myTasks"])
	}
	taskID := uint(myTasks[0].(map[string]any)["taskId"].(float64))
	expectCode(t, callAs(t, r, 7, http.MethodPost, fmt.Sprintf("/api/v1/workflow/tasks/%d/action", taskID), `{"action":"approve"}`), 400, "当前审批人")
	expectCode(t, callAs(t, r, 1, http.MethodPost, fmt.Sprintf("/api/v1/workflow/tasks/%d/action", taskID), `{"action":"reject"}`), 400, "审批意见")
	expectCode(t, callAs(t, r, 1, http.MethodPost, fmt.Sprintf("/api/v1/workflow/tasks/%d/action", taskID), `{"action":"approve","comment":"同意"}`), 200, "")

	mine := callAs(t, r, 6, http.MethodGet, "/api/v1/workflow/instances/mine", "")
	if rows := mine["data"].([]any); len(rows) != 1 || rows[0].(map[string]any)["current"] != "人事复核" {
		t.Fatalf("mine = %v", mine)
	}
	// 用户 7 的数据权限为本部门（无部门），看不到用户 6 的申请
	list := callAs(t, r, 7, http.MethodGet, "/api/v1/workflow/monitor/instances", "")
	if rows := list["data"].([]any); len(rows) != 0 {
		t.Fatalf("scoped monitor rows = %v", rows)
	}
	expectCode(t, callAs(t, r, 7, http.MethodPost, fmt.Sprintf("/api/v1/workflow/monitor/instances/%d/cancel", instID), `{}`), 404, "数据范围")
	expectCode(t, callAs(t, r, 1, http.MethodPost, fmt.Sprintf("/api/v1/workflow/monitor/instances/%d/cancel", instID), `{"comment":"测试"}`), 200, "")
}

func wfRaw(t *testing.T, r *gin.Engine, uid uint, method, url, body string) string {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("X-User-Id", strconv.Itoa(int(uid)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Body.String()
}

func TestWorkflowValidateAndPublishProblems(t *testing.T) {
	r, _ := newWorkflowRouter(t)
	resp := callAs(t, r, 1, http.MethodPost, "/api/v1/workflow/definitions", `{"name":"测试流程"}`)
	id := uint(resp["id"].(float64))
	bad := `"graph":{"nodes":[{"id":"s","type":"wf-start"},{"id":"a","type":"wf-approve","properties":{"approverType":"user"}},{"id":"e","type":"wf-success"}],
		"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"a"},{"id":"2","type":"wf-flow","sourceNodeId":"a","targetNodeId":"e"}]}`
	if body := wfRaw(t, r, 1, http.MethodPost, "/api/v1/workflow/definitions/validate", "{"+bad+"}"); !strings.Contains(body, `"nodeId":"a"`) ||
		!strings.Contains(body, "请选择审批人") {
		t.Fatalf("validate = %s", body)
	}
	if body := wfRaw(t, r, 1, http.MethodPut, fmt.Sprintf("/api/v1/workflow/definitions/%d", id), `{"name":"测试流程",`+bad+"}"); !strings.Contains(body, `"dirty"`) {
		t.Fatalf("save draft = %s", body)
	}
	resp = callAs(t, r, 1, http.MethodPost, fmt.Sprintf("/api/v1/workflow/definitions/%d/publish", id), `{}`)
	expectCode(t, resp, 400, "请选择审批人")
	if probs, ok := resp["problems"].([]any); !ok || len(probs) != 1 {
		t.Fatalf("publish problems = %v", resp)
	}
	expectCode(t, callAs(t, r, 1, http.MethodPut, fmt.Sprintf("/api/v1/workflow/definitions/%d/enabled", id), `{"enabled":true}`), 400, "尚未发布")
	copied := callAs(t, r, 6, http.MethodPost, fmt.Sprintf("/api/v1/workflow/definitions/%d/copy", id), "")
	if copied["name"] != "测试流程（副本）" {
		t.Fatalf("copy = %v", copied)
	}
	var leaveID float64
	for _, d := range func() []any {
		var out []any
		_ = json.Unmarshal([]byte(wfRaw(t, r, 1, http.MethodGet, "/api/v1/workflow/definitions", "")), &out)
		return out
	}() {
		if m := d.(map[string]any); m["name"] == "请假申请" {
			leaveID = m["id"].(float64)
		}
	}
	callAs(t, r, 6, http.MethodPost, "/api/v1/workflow/instances",
		fmt.Sprintf(`{"definitionId":%d,"form":{"leaveType":"年假","days":1,"period":["2026-10-01","2026-10-01"],"reason":"x"}}`, int(leaveID)))
	expectCode(t, callAs(t, r, 1, http.MethodDelete, fmt.Sprintf("/api/v1/workflow/definitions/%d", int(leaveID)), ""), 400, "不能删除")
	expectCode(t, callAs(t, r, 1, http.MethodDelete, fmt.Sprintf("/api/v1/workflow/definitions/%d", id), ""), 200, "")
}
