package workflow

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type seedMenu struct {
	name, path, component, title, icon string
	sort                               int
	buttons                            []model.MenuButton
}

var workflowMenus = []seedMenu{
	{"wfStart", "start", "views/workflow/start/index.vue", "发起申请", "Promotion", 1, nil},
	{"wfTodo", "todo", "views/workflow/todo/index.vue", "待我审批", "Bell", 2, []model.MenuButton{{Name: "batchApprove", Desc: "批量通过"}}},
	{"wfMine", "mine", "views/workflow/mine/index.vue", "我的申请", "Tickets", 3, nil},
	{"wfDone", "done", "views/workflow/done/index.vue", "我已审批", "Finished", 4, nil},
	{"wfDesign", "design", "views/workflow/design/index.vue", "流程设计", "SetUp", 5, []model.MenuButton{
		{Name: "add", Desc: "新建流程"}, {Name: "edit", Desc: "编辑、复制、启停"}, {Name: "publish", Desc: "发布"}, {Name: "delete", Desc: "删除"}}},
	{"wfMonitor", "monitor", "views/workflow/monitor/index.vue", "流程监控", "DataAnalysis", 6, []model.MenuButton{
		{Name: "cancel", Desc: "强制作废"}, {Name: "retry", Desc: "异常重试"}}},
}

// Seed 首次启动时写入工作流菜单和示例流程；已存在同名菜单或流程时跳过，之后删除也不会重建
func Seed(db *gorm.DB) error {
	if err := model.MigrateWorkflow(db); err != nil {
		return err
	}
	// 还没有超级管理员（尚未完成初始化）时不写入，示例流程需要以管理员作为创建人和兜底审批人
	if admins, err := enabledAdmins(db); err != nil || len(admins) == 0 {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.Setting{}).Where(&model.Setting{Key: model.SettingWorkflowSeeded}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		if err := seedMenus(tx); err != nil {
			return err
		}
		if err := seedDemos(tx); err != nil {
			return err
		}
		return tx.Create(&model.Setting{Key: model.SettingWorkflowSeeded, Value: "true"}).Error
	})
}

func seedMenus(tx *gorm.DB) error {
	var parent model.Menu
	err := tx.Where("name = ?", "workflow").Limit(1).Find(&parent).Error
	if err == nil && parent.ID == 0 {
		var maxSort int
		tx.Model(&model.Menu{}).Where("parent_id = 0").Select("COALESCE(MAX(sort), 0)").Scan(&maxSort)
		parent = model.Menu{Name: "workflow", Path: "workflow", Component: "views/routerHolder.vue", Sort: maxSort + 1,
			Meta: model.MenuMeta{Title: "工作流", Icon: "Stamp"}, Buttons: []model.MenuButton{}}
		if err := tx.Create(&parent).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for _, m := range workflowMenus {
		var count int64
		if err := tx.Model(&model.Menu{}).Where("name = ?", m.name).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		buttons := m.buttons
		if buttons == nil {
			buttons = []model.MenuButton{}
		}
		if err := tx.Create(&model.Menu{ParentID: parent.ID, Name: m.name, Path: m.path, Component: m.component, Sort: m.sort,
			Meta: model.MenuMeta{Title: m.title, Icon: m.icon}, Buttons: buttons}).Error; err != nil {
			return err
		}
	}
	return nil
}

// graphBuilder 用于拼装示例流程图
type graphBuilder struct {
	g Graph
}

func (b *graphBuilder) node(id, typ string, x, y float64, name string, props NodeProps) {
	text, _ := json.Marshal(map[string]any{"x": x, "y": y + 38, "value": name})
	b.g.Nodes = append(b.g.Nodes, Node{ID: id, Type: typ, X: x, Y: y, Text: text, Properties: props})
}

func (b *graphBuilder) edge(id, from, to, label string, props EdgeProps) {
	e := Edge{ID: id, Type: EdgeFlow, SourceNodeID: from, TargetNodeID: to, Properties: props}
	if label != "" {
		e.Text, _ = json.Marshal(map[string]any{"value": label})
	}
	b.g.Edges = append(b.g.Edges, e)
}

// build 按审批节点的退回目标补上红色退回连线
func (b *graphBuilder) build() string {
	names := map[string]string{}
	for _, n := range b.g.Nodes {
		names[n.ID] = n.Name()
	}
	for _, n := range b.g.Nodes {
		for _, t := range n.Properties.ReturnTargets {
			b.edge("r_"+n.ID+"_"+t, n.ID, t, "驳回至："+names[t], EdgeProps{})
			b.g.Edges[len(b.g.Edges)-1].Type = EdgeReject
		}
	}
	raw, _ := json.Marshal(b.g)
	return string(raw)
}

func approve(typ string, mode string) NodeProps {
	return NodeProps{ApproverType: typ, Mode: mode, AllowReject: true, AllowTransfer: true, EmptyPolicy: EmptyToAdmin, DeptLevel: 1}
}

func users(p NodeProps, ids ...uint) NodeProps {
	p.ApproverType, p.UserIDs = ApproverUser, ids
	return p
}

func num(v float64) *float64 { return &v }

type demo struct {
	key, name, category, desc, icon, color string
	form                                   FormSchema
	graph                                  string
}

// seedDemos 示例审批人取自现有数据：存在「人事」「财务」角色时按角色审批，否则由第一个超级管理员
// 和第一个启用的普通用户审批；部门负责人未设置时由超级管理员审批
func seedDemos(tx *gorm.DB) error {
	admins, err := enabledAdmins(tx)
	if err != nil || len(admins) == 0 {
		return err
	}
	admin := admins[0]
	other := admin
	var u model.User
	if tx.Where("is_admin = ? AND enabled = ?", false, true).Order("id").Limit(1).Find(&u).Error == nil && u.ID > 0 {
		other = u.ID
	}
	pair := []uint{admin}
	if other != admin {
		pair = append(pair, other)
	}
	roleOr := func(p NodeProps, names []string, fallback ...uint) NodeProps {
		var role model.Role
		if tx.Where("name IN ?", names).Order("id").Limit(1).Find(&role).Error == nil && role.ID > 0 {
			p.ApproverType, p.RoleIDs = ApproverRole, []uint{role.ID}
			return p
		}
		return users(p, fallback...)
	}

	var demos []demo

	leave := &graphBuilder{}
	leave.node("start", NodeStart, 120, 260, "开始", NodeProps{})
	leave.node("submit", NodeApprove, 290, 260, "提交请假", NodeProps{ApproverType: ApproverInitiator, Mode: ModeAny})
	dept := approve(ApproverDeptLeader, ModeAny)
	dept.ReturnTargets, dept.AllowReturnInitiator = []string{"submit"}, true
	leave.node("dept", NodeApprove, 470, 150, "部门审批", dept)
	leave.node("days", NodeDecision, 650, 150, "请假天数", NodeProps{})
	gm := users(approve("", ModeAny), admin)
	gm.ReturnTargets = []string{"dept"}
	leave.node("gm", NodeApprove, 830, 60, "总经理审批", gm)
	hr := roleOr(approve("", ModeAny), []string{"人事", "人事专员", "HR"}, admin)
	hr.ReturnTargets = []string{"dept"}
	leave.node("hr", NodeApprove, 830, 260, "人事复核", hr)
	leave.node("success", NodeSuccess, 1010, 260, "成功", NodeProps{})
	leave.edge("e1", "start", "submit", "发起", EdgeProps{})
	leave.edge("e2", "submit", "dept", "提交", EdgeProps{})
	leave.edge("e3", "dept", "days", "通过", EdgeProps{})
	leave.edge("e4", "days", "gm", "天数 > 3", EdgeProps{Condition: "days > 3"})
	leave.edge("e5", "days", "hr", "默认", EdgeProps{IsDefault: true})
	leave.edge("e6", "gm", "hr", "同意", EdgeProps{})
	leave.edge("e7", "hr", "success", "完成", EdgeProps{})
	demos = append(demos, demo{"leave", "请假申请", "人事", "员工请假，超过 3 天需总经理审批", "Calendar", "#409eff",
		FormSchema{Fields: []FormField{
			{Key: "leaveType", Label: "请假类型", Type: FieldSelect, Required: true, Options: []string{"年假", "事假", "病假", "调休", "婚假", "产假"}, Half: true},
			{Key: "days", Label: "请假天数", Type: FieldNumber, Required: true, Min: num(0.5), Max: num(365), Precision: 1, Half: true},
			{Key: "period", Label: "请假时间", Type: FieldDateRange, Required: true},
			{Key: "reason", Label: "请假事由", Type: FieldTextarea, Required: true, Placeholder: "请说明请假原因"},
			{Key: "handover", Label: "工作交接人", Type: FieldUser},
		}}, leave.build()})

	exp := &graphBuilder{}
	exp.node("start", NodeStart, 120, 220, "开始", NodeProps{})
	lead := approve(ApproverDeptLeader, ModeAny)
	lead.AllowReturnInitiator = true
	exp.node("leader", NodeApprove, 290, 220, "直属领导", lead)
	exp.node("amount", NodeDecision, 460, 220, "金额判断", NodeProps{})
	exp.node("over", NodeFail, 640, 340, "超出上限", NodeProps{})
	dir := users(approve("", ModeAny), admin)
	dir.ReturnTargets = []string{"leader"}
	exp.node("director", NodeApprove, 640, 100, "总监审批", dir)
	fin := roleOr(approve("", ModeAll), []string{"财务", "财务专员"}, pair...)
	fin.ReturnTargets, fin.AllowReturnInitiator, fin.AllowAddSign = []string{"leader"}, true, true
	exp.node("finance", NodeApprove, 820, 220, "财务会签", fin)
	exp.node("success", NodeSuccess, 1000, 220, "成功", NodeProps{})
	exp.edge("e1", "start", "leader", "发起", EdgeProps{})
	exp.edge("e2", "leader", "amount", "通过", EdgeProps{})
	exp.edge("e3", "amount", "over", "金额 > 50000", EdgeProps{Condition: "amount > 50000"})
	exp.edge("e4", "amount", "director", "金额 ≥ 5000", EdgeProps{Condition: "amount >= 5000"})
	exp.edge("e5", "amount", "finance", "默认", EdgeProps{IsDefault: true})
	exp.edge("e6", "director", "finance", "同意", EdgeProps{})
	exp.edge("e7", "finance", "success", "完成", EdgeProps{})
	demos = append(demos, demo{"expense", "报销申请", "财务", "费用报销，5000 元以上需总监审批，财务会签", "Money", "#e6a23c",
		FormSchema{Fields: []FormField{
			{Key: "expenseType", Label: "费用类型", Type: FieldSelect, Required: true, Options: []string{"差旅费", "交通费", "招待费", "办公用品", "其他"}, Half: true},
			{Key: "amount", Label: "报销金额（元）", Type: FieldNumber, Required: true, Min: num(0.01), Precision: 2, Half: true},
			{Key: "spendDate", Label: "发生日期", Type: FieldDate, Required: true, Half: true},
			{Key: "detail", Label: "费用说明", Type: FieldTextarea, Required: true},
		}}, exp.build()})

	buy := &graphBuilder{}
	buy.node("start", NodeStart, 100, 220, "开始", NodeProps{})
	buy.node("leader", NodeApprove, 250, 220, "部门审批", approve(ApproverDeptLeader, ModeAny))
	buy.node("calc", NodeScript, 400, 220, "计算金额", NodeProps{Assignments: []Assignment{
		{Var: "total", Expr: "qty * price"}, {Var: "level", Expr: `qty * price >= 20000 ? "重大" : "常规"`}}})
	buy.node("fork", NodeParallel, 540, 220, "并行", NodeProps{})
	bf := users(approve("", ModeAny), admin)
	bf.ReturnTargets = []string{"leader"}
	buy.node("fin", NodeApprove, 690, 120, "财务审核", roleOr(bf, []string{"财务", "财务专员"}, admin))
	ba := users(approve("", ModeAny), other)
	ba.ReturnTargets = []string{"leader"}
	buy.node("admin", NodeApprove, 690, 320, "行政审核", ba)
	buy.node("join", NodeJoin, 840, 220, "合并", NodeProps{})
	buy.node("level", NodeDecision, 980, 220, "采购级别", NodeProps{})
	buy.node("boss", NodeApprove, 1120, 120, "总经理审批", users(approve("", ModeAny), admin))
	buy.node("success", NodeSuccess, 1260, 220, "成功", NodeProps{})
	buy.edge("e1", "start", "leader", "发起", EdgeProps{})
	buy.edge("e2", "leader", "calc", "通过", EdgeProps{})
	buy.edge("e3", "calc", "fork", "", EdgeProps{})
	buy.edge("e4", "fork", "fin", "", EdgeProps{})
	buy.edge("e5", "fork", "admin", "", EdgeProps{})
	buy.edge("e6", "fin", "join", "通过", EdgeProps{})
	buy.edge("e7", "admin", "join", "通过", EdgeProps{})
	buy.edge("e8", "join", "level", "", EdgeProps{})
	buy.edge("e9", "level", "boss", "重大采购", EdgeProps{Condition: `level == "重大"`})
	buy.edge("e10", "level", "success", "默认", EdgeProps{IsDefault: true})
	buy.edge("e11", "boss", "success", "同意", EdgeProps{})
	demos = append(demos, demo{"purchase", "采购申请", "行政", "财务与行政并行审核，脚本计算总额，2 万元以上需总经理审批", "ShoppingCart", "#67c23a",
		FormSchema{Fields: []FormField{
			{Key: "item", Label: "采购物品", Type: FieldText, Required: true},
			{Key: "qty", Label: "数量", Type: FieldNumber, Required: true, Min: num(1), Half: true},
			{Key: "price", Label: "单价（元）", Type: FieldNumber, Required: true, Min: num(0.01), Precision: 2, Half: true},
			{Key: "arrival", Label: "期望到货日期", Type: FieldDate, Half: true},
			{Key: "reason", Label: "采购理由", Type: FieldTextarea, Required: true},
		}}, buy.build()})

	seal := &graphBuilder{}
	seal.node("start", NodeStart, 120, 200, "开始", NodeProps{})
	seal.node("review", NodeApprove, 320, 200, "部门会审（或签）", users(approve("", ModeAny), pair...))
	keeper := users(approve("", ModeSequential), other, admin)
	keeper.ReturnTargets, keeper.AllowReturnInitiator, keeper.AllowAddSign = []string{"review"}, true, true
	if other == admin {
		keeper.UserIDs = []uint{admin}
	}
	seal.node("keeper", NodeApprove, 540, 200, "印章管理（依次）", keeper)
	seal.node("success", NodeSuccess, 740, 200, "成功", NodeProps{})
	seal.edge("e1", "start", "review", "发起", EdgeProps{})
	seal.edge("e2", "review", "keeper", "通过", EdgeProps{})
	seal.edge("e3", "keeper", "success", "用印完成", EdgeProps{})
	demos = append(demos, demo{"seal", "用印申请", "行政", "部门负责人任一人同意后，由印章管理员依次审批", "Stamp", "#f56c6c",
		FormSchema{Fields: []FormField{
			{Key: "sealType", Label: "印章类型", Type: FieldSelect, Required: true, Options: []string{"公章", "合同章", "财务章", "法人章"}, Half: true},
			{Key: "copies", Label: "用印份数", Type: FieldNumber, Required: true, Min: num(1), Max: num(100), Half: true},
			{Key: "fileName", Label: "文件名称", Type: FieldText, Required: true},
			{Key: "purpose", Label: "用印事由", Type: FieldTextarea, Required: true},
		}}, seal.build()})

	gen := &graphBuilder{}
	gen.node("start", NodeStart, 140, 200, "开始", NodeProps{})
	pick := approve(ApproverInitiatorSelect, ModeSequential)
	pick.AllowReturnInitiator, pick.AllowAddSign = true, true
	gen.node("pick", NodeApprove, 360, 200, "审批人审批", pick)
	gen.node("success", NodeSuccess, 580, 200, "成功", NodeProps{})
	gen.edge("e1", "start", "pick", "发起", EdgeProps{})
	gen.edge("e2", "pick", "success", "通过", EdgeProps{})
	demos = append(demos, demo{"general", "通用审批", "通用", "发起时自选审批人，按顺序依次审批", "Document", "#909399",
		FormSchema{Fields: []FormField{
			{Key: "subject", Label: "事项标题", Type: FieldText, Required: true},
			{Key: "content", Label: "事项内容", Type: FieldTextarea, Required: true},
			{Key: "deadline", Label: "期望完成日期", Type: FieldDate, Half: true},
		}}, gen.build()})

	for i, d := range demos {
		var count int64
		if err := tx.Model(&model.WfDefinition{}).Where("seed_key = ? OR name = ?", d.key, d.name).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		form, _ := json.Marshal(d.form)
		if _, err := buildPlan(d.graph, string(form)); err != nil {
			return fmt.Errorf("示例流程「%s」无效：%w", d.name, err)
		}
		def := &model.WfDefinition{Name: d.name, Category: d.category, Description: d.desc, Icon: d.icon, Color: d.color, Sort: i + 1,
			Enabled: true, Graph: d.graph, Form: string(form), SeedKey: d.key, CreatedBy: admin, UpdatedBy: admin}
		if err := tx.Create(def).Error; err != nil {
			return err
		}
		ver := &model.WfVersion{DefinitionID: def.ID, Version: 1, Name: d.name, Graph: d.graph, Form: string(form), Remark: "示例流程",
			CreatedBy: admin}
		if err := tx.Create(ver).Error; err != nil {
			return err
		}
		if err := tx.Model(def).Updates(map[string]any{"version": 1, "version_id": ver.ID}).Error; err != nil {
			return err
		}
	}
	return nil
}
