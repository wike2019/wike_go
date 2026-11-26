package workflow

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// 测试数据：1 超级管理员，2 员工（部门 10），3 部门负责人，4、5 普通审批人
func newTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "core.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, u := range []model.User{
		{ID: 1, Username: "admin", Nickname: "管理员", Enabled: true, IsAdmin: true},
		{ID: 2, Username: "emp", Nickname: "员工", Enabled: true},
		{ID: 3, Username: "boss", Nickname: "负责人", Enabled: true},
		{ID: 4, Username: "a", Nickname: "甲", Enabled: true},
		{ID: 5, Username: "b", Nickname: "乙", Enabled: true},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	db.Create(&model.Dept{ID: 10, Name: "研发部", LeaderID: 3})
	db.Create(&model.UserDept{UserID: 2, DeptID: 10})
	s, err := newService(db, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.sync = true
	return s, db
}

func publishDemo(t *testing.T, s *Service, name, graph string, form FormSchema) uint {
	t.Helper()
	formRaw, _ := json.Marshal(form)
	d, err := s.CreateDefinition(Actor{UserID: 1, Admin: true}, DefinitionInput{Name: name, Graph: json.RawMessage(graph), Form: formRaw})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(Actor{UserID: 1, Admin: true}, d.ID, ""); err != nil {
		t.Fatalf("publish %s: %v", name, err)
	}
	return d.ID
}

func pending(t *testing.T, db *gorm.DB, inst uint) map[uint]model.WfTask {
	t.Helper()
	var tasks []model.WfTask
	db.Where("instance_id = ? AND status = ?", inst, model.WfTaskPending).Find(&tasks)
	out := map[uint]model.WfTask{}
	for _, task := range tasks {
		out[task.AssigneeID] = task
	}
	return out
}

func mustAct(t *testing.T, s *Service, uid, task uint, in ActInput) {
	t.Helper()
	if err := s.Act(Actor{UserID: uid}, task, in); err != nil {
		t.Fatalf("user %d act %s on %d: %v", uid, in.Action, task, err)
	}
}

func status(t *testing.T, db *gorm.DB, id uint) model.WfInstance {
	t.Helper()
	var inst model.WfInstance
	db.First(&inst, id)
	return inst
}

func leaveGraph() (string, FormSchema) {
	b := &graphBuilder{}
	b.node("start", NodeStart, 0, 0, "开始", NodeProps{})
	b.node("submit", NodeApprove, 0, 0, "提交请假", NodeProps{ApproverType: ApproverInitiator})
	dept := approve(ApproverDeptLeader, ModeAny)
	dept.ReturnTargets, dept.AllowReturnInitiator = []string{"submit"}, true
	b.node("dept", NodeApprove, 0, 0, "部门审批", dept)
	b.node("days", NodeDecision, 0, 0, "天数", NodeProps{})
	b.node("gm", NodeApprove, 0, 0, "总经理", users(approve("", ModeAny), 1))
	hr := users(approve("", ModeAny), 4)
	hr.ReturnTargets = []string{"dept"}
	b.node("hr", NodeApprove, 0, 0, "人事复核", hr)
	b.node("ok", NodeSuccess, 0, 0, "成功", NodeProps{})
	b.edge("e1", "start", "submit", "", EdgeProps{})
	b.edge("e2", "submit", "dept", "", EdgeProps{})
	b.edge("e3", "dept", "days", "", EdgeProps{})
	b.edge("e4", "days", "gm", "", EdgeProps{Condition: "days > 3"})
	b.edge("e5", "days", "hr", "", EdgeProps{IsDefault: true})
	b.edge("e6", "gm", "hr", "", EdgeProps{})
	b.edge("e7", "hr", "ok", "", EdgeProps{})
	return b.build(), FormSchema{Fields: []FormField{{Key: "days", Label: "天数", Type: FieldNumber, Required: true, Min: num(0.5), Precision: 1}}}
}

func TestLeaveFlowWithDecisionAndReturn(t *testing.T) {
	s, db := newTestService(t)
	graph, form := leaveGraph()
	def := publishDemo(t, s, "请假", graph, form)

	if _, err := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{}}); err == nil ||
		!strings.Contains(err.Error(), "请填写「天数」") {
		t.Fatalf("missing field err = %v", err)
	}
	inst, err := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{"days": 5.0}})
	if err != nil {
		t.Fatal(err)
	}
	if got := status(t, db, inst.ID); got.Status != model.WfRunning || got.Current != "部门审批" {
		t.Fatalf("after start = %s %s", got.Status, got.Current)
	}
	tasks := pending(t, db, inst.ID)
	if _, ok := tasks[3]; !ok || len(tasks) != 1 {
		t.Fatalf("dept leader should get task, got %v", tasks)
	}
	if err := s.Act(Actor{UserID: 4}, tasks[3].ID, ActInput{Action: ActApprove}); err == nil {
		t.Fatal("non-assignee must not act")
	}
	if err := s.Act(Actor{UserID: 3}, tasks[3].ID, ActInput{Action: ActReturn, Target: "submit"}); err == nil {
		t.Fatal("return requires comment")
	}
	// 退回到提交节点：发起人收到待办，可以修改表单后重新提交
	mustAct(t, s, 3, tasks[3].ID, ActInput{Action: ActReturn, Target: "submit", Comment: "天数写错了"})
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[2]; !ok {
		t.Fatalf("initiator should get resubmit task, got %v", tasks)
	}
	mustAct(t, s, 2, tasks[2].ID, ActInput{Action: ActApprove, Form: map[string]any{"days": 2.0}})
	tasks = pending(t, db, inst.ID)
	mustAct(t, s, 3, tasks[3].ID, ActInput{Action: ActApprove})
	// 天数改为 2，不经过总经理
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[4]; !ok || len(tasks) != 1 {
		t.Fatalf("hr should get task, got %v", tasks)
	}
	mustAct(t, s, 4, tasks[4].ID, ActInput{Action: ActReturn, Target: "dept", Comment: "请再确认"})
	tasks = pending(t, db, inst.ID)
	mustAct(t, s, 3, tasks[3].ID, ActInput{Action: ActApprove})
	tasks = pending(t, db, inst.ID)
	mustAct(t, s, 4, tasks[4].ID, ActInput{Action: ActApprove, Comment: "同意"})
	got := status(t, db, inst.ID)
	if got.Status != model.WfApproved || got.FinishedAt == nil {
		t.Fatalf("final status = %s", got.Status)
	}
	if d, err := s.Detail(Actor{UserID: 5}, inst.ID, false); err == nil || d != nil {
		t.Fatal("unrelated user must not see detail")
	}
	d, err := s.Detail(Actor{UserID: 2}, inst.ID, false)
	if err != nil || d.NodeStates["ok"] != model.WfRunDone || d.NodeStates["gm"] != "" {
		t.Fatalf("detail states = %v, %v", d.NodeStates, err)
	}

	inst2, _ := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{"days": 10.0}})
	mustAct(t, s, 3, pending(t, db, inst2.ID)[3].ID, ActInput{Action: ActApprove})
	if _, ok := pending(t, db, inst2.ID)[1]; !ok {
		t.Fatal("days > 3 should go to gm")
	}
	if err := s.Withdraw(Actor{UserID: 2}, inst2.ID, ""); err == nil {
		t.Fatal("withdraw after approval must fail")
	}
}

func TestWithdrawCancelAndReturnInitiator(t *testing.T) {
	s, db := newTestService(t)
	graph, form := leaveGraph()
	def := publishDemo(t, s, "请假", graph, form)
	inst, _ := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{"days": 1.0}})
	if err := s.Withdraw(Actor{UserID: 3}, inst.ID, ""); err == nil {
		t.Fatal("only initiator can withdraw")
	}
	if err := s.Withdraw(Actor{UserID: 2}, inst.ID, "不请了"); err != nil {
		t.Fatal(err)
	}
	if got := status(t, db, inst.ID); got.Status != model.WfWithdrawn || len(pending(t, db, inst.ID)) != 0 {
		t.Fatalf("withdrawn = %s", got.Status)
	}

	inst, _ = s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{"days": 1.0}})
	mustAct(t, s, 3, pending(t, db, inst.ID)[3].ID, ActInput{Action: ActReturn, Target: ReturnToInitiator, Comment: "补充材料"})
	if got := status(t, db, inst.ID); got.Status != model.WfReturned {
		t.Fatalf("returned = %s", got.Status)
	}
	if err := s.Resubmit(Actor{UserID: 2}, inst.ID, ResubmitInput{Form: map[string]any{"days": 1.5}}); err != nil {
		t.Fatal(err)
	}
	if got := status(t, db, inst.ID); got.Status != model.WfRunning || !strings.Contains(got.Form, "1.5") {
		t.Fatalf("resubmitted = %s %s", got.Status, got.Form)
	}
	if err := s.Cancel(Actor{UserID: 2}, inst.ID, "作废", false); err != nil {
		t.Fatal(err)
	}
	if got := status(t, db, inst.ID); got.Status != model.WfCanceled {
		t.Fatalf("canceled = %s", got.Status)
	}
}

func TestCountersignSequentialAndAddSign(t *testing.T) {
	s, db := newTestService(t)
	b := &graphBuilder{}
	b.node("start", NodeStart, 0, 0, "开始", NodeProps{})
	all := users(approve("", ModeAll), 4, 5)
	b.node("all", NodeApprove, 0, 0, "会签", all)
	seq := users(approve("", ModeSequential), 5, 4)
	seq.AllowAddSign = true
	b.node("seq", NodeApprove, 0, 0, "依次", seq)
	b.node("ok", NodeSuccess, 0, 0, "成功", NodeProps{})
	b.edge("e1", "start", "all", "", EdgeProps{})
	b.edge("e2", "all", "seq", "", EdgeProps{})
	b.edge("e3", "seq", "ok", "", EdgeProps{})
	def := publishDemo(t, s, "会签", b.build(), FormSchema{})
	inst, err := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def})
	if err != nil {
		t.Fatal(err)
	}
	tasks := pending(t, db, inst.ID)
	if len(tasks) != 2 {
		t.Fatalf("countersign tasks = %v", tasks)
	}
	mustAct(t, s, 4, tasks[4].ID, ActInput{Action: ActApprove})
	if got := status(t, db, inst.ID); got.Current != "会签" {
		t.Fatalf("should wait for all, current = %s", got.Current)
	}
	mustAct(t, s, 5, tasks[5].ID, ActInput{Action: ActApprove})
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[5]; !ok || len(tasks) != 1 {
		t.Fatalf("sequential first should be 5, got %v", tasks)
	}
	mustAct(t, s, 5, tasks[5].ID, ActInput{Action: ActAddSign, UserID: 3})
	mustAct(t, s, 5, tasks[5].ID, ActInput{Action: ActApprove})
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[3]; !ok {
		t.Fatalf("add-sign user should be next, got %v", tasks)
	}
	mustAct(t, s, 3, tasks[3].ID, ActInput{Action: ActApprove})
	mustAct(t, s, 4, pending(t, db, inst.ID)[4].ID, ActInput{Action: ActApprove})
	if got := status(t, db, inst.ID); got.Status != model.WfApproved {
		t.Fatalf("final = %s", got.Status)
	}
}

func parallelGraph() string {
	b := &graphBuilder{}
	b.node("start", NodeStart, 0, 0, "开始", NodeProps{})
	b.node("lead", NodeApprove, 0, 0, "部门", users(approve("", ModeAny), 3))
	b.node("calc", NodeScript, 0, 0, "计算", NodeProps{Assignments: []Assignment{{Var: "total", Expr: "qty * price"}}})
	b.node("fork", NodeParallel, 0, 0, "并行", NodeProps{})
	b.node("fin", NodeApprove, 0, 0, "财务", users(approve("", ModeAny), 4))
	b.node("adm", NodeApprove, 0, 0, "行政", users(approve("", ModeAny), 5))
	b.node("join", NodeJoin, 0, 0, "合并", NodeProps{})
	final := users(approve("", ModeAny), 1)
	final.ReturnTargets = []string{"fin"}
	b.node("final", NodeApprove, 0, 0, "终审", final)
	b.node("ok", NodeSuccess, 0, 0, "成功", NodeProps{})
	for i, e := range [][2]string{{"start", "lead"}, {"lead", "calc"}, {"calc", "fork"}, {"fork", "fin"}, {"fork", "adm"},
		{"fin", "join"}, {"adm", "join"}, {"join", "final"}, {"final", "ok"}} {
		b.edge("e"+string(rune('a'+i)), e[0], e[1], "", EdgeProps{})
	}
	return b.build()
}

func TestParallelJoinAndReturnIntoBranch(t *testing.T) {
	s, db := newTestService(t)
	def := publishDemo(t, s, "采购", parallelGraph(), FormSchema{Fields: []FormField{
		{Key: "qty", Label: "数量", Type: FieldNumber, Required: true}, {Key: "price", Label: "单价", Type: FieldNumber, Required: true, Precision: 2}}})
	inst, _ := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{"qty": 3.0, "price": 2.5}})
	mustAct(t, s, 3, pending(t, db, inst.ID)[3].ID, ActInput{Action: ActApprove})
	got := status(t, db, inst.ID)
	if !strings.Contains(got.Vars, `"total":7.5`) {
		t.Fatalf("script vars = %s", got.Vars)
	}
	tasks := pending(t, db, inst.ID)
	if len(tasks) != 2 {
		t.Fatalf("parallel tasks = %v", tasks)
	}
	mustAct(t, s, 4, tasks[4].ID, ActInput{Action: ActApprove})
	if len(pending(t, db, inst.ID)) != 1 || status(t, db, inst.ID).Current != "行政、合并" {
		t.Fatalf("join should wait, current = %s", status(t, db, inst.ID).Current)
	}
	mustAct(t, s, 5, tasks[5].ID, ActInput{Action: ActApprove})
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[1]; !ok {
		t.Fatalf("final should get task after join, got %v", tasks)
	}
	// 合并后退回到财务：只重走财务分支，行政分支保留已到达
	mustAct(t, s, 1, tasks[1].ID, ActInput{Action: ActReturn, Target: "fin", Comment: "财务再核一下"})
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[4]; !ok || len(tasks) != 1 {
		t.Fatalf("only finance should rerun, got %v", tasks)
	}
	mustAct(t, s, 4, tasks[4].ID, ActInput{Action: ActApprove})
	tasks = pending(t, db, inst.ID)
	if _, ok := tasks[1]; !ok {
		t.Fatalf("join should complete with previous admin arrival, got %v", tasks)
	}
	mustAct(t, s, 1, tasks[1].ID, ActInput{Action: ActApprove})
	if got := status(t, db, inst.ID); got.Status != model.WfApproved {
		t.Fatalf("final = %s", got.Status)
	}
}

func TestConcurrentApprovalAdvancesOnce(t *testing.T) {
	s, db := newTestService(t)
	b := &graphBuilder{}
	b.node("start", NodeStart, 0, 0, "开始", NodeProps{})
	b.node("any", NodeApprove, 0, 0, "或签", users(approve("", ModeAny), 4, 5))
	b.node("next", NodeApprove, 0, 0, "下一步", users(approve("", ModeAny), 3))
	b.node("ok", NodeSuccess, 0, 0, "成功", NodeProps{})
	b.edge("e1", "start", "any", "", EdgeProps{})
	b.edge("e2", "any", "next", "", EdgeProps{})
	b.edge("e3", "next", "ok", "", EdgeProps{})
	def := publishDemo(t, s, "或签", b.build(), FormSchema{})
	inst, _ := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def})
	tasks := pending(t, db, inst.ID)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, uid := range []uint{4, 5} {
		wg.Add(1)
		go func(i int, uid uint) {
			defer wg.Done()
			errs[i] = s.Act(Actor{UserID: uid}, tasks[uid].ID, ActInput{Action: ActApprove})
		}(i, uid)
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("exactly one approval should win: %v", errs)
	}
	var runs int64
	db.Model(&model.WfNodeRun{}).Where("instance_id = ? AND node_id = ?", inst.ID, "next").Count(&runs)
	if runs != 1 {
		t.Fatalf("next node entered %d times", runs)
	}
}

func TestValidationProblems(t *testing.T) {
	form := &FormSchema{Fields: []FormField{{Key: "amount", Label: "金额", Type: FieldNumber}}}
	cases := []struct {
		graph, want string
	}{
		{`{"nodes":[],"edges":[]}`, "缺少开始节点"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"a","type":"wf-approve","properties":{}},{"id":"e","type":"wf-success"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"a"},{"id":"2","type":"wf-flow","sourceNodeId":"a","targetNodeId":"e"}]}`, "请设置审批人"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"d","type":"wf-decision"},{"id":"e","type":"wf-success"},{"id":"f","type":"wf-fail"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"d"},{"id":"2","type":"wf-flow","sourceNodeId":"d","targetNodeId":"e","properties":{"condition":"amount > 1"}},
			{"id":"3","type":"wf-flow","sourceNodeId":"d","targetNodeId":"f","properties":{"condition":"amount < 1"}}]}`, "默认分支"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"d","type":"wf-decision"},{"id":"e","type":"wf-success"},{"id":"f","type":"wf-fail"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"d"},{"id":"2","type":"wf-flow","sourceNodeId":"d","targetNodeId":"e","properties":{"condition":"amout > 1"}},
			{"id":"3","type":"wf-flow","sourceNodeId":"d","targetNodeId":"f","properties":{"isDefault":true}}]}`, "有误"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"p","type":"wf-parallel"},{"id":"a","type":"wf-script","properties":{"assignments":[{"var":"x","expr":"1"}]}},
			{"id":"b","type":"wf-script","properties":{"assignments":[{"var":"y","expr":"2"}]}},{"id":"e","type":"wf-success"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"p"},{"id":"2","type":"wf-flow","sourceNodeId":"p","targetNodeId":"a"},
			{"id":"3","type":"wf-flow","sourceNodeId":"p","targetNodeId":"b"},{"id":"4","type":"wf-flow","sourceNodeId":"a","targetNodeId":"e"},{"id":"5","type":"wf-flow","sourceNodeId":"b","targetNodeId":"e"}]}`, "并行"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"a","type":"wf-script","properties":{"assignments":[{"var":"x","expr":"1"}]}},{"id":"b","type":"wf-script","properties":{"assignments":[{"var":"y","expr":"1"}]}},{"id":"e","type":"wf-success"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"a"},{"id":"2","type":"wf-flow","sourceNodeId":"a","targetNodeId":"b"},{"id":"3","type":"wf-flow","sourceNodeId":"b","targetNodeId":"a"}]}`, "环路"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"a","type":"wf-approve","properties":{"approverType":"initiator","returnTargets":["b"]}},{"id":"b","type":"wf-approve","properties":{"approverType":"initiator"}},{"id":"e","type":"wf-success"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"a"},{"id":"2","type":"wf-flow","sourceNodeId":"a","targetNodeId":"b"},{"id":"3","type":"wf-flow","sourceNodeId":"b","targetNodeId":"e"}]}`, "退回目标"},
		{`{"nodes":[{"id":"s","type":"wf-start"},{"id":"x","type":"wf-script","properties":{"assignments":[{"var":"y","expr":"1"}]}},{"id":"e","type":"wf-success"}],
			"edges":[{"id":"1","type":"wf-flow","sourceNodeId":"s","targetNodeId":"e"}]}`, "无法从开始节点到达"},
	}
	for _, c := range cases {
		g, err := ParseGraph(c.graph)
		if err != nil {
			t.Fatal(err)
		}
		_, probs := Analyze(g, form)
		found := false
		for _, p := range probs {
			found = found || strings.Contains(p.Message, c.want)
		}
		if !found {
			t.Errorf("want problem %q, got %v", c.want, probs)
		}
	}
}

func TestHTTPNodeBlocksIntranetAndRuns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"score": 90}`))
	}))
	defer srv.Close()
	blocked := newHTTPRunner(nil)
	if _, err := blocked.Do(t.Context(), NodeProps{Method: "GET", URL: srv.URL}, nil); !errors.Is(err, errBlockedAddr) {
		t.Fatalf("loopback should be blocked, got %v", err)
	}

	s, db := newTestService(t)
	s.http = newHTTPRunner([]string{"127.0.0.1"})
	b := &graphBuilder{}
	b.node("start", NodeStart, 0, 0, "开始", NodeProps{})
	b.node("h", NodeHTTP, 0, 0, "查询", NodeProps{Method: "GET", URL: srv.URL + "/?q={{name}}", ResultVar: "res", TimeoutSec: 5})
	b.node("d", NodeDecision, 0, 0, "判断", NodeProps{})
	b.node("ok", NodeSuccess, 0, 0, "成功", NodeProps{})
	b.node("no", NodeFail, 0, 0, "失败", NodeProps{})
	b.edge("e1", "start", "h", "", EdgeProps{})
	b.edge("e2", "h", "d", "", EdgeProps{})
	b.edge("e3", "d", "ok", "", EdgeProps{Condition: "res.ok && res.body.score >= 60"})
	b.edge("e4", "d", "no", "", EdgeProps{IsDefault: true})
	graph := b.build()
	formRaw, _ := json.Marshal(FormSchema{Fields: []FormField{{Key: "name", Label: "名称", Type: FieldText}}})
	if _, err := s.CreateDefinition(Actor{UserID: 2}, DefinitionInput{Name: "x", Graph: json.RawMessage(graph), Form: formRaw}); err == nil {
		t.Fatal("non-admin must not add HTTP node")
	}
	def := publishDemo(t, s, "HTTP", graph, FormSchema{Fields: []FormField{{Key: "name", Label: "名称", Type: FieldText}}})
	inst, err := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def, Form: map[string]any{"name": "a b"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := status(t, db, inst.ID); got.Status != model.WfApproved {
		t.Fatalf("http flow = %s %s", got.Status, got.Error)
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	_, db := newTestService(t)
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	var defs, menus int64
	db.Model(&model.WfDefinition{}).Count(&defs)
	db.Model(&model.Menu{}).Count(&menus)
	if defs != 5 || menus != 7 {
		t.Fatalf("seeded defs=%d menus=%d", defs, menus)
	}
	db.Where("seed_key = ?", "leave").Delete(&model.WfDefinition{})
	if err := Seed(db); err != nil {
		t.Fatal(err)
	}
	db.Model(&model.WfDefinition{}).Count(&defs)
	if defs != 4 {
		t.Fatalf("deleted demo must not be recreated, defs=%d", defs)
	}
}

func TestDeptConditionAndOwnerErrors(t *testing.T) {
	s, db := newTestService(t)
	b := &graphBuilder{}
	b.node("start", NodeStart, 0, 0, "开始", NodeProps{})
	b.node("route", NodeDecision, 0, 0, "按部门", NodeProps{})
	b.node("rd", NodeApprove, 0, 0, "研发审批", users(approve("", ModeAny), 4))
	b.node("other", NodeApprove, 0, 0, "其他审批", users(approve("", ModeAny), 5))
	b.node("ok", NodeSuccess, 0, 0, "成功", NodeProps{})
	b.edge("e1", "start", "route", "", EdgeProps{})
	b.edge("e2", "route", "rd", "", EdgeProps{Condition: `initiator.dept == "研发部"`})
	b.edge("e3", "route", "other", "", EdgeProps{IsDefault: true})
	b.edge("e4", "rd", "ok", "", EdgeProps{})
	b.edge("e5", "other", "ok", "", EdgeProps{})
	def := publishDemo(t, s, "按部门", b.build(), FormSchema{Fields: []FormField{}})

	inst, err := s.StartInstance(Actor{UserID: 2}, StartInput{DefinitionID: def})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pending(t, db, inst.ID)[4]; !ok {
		t.Fatalf("initiator.dept should route to 研发审批, got %v", pending(t, db, inst.ID))
	}
	long := strings.Repeat("长", maxCommentLen+1)
	if err := s.Withdraw(Actor{UserID: 2}, inst.ID, long); err == nil || !strings.Contains(err.Error(), "撤回原因不能超过") {
		t.Fatalf("long withdraw comment err = %v", err)
	}
	if err := s.Resubmit(Actor{UserID: 2}, inst.ID, ResubmitInput{Comment: long}); err == nil || !strings.Contains(err.Error(), "修改说明不能超过") {
		t.Fatalf("long resubmit comment err = %v", err)
	}
	mustAct(t, s, 4, pending(t, db, inst.ID)[4].ID, ActInput{Action: ActApprove})
	if err := s.Withdraw(Actor{UserID: 2}, inst.ID, ""); err == nil || !strings.Contains(err.Error(), "流程已结束") {
		t.Fatalf("withdraw finished err = %v", err)
	}
	var biz *Error
	if _, err := s.Detail(Actor{UserID: 5}, inst.ID, false); !errors.Is(err, ErrForbidden) || !errors.As(err, &biz) {
		t.Fatalf("forbidden detail err = %v", err)
	}
}
