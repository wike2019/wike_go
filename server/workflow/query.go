package workflow

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// CatalogItem 为可发起的流程
type CatalogItem struct {
	ID          uint   `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Color       string `json:"color"`
	Version     int    `json:"version"`
}

func (s *Service) Catalog() ([]CatalogItem, error) {
	var defs []model.WfDefinition
	if err := s.db.Omit("graph", "form").Where("enabled = ? AND version > 0", true).Order("sort, id").Find(&defs).Error; err != nil {
		return nil, err
	}
	out := make([]CatalogItem, len(defs))
	for i, d := range defs {
		out[i] = CatalogItem{ID: d.ID, Name: d.Name, Category: d.Category, Description: d.Description, Icon: d.Icon, Color: d.Color,
			Version: d.Version}
	}
	return out, nil
}

type SelectNode struct {
	NodeID string `json:"nodeId"`
	Name   string `json:"name"`
}

type DeptOption struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// StartInfo 为发起页需要的信息：表单、流程图、需要自选审批人的节点和发起人所在部门
type StartInfo struct {
	CatalogItem
	Graph  json.RawMessage `json:"graph"`
	Form   json.RawMessage `json:"form"`
	Select []SelectNode    `json:"select"`
	Depts  []DeptOption    `json:"depts"`
}

func (s *Service) StartInfo(a Actor, id uint) (*StartInfo, error) {
	d, err := s.findDefinition(s.db, id)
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
	info := &StartInfo{CatalogItem: CatalogItem{ID: d.ID, Name: d.Name, Category: d.Category, Description: d.Description,
		Icon: d.Icon, Color: d.Color, Version: ver.Version}, Graph: json.RawMessage(ver.Graph), Form: json.RawMessage(ver.Form),
		Select: []SelectNode{}, Depts: []DeptOption{}}
	for _, n := range p.ApproversToSelect() {
		info.Select = append(info.Select, SelectNode{NodeID: n.ID, Name: n.Name()})
	}
	if err := s.db.Model(&model.Dept{}).Select("id", "name").
		Where("id IN (?)", s.db.Model(&model.UserDept{}).Select("dept_id").Where("user_id = ?", a.UserID)).
		Order("id").Scan(&info.Depts).Error; err != nil {
		return nil, err
	}
	return info, nil
}

// Query 为列表查询条件
type Query struct {
	Status       string
	Keyword      string
	DefinitionID uint
	Offset       int
	Limit        int
	// Scope 为流程监控的数据权限过滤，作用于 wf_instances
	Scope func(*gorm.DB) *gorm.DB
}

type InstanceRow struct {
	model.WfInstance
	Initiator string `json:"initiator"`
	DeptName  string `json:"deptName"`
}

func (s *Service) instanceRows(q *gorm.DB, query Query) ([]InstanceRow, int64, error) {
	if query.Status != "" {
		q = q.Where("wf_instances.status = ?", query.Status)
	}
	if query.DefinitionID > 0 {
		q = q.Where("wf_instances.definition_id = ?", query.DefinitionID)
	}
	if k := strings.TrimSpace(query.Keyword); k != "" {
		like := "%" + k + "%"
		q = q.Where("(wf_instances.title LIKE ? OR wf_instances.name LIKE ? OR CAST(wf_instances.id AS TEXT) = ?)", like, like, k)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []model.WfInstance
	if err := q.Omit("form", "vars", "assignees").Order("wf_instances.id DESC").Offset(query.Offset).Limit(query.Limit).
		Find(&list).Error; err != nil {
		return nil, 0, err
	}
	var uids, deptIDs []uint
	for _, i := range list {
		uids = append(uids, i.InitiatorID)
		deptIDs = append(deptIDs, i.DeptID)
	}
	names := userNames(s.db, uids)
	depts := deptNames(s.db, deptIDs)
	out := make([]InstanceRow, len(list))
	for i, inst := range list {
		out[i] = InstanceRow{WfInstance: inst, Initiator: names[inst.InitiatorID], DeptName: depts[inst.DeptID]}
	}
	return out, total, nil
}

func deptNames(db *gorm.DB, ids []uint) map[uint]string {
	out := map[uint]string{}
	if len(ids) == 0 {
		return out
	}
	var depts []model.Dept
	db.Select("id", "name").Where("id IN ?", ids).Find(&depts)
	for _, d := range depts {
		out[d.ID] = d.Name
	}
	return out
}

func (s *Service) Mine(a Actor, query Query) ([]InstanceRow, int64, error) {
	return s.instanceRows(s.db.Model(&model.WfInstance{}).Where("initiator_id = ?", a.UserID), query)
}

func (s *Service) Monitor(query Query) ([]InstanceRow, int64, error) {
	q := s.db.Model(&model.WfInstance{})
	if query.Scope != nil {
		q = q.Scopes(query.Scope)
	}
	return s.instanceRows(q, query)
}

type TaskRow struct {
	model.WfTask
	Title      string    `json:"title"`
	Name       string    `json:"name"`
	Category   string    `json:"category"`
	Initiator  string    `json:"initiator"`
	Status     string    `json:"status"`
	InstStatus string    `json:"instanceStatus"`
	Current    string    `json:"current"`
	StartedAt  time.Time `json:"startedAt"`
	Overdue    bool      `json:"overdue"`
}

func (s *Service) taskRows(q *gorm.DB, query Query) ([]TaskRow, int64, error) {
	q = q.Joins("JOIN wf_instances ON wf_instances.id = wf_tasks.instance_id")
	if k := strings.TrimSpace(query.Keyword); k != "" {
		like := "%" + k + "%"
		q = q.Where("(wf_instances.title LIKE ? OR wf_instances.name LIKE ? OR wf_tasks.node_name LIKE ?)", like, like, like)
	}
	if query.DefinitionID > 0 {
		q = q.Where("wf_instances.definition_id = ?", query.DefinitionID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var tasks []model.WfTask
	if err := q.Select("wf_tasks.*").Order("wf_tasks.id DESC").Offset(query.Offset).Limit(query.Limit).Find(&tasks).Error; err != nil {
		return nil, 0, err
	}
	var instIDs []uint
	for _, t := range tasks {
		instIDs = append(instIDs, t.InstanceID)
	}
	var insts []model.WfInstance
	if len(instIDs) > 0 {
		if err := s.db.Omit("form", "vars", "assignees").Where("id IN ?", instIDs).Find(&insts).Error; err != nil {
			return nil, 0, err
		}
	}
	byID := map[uint]model.WfInstance{}
	var uids []uint
	for _, i := range insts {
		byID[i.ID] = i
		uids = append(uids, i.InitiatorID)
	}
	names := userNames(s.db, uids)
	now := s.now()
	out := make([]TaskRow, len(tasks))
	for i, t := range tasks {
		inst := byID[t.InstanceID]
		out[i] = TaskRow{WfTask: t, Title: inst.Title, Name: inst.Name, Category: inst.Category, Initiator: names[inst.InitiatorID],
			Status: t.Status, InstStatus: inst.Status, Current: inst.Current, StartedAt: inst.CreatedAt,
			Overdue: t.Status == model.WfTaskPending && t.DueAt != nil && t.DueAt.Before(now)}
	}
	return out, total, nil
}

func (s *Service) Todo(a Actor, query Query) ([]TaskRow, int64, error) {
	q := s.db.Model(&model.WfTask{}).Where("wf_tasks.assignee_id = ? AND wf_tasks.status = ?", a.UserID, model.WfTaskPending).
		Where("wf_instances.status = ?", model.WfRunning)
	return s.taskRows(q, query)
}

func (s *Service) Done(a Actor, query Query) ([]TaskRow, int64, error) {
	q := s.db.Model(&model.WfTask{}).Where("wf_tasks.assignee_id = ? AND wf_tasks.status IN ?", a.UserID,
		[]string{model.WfTaskApproved, model.WfTaskRejected, model.WfTaskReturned, model.WfTaskTransferred})
	if query.Status != "" {
		q = q.Where("wf_tasks.status = ?", query.Status)
	}
	return s.taskRows(q, query)
}

func (s *Service) TodoCount(a Actor) (int64, error) {
	var n int64
	err := s.db.Model(&model.WfTask{}).Joins("JOIN wf_instances ON wf_instances.id = wf_tasks.instance_id").
		Where("wf_tasks.assignee_id = ? AND wf_tasks.status = ? AND wf_instances.status = ?", a.UserID, model.WfTaskPending, model.WfRunning).
		Count(&n).Error
	return n, err
}

type TaskView struct {
	model.WfTask
	Assignee string `json:"assignee"`
	FromUser string `json:"fromUser"`
}

type ActionView struct {
	model.WfAction
}

type TargetOption struct {
	NodeID string `json:"nodeId"`
	Name   string `json:"name"`
}

// MyTask 为当前用户在该实例中的待办及其可执行的操作
type MyTask struct {
	TaskID        uint           `json:"taskId"`
	NodeID        string         `json:"nodeId"`
	NodeName      string         `json:"nodeName"`
	AllowReject   bool           `json:"allowReject"`
	AllowTransfer bool           `json:"allowTransfer"`
	AllowAddSign  bool           `json:"allowAddSign"`
	ReturnTargets []TargetOption `json:"returnTargets"`
	// Resubmit 为 true 表示这是退回到发起人节点的待办，可以修改表单后重新提交
	Resubmit bool `json:"resubmit"`
}

type InstanceDetail struct {
	Instance    InstanceRow       `json:"instance"`
	Form        json.RawMessage   `json:"form"`
	Data        map[string]any    `json:"data"`
	Vars        map[string]any    `json:"vars"`
	Graph       json.RawMessage   `json:"graph"`
	Assignees   map[string]any    `json:"assignees"`
	NodeStates  map[string]string `json:"nodeStates"`
	DoneEdges   []string          `json:"doneEdges"`
	Tasks       []TaskView        `json:"tasks"`
	Actions     []model.WfAction  `json:"actions"`
	MyTasks     []MyTask          `json:"myTasks"`
	CanWithdraw bool              `json:"canWithdraw"`
	CanCancel   bool              `json:"canCancel"`
	CanResubmit bool              `json:"canResubmit"`
	Select      []SelectNode      `json:"select"`
	UserNames   map[uint]string   `json:"userNames"`
}

// Detail 返回实例详情；发起人、参与过审批的人和超级管理员可以查看，monitor 为流程监控中已按数据权限校验的访问
func (s *Service) Detail(a Actor, id uint, monitor bool) (*InstanceDetail, error) {
	var inst model.WfInstance
	if err := s.db.First(&inst, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var tasks []model.WfTask
	if err := s.db.Where("instance_id = ?", id).Order("id").Find(&tasks).Error; err != nil {
		return nil, err
	}
	involved := inst.InitiatorID == a.UserID || a.Admin || monitor
	for _, t := range tasks {
		if t.AssigneeID == a.UserID {
			involved = true
		}
	}
	if !involved {
		return nil, ErrForbidden
	}
	p, ver, err := s.plan(s.db, inst.VersionID)
	if err != nil {
		return nil, err
	}
	var runs []model.WfNodeRun
	if err := s.db.Where("instance_id = ?", id).Order("id").Find(&runs).Error; err != nil {
		return nil, err
	}
	var actions []model.WfAction
	if err := s.db.Where("instance_id = ?", id).Order("id").Find(&actions).Error; err != nil {
		return nil, err
	}
	uids := []uint{inst.InitiatorID}
	for _, t := range tasks {
		uids = append(uids, t.AssigneeID, t.FromUserID)
	}
	form := decodeMap(inst.Form)
	for _, f := range p.Form.Fields {
		if f.Type != FieldUser {
			continue
		}
		switch v := form[f.Key].(type) {
		case float64:
			uids = append(uids, uint(v))
		case []any:
			for _, item := range v {
				if n, ok := item.(float64); ok {
					uids = append(uids, uint(n))
				}
			}
		}
	}
	assignees := decodeMap(inst.Assignees)
	for _, v := range assignees {
		if arr, ok := v.([]any); ok {
			for _, item := range arr {
				if n, ok := item.(float64); ok {
					uids = append(uids, uint(n))
				}
			}
		}
	}
	names := userNames(s.db, uids)
	d := &InstanceDetail{
		Instance: InstanceRow{WfInstance: inst, Initiator: names[inst.InitiatorID], DeptName: deptNames(s.db, []uint{inst.DeptID})[inst.DeptID]},
		Form:     json.RawMessage(ver.Form), Data: form, Vars: decodeMap(inst.Vars), Graph: json.RawMessage(ver.Graph),
		Assignees: assignees, NodeStates: map[string]string{}, DoneEdges: []string{}, Tasks: []TaskView{}, Actions: actions,
		MyTasks: []MyTask{}, Select: []SelectNode{}, UserNames: names,
	}
	// 同一节点多次执行时以最后一次为准
	for _, r := range runs {
		state := r.Status
		if state == model.WfRunWaiting {
			state = model.WfRunActive
		}
		d.NodeStates[r.NodeID] = state
		if r.ViaEdge != "" && r.Status != model.WfRunCanceled && !slices.Contains(d.DoneEdges, r.ViaEdge) {
			d.DoneEdges = append(d.DoneEdges, r.ViaEdge)
		}
	}
	for _, t := range tasks {
		d.Tasks = append(d.Tasks, TaskView{WfTask: t, Assignee: names[t.AssigneeID], FromUser: names[t.FromUserID]})
		if t.AssigneeID != a.UserID || t.Status != model.WfTaskPending || inst.Status != model.WfRunning {
			continue
		}
		n := p.Nodes[t.NodeID]
		if n == nil {
			continue
		}
		mt := MyTask{TaskID: t.ID, NodeID: n.ID, NodeName: n.Name(), AllowReject: n.Properties.AllowReject,
			AllowTransfer: n.Properties.AllowTransfer, AllowAddSign: n.Properties.AllowAddSign, ReturnTargets: []TargetOption{},
			Resubmit: n.Properties.ApproverType == ApproverInitiator}
		for _, target := range n.Properties.ReturnTargets {
			if tn := p.Nodes[target]; tn != nil {
				mt.ReturnTargets = append(mt.ReturnTargets, TargetOption{NodeID: target, Name: tn.Name()})
			}
		}
		if n.Properties.AllowReturnInitiator {
			mt.ReturnTargets = append(mt.ReturnTargets, TargetOption{NodeID: ReturnToInitiator, Name: "发起人"})
		}
		d.MyTasks = append(d.MyTasks, mt)
	}
	if inst.InitiatorID == a.UserID {
		if d.CanWithdraw, err = canWithdraw(s.db, &inst); err != nil {
			return nil, err
		}
		d.CanCancel = inst.Status == model.WfRunning || inst.Status == model.WfReturned || inst.Status == model.WfError
		d.CanResubmit = inst.Status == model.WfReturned
		for _, n := range p.ApproversToSelect() {
			d.Select = append(d.Select, SelectNode{NodeID: n.ID, Name: n.Name()})
		}
	}
	return d, nil
}

// InMonitorScope 判断实例是否在数据范围内
func (s *Service) InMonitorScope(id uint, scope func(*gorm.DB) *gorm.DB) (bool, error) {
	var count int64
	q := s.db.Model(&model.WfInstance{}).Where("id = ?", id)
	if scope != nil {
		q = q.Scopes(scope)
	}
	err := q.Count(&count).Error
	return count > 0, err
}

type UserOption struct {
	ID       uint   `json:"id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
}

// UserOptions 为选择审批人、转交等使用的启用账号列表，scope 为当前用户的数据范围
func (s *Service) UserOptions(keyword string, scope func(*gorm.DB) *gorm.DB) ([]UserOption, error) {
	q := s.db.Model(&model.User{}).Select("id", "username", "nickname").Where("enabled = ?", true)
	if scope != nil {
		q = q.Scopes(scope)
	}
	if k := strings.TrimSpace(keyword); k != "" {
		q = q.Where("username LIKE ? OR nickname LIKE ?", "%"+k+"%", "%"+k+"%")
	}
	out := []UserOption{}
	err := q.Order("id").Limit(500).Scan(&out).Error
	return out, err
}

type RoleOption struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Users int64  `json:"users"`
}

func (s *Service) RoleOptions() ([]RoleOption, error) {
	out := []RoleOption{}
	err := s.db.Model(&model.Role{}).Select("roles.id, roles.name, (SELECT COUNT(*) FROM user_roles WHERE user_roles.role_id = roles.id) AS users").
		Order("roles.id").Scan(&out).Error
	return out, err
}
