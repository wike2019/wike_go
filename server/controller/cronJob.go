package controller

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	coreModel "github.com/wike2019/wike_core/model"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

const defaultLogRetentionDays = 90

const (
	maxScriptBytes    = 64 << 10
	maxScriptTimeout  = 24 * 60 * 60
	maxCronJobNameLen = 50
	maxWebhookURLLen  = 2048
	maxWebhookHeaders = 8 << 10
)

type cronJobQuery struct {
	Name    string `form:"name"`
	Type    string `form:"type"`
	Enabled *bool  `form:"enabled"`
}

// customJobBody 为新增和编辑脚本、Webhook 任务的请求体，Type 仅新增时生效且默认为 script，
// 只校验和保存与 Type 对应的字段，Timeout 单位为秒
type customJobBody struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Remark      string `json:"remark"`
	Cron        string `json:"cron"`
	Enabled     bool   `json:"enabled"`
	Interpreter string `json:"interpreter"`
	Script      string `json:"script"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Headers     string `json:"headers"`
	Body        string `json:"body"`
	Timeout     int    `json:"timeout"`
}

type cronJobLogQuery struct {
	Success   *bool  `form:"success"`
	StartTime string `form:"startTime"`
	EndTime   string `form:"endTime"`
}

// cronJobItem 的 NextRunAt 在任务停用或表达式永不触发时为空，LastRun 为最近一次执行记录
type cronJobItem struct {
	coreModel.CronJob
	NextRunAt *time.Time            `json:"nextRunAt"`
	LastRun   *coreModel.CronJobLog `json:"lastRun"`
}

// CronJobController 管理定时任务：代码中注册的函数任务只能修改表达式、说明和启用状态；
// 脚本和 Webhook 任务可在页面上新增、编辑执行内容和删除，这几项操作仅超级管理员可用（见 authorize）
type CronJobController struct {
	ctl.Controller
	db            *gorm.DB
	cron          *kernel.DefaultCron
	retentionDays int
}

func NewCronJobController(coreDb *kernel.CoreDb, g *kernel.GCore, defaultCron *kernel.DefaultCron, cfg *viper.Viper) *CronJobController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate cron job tables: " + err.Error())
	}
	m := &CronJobController{db: coreDb.DB, cron: defaultCron, retentionDays: cfg.GetInt("log_retention_days")}
	if m.retentionDays <= 0 {
		m.retentionDays = defaultLogRetentionDays
	}
	g.Cron("0 0 3 * * *", m.cleanExpiredLogs, "CleanExpiredLogs",
		"清理超过保留天数（配置项 log_retention_days，默认90天）的操作日志、登录日志和定时任务执行日志", true)
	return m
}

func (m *CronJobController) Path() string {
	return "/api/v1/cron-jobs"
}

func (m *CronJobController) GroupName() string {
	return "定时任务"
}

func (m *CronJobController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("", "分页查询定时任务", m.list)
	r.POST("", "新增脚本或Webhook任务", m.createCustom)
	r.PUT("/:id", "编辑定时任务", m.update)
	r.PUT("/:id/script", "编辑脚本或Webhook任务", m.updateCustom)
	r.DELETE("/:id", "删除脚本或Webhook任务", m.deleteCustom)
	r.PUT("/:id/enabled", "启用或停用定时任务", m.saveEnabled)
	r.POST("/:id/trigger", "手动触发定时任务", m.trigger)
	r.GET("/:id/logs", "分页查询定时任务执行日志", m.logs)
}

func (m *CronJobController) list(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q cronJobQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}

	query := m.db.Model(&coreModel.CronJob{})
	if q.Name = strings.TrimSpace(q.Name); q.Name != "" {
		query = query.Where("name LIKE ? OR remark LIKE ?", "%"+q.Name+"%", "%"+q.Name+"%")
	}
	if q.Type != "" {
		query = query.Where("type = ?", q.Type)
	}
	if q.Enabled != nil {
		query = query.Where("enabled = ?", *q.Enabled)
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)

	var jobs []coreModel.CronJob
	ctl.Error(query.Order("id").Offset(r.Offset).Limit(r.Count).Find(&jobs).Error, 500)
	ids := make([]uint, 0, len(jobs))
	for _, job := range jobs {
		ids = append(ids, job.ID)
	}
	var lastRuns []coreModel.CronJobLog
	if len(ids) > 0 {
		latest := m.db.Model(&coreModel.CronJobLog{}).Select("MAX(id)").Where("job_id IN ?", ids).Group("job_id")
		ctl.Error(m.db.Where("id IN (?)", latest).Find(&lastRuns).Error, 500)
	}
	lastRunOf := make(map[uint]*coreModel.CronJobLog, len(lastRuns))
	for i := range lastRuns {
		lastRunOf[lastRuns[i].JobID] = &lastRuns[i]
	}

	now := time.Now()
	items := make([]cronJobItem, 0, len(jobs))
	for _, job := range jobs {
		item := cronJobItem{CronJob: job, LastRun: lastRunOf[job.ID]}
		if job.Enabled {
			if next, err := kernel.CronNext(job.Cron, now); err == nil && !next.IsZero() {
				item.NextRunAt = &next
			}
		}
		items = append(items, item)
	}
	r.OKWithList(items)
}

func (m *CronJobController) update(c *gin.Context) {
	r := m.SetContext(c)
	job, ok := m.find(r)
	if !ok {
		return
	}
	var body struct {
		Cron   string `json:"cron"`
		Remark string `json:"remark"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if !normalizeCronAndRemark(r, &body.Cron, &body.Remark) {
		return
	}
	ctl.Error(m.db.Model(job).Updates(map[string]any{"cron": body.Cron, "remark": body.Remark}).Error, 500)
	ctl.Error(m.cron.Reload(), 500)
	r.OKWithMsg("编辑成功")
}

func (m *CronJobController) createCustom(c *gin.Context) {
	r := m.SetContext(c)
	job, ok := parseCustomBody(r, "")
	if !ok || !m.nameAvailable(r, job.Name, 0) {
		return
	}
	ctl.Error(m.db.Create(job).Error, 500)
	ctl.Error(m.cron.Reload(), 500)
	r.OKWithMsg("新增成功")
}

// updateCustom 修改脚本或 Webhook 任务的全部配置，类型不可修改，启用状态仍通过 saveEnabled 修改；正在执行的旧配置不受影响
func (m *CronJobController) updateCustom(c *gin.Context) {
	r := m.SetContext(c)
	job, ok := m.findCustom(r)
	if !ok {
		return
	}
	updated, ok := parseCustomBody(r, job.Type)
	if !ok || !m.nameAvailable(r, updated.Name, job.ID) {
		return
	}
	ctl.Error(m.db.Model(job).
		Select("name", "remark", "cron", "interpreter", "script", "method", "url", "headers", "body", "timeout").
		Updates(updated).Error, 500)
	ctl.Error(m.cron.Reload(), 500)
	r.OKWithMsg("编辑成功")
}

func (m *CronJobController) deleteCustom(c *gin.Context) {
	r := m.SetContext(c)
	job, ok := m.findCustom(r)
	if !ok {
		return
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("job_id = ?", job.ID).Delete(&coreModel.CronJobLog{}).Error; err != nil {
			return err
		}
		return tx.Delete(job).Error
	}), 500)
	ctl.Error(m.cron.Reload(), 500)
	r.OKWithMsg("删除成功")
}

func (m *CronJobController) nameAvailable(r *ctl.Controller, name string, selfID uint) bool {
	var count int64
	ctl.Error(m.db.Model(&coreModel.CronJob{}).Where("name = ? AND id <> ?", name, selfID).Count(&count).Error, 500)
	if count > 0 {
		r.Failed(ctl.ParamError, "任务名已存在")
		return false
	}
	return true
}

// parseCustomBody 校验请求体并返回待保存的任务，jobType 为空表示新增，此时取请求体中的类型
func parseCustomBody(r *ctl.Controller, jobType string) (*coreModel.CronJob, bool) {
	body := new(customJobBody)
	if err := json.Unmarshal(r.Data, body); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	if jobType == "" {
		jobType = body.Type
		if jobType == "" {
			jobType = coreModel.CronJobTypeScript
		}
	}
	body.Name = strings.TrimSpace(body.Name)
	switch n := utf8.RuneCountInString(body.Name); {
	case n == 0:
		r.Failed(ctl.ParamError, "请输入任务名")
		return nil, false
	case n > maxCronJobNameLen:
		r.Failed(ctl.ParamError, "任务名不能超过50个字符")
		return nil, false
	}
	if !normalizeCronAndRemark(r, &body.Cron, &body.Remark) {
		return nil, false
	}
	if body.Timeout < 1 || body.Timeout > maxScriptTimeout {
		r.Failed(ctl.ParamError, "超时时间需在1到86400秒之间")
		return nil, false
	}
	job := &coreModel.CronJob{
		Name:    body.Name,
		Type:    jobType,
		Remark:  body.Remark,
		Cron:    body.Cron,
		Enabled: body.Enabled,
		Timeout: body.Timeout,
	}
	switch jobType {
	case coreModel.CronJobTypeScript:
		job.Interpreter, job.Script = body.Interpreter, body.Script
		return job, validScript(r, job)
	case coreModel.CronJobTypeWebhook:
		job.Method = strings.ToUpper(strings.TrimSpace(body.Method))
		job.URL = strings.TrimSpace(body.URL)
		job.Headers = strings.TrimSpace(body.Headers)
		job.Body = body.Body
		return job, validWebhook(r, job)
	}
	r.Failed(ctl.ParamError, "任务类型只能是脚本或Webhook")
	return nil, false
}

func validScript(r *ctl.Controller, job *coreModel.CronJob) bool {
	switch {
	case !kernel.ValidInterpreter(job.Interpreter):
		r.Failed(ctl.ParamError, "请选择支持的解释器："+strings.Join(kernel.ScriptInterpreters, "、"))
	case strings.TrimSpace(job.Script) == "":
		r.Failed(ctl.ParamError, "请输入脚本内容")
	case len(job.Script) > maxScriptBytes:
		r.Failed(ctl.ParamError, "脚本不能超过64KB")
	default:
		return true
	}
	return false
}

func validWebhook(r *ctl.Controller, job *coreModel.CronJob) bool {
	if !kernel.ValidWebhookMethod(job.Method) {
		r.Failed(ctl.ParamError, "请选择支持的请求方法："+strings.Join(kernel.WebhookMethods, "、"))
		return false
	}
	switch {
	case job.URL == "":
		r.Failed(ctl.ParamError, "请输入请求地址")
		return false
	case len(job.URL) > maxWebhookURLLen:
		r.Failed(ctl.ParamError, "请求地址不能超过2048个字符")
		return false
	case !kernel.ValidWebhookURL(job.URL):
		r.Failed(ctl.ParamError, "请求地址需为以 http:// 或 https:// 开头的完整地址")
		return false
	case len(job.Headers) > maxWebhookHeaders:
		r.Failed(ctl.ParamError, "请求头不能超过8KB")
		return false
	case len(job.Body) > maxScriptBytes:
		r.Failed(ctl.ParamError, "请求体不能超过64KB")
		return false
	}
	if _, err := kernel.ParseWebhookHeaders(job.Headers); err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return false
	}
	return true
}

func normalizeCronAndRemark(r *ctl.Controller, spec, remark *string) bool {
	*spec = strings.Join(strings.Fields(*spec), " ")
	*remark = strings.TrimSpace(*remark)
	if *spec == "" {
		r.Failed(ctl.ParamError, "请输入cron表达式")
		return false
	}
	if _, err := kernel.CronNext(*spec, time.Now()); err != nil {
		r.Failed(ctl.ParamError, "cron表达式格式错误："+err.Error())
		return false
	}
	if utf8.RuneCountInString(*remark) > 200 {
		r.Failed(ctl.ParamError, "说明不能超过200个字符")
		return false
	}
	return true
}

func (m *CronJobController) saveEnabled(c *gin.Context) {
	r := m.SetContext(c)
	job, ok := m.find(r)
	if !ok {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(r.Data, &body); err != nil || body.Enabled == nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	ctl.Error(m.db.Model(job).Update("enabled", *body.Enabled).Error, 500)
	ctl.Error(m.cron.Reload(), 500)
	if *body.Enabled {
		r.OKWithMsg("已启用")
	} else {
		r.OKWithMsg("已停用")
	}
}

// trigger 停用的任务也可以手动执行，任务在后台运行，结果通过执行日志查看
func (m *CronJobController) trigger(c *gin.Context) {
	r := m.SetContext(c)
	job, ok := m.find(r)
	if !ok {
		return
	}
	switch err := m.cron.Trigger(job.Name); {
	case errors.Is(err, kernel.ErrCronJobRunning):
		r.Failed(ctl.ParamError, "任务正在执行中，请稍后再试")
	case errors.Is(err, kernel.ErrCronJobNotFound):
		r.Failed(ctl.NotFound, "任务不存在或未在代码中注册")
	default:
		ctl.Error(err, 500)
		r.OKWithMsg("已触发，执行结果请查看日志")
	}
}

func (m *CronJobController) logs(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	job, ok := m.find(r)
	if !ok {
		return
	}
	var q cronJobLogQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}

	query := m.db.Model(&coreModel.CronJobLog{}).Where("job_id = ?", job.ID)
	if q.Success != nil {
		query = query.Where("success = ?", *q.Success)
	}
	query, ok = whereCreatedBetween(r, query, q.StartTime, q.EndTime)
	if !ok {
		return
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)

	logs := []coreModel.CronJobLog{}
	ctl.Error(query.Order("id DESC").Offset(r.Offset).Limit(r.Count).Find(&logs).Error, 500)
	r.OKWithList(logs)
}

func (m *CronJobController) find(r *ctl.Controller) (*coreModel.CronJob, bool) {
	id, ok := parseID(r, "定时任务")
	if !ok {
		return nil, false
	}
	job := new(coreModel.CronJob)
	err := m.db.First(job, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "定时任务不存在")
		return nil, false
	}
	ctl.Error(err, 500)
	return job, true
}

func (m *CronJobController) findCustom(r *ctl.Controller) (*coreModel.CronJob, bool) {
	job, ok := m.find(r)
	if ok && job.Type == coreModel.CronJobTypeFunc {
		r.Failed(ctl.ParamError, "代码中注册的任务不能编辑执行内容或删除")
		return nil, false
	}
	return job, ok
}

// cleanExpiredLogs 出错时 panic，由调度器记为执行失败
func (m *CronJobController) cleanExpiredLogs() {
	before := time.Now().AddDate(0, 0, -m.retentionDays)
	for _, table := range []any{&model.OperationLog{}, &model.LoginLog{}, &coreModel.CronJobLog{}} {
		if err := m.db.Where("created_at < ?", before).Delete(table).Error; err != nil {
			panic(err)
		}
	}
}
