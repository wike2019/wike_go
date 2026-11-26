package controller

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/workflow"
)

// wfActor 为当前用户；数据权限约定未设置 operatorKey 的是超级管理员
func wfActor(r *ctl.Controller) (workflow.Actor, bool) {
	uid := r.GetUint(userIDKey)
	if uid == 0 {
		r.Failed(ctl.UnAuthorized, "请先登录")
		return workflow.Actor{}, false
	}
	return workflow.Actor{UserID: uid, Admin: r.GetUint(operatorKey) == 0}, true
}

// wfFail 把业务错误写成失败响应；流程校验错误附带出错的节点，供设计器高亮
func wfFail(r *ctl.Controller, err error) bool {
	if err == nil {
		return false
	}
	var verr *workflow.ValidationError
	switch {
	case errors.As(err, &verr):
		r.AbortWithStatusJSON(200, gin.H{"code": ctl.ParamError, "msg": err.Error(), "problems": verr.Problems,
			"trace_id": r.GetString("trace_id")})
		r.Set("error_code", int(ctl.ParamError))
		r.Set("error_msg", err.Error())
	case errors.Is(err, workflow.ErrNotFound):
		r.Failed(ctl.NotFound, err.Error())
	case errors.Is(err, workflow.ErrForbidden):
		forbidden(r.Context, err.Error())
	case errors.As(err, new(*workflow.Error)):
		r.Failed(ctl.ParamError, err.Error())
	default:
		// 数据库等内部错误按系统异常处理，不把细节返回给用户
		ctl.Error(err, 500)
	}
	return true
}

func wfBind(r *ctl.Controller, out any) bool {
	if len(r.Data) == 0 {
		return true
	}
	if err := json.Unmarshal(r.Data, out); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return false
	}
	return true
}

func wfQuery(r *ctl.Controller) workflow.Query {
	r.PageInit()
	def, _ := strconv.ParseUint(r.Query("definitionId"), 10, 64)
	return workflow.Query{Status: r.Query("status"), Keyword: r.Query("keyword"), DefinitionID: uint(def), Offset: r.Offset, Limit: r.Count}
}

// WorkflowDesignController 维护流程定义：草稿、发布版本、启停和复制，以及用查询模型对话式设计流程
type WorkflowDesignController struct {
	ctl.Controller
	wf      *workflow.Service
	db      *gorm.DB
	timeout time.Duration
}

// NewWorkflowDesignController 的 AI 设计沿用大模型聊天的 ai_chat.timeout，覆盖自动修正在内的整次请求
func NewWorkflowDesignController(wf *workflow.Service, coreDb *kernel.CoreDb, cfg *viper.Viper) *WorkflowDesignController {
	m := &WorkflowDesignController{wf: wf, db: coreDb.DB, timeout: defaultAIChatTimeout}
	if cfg != nil {
		if d := cfg.GetDuration("ai_chat.timeout"); d > 0 {
			m.timeout = d
		}
	}
	return m
}

func (m *WorkflowDesignController) Path() string {
	return "/api/v1/workflow/definitions"
}

func (m *WorkflowDesignController) GroupName() string {
	return "流程设计"
}

func (m *WorkflowDesignController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "获取流程定义列表", m.list)
	r.POST("", "新建流程定义", m.create)
	r.POST("/validate", "校验流程图", m.validate)
	r.POST("/assistant", "AI 对话设计流程", m.assist)
	r.GET("/:id", "获取流程定义详情", m.detail)
	r.PUT("/:id", "保存流程定义草稿", m.update)
	r.DELETE("/:id", "删除流程定义", m.remove)
	r.POST("/:id/publish", "发布流程定义", m.publish)
	r.PUT("/:id/enabled", "启用或停用流程", m.enabled)
	r.POST("/:id/copy", "复制流程定义", m.copy)
	r.GET("/:id/versions", "获取流程版本列表", m.versions)
	r.GET("/versions/:id", "获取流程版本详情", m.version)
	r.GET("/options/roles", "获取可选审批角色", m.roles)
}

func (m *WorkflowDesignController) list(c *gin.Context) {
	r := m.SetContext(c)
	list, err := m.wf.ListDefinitions(c.Query("keyword"), c.Query("category"))
	ctl.Error(err, 500)
	r.OK(list)
}

func (m *WorkflowDesignController) detail(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "流程")
	if !ok {
		return
	}
	d, err := m.wf.GetDefinition(id)
	if wfFail(r, err) {
		return
	}
	r.OK(d)
}

func (m *WorkflowDesignController) create(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	var in workflow.DefinitionInput
	if !ok || !wfBind(r, &in) {
		return
	}
	d, err := m.wf.CreateDefinition(a, in)
	if wfFail(r, err) {
		return
	}
	r.OK(gin.H{"id": d.ID})
}

func (m *WorkflowDesignController) update(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	if !ok {
		return
	}
	id, ok := parseID(r, "流程")
	var in workflow.DefinitionInput
	if !ok || !wfBind(r, &in) {
		return
	}
	d, err := m.wf.UpdateDefinition(a, id, in)
	if wfFail(r, err) {
		return
	}
	r.OK(gin.H{"id": d.ID, "dirty": d.Dirty, "updatedAt": d.UpdatedAt})
}

func (m *WorkflowDesignController) remove(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "流程")
	if !ok || wfFail(r, m.wf.DeleteDefinition(id)) {
		return
	}
	r.OKWithMsg("删除成功")
}

// validate 校验请求中的流程图和表单；带 id 参数时，未提交的部分取该流程已保存的草稿
func (m *WorkflowDesignController) validate(c *gin.Context) {
	r := m.SetContext(c)
	var in workflow.DefinitionInput
	if !wfBind(r, &in) {
		return
	}
	id, _ := strconv.ParseUint(c.Query("id"), 10, 64)
	probs, err := m.wf.Validate(uint(id), in)
	if wfFail(r, err) {
		return
	}
	r.OK(probs)
}

func (m *WorkflowDesignController) publish(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	if !ok {
		return
	}
	id, ok := parseID(r, "流程")
	var body struct {
		Remark string `json:"remark"`
	}
	if !ok || !wfBind(r, &body) {
		return
	}
	ver, err := m.wf.Publish(a, id, body.Remark)
	if wfFail(r, err) {
		return
	}
	r.OK(ver)
}

func (m *WorkflowDesignController) enabled(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "流程")
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if !ok || !wfBind(r, &body) || wfFail(r, m.wf.SetEnabled(id, body.Enabled)) {
		return
	}
	r.OKWithMsg("保存成功")
}

func (m *WorkflowDesignController) copy(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	if !ok {
		return
	}
	id, ok := parseID(r, "流程")
	if !ok {
		return
	}
	d, err := m.wf.CopyDefinition(a, id)
	if wfFail(r, err) {
		return
	}
	r.OK(gin.H{"id": d.ID, "name": d.Name})
}

func (m *WorkflowDesignController) versions(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "流程")
	if !ok {
		return
	}
	list, err := m.wf.Versions(id)
	ctl.Error(err, 500)
	r.OK(list)
}

func (m *WorkflowDesignController) version(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "版本")
	if !ok {
		return
	}
	v, err := m.wf.Version(id)
	if wfFail(r, err) {
		return
	}
	r.OK(v)
}

func (m *WorkflowDesignController) roles(c *gin.Context) {
	r := m.SetContext(c)
	list, err := m.wf.RoleOptions()
	ctl.Error(err, 500)
	r.OK(list)
}

// WorkflowController 为发起申请和审批：仅发起人、当前审批人能操作各自的申请和待办
type WorkflowController struct {
	ctl.Controller
	wf *workflow.Service
	db *gorm.DB
}

func NewWorkflowController(wf *workflow.Service, coreDb *kernel.CoreDb) *WorkflowController {
	db := coreDb.DB
	wf.SetNotifier(func(to []string, subject, html string) error {
		cfg, err := loadMailConfig(db)
		if err != nil || !cfg.Configured() {
			return err
		}
		return sendMail(db, to, subject, html)
	})
	return &WorkflowController{wf: wf, db: db}
}

func (m *WorkflowController) Path() string {
	return "/api/v1/workflow"
}

func (m *WorkflowController) GroupName() string {
	return "工作流"
}

func (m *WorkflowController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/catalog", "获取可发起的流程", m.catalog)
	r.GET("/catalog/:id", "获取发起表单", m.startInfo)
	r.POST("/instances", "发起申请", m.start)
	r.GET("/instances/mine", "获取我的申请", m.mine)
	r.GET("/instances/:id", "获取申请详情", m.detail)
	r.POST("/instances/:id/withdraw", "撤回申请", m.withdraw)
	r.POST("/instances/:id/cancel", "作废申请", m.cancel)
	r.POST("/instances/:id/resubmit", "重新提交申请", m.resubmit)
	r.GET("/tasks/todo", "获取待我审批", m.todo)
	r.GET("/tasks/done", "获取我已审批", m.done)
	r.GET("/tasks/count", "获取待办数量", m.count)
	r.POST("/tasks/:id/action", "处理待办", m.act)
	r.POST("/tasks/batch-approve", "批量通过待办", m.batch)
	r.GET("/options/users", "获取可选人员", m.users)
}

func (m *WorkflowController) begin(c *gin.Context) (*ctl.Controller, workflow.Actor, bool) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	return r, a, ok
}

func (m *WorkflowController) catalog(c *gin.Context) {
	r := m.SetContext(c)
	list, err := m.wf.Catalog()
	ctl.Error(err, 500)
	r.OK(list)
}

func (m *WorkflowController) startInfo(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "流程")
	if !ok {
		return
	}
	info, err := m.wf.StartInfo(a, id)
	if wfFail(r, err) {
		return
	}
	r.OK(info)
}

func (m *WorkflowController) start(c *gin.Context) {
	r, a, ok := m.begin(c)
	var in workflow.StartInput
	if !ok || !wfBind(r, &in) {
		return
	}
	inst, err := m.wf.StartInstance(a, in)
	if wfFail(r, err) {
		return
	}
	r.OK(gin.H{"id": inst.ID, "title": inst.Title})
}

func (m *WorkflowController) mine(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	list, total, err := m.wf.Mine(a, wfQuery(r))
	ctl.Error(err, 500)
	r.FormatTotal(total)
	r.OKWithList(list)
}

func (m *WorkflowController) detail(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "申请")
	if !ok {
		return
	}
	d, err := m.wf.Detail(a, id, false)
	if wfFail(r, err) {
		return
	}
	r.OK(d)
}

type wfCommentBody struct {
	Comment string `json:"comment"`
}

func (m *WorkflowController) withdraw(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "申请")
	var body wfCommentBody
	if !ok || !wfBind(r, &body) || wfFail(r, m.wf.Withdraw(a, id, body.Comment)) {
		return
	}
	r.OKWithMsg("已撤回")
}

func (m *WorkflowController) cancel(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "申请")
	var body wfCommentBody
	if !ok || !wfBind(r, &body) || wfFail(r, m.wf.Cancel(a, id, body.Comment, false)) {
		return
	}
	r.OKWithMsg("已作废")
}

func (m *WorkflowController) resubmit(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "申请")
	var in workflow.ResubmitInput
	if !ok || !wfBind(r, &in) || wfFail(r, m.wf.Resubmit(a, id, in)) {
		return
	}
	r.OKWithMsg("已重新提交")
}

func (m *WorkflowController) todo(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	list, total, err := m.wf.Todo(a, wfQuery(r))
	ctl.Error(err, 500)
	r.FormatTotal(total)
	r.OKWithList(list)
}

func (m *WorkflowController) done(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	list, total, err := m.wf.Done(a, wfQuery(r))
	ctl.Error(err, 500)
	r.FormatTotal(total)
	r.OKWithList(list)
}

func (m *WorkflowController) count(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	n, err := m.wf.TodoCount(a)
	ctl.Error(err, 500)
	r.OK(gin.H{"count": n})
}

func (m *WorkflowController) act(c *gin.Context) {
	r, a, ok := m.begin(c)
	if !ok {
		return
	}
	id, ok := parseID(r, "待办")
	var in workflow.ActInput
	if !ok || !wfBind(r, &in) || wfFail(r, m.wf.Act(a, id, in)) {
		return
	}
	r.OKWithMsg("处理成功")
}

func (m *WorkflowController) batch(c *gin.Context) {
	r, a, ok := m.begin(c)
	var body struct {
		TaskIDs []uint `json:"taskIds"`
		Comment string `json:"comment"`
	}
	if !ok || !wfBind(r, &body) {
		return
	}
	if len(body.TaskIDs) == 0 || len(body.TaskIDs) > 100 {
		r.Failed(ctl.ParamError, "请选择1-100条待办")
		return
	}
	r.OK(m.wf.BatchApprove(a, body.TaskIDs, body.Comment))
}

func (m *WorkflowController) users(c *gin.Context) {
	r := m.SetContext(c)
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	list, err := m.wf.UserOptions(c.Query("keyword"), scope.users())
	ctl.Error(err, 500)
	r.OK(list)
}

// WorkflowMonitorController 为管理员查看全部申请（受数据权限约束，按发起人所属部门过滤）、强制作废和重试
type WorkflowMonitorController struct {
	ctl.Controller
	wf *workflow.Service
	db *gorm.DB
}

func NewWorkflowMonitorController(wf *workflow.Service, coreDb *kernel.CoreDb) *WorkflowMonitorController {
	return &WorkflowMonitorController{wf: wf, db: coreDb.DB}
}

func (m *WorkflowMonitorController) Path() string {
	return "/api/v1/workflow/monitor"
}

func (m *WorkflowMonitorController) GroupName() string {
	return "流程监控"
}

func (m *WorkflowMonitorController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/instances", "获取全部申请", m.list)
	r.GET("/instances/:id", "查看申请详情", m.detail)
	r.POST("/instances/:id/cancel", "强制作废申请", m.cancel)
	r.POST("/instances/:id/retry", "重试异常节点", m.retry)
}

func (m *WorkflowMonitorController) scope(c *gin.Context) func(*gorm.DB) *gorm.DB {
	s, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	return s.filter("wf_instances.initiator_id IN (SELECT user_id FROM user_depts WHERE dept_id IN ?)", "wf_instances.initiator_id")
}

// inScope 校验实例在当前用户的数据范围内
func (m *WorkflowMonitorController) inScope(r *ctl.Controller) (uint, bool) {
	id, ok := parseID(r, "申请")
	if !ok {
		return 0, false
	}
	in, err := m.wf.InMonitorScope(id, m.scope(r.Context))
	ctl.Error(err, 500)
	if !in {
		r.Failed(ctl.NotFound, "申请不存在或不在您的数据范围内")
		return 0, false
	}
	return id, true
}

func (m *WorkflowMonitorController) list(c *gin.Context) {
	r := m.SetContext(c)
	q := wfQuery(r)
	q.Scope = m.scope(c)
	list, total, err := m.wf.Monitor(q)
	ctl.Error(err, 500)
	r.FormatTotal(total)
	r.OKWithList(list)
}

func (m *WorkflowMonitorController) detail(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	if !ok {
		return
	}
	id, ok := m.inScope(r)
	if !ok {
		return
	}
	d, err := m.wf.Detail(a, id, true)
	if wfFail(r, err) {
		return
	}
	r.OK(d)
}

func (m *WorkflowMonitorController) cancel(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	if !ok {
		return
	}
	id, ok := m.inScope(r)
	var body wfCommentBody
	if !ok || !wfBind(r, &body) || wfFail(r, m.wf.Cancel(a, id, body.Comment, true)) {
		return
	}
	r.OKWithMsg("已作废")
}

func (m *WorkflowMonitorController) retry(c *gin.Context) {
	r := m.SetContext(c)
	a, ok := wfActor(r)
	if !ok {
		return
	}
	id, ok := m.inScope(r)
	if !ok || wfFail(r, m.wf.Retry(a, id)) {
		return
	}
	r.OKWithMsg("已重新执行")
}
