package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// 审批历史中的操作类型
const (
	ActStart    = "start"
	ActSubmit   = "submit"
	ActResubmit = "resubmit"
	ActApprove  = "approve"
	ActReject   = "reject"
	ActReturn   = "return"
	ActTransfer = "transfer"
	ActAddSign  = "addSign"
	ActWithdraw = "withdraw"
	ActCancel   = "cancel"
	ActAuto     = "auto"
	ActDecision = "decision"
	ActScript   = "script"
	ActHTTP     = "http"
	ActError    = "error"
	ActRetry    = "retry"
	ActTimeout  = "timeout"
	ActEnd      = "end"
)

// ReturnToInitiator 为退回目标中的「发起人」
const ReturnToInitiator = "__initiator__"

const maxCommentLen = 500

// exec 为一次推进流程的上下文，只在 Service.write 的事务内使用
type exec struct {
	s    *Service
	tx   *gorm.DB
	inst *model.WfInstance
	plan *Plan
	form map[string]any
	vars map[string]any
	// assignees 为发起人自选的审批人
	assignees map[string][]uint
	now       time.Time
	// submitting 为 true 时发起人类型的审批节点直接视为已提交（发起、重新提交时）
	submitting  bool
	pendingHTTP bool
	notices     []uint
	names       map[uint]string
}

func (s *Service) newExec(tx *gorm.DB, inst *model.WfInstance) (*exec, error) {
	p, _, err := s.plan(tx, inst.VersionID)
	if err != nil {
		return nil, err
	}
	assignees := map[string][]uint{}
	for k, v := range decodeMap(inst.Assignees) {
		if arr, ok := v.([]any); ok {
			for _, item := range arr {
				if n, ok := item.(float64); ok {
					assignees[k] = append(assignees[k], uint(n))
				}
			}
		}
	}
	return &exec{s: s, tx: tx, inst: inst, plan: p, form: decodeMap(inst.Form), vars: decodeMap(inst.Vars),
		assignees: assignees, now: s.now(), names: map[uint]string{}}, nil
}

func (e *exec) name(uid uint) string {
	if uid == 0 {
		return "系统"
	}
	if n, ok := e.names[uid]; ok {
		return n
	}
	n := userName(e.tx, uid)
	e.names[uid] = n
	return n
}

func (e *exec) log(act model.WfAction) error {
	act.InstanceID = e.inst.ID
	if act.UserName == "" {
		act.UserName = e.name(act.UserID)
	}
	act.CreatedAt = e.now
	return e.tx.Create(&act).Error
}

func (e *exec) env() map[string]any {
	var deptName string
	if e.inst.DeptID != 0 {
		var names []string
		e.tx.Model(&model.Dept{}).Where("id = ?", e.inst.DeptID).Limit(1).Pluck("name", &names)
		if len(names) > 0 {
			deptName = names[0]
		}
	}
	return buildEnv(e.plan.Form, e.form, e.vars, map[string]any{"id": float64(e.inst.InitiatorID), "deptId": float64(e.inst.DeptID),
		"name": e.name(e.inst.InitiatorID), "dept": deptName})
}

// save 以乐观锁保存实例：Revision 不一致说明有其他请求先推进了流程
func (e *exec) save() error {
	var runs []model.WfNodeRun
	if err := e.tx.Select("node_name").Where("instance_id = ? AND status IN ?", e.inst.ID,
		[]string{model.WfRunActive, model.WfRunWaiting, model.WfRunFailed}).Order("id").Find(&runs).Error; err != nil {
		return err
	}
	var names []string
	for _, r := range runs {
		if !slices.Contains(names, r.NodeName) {
			names = append(names, r.NodeName)
		}
	}
	e.inst.Current = strings.Join(names, "、")
	e.inst.Form = encode(e.form)
	e.inst.Vars = encode(e.vars)
	old := e.inst.Revision
	e.inst.Revision++
	e.inst.UpdatedAt = e.now
	res := e.tx.Model(&model.WfInstance{}).Where("id = ? AND revision = ?", e.inst.ID, old).Updates(map[string]any{
		"status": e.inst.Status, "form": e.inst.Form, "vars": e.inst.Vars, "current": e.inst.Current, "error": e.inst.Error,
		"revision": e.inst.Revision, "updated_at": e.now, "finished_at": e.inst.FinishedAt, "assignees": e.inst.Assignees,
		"title": e.inst.Title,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrConflict
	}
	return nil
}

func (e *exec) finish(status string) {
	e.inst.Status = status
	t := e.now
	e.inst.FinishedAt = &t
}

// follow 沿连线进入下一个节点，从并行节点出发时进入新的分支
func (e *exec) follow(from string, edge *Edge, scope []string) error {
	next := slices.Clone(scope)
	if e.plan.Nodes[from].Type == NodeParallel {
		next = append(next, from+":"+edge.ID)
	}
	return e.enter(edge.TargetNodeID, edge.ID, next)
}

func (e *exec) followOnly(from string, scope []string) error {
	out := e.plan.Out[from]
	if len(out) != 1 {
		return bizErrf("节点「%s」的出线数量异常", e.plan.Nodes[from].Name())
	}
	return e.follow(from, out[0], scope)
}

func (e *exec) newRun(n *Node, via string, scope []string, status string) (*model.WfNodeRun, error) {
	run := &model.WfNodeRun{InstanceID: e.inst.ID, NodeID: n.ID, NodeType: n.Type, NodeName: n.Name(), ViaEdge: via,
		Scope: scopeKey(scope), Status: status, Mode: n.mode(), CreatedAt: e.now}
	if status == model.WfRunDone || status == model.WfRunFailed {
		t := e.now
		run.EndedAt = &t
	}
	return run, e.tx.Create(run).Error
}

func (e *exec) endRun(run *model.WfNodeRun, status, errMsg string) error {
	t := e.now
	run.Status, run.EndedAt, run.Error = status, &t, errMsg
	return e.tx.Model(run).Updates(map[string]any{"status": status, "ended_at": &t, "error": errMsg, "queue": run.Queue,
		"arrived": run.Arrived}).Error
}

// fail 把自动节点的错误暴露出来：实例进入异常状态，等待管理员修正后重试
func (e *exec) fail(run *model.WfNodeRun, err error) error {
	if err := e.endRun(run, model.WfRunFailed, err.Error()); err != nil {
		return err
	}
	e.inst.Status = model.WfError
	e.inst.Error = fmt.Sprintf("「%s」执行失败：%s", run.NodeName, err.Error())
	return e.log(model.WfAction{NodeID: run.NodeID, NodeName: run.NodeName, Action: ActError, Detail: err.Error()})
}

func (e *exec) enter(nodeID, via string, scope []string) error {
	if e.inst.Status != model.WfRunning {
		return nil
	}
	n := e.plan.Nodes[nodeID]
	switch n.Type {
	case NodeStart:
		if _, err := e.newRun(n, via, scope, model.WfRunDone); err != nil {
			return err
		}
		return e.followOnly(n.ID, scope)
	case NodeApprove:
		return e.enterApprove(n, via, scope)
	case NodeHTTP:
		if _, err := e.newRun(n, via, scope, model.WfRunWaiting); err != nil {
			return err
		}
		e.pendingHTTP = true
		return nil
	case NodeScript:
		run, err := e.newRun(n, via, scope, model.WfRunActive)
		if err != nil {
			return err
		}
		var details []string
		for _, a := range n.Properties.Assignments {
			v, err := runExpr(a.Expr, e.env(), false)
			if err != nil {
				return e.fail(run, err)
			}
			e.vars[strings.TrimSpace(a.Var)] = v
			details = append(details, fmt.Sprintf("%s = %v", a.Var, v))
		}
		if err := e.endRun(run, model.WfRunDone, ""); err != nil {
			return err
		}
		if err := e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), Action: ActScript, Detail: strings.Join(details, "；")}); err != nil {
			return err
		}
		return e.followOnly(n.ID, scope)
	case NodeDecision:
		run, err := e.newRun(n, via, scope, model.WfRunActive)
		if err != nil {
			return err
		}
		var chosen, fallback *Edge
		env := e.env()
		for _, edge := range e.plan.Out[n.ID] {
			if edge.Properties.IsDefault {
				fallback = edge
				continue
			}
			ok, err := EvalCondition(edge.Properties.Condition, env)
			if err != nil {
				return e.fail(run, err)
			}
			if ok {
				chosen = edge
				break
			}
		}
		if chosen == nil {
			chosen = fallback
		}
		if err := e.endRun(run, model.WfRunDone, ""); err != nil {
			return err
		}
		target := e.plan.Nodes[chosen.TargetNodeID].Name()
		detail := "满足条件「" + chosen.Label() + "」"
		if chosen.Label() == "" {
			detail = "满足条件 " + chosen.Properties.Condition
		}
		if chosen.Properties.IsDefault {
			detail = "条件都不满足，走默认分支"
		}
		if err := e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), Action: ActDecision, ToNode: target, Detail: detail}); err != nil {
			return err
		}
		return e.follow(n.ID, chosen, scope)
	case NodeParallel:
		if _, err := e.newRun(n, via, scope, model.WfRunDone); err != nil {
			return err
		}
		for _, edge := range e.plan.Out[n.ID] {
			if err := e.follow(n.ID, edge, scope); err != nil {
				return err
			}
		}
		return nil
	case NodeJoin:
		return e.enterJoin(n, via, scope)
	case NodeSuccess, NodeFail:
		if _, err := e.newRun(n, via, scope, model.WfRunDone); err != nil {
			return err
		}
		if err := e.cancelScope(nil, "流程已结束"); err != nil {
			return err
		}
		status, detail := model.WfApproved, "审批通过"
		if n.Type == NodeFail {
			status, detail = model.WfRejected, "流程结束：未通过"
		}
		e.finish(status)
		return e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), Action: ActEnd, Detail: detail})
	}
	return bizErrf("未知的节点类型「%s」", n.Type)
}

// enterJoin 记录到达的分支，全部分支到达后继续
func (e *exec) enterJoin(n *Node, via string, scope []string) error {
	if len(scope) == 0 {
		return bizErrf("合并节点「%s」缺少并行分支", n.Name())
	}
	key := scope[len(scope)-1]
	outer := scope[:len(scope)-1]
	var run model.WfNodeRun
	err := e.tx.Where("instance_id = ? AND node_id = ? AND status = ?", e.inst.ID, n.ID, model.WfRunWaiting).Limit(1).Find(&run).Error
	if err == nil && run.ID == 0 {
		r, err := e.newRun(n, via, outer, model.WfRunWaiting)
		if err != nil {
			return err
		}
		run = *r
	} else if err != nil {
		return err
	}
	arrived := decodeStrings(run.Arrived)
	if !slices.Contains(arrived, key) {
		arrived = append(arrived, key)
	}
	run.Arrived = encode(arrived)
	parallel := e.plan.ParallelOf[n.ID]
	for _, edge := range e.plan.Out[parallel] {
		if !slices.Contains(arrived, parallel+":"+edge.ID) {
			return e.tx.Model(&run).Update("arrived", run.Arrived).Error
		}
	}
	if err := e.endRun(&run, model.WfRunDone, ""); err != nil {
		return err
	}
	return e.followOnly(n.ID, outer)
}

func (e *exec) enterApprove(n *Node, via string, scope []string) error {
	props := n.Properties
	if props.ApproverType == ApproverInitiator && e.submitting {
		if _, err := e.newRun(n, via, scope, model.WfRunDone); err != nil {
			return err
		}
		if err := e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), UserID: e.inst.InitiatorID, Action: ActSubmit}); err != nil {
			return err
		}
		return e.followOnly(n.ID, scope)
	}
	users, err := e.resolve(n)
	if err != nil {
		return err
	}
	fallback := ""
	if len(users) == 0 && props.EmptyPolicy != EmptyPass {
		if users, err = enabledAdmins(e.tx); err != nil {
			return err
		}
		fallback = "未找到审批人，已转交超级管理员"
	}
	if len(users) == 0 {
		if _, err := e.newRun(n, via, scope, model.WfRunDone); err != nil {
			return err
		}
		if err := e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), Action: ActAuto, Detail: "未找到审批人，自动通过"}); err != nil {
			return err
		}
		return e.followOnly(n.ID, scope)
	}
	run, err := e.newRun(n, via, scope, model.WfRunActive)
	if err != nil {
		return err
	}
	if fallback != "" {
		if err := e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), Action: ActAuto, Detail: fallback}); err != nil {
			return err
		}
	}
	first := users
	if run.Mode == ModeSequential {
		first = users[:1]
		run.Queue = encode(users[1:])
		if err := e.tx.Model(run).Update("queue", run.Queue).Error; err != nil {
			return err
		}
	}
	for _, uid := range first {
		if err := e.createTask(run, n, uid, 0); err != nil {
			return err
		}
	}
	return nil
}

func (e *exec) createTask(run *model.WfNodeRun, n *Node, uid, from uint) error {
	task := &model.WfTask{InstanceID: e.inst.ID, RunID: run.ID, NodeID: n.ID, NodeName: n.Name(), AssigneeID: uid,
		Status: model.WfTaskPending, FromUserID: from, CreatedAt: e.now}
	if h := n.Properties.TimeoutHours; h > 0 {
		due := e.now.Add(time.Duration(h * float64(time.Hour)))
		task.DueAt = &due
	}
	if n.Properties.Notify {
		e.notices = append(e.notices, uid)
	}
	return e.tx.Create(task).Error
}

// resolve 按节点配置找出审批人，去掉已禁用的账号并保持配置的顺序
func (e *exec) resolve(n *Node) ([]uint, error) {
	props := n.Properties
	var ids []uint
	switch props.ApproverType {
	case ApproverUser:
		ids = props.UserIDs
	case ApproverRole:
		if err := e.tx.Model(&model.UserRole{}).Where("role_id IN ?", props.RoleIDs).Order("user_id").
			Distinct().Pluck("user_id", &ids).Error; err != nil {
			return nil, err
		}
	case ApproverDeptLeader:
		leader, err := deptLeader(e.tx, e.inst.DeptID, e.inst.InitiatorID, max(props.DeptLevel, 1))
		if err != nil {
			return nil, err
		}
		if leader > 0 {
			ids = []uint{leader}
		}
	case ApproverInitiatorSelect:
		ids = e.assignees[n.ID]
	case ApproverInitiator:
		ids = []uint{e.inst.InitiatorID}
	}
	return enabledUsers(e.tx, ids)
}

func enabledUsers(db *gorm.DB, ids []uint) ([]uint, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var enabled []uint
	if err := db.Model(&model.User{}).Where("id IN ? AND enabled = ?", ids, true).Pluck("id", &enabled).Error; err != nil {
		return nil, err
	}
	var out []uint
	for _, id := range ids {
		if slices.Contains(enabled, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func enabledAdmins(db *gorm.DB) ([]uint, error) {
	var ids []uint
	err := db.Model(&model.User{}).Where("is_admin = ? AND enabled = ?", true, true).Order("id").Pluck("id", &ids).Error
	return ids, err
}

// deptLeader 从发起人所在部门逐级向上查找负责人：跳过未设置负责人的部门和发起人本人，level 为第几级负责人
func deptLeader(db *gorm.DB, deptID, initiator uint, level int) (uint, error) {
	var leaders []uint
	seen := map[uint]bool{}
	for deptID != 0 && !seen[deptID] {
		seen[deptID] = true
		var d model.Dept
		if err := db.Select("id", "parent_id", "leader_id").First(&d, deptID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				break
			}
			return 0, err
		}
		if d.LeaderID != 0 && d.LeaderID != initiator && !slices.Contains(leaders, d.LeaderID) {
			leaders = append(leaders, d.LeaderID)
			if len(leaders) == level {
				return d.LeaderID, nil
			}
		}
		deptID = d.ParentID
	}
	if len(leaders) > 0 {
		return leaders[len(leaders)-1], nil
	}
	return 0, nil
}

// cancelScope 取消分支路径以 prefix 开头的所有进行中节点及其待办；prefix 为空表示全部
func (e *exec) cancelScope(prefix []string, reason string) error {
	var runs []model.WfNodeRun
	if err := e.tx.Where("instance_id = ? AND status IN ?", e.inst.ID,
		[]string{model.WfRunActive, model.WfRunWaiting, model.WfRunFailed}).Find(&runs).Error; err != nil {
		return err
	}
	for i := range runs {
		if !hasScopePrefix(splitScope(runs[i].Scope), prefix) {
			continue
		}
		if err := e.endRun(&runs[i], model.WfRunCanceled, ""); err != nil {
			return err
		}
		if err := e.cancelTasks(runs[i].ID, 0, reason); err != nil {
			return err
		}
	}
	return nil
}

// cancelTasks 取消节点中除 except 以外的待办
func (e *exec) cancelTasks(runID, except uint, reason string) error {
	t := e.now
	return e.tx.Model(&model.WfTask{}).Where("run_id = ? AND status = ? AND id <> ?", runID, model.WfTaskPending, except).
		Updates(map[string]any{"status": model.WfTaskCanceled, "handled_at": &t, "comment": reason}).Error
}

// returnTo 退回到之前的节点重新审批：只取消受影响的分支；目标在已合并的分支内时，
// 重新打开对应的合并节点并保留其他分支的到达记录
func (e *exec) returnTo(run *model.WfNodeRun, target string) error {
	from := splitScope(run.Scope)
	to := e.plan.Scope[target]
	common := commonScope(from, to)
	if err := e.cancelScope(common, "流程已退回"); err != nil {
		return err
	}
	for i := len(common); i < len(to); i++ {
		parallel, branch, _ := strings.Cut(to[i], ":")
		join := e.plan.Nodes[e.plan.JoinOf[parallel]]
		var arrived []string
		for _, edge := range e.plan.Out[parallel] {
			if edge.ID != branch {
				arrived = append(arrived, parallel+":"+edge.ID)
			}
		}
		r, err := e.newRun(join, "", to[:i], model.WfRunWaiting)
		if err != nil {
			return err
		}
		if err := e.tx.Model(r).Update("arrived", encode(arrived)).Error; err != nil {
			return err
		}
	}
	return e.enter(target, "", to)
}

// StartInput 为发起申请的请求
type StartInput struct {
	DefinitionID uint              `json:"definitionId"`
	Form         map[string]any    `json:"form"`
	Assignees    map[string][]uint `json:"assignees"`
	DeptID       uint              `json:"deptId"`
}

func (s *Service) userExists(db *gorm.DB) func([]uint) bool {
	return func(ids []uint) bool {
		ok, err := countIs(db, &model.User{}, ids)
		return err == nil && ok
	}
}

// checkAssignees 校验发起人为「发起人自选」节点选择的审批人
func (s *Service) checkAssignees(db *gorm.DB, p *Plan, in map[string][]uint) (map[string][]uint, error) {
	out := map[string][]uint{}
	for _, n := range p.ApproversToSelect() {
		ids := uniqIDs(in[n.ID])
		if len(ids) == 0 {
			return nil, bizErrf("请为「%s」选择审批人", n.Name())
		}
		if len(ids) > maxApprovers {
			return nil, bizErrf("「%s」的审批人不能超过%d个", n.Name(), maxApprovers)
		}
		enabled, err := enabledUsers(db, ids)
		if err != nil {
			return nil, err
		}
		if len(enabled) != len(ids) {
			return nil, bizErrf("「%s」选择的审批人不存在或已禁用", n.Name())
		}
		out[n.ID] = ids
	}
	return out, nil
}

// initiatorDept 取发起人选择的部门，未选择或不属于该部门时取其所在的第一个部门
func initiatorDept(db *gorm.DB, uid, want uint) (uint, error) {
	var depts []uint
	if err := db.Model(&model.UserDept{}).Where("user_id = ?", uid).Order("dept_id").Pluck("dept_id", &depts).Error; err != nil {
		return 0, err
	}
	if want != 0 && slices.Contains(depts, want) {
		return want, nil
	}
	if len(depts) > 0 {
		return depts[0], nil
	}
	return 0, nil
}

func (s *Service) StartInstance(a Actor, in StartInput) (*model.WfInstance, error) {
	d, err := s.findDefinition(s.db, in.DefinitionID)
	if err != nil {
		return nil, err
	}
	if d.Version == 0 || !d.Enabled {
		return nil, bizErr("该流程未发布或已停用")
	}
	p, ver, err := s.plan(s.db, d.VersionID)
	if err != nil {
		return nil, err
	}
	form, err := p.Form.Normalize(in.Form, s.userExists(s.db))
	if err != nil {
		return nil, err
	}
	assignees, err := s.checkAssignees(s.db, p, in.Assignees)
	if err != nil {
		return nil, err
	}
	dept, err := initiatorDept(s.db, a.UserID, in.DeptID)
	if err != nil {
		return nil, err
	}
	inst := &model.WfInstance{DefinitionID: d.ID, VersionID: ver.ID, Version: ver.Version, Name: d.Name, Category: d.Category,
		InitiatorID: a.UserID, DeptID: dept, Status: model.WfRunning, Form: encode(form), Vars: "{}", Assignees: encode(assignees)}
	var e *exec
	err = s.write(func(tx *gorm.DB) error {
		inst.ID, inst.Revision = 0, 0
		inst.Title = userName(tx, a.UserID) + "的" + d.Name
		inst.CreatedAt = s.now()
		if err := tx.Create(inst).Error; err != nil {
			return err
		}
		if e, err = s.newExec(tx, inst); err != nil {
			return err
		}
		e.submitting = true
		if err := e.log(model.WfAction{NodeID: p.Start, NodeName: p.Nodes[p.Start].Name(), UserID: a.UserID, Action: ActStart}); err != nil {
			return err
		}
		if err := e.enter(p.Start, "", nil); err != nil {
			return err
		}
		return e.save()
	})
	if err != nil {
		return nil, err
	}
	s.after(e)
	return inst, nil
}

// after 在事务提交后发送提醒并执行 HTTP 节点
func (s *Service) after(e *exec) {
	if e == nil {
		return
	}
	if len(e.notices) > 0 && s.notify != nil {
		s.sendNotices(e.inst.Title, e.notices)
	}
	if e.pendingHTTP {
		s.drain(e.inst.ID)
	}
}

func (s *Service) sendNotices(title string, uids []uint) {
	var users []model.User
	s.db.Select("id", "email").Where("id IN ? AND enabled = ?", uids, true).Find(&users)
	var to []string
	for _, u := range users {
		if u.Email != "" && model.ValidMailAddress(u.Email) {
			to = append(to, u.Email)
		}
	}
	if len(to) == 0 {
		return
	}
	notify := s.notify
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		html := fmt.Sprintf("<p>您有一条新的待审批事项：<b>%s</b></p><p>请登录系统在「工作流 - 待我审批」中处理。</p>", htmlEscape(title))
		if err := notify(to, "【待审批】"+title, html); err != nil {
			s.log.Warn("发送工作流待办提醒失败", zap.Error(err))
		}
	}()
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// drain 在事务外执行实例中等待的 HTTP 节点，执行完再在事务中记录结果并继续推进
func (s *Service) drain(instID uint) {
	run := func() {
		for i := 0; i < 50; i++ {
			var run model.WfNodeRun
			if err := s.db.Where("instance_id = ? AND node_type = ? AND status = ?", instID, NodeHTTP, model.WfRunWaiting).
				Order("id").Limit(1).Find(&run).Error; err != nil || run.ID == 0 {
				return
			}
			var inst model.WfInstance
			if err := s.db.First(&inst, instID).Error; err != nil || inst.Status != model.WfRunning {
				return
			}
			p, _, err := s.plan(s.db, inst.VersionID)
			if err != nil {
				return
			}
			n := p.Nodes[run.NodeID]
			tmp := &exec{s: s, tx: s.db, inst: &inst, plan: p, form: decodeMap(inst.Form), vars: decodeMap(inst.Vars), names: map[uint]string{}}
			result, callErr := s.http.Do(context.Background(), n.Properties, tmp.env())
			var e *exec
			err = s.write(func(tx *gorm.DB) error {
				var cur model.WfInstance
				if err := tx.First(&cur, instID).Error; err != nil {
					return err
				}
				var fresh model.WfNodeRun
				if err := tx.First(&fresh, run.ID).Error; err != nil || fresh.Status != model.WfRunWaiting || cur.Status != model.WfRunning {
					return errStale
				}
				if e, err = s.newExec(tx, &cur); err != nil {
					return err
				}
				if callErr != nil {
					if err := e.fail(&fresh, callErr); err != nil {
						return err
					}
					return e.save()
				}
				e.vars[strings.TrimSpace(n.Properties.ResultVar)] = result
				if err := e.endRun(&fresh, model.WfRunDone, ""); err != nil {
					return err
				}
				detail := fmt.Sprintf("%s %s → %v", strings.ToUpper(n.Properties.Method), n.Properties.URL, result["status"])
				if err := e.log(model.WfAction{NodeID: n.ID, NodeName: n.Name(), Action: ActHTTP, Detail: detail}); err != nil {
					return err
				}
				if err := e.followOnly(n.ID, splitScope(fresh.Scope)); err != nil {
					return err
				}
				return e.save()
			})
			if err != nil {
				if !errors.Is(err, errStale) {
					s.log.Warn("执行工作流 HTTP 节点失败", zap.Uint("instance_id", instID), zap.Error(err))
				}
				return
			}
			if len(e.notices) > 0 && s.notify != nil {
				s.sendNotices(e.inst.Title, e.notices)
			}
		}
	}
	if s.sync {
		run()
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		run()
	}()
}

var errStale = errors.New("stale")

// ActInput 为处理待办的请求
type ActInput struct {
	Action  string         `json:"action"`
	Comment string         `json:"comment"`
	Target  string         `json:"target"`
	UserID  uint           `json:"userId"`
	Form    map[string]any `json:"form"`
}

// Act 处理待办：approve 同意，reject 驳回并结束，return 退回到之前的节点或发起人，transfer 转交，addSign 加签
func (s *Service) Act(a Actor, taskID uint, in ActInput) error {
	return s.act(a, taskID, in, false)
}

func (s *Service) act(a Actor, taskID uint, in ActInput, system bool) error {
	in.Comment = strings.TrimSpace(in.Comment)
	if utf8.RuneCountInString(in.Comment) > maxCommentLen {
		return bizErrf("审批意见不能超过%d个字符", maxCommentLen)
	}
	if (in.Action == ActReject || in.Action == ActReturn) && in.Comment == "" {
		return bizErr("驳回或退回时请填写审批意见")
	}
	var e *exec
	err := s.write(func(tx *gorm.DB) error {
		var task model.WfTask
		if err := tx.First(&task, taskID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if !system && task.AssigneeID != a.UserID {
			return bizErr("只有当前审批人可以处理该待办")
		}
		if task.Status != model.WfTaskPending {
			return bizErr("该待办已处理，请刷新")
		}
		var inst model.WfInstance
		if err := tx.First(&inst, task.InstanceID).Error; err != nil {
			return err
		}
		if inst.Status != model.WfRunning {
			return bizErr("流程已不在审批中")
		}
		var run model.WfNodeRun
		if err := tx.First(&run, task.RunID).Error; err != nil {
			return err
		}
		var err error
		if e, err = s.newExec(tx, &inst); err != nil {
			return err
		}
		n := e.plan.Nodes[task.NodeID]
		if n == nil {
			return ErrNotFound
		}
		uid := a.UserID
		if system {
			uid = 0
		}
		if err := e.handle(&task, &run, n, uid, in, system); err != nil {
			return err
		}
		return e.save()
	})
	if err != nil {
		return err
	}
	s.after(e)
	return nil
}

func (e *exec) markTask(task *model.WfTask, status, comment string) error {
	t := e.now
	res := e.tx.Model(&model.WfTask{}).Where("id = ? AND status = ?", task.ID, model.WfTaskPending).
		Updates(map[string]any{"status": status, "comment": comment, "handled_at": &t})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrConflict
	}
	return nil
}

func (e *exec) handle(task *model.WfTask, run *model.WfNodeRun, n *Node, uid uint, in ActInput, system bool) error {
	props := n.Properties
	act := model.WfAction{TaskID: task.ID, NodeID: n.ID, NodeName: n.Name(), UserID: uid, Comment: in.Comment}
	if system {
		act.Action = ActTimeout
	}
	scope := splitScope(run.Scope)
	switch in.Action {
	case ActApprove:
		if err := e.markTask(task, model.WfTaskApproved, in.Comment); err != nil {
			return err
		}
		if props.ApproverType == ApproverInitiator {
			if in.Form != nil {
				form, err := e.plan.Form.Normalize(in.Form, e.s.userExists(e.tx))
				if err != nil {
					return err
				}
				e.form = form
			}
			if act.Action == "" {
				act.Action = ActResubmit
			}
		} else if act.Action == "" {
			act.Action = ActApprove
		}
		if system {
			act.Detail = "超时自动通过"
		}
		if err := e.log(act); err != nil {
			return err
		}
		switch run.Mode {
		case ModeAll:
			var left int64
			if err := e.tx.Model(&model.WfTask{}).Where("run_id = ? AND status = ?", run.ID, model.WfTaskPending).Count(&left).Error; err != nil {
				return err
			}
			if left > 0 {
				return nil
			}
		case ModeSequential:
			queue := decodeIDs(run.Queue)
			if len(queue) > 0 {
				run.Queue = encode(queue[1:])
				if err := e.tx.Model(run).Update("queue", run.Queue).Error; err != nil {
					return err
				}
				return e.createTask(run, n, queue[0], 0)
			}
		default:
			if err := e.cancelTasks(run.ID, task.ID, e.name(uid)+"已处理"); err != nil {
				return err
			}
		}
		if err := e.endRun(run, model.WfRunDone, ""); err != nil {
			return err
		}
		return e.followOnly(n.ID, scope)
	case ActReject:
		if !props.AllowReject && !system {
			return bizErr("该节点不允许驳回")
		}
		if err := e.markTask(task, model.WfTaskRejected, in.Comment); err != nil {
			return err
		}
		if act.Action == "" {
			act.Action = ActReject
		}
		if system {
			act.Detail = "超时自动驳回"
		}
		if err := e.log(act); err != nil {
			return err
		}
		if err := e.cancelScope(nil, "流程已驳回"); err != nil {
			return err
		}
		e.finish(model.WfRejected)
		return nil
	case ActReturn:
		if in.Target == ReturnToInitiator {
			if !props.AllowReturnInitiator {
				return bizErr("该节点不允许退回发起人")
			}
		} else if !slices.Contains(props.ReturnTargets, in.Target) || e.plan.Nodes[in.Target] == nil {
			return bizErr("退回目标无效")
		}
		if err := e.markTask(task, model.WfTaskReturned, in.Comment); err != nil {
			return err
		}
		act.Action = ActReturn
		if in.Target == ReturnToInitiator {
			act.ToNode = "发起人"
			if err := e.log(act); err != nil {
				return err
			}
			if err := e.cancelScope(nil, "流程已退回发起人"); err != nil {
				return err
			}
			e.inst.Status = model.WfReturned
			return nil
		}
		act.ToNode = e.plan.Nodes[in.Target].Name()
		if err := e.log(act); err != nil {
			return err
		}
		return e.returnTo(run, in.Target)
	case ActTransfer, ActAddSign:
		if in.Action == ActTransfer && !props.AllowTransfer {
			return bizErr("该节点不允许转交")
		}
		if in.Action == ActAddSign && !props.AllowAddSign {
			return bizErr("该节点不允许加签")
		}
		target, err := enabledUsers(e.tx, []uint{in.UserID})
		if err != nil {
			return err
		}
		if len(target) == 0 {
			return bizErr("请选择有效的人员")
		}
		if in.UserID == uid {
			return bizErr("不能选择自己")
		}
		var dup int64
		if err := e.tx.Model(&model.WfTask{}).Where("run_id = ? AND assignee_id = ? AND status = ?", run.ID, in.UserID,
			model.WfTaskPending).Count(&dup).Error; err != nil {
			return err
		}
		if dup > 0 || slices.Contains(decodeIDs(run.Queue), in.UserID) {
			return bizErrf("%s已在本节点的审批人中", e.name(in.UserID))
		}
		act.Action, act.ToNode = in.Action, e.name(in.UserID)
		if err := e.log(act); err != nil {
			return err
		}
		if in.Action == ActTransfer {
			if err := e.markTask(task, model.WfTaskTransferred, in.Comment); err != nil {
				return err
			}
			return e.createTask(run, n, in.UserID, uid)
		}
		if run.Mode == ModeSequential {
			run.Queue = encode(append([]uint{in.UserID}, decodeIDs(run.Queue)...))
			return e.tx.Model(run).Update("queue", run.Queue).Error
		}
		return e.createTask(run, n, in.UserID, uid)
	}
	return bizErr("不支持的操作")
}

// BatchResult 为批量审批中每条待办的结果
type BatchResult struct {
	TaskID uint   `json:"taskId"`
	OK     bool   `json:"ok"`
	Msg    string `json:"msg,omitempty"`
}

func (s *Service) BatchApprove(a Actor, ids []uint, comment string) []BatchResult {
	out := make([]BatchResult, 0, len(ids))
	for _, id := range uniqIDs(ids) {
		err := s.Act(a, id, ActInput{Action: ActApprove, Comment: comment})
		r := BatchResult{TaskID: id, OK: err == nil}
		if err != nil {
			r.Msg = err.Error()
		}
		out = append(out, r)
	}
	return out
}

// instanceOp 在事务中对实例执行操作
func (s *Service) instanceOp(id uint, fn func(e *exec) error) error {
	var e *exec
	err := s.write(func(tx *gorm.DB) error {
		var inst model.WfInstance
		if err := tx.First(&inst, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var err error
		if e, err = s.newExec(tx, &inst); err != nil {
			return err
		}
		if err := fn(e); err != nil {
			return err
		}
		return e.save()
	})
	if err != nil {
		return err
	}
	s.after(e)
	return nil
}

// canWithdraw 发起人在最近一次提交后还没有审批人处理过时可以撤回
func canWithdraw(db *gorm.DB, inst *model.WfInstance) (bool, error) {
	if inst.Status != model.WfRunning {
		return false, nil
	}
	var last model.WfAction
	if err := db.Where("instance_id = ? AND action IN ?", inst.ID, []string{ActStart, ActResubmit}).Order("id DESC").
		First(&last).Error; err != nil {
		return false, err
	}
	var count int64
	err := db.Model(&model.WfAction{}).Where("instance_id = ? AND id > ? AND action IN ?", inst.ID, last.ID,
		[]string{ActApprove, ActReject, ActReturn, ActTransfer, ActAddSign, ActTimeout}).Count(&count).Error
	return count == 0, err
}

func (s *Service) Withdraw(a Actor, id uint, comment string) error {
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > maxCommentLen {
		return bizErrf("撤回原因不能超过%d个字符", maxCommentLen)
	}
	return s.instanceOp(id, func(e *exec) error {
		if e.inst.InitiatorID != a.UserID {
			return bizErr("只有发起人可以撤回")
		}
		switch e.inst.Status {
		case model.WfRunning:
		case model.WfReturned:
			return bizErr("申请已退回给您，请修改后重新提交或作废")
		case model.WfError:
			return bizErr("流程执行异常，不能撤回，可以作废")
		default:
			return bizErr("流程已结束，不能撤回")
		}
		ok, err := canWithdraw(e.tx, e.inst)
		if err != nil {
			return err
		}
		if !ok {
			return bizErr("审批人已开始处理，不能撤回")
		}
		if err := e.cancelScope(nil, "发起人已撤回"); err != nil {
			return err
		}
		e.finish(model.WfWithdrawn)
		return e.log(model.WfAction{UserID: a.UserID, Action: ActWithdraw, Comment: strings.TrimSpace(comment)})
	})
}

// Cancel 作废申请：发起人可作废自己未结束的申请，force 为管理员在流程监控中强制作废
func (s *Service) Cancel(a Actor, id uint, reason string, force bool) error {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxCommentLen {
		return bizErrf("作废原因不能超过%d个字符", maxCommentLen)
	}
	return s.instanceOp(id, func(e *exec) error {
		if !force && e.inst.InitiatorID != a.UserID {
			return bizErr("只有发起人可以作废")
		}
		switch e.inst.Status {
		case model.WfRunning, model.WfReturned, model.WfError:
		default:
			return bizErr("流程已结束，不能作废")
		}
		if err := e.cancelScope(nil, "流程已作废"); err != nil {
			return err
		}
		e.finish(model.WfCanceled)
		detail := ""
		if force {
			detail = "管理员强制作废"
		}
		return e.log(model.WfAction{UserID: a.UserID, Action: ActCancel, Comment: reason, Detail: detail})
	})
}

// ResubmitInput 为退回发起人后重新提交的请求
type ResubmitInput struct {
	Form      map[string]any    `json:"form"`
	Assignees map[string][]uint `json:"assignees"`
	Comment   string            `json:"comment"`
}

func (s *Service) Resubmit(a Actor, id uint, in ResubmitInput) error {
	in.Comment = strings.TrimSpace(in.Comment)
	if utf8.RuneCountInString(in.Comment) > maxCommentLen {
		return bizErrf("修改说明不能超过%d个字符", maxCommentLen)
	}
	return s.instanceOp(id, func(e *exec) error {
		if e.inst.InitiatorID != a.UserID {
			return bizErr("只有发起人可以重新提交")
		}
		if e.inst.Status != model.WfReturned {
			return bizErr("只有被退回的申请可以重新提交")
		}
		form, err := e.plan.Form.Normalize(in.Form, e.s.userExists(e.tx))
		if err != nil {
			return err
		}
		assignees, err := e.s.checkAssignees(e.tx, e.plan, in.Assignees)
		if err != nil {
			return err
		}
		e.form, e.assignees = form, assignees
		e.inst.Assignees = encode(assignees)
		e.inst.Status, e.inst.Error = model.WfRunning, ""
		e.submitting = true
		if err := e.log(model.WfAction{NodeID: e.plan.Start, NodeName: e.plan.Nodes[e.plan.Start].Name(), UserID: a.UserID,
			Action: ActResubmit, Comment: strings.TrimSpace(in.Comment)}); err != nil {
			return err
		}
		return e.enter(e.plan.Start, "", nil)
	})
}

// Retry 重新执行出错的自动节点
func (s *Service) Retry(a Actor, id uint) error {
	return s.instanceOp(id, func(e *exec) error {
		if e.inst.Status != model.WfError {
			return bizErr("只有异常的流程可以重试")
		}
		var failed []model.WfNodeRun
		if err := e.tx.Where("instance_id = ? AND status = ?", e.inst.ID, model.WfRunFailed).Find(&failed).Error; err != nil {
			return err
		}
		e.inst.Status, e.inst.Error = model.WfRunning, ""
		if err := e.log(model.WfAction{UserID: a.UserID, Action: ActRetry}); err != nil {
			return err
		}
		for i := range failed {
			if err := e.endRun(&failed[i], model.WfRunCanceled, failed[i].Error); err != nil {
				return err
			}
			if err := e.enter(failed[i].NodeID, failed[i].ViaEdge, splitScope(failed[i].Scope)); err != nil {
				return err
			}
		}
		return nil
	})
}

// HandleTimeouts 处理已超时且配置了自动通过或自动驳回的待办
func (s *Service) HandleTimeouts() {
	now := s.now()
	// 超时处理为「不处理」的待办会一直满足条件，按 ID 分批扫描，避免它们占满批次
	for last := uint(0); ; {
		var tasks []model.WfTask
		if err := s.db.Where("status = ? AND due_at IS NOT NULL AND due_at < ? AND id > ?", model.WfTaskPending, now, last).
			Order("id").Limit(200).Find(&tasks).Error; err != nil || len(tasks) == 0 {
			return
		}
		last = tasks[len(tasks)-1].ID
		s.handleTimeoutBatch(tasks)
	}
}

func (s *Service) handleTimeoutBatch(tasks []model.WfTask) {
	for _, t := range tasks {
		var inst model.WfInstance
		if s.db.First(&inst, t.InstanceID).Error != nil {
			continue
		}
		p, _, err := s.plan(s.db, inst.VersionID)
		if err != nil || p.Nodes[t.NodeID] == nil {
			continue
		}
		var action string
		switch p.Nodes[t.NodeID].Properties.TimeoutAction {
		case TimeoutPass:
			action = ActApprove
		case TimeoutReject:
			action = ActReject
		default:
			continue
		}
		if err := s.act(Actor{}, t.ID, ActInput{Action: action, Comment: "审批超时，系统自动处理"}, true); err != nil {
			s.log.Warn("处理工作流超时待办失败", zap.Uint("task_id", t.ID), zap.Error(err))
		}
	}
}
