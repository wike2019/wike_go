package controller

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/auth"
	"github.com/wike2019/server/model"
	"github.com/wike2019/server/monitor"
)

// seriesRanges 为趋势查询支持的快捷时间范围
var seriesRanges = map[string]time.Duration{
	"15m": 15 * time.Minute, "30m": 30 * time.Minute, "1h": time.Hour, "3h": 3 * time.Hour, "6h": 6 * time.Hour,
	"12h": 12 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour,
}

type alertEventQuery struct {
	Status   string `form:"status"`
	Severity string `form:"severity"`
	RuleID   uint   `form:"ruleId"`
}

// MonitorController 提供服务器监控的概览、趋势查询和告警管理；告警规则的写操作仅超级管理员可用（见 authorize）
type MonitorController struct {
	ctl.Controller
	db  *gorm.DB
	mon *monitor.Monitor
}

func NewMonitorController(coreDb *kernel.CoreDb, mon *monitor.Monitor, session *auth.Session, rdb *redis.Client) *MonitorController {
	m := &MonitorController{db: coreDb.DB, mon: mon}
	mon.SetNotifier(&alertMailer{db: coreDb.DB})
	mon.SetGauge("online_users", func(ctx context.Context) (float64, error) {
		sessions, err := session.OnlineSessions(ctx)
		return float64(len(sessions)), err
	})
	mon.SetGauge("db_size", func(ctx context.Context) (float64, error) {
		var pages, size int64
		db := coreDb.DB.WithContext(ctx)
		if err := db.Raw("PRAGMA page_count").Scan(&pages).Error; err != nil {
			return 0, err
		}
		if err := db.Raw("PRAGMA page_size").Scan(&size).Error; err != nil {
			return 0, err
		}
		return float64(pages * size), nil
	})
	if rdb != nil {
		mon.SetRedis(monitor.NewRedisProbe(rdb))
	}
	return m
}

func (m *MonitorController) Path() string {
	return "/api/v1/monitor"
}

func (m *MonitorController) GroupName() string {
	return "服务器监控"
}

func (m *MonitorController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/overview", "获取服务器监控概览", m.overview)
	r.GET("/metrics", "获取监控指标清单", m.metrics)
	r.GET("/series", "查询监控指标趋势", m.series)
	r.GET("/alert-rules", "查询告警规则", m.rules)
	r.POST("/alert-rules", "新增告警规则", m.createRule)
	r.PUT("/alert-rules/:id", "修改告警规则", m.updateRule)
	r.DELETE("/alert-rules/:id", "删除告警规则", m.deleteRule)
	r.POST("/alert-rules/:id/test", "发送测试告警通知", m.testRule)
	r.GET("/alert-events", "分页查询告警事件", m.events)
	r.PUT("/alert-events/:id/ack", "确认告警事件", m.ackEvent)
}

func (m *MonitorController) overview(c *gin.Context) {
	m.SetContext(c).OK(m.mon.Overview())
}

func (m *MonitorController) metrics(c *gin.Context) {
	m.SetContext(c).OK(monitor.Metrics())
}

// series 支持 range=1h 这类快捷范围，或以毫秒时间戳指定 start、end
func (m *MonitorController) series(c *gin.Context) {
	r := m.SetContext(c)
	var keys []string
	for _, k := range strings.Split(c.Query("metrics"), ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	to := time.Now()
	var from time.Time
	if span, ok := seriesRanges[c.DefaultQuery("range", "1h")]; ok && c.Query("start") == "" {
		from = to.Add(-span)
	} else {
		start, err1 := strconv.ParseInt(c.Query("start"), 10, 64)
		end, err2 := strconv.ParseInt(c.Query("end"), 10, 64)
		if err1 != nil || err2 != nil || start >= end {
			r.Failed(ctl.ParamError, "时间范围无效")
			return
		}
		from, to = time.UnixMilli(start), time.UnixMilli(min(end, to.Add(time.Minute).UnixMilli()))
	}
	results, err := m.mon.Series(c.Request.Context(), keys, from, to)
	var invalid monitor.ErrInvalidQuery
	if errors.As(err, &invalid) {
		r.Failed(ctl.ParamError, invalid.Error())
		return
	}
	if err != nil {
		r.Failed(ctl.Failed, err.Error())
		return
	}
	r.OK(gin.H{"from": from.UnixMilli(), "to": to.UnixMilli(), "results": results})
}

func (m *MonitorController) rules(c *gin.Context) {
	r := m.SetContext(c)
	rules := []model.AlertRule{}
	ctl.Error(m.db.Order("id").Find(&rules).Error, 500)
	r.OK(rules)
}

func (m *MonitorController) bindRule(r *ctl.Controller) (model.AlertRule, bool) {
	var rule model.AlertRule
	if err := json.Unmarshal(r.Data, &rule); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return rule, false
	}
	if msg := monitor.NormalizeRule(&rule); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return rule, false
	}
	return rule, true
}

func (m *MonitorController) createRule(c *gin.Context) {
	r := m.SetContext(c)
	rule, ok := m.bindRule(r)
	if !ok {
		return
	}
	rule.ID = 0
	ctl.Error(m.db.Create(&rule).Error, 500)
	r.OK(rule)
}

func (m *MonitorController) updateRule(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "告警规则")
	if !ok {
		return
	}
	rule, ok := m.bindRule(r)
	if !ok {
		return
	}
	var existing model.AlertRule
	if err := m.db.First(&existing, id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "告警规则不存在")
		return
	} else {
		ctl.Error(err, 500)
	}
	rule.ID, rule.CreatedAt = id, existing.CreatedAt
	ctl.Error(m.db.Save(&rule).Error, 500)
	r.OK(rule)
}

// deleteRule 保留已产生的告警事件，正在告警的序列会在下次评估时静默解除
func (m *MonitorController) deleteRule(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "告警规则")
	if !ok {
		return
	}
	res := m.db.Delete(&model.AlertRule{}, id)
	ctl.Error(res.Error, 500)
	if res.RowsAffected == 0 {
		r.Failed(ctl.NotFound, "告警规则不存在")
		return
	}
	r.OKWithMsg("删除成功")
}

// testRule 按规则的收件人发送一封测试通知，用于确认邮件能送达
func (m *MonitorController) testRule(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "告警规则")
	if !ok {
		return
	}
	var rule model.AlertRule
	if err := m.db.First(&rule, id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "告警规则不存在")
		return
	} else {
		ctl.Error(err, 500)
	}
	n := monitor.Notification{
		Kind: monitor.NotifyFiring,
		Host: m.mon.Host(),
		Rule: rule,
		Event: model.AlertEvent{
			RuleID: rule.ID, RuleName: rule.Name + "（测试通知）", Metric: rule.Metric, Series: rule.Series,
			Severity: rule.Severity, Operator: rule.Operator, Threshold: rule.Threshold, Value: rule.Threshold, FiredAt: time.Now(),
		},
	}
	if err := (&alertMailer{db: m.db}).Notify(c.Request.Context(), n); err != nil {
		r.Failed(ctl.ParamError, err.Error())
		return
	}
	r.OKWithMsg("测试通知已发送，请查收")
}

func (m *MonitorController) events(c *gin.Context) {
	r := m.SetContext(c)
	r.PageInit()
	var q alertEventQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}
	query := m.db.Model(&model.AlertEvent{})
	if q.Status != "" {
		query = query.Where("status = ?", q.Status)
	}
	if q.Severity != "" {
		query = query.Where("severity = ?", q.Severity)
	}
	if q.RuleID != 0 {
		query = query.Where("rule_id = ?", q.RuleID)
	}
	query = query.Session(&gorm.Session{})

	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)
	events := []model.AlertEvent{}
	ctl.Error(query.Order("fired_at DESC, id DESC").Offset(r.Offset).Limit(r.Count).Find(&events).Error, 500)
	r.OKWithList(events)
}

func (m *MonitorController) ackEvent(c *gin.Context) {
	r := m.SetContext(c)
	id, ok := parseID(r, "告警事件")
	if !ok {
		return
	}
	var user model.User
	ctl.Error(m.db.Select("id", "username", "nickname").First(&user, c.GetUint(userIDKey)).Error, 500)
	name := user.Nickname
	if name == "" {
		name = user.Username
	}
	res := m.db.Model(&model.AlertEvent{}).Where("id = ? AND ack_at IS NULL", id).
		Updates(map[string]any{"ack_by": name, "ack_at": time.Now()})
	ctl.Error(res.Error, 500)
	if res.RowsAffected == 0 {
		var count int64
		ctl.Error(m.db.Model(&model.AlertEvent{}).Where("id = ?", id).Count(&count).Error, 500)
		if count == 0 {
			r.Failed(ctl.NotFound, "告警事件不存在")
			return
		}
		r.Failed(ctl.ParamError, "告警事件已确认")
		return
	}
	r.OKWithMsg("已确认")
}

// alertMailer 用系统配置的发件邮箱发送告警邮件；规则未配置收件人时发给填写了邮箱的超级管理员
type alertMailer struct {
	db *gorm.DB
}

func (a *alertMailer) Notify(ctx context.Context, n monitor.Notification) error {
	to := monitor.ReceiverList(n.Rule)
	if len(to) == 0 {
		var admins []model.User
		if err := a.db.WithContext(ctx).Select("email").
			Where("is_admin = ? AND enabled = ? AND email <> ''", true, true).Find(&admins).Error; err != nil {
			return err
		}
		for _, u := range admins {
			if model.ValidMailAddress(u.Email) {
				to = append(to, u.Email)
			}
		}
	}
	if len(to) == 0 {
		return errors.New("规则未配置收件邮箱，且超级管理员未填写邮箱")
	}
	return sendMail(a.db, to, n.Subject(), n.HTML())
}
