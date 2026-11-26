package monitor

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

const (
	notifyQueueSize   = 100
	notifyTimeout     = 30 * time.Second
	eventRetention    = 90 * 24 * time.Hour
	purgeEvery        = time.Hour
	maxReceivers      = 20
	maxForSeconds     = 86400
	maxRepeatMinutes  = 7 * 24 * 60
	maxRuleNameLength = 64
)

// 通知类型
const (
	NotifyFiring   = "firing"
	NotifyRepeat   = "repeat"
	NotifyResolved = "resolved"
)

// Notification 为一次告警通知，Event 为通知时的事件快照
type Notification struct {
	Kind  string
	Host  string
	Rule  model.AlertRule
	Event model.AlertEvent
}

// Notifier 发送告警通知，如邮件、钉钉、企业微信或飞书 Webhook
type Notifier interface {
	Notify(ctx context.Context, n Notification) error
}

type alertKey struct {
	ruleID uint
	series string
}

// alertState 为一条序列的告警状态：pending 时只在内存中计时，达到持续时长后才生成事件
type alertState struct {
	pendingSince time.Time
	firing       bool
	eventID      uint
	lastNotified time.Time
}

// AlertEngine 按 OK -> Pending -> Firing -> Resolved 的状态机评估告警规则
type AlertEngine struct {
	db     *gorm.DB
	logger *zap.Logger
	now    func() time.Time
	host   string

	mu        sync.Mutex
	states    map[alertKey]*alertState
	lastPurge time.Time
	stopped   bool

	notifierMu sync.RWMutex
	notifier   Notifier
	queue      chan Notification
	wg         sync.WaitGroup
}

func newAlertEngine(db *gorm.DB, logger *zap.Logger, now func() time.Time) *AlertEngine {
	return &AlertEngine{
		db:     db,
		logger: logger,
		now:    now,
		states: make(map[alertKey]*alertState),
		queue:  make(chan Notification, notifyQueueSize),
	}
}

func (e *AlertEngine) SetNotifier(n Notifier) {
	e.notifierMu.Lock()
	defer e.notifierMu.Unlock()
	e.notifier = n
}

func (e *AlertEngine) start() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		for n := range e.queue {
			e.deliver(n)
		}
	}()
}

func (e *AlertEngine) stopWorker() {
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return
	}
	e.stopped = true
	close(e.queue)
	e.mu.Unlock()
	e.wg.Wait()
}

func (e *AlertEngine) deliver(n Notification) {
	e.notifierMu.RLock()
	notifier := e.notifier
	e.notifierMu.RUnlock()
	if notifier == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	err := notifier.Notify(ctx, n)
	updates := map[string]any{"notify_error": ""}
	if err != nil {
		e.logger.Warn("发送告警通知失败", zap.String("rule", n.Rule.Name), zap.Error(err))
		updates["notify_error"] = truncate(err.Error(), 500)
	} else {
		updates["notified_at"] = e.now()
	}
	if e.db != nil {
		if err := e.db.Model(&model.AlertEvent{}).Where("id = ?", n.Event.ID).Updates(updates).Error; err != nil {
			e.logger.Warn("记录告警通知结果失败", zap.Error(err))
		}
	}
}

// Restore 从数据库恢复重启前仍在告警的事件，避免重复触发且恢复时仍能发出通知
func (e *AlertEngine) Restore() error {
	if e.db == nil {
		return nil
	}
	var events []model.AlertEvent
	if err := e.db.Where("status = ?", model.AlertStatusFiring).Find(&events).Error; err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ev := range events {
		last := ev.FiredAt
		if ev.NotifiedAt != nil {
			last = *ev.NotifiedAt
		}
		e.states[alertKey{ev.RuleID, ev.Series}] = &alertState{pendingSince: ev.FiredAt, firing: true, eventID: ev.ID, lastNotified: last}
	}
	return nil
}

// FiringCount 返回正在告警的序列数
func (e *AlertEngine) FiringCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, st := range e.states {
		if st.firing {
			n++
		}
	}
	return n
}

// Evaluate 用一次快照评估全部启用的规则；快照中缺少某条序列时保持其原有状态
func (e *AlertEngine) Evaluate(snap Snapshot) {
	if e.db == nil {
		return
	}
	var rules []model.AlertRule
	if err := e.db.Where("enabled = ?", true).Find(&rules).Error; err != nil {
		e.logger.Warn("读取告警规则失败", zap.Error(err))
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped {
		return
	}
	now := snap.Time
	enabled := make(map[uint]model.AlertRule, len(rules))
	for _, rule := range rules {
		enabled[rule.ID] = rule
		metric := LookupMetric(rule.Metric)
		if metric == nil {
			continue
		}
		for _, sv := range metric.Values(snap) {
			if sv.Value == nil || (rule.Series != "" && sv.Series != rule.Series) {
				continue
			}
			e.step(rule, alertKey{rule.ID, sv.Series}, *sv.Value, breached(*sv.Value, rule.Operator, rule.Threshold), now)
		}
	}
	for key, st := range e.states {
		rule, ok := enabled[key.ruleID]
		if ok && (rule.Series == "" || rule.Series == key.series) {
			continue
		}
		// 规则已删除、停用或改为只看其他序列：静默解除，不再发送恢复通知
		if st.firing {
			e.resolve(rule, st, nil, now, false)
		}
		delete(e.states, key)
	}
	if now.Sub(e.lastPurge) >= purgeEvery {
		e.lastPurge = now
		if err := e.db.Where("status = ? AND fired_at < ?", model.AlertStatusResolved, now.Add(-eventRetention)).
			Delete(&model.AlertEvent{}).Error; err != nil {
			e.logger.Warn("清理过期告警事件失败", zap.Error(err))
		}
	}
}

func (e *AlertEngine) step(rule model.AlertRule, key alertKey, value float64, breach bool, now time.Time) {
	st := e.states[key]
	if !breach {
		if st != nil && st.firing {
			e.resolve(rule, st, &value, now, true)
		}
		delete(e.states, key)
		return
	}
	if st == nil {
		st = &alertState{pendingSince: now}
		e.states[key] = st
	}
	if !st.firing {
		if now.Sub(st.pendingSince) >= time.Duration(rule.ForSeconds)*time.Second {
			e.fire(rule, key, st, value, now)
		}
		return
	}
	var ev model.AlertEvent
	if err := e.db.First(&ev, st.eventID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 事件记录被删除时重新触发
			e.fire(rule, key, st, value, now)
			return
		}
		e.logger.Warn("读取告警事件失败", zap.Error(err))
		return
	}
	ev.Value = value
	if err := e.db.Model(&ev).Update("value", value).Error; err != nil {
		e.logger.Warn("更新告警事件失败", zap.Error(err))
	}
	if rule.RepeatMinutes > 0 && now.Sub(st.lastNotified) >= time.Duration(rule.RepeatMinutes)*time.Minute {
		st.lastNotified = now
		e.enqueue(NotifyRepeat, rule, ev)
	}
}

func (e *AlertEngine) fire(rule model.AlertRule, key alertKey, st *alertState, value float64, now time.Time) {
	ev := model.AlertEvent{
		RuleID: rule.ID, RuleName: rule.Name, Metric: rule.Metric, Series: key.series, Severity: rule.Severity,
		Operator: rule.Operator, Threshold: rule.Threshold, Value: value, Status: model.AlertStatusFiring, FiredAt: now,
	}
	if err := e.db.Create(&ev).Error; err != nil {
		e.logger.Warn("记录告警事件失败", zap.Error(err))
		return
	}
	st.firing, st.eventID, st.lastNotified = true, ev.ID, now
	e.enqueue(NotifyFiring, rule, ev)
}

func (e *AlertEngine) resolve(rule model.AlertRule, st *alertState, value *float64, now time.Time, notify bool) {
	var ev model.AlertEvent
	if err := e.db.First(&ev, st.eventID).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			e.logger.Warn("读取告警事件失败", zap.Error(err))
		}
		return
	}
	updates := map[string]any{"status": model.AlertStatusResolved, "resolved_at": now}
	if value != nil {
		updates["value"] = *value
		ev.Value = *value
	}
	if err := e.db.Model(&ev).Updates(updates).Error; err != nil {
		e.logger.Warn("解除告警事件失败", zap.Error(err))
		return
	}
	ev.Status, ev.ResolvedAt = model.AlertStatusResolved, &now
	if notify {
		e.enqueue(NotifyResolved, rule, ev)
	}
}

// enqueue 调用方需持有 e.mu；队列满时丢弃通知，事件记录不受影响
func (e *AlertEngine) enqueue(kind string, rule model.AlertRule, ev model.AlertEvent) {
	if e.stopped {
		return
	}
	select {
	case e.queue <- Notification{Kind: kind, Host: e.host, Rule: rule, Event: ev}:
	default:
		e.logger.Warn("告警通知队列已满，丢弃通知", zap.String("rule", rule.Name))
	}
}

func breached(v float64, op string, threshold float64) bool {
	switch op {
	case model.AlertOpGt:
		return v > threshold
	case model.AlertOpGte:
		return v >= threshold
	case model.AlertOpLt:
		return v < threshold
	case model.AlertOpLte:
		return v <= threshold
	}
	return false
}

var receiverSeparator = regexp.MustCompile(`[,;，；\s]+`)

// NormalizeRule 规范化并校验告警规则，返回不合法的原因
func NormalizeRule(r *model.AlertRule) string {
	r.Name = strings.TrimSpace(r.Name)
	r.Metric = strings.TrimSpace(r.Metric)
	r.Series = strings.TrimSpace(r.Series)
	r.Severity = strings.TrimSpace(r.Severity)
	metric := LookupMetric(r.Metric)
	switch {
	case r.Name == "" || utf8.RuneCountInString(r.Name) > maxRuleNameLength:
		return fmt.Sprintf("规则名称需为1-%d个字符", maxRuleNameLength)
	case metric == nil:
		return "未知指标"
	case r.Series != "" && metric.SeriesTag == "":
		return "该指标只有一条序列，不能指定序列"
	case len(r.Series) > tagLength:
		return "序列名称过长"
	case r.Operator != model.AlertOpGt && r.Operator != model.AlertOpGte && r.Operator != model.AlertOpLt && r.Operator != model.AlertOpLte:
		return "比较方式无效"
	case math.IsNaN(r.Threshold) || math.IsInf(r.Threshold, 0):
		return "阈值无效"
	case r.ForSeconds < 0 || r.ForSeconds > maxForSeconds:
		return fmt.Sprintf("持续时长需为0-%d秒", maxForSeconds)
	case r.RepeatMinutes < 0 || r.RepeatMinutes > maxRepeatMinutes:
		return fmt.Sprintf("重复通知间隔需为0-%d分钟", maxRepeatMinutes)
	case r.Severity != model.AlertSeverityInfo && r.Severity != model.AlertSeverityWarning && r.Severity != model.AlertSeverityCritical:
		return "告警级别无效"
	}
	var receivers []string
	seen := make(map[string]bool)
	for _, addr := range receiverSeparator.Split(r.Receivers, -1) {
		if addr == "" || seen[addr] {
			continue
		}
		if !model.ValidMailAddress(addr) {
			return "收件邮箱格式错误：" + addr
		}
		seen[addr] = true
		receivers = append(receivers, addr)
	}
	if len(receivers) > maxReceivers {
		return fmt.Sprintf("收件邮箱不能超过%d个", maxReceivers)
	}
	r.Receivers = strings.Join(receivers, ",")
	return ""
}

// ReceiverList 返回规则中配置的收件邮箱
func ReceiverList(r model.AlertRule) []string {
	if r.Receivers == "" {
		return nil
	}
	return strings.Split(r.Receivers, ",")
}

// DefaultRules 为首次启动时创建的全部告警规则
func DefaultRules() []model.AlertRule {
	return slices.Concat(baseRules(), postgresRules(), milvusRules(), esRules())
}

func baseRules() []model.AlertRule {
	return []model.AlertRule{
		{Name: "CPU 使用率过高", Metric: "cpu.usage", Operator: model.AlertOpGt, Threshold: 90, ForSeconds: 300, Severity: model.AlertSeverityCritical, RepeatMinutes: 60, Enabled: true},
		{Name: "内存使用率过高", Metric: "mem.used_pct", Operator: model.AlertOpGt, Threshold: 90, ForSeconds: 300, Severity: model.AlertSeverityCritical, RepeatMinutes: 60, Enabled: true},
		{Name: "磁盘使用率过高", Metric: "disk.used_pct", Operator: model.AlertOpGt, Threshold: 85, ForSeconds: 60, Severity: model.AlertSeverityWarning, RepeatMinutes: 240, Enabled: true},
		{Name: "HTTP 5xx 比例过高", Metric: "http.rate_5xx", Operator: model.AlertOpGt, Threshold: 5, ForSeconds: 120, Severity: model.AlertSeverityWarning, RepeatMinutes: 60, Enabled: true},
		{Name: "监控数据写入失败", Metric: "monitor.store_failures", Operator: model.AlertOpGt, Threshold: 0, ForSeconds: 120, Severity: model.AlertSeverityWarning, RepeatMinutes: 120, Enabled: true},
		{Name: "Redis 不可用", Metric: "redis.up", Operator: model.AlertOpLt, Threshold: 100, ForSeconds: 60, Severity: model.AlertSeverityCritical, RepeatMinutes: 30, Enabled: true},
		{Name: "MySQL 不可用", Metric: "mysql.up", Operator: model.AlertOpLt, Threshold: 100, ForSeconds: 60, Severity: model.AlertSeverityCritical, RepeatMinutes: 30, Enabled: true},
		{Name: "MySQL 连接使用率过高", Metric: "mysql.conn_used_pct", Operator: model.AlertOpGt, Threshold: 80, ForSeconds: 300, Severity: model.AlertSeverityWarning, RepeatMinutes: 60, Enabled: true},
	}
}

func postgresRules() []model.AlertRule {
	return []model.AlertRule{
		{Name: "PostgreSQL 不可用", Metric: "postgres.up", Operator: model.AlertOpLt, Threshold: 100, ForSeconds: 60, Severity: model.AlertSeverityCritical, RepeatMinutes: 30, Enabled: true},
		{Name: "PostgreSQL 连接使用率过高", Metric: "postgres.conn_used_pct", Operator: model.AlertOpGt, Threshold: 80, ForSeconds: 300, Severity: model.AlertSeverityWarning, RepeatMinutes: 60, Enabled: true},
		{Name: "PostgreSQL 存在长事务", Metric: "postgres.longest_xact", Operator: model.AlertOpGt, Threshold: 600, ForSeconds: 60, Severity: model.AlertSeverityWarning, RepeatMinutes: 60, Enabled: true},
	}
}

func milvusRules() []model.AlertRule {
	return []model.AlertRule{
		{Name: "Milvus 不可用", Metric: "milvus.up", Operator: model.AlertOpLt, Threshold: 100, ForSeconds: 60, Severity: model.AlertSeverityCritical, RepeatMinutes: 30, Enabled: true},
		{Name: "Milvus 搜索延迟过高", Metric: "milvus.search_latency_ms", Operator: model.AlertOpGt, Threshold: 1000, ForSeconds: 300, Severity: model.AlertSeverityWarning, RepeatMinutes: 60, Enabled: true},
	}
}

// esRules 的磁盘阈值取 Elasticsearch 的低水位 85%，超过后不再向该节点分配副本分片
func esRules() []model.AlertRule {
	return []model.AlertRule{
		{Name: "ES 不可用", Metric: "es.up", Operator: model.AlertOpLt, Threshold: 100, ForSeconds: 60, Severity: model.AlertSeverityCritical, RepeatMinutes: 30, Enabled: true},
		{Name: "ES 集群状态为红色", Metric: "es.status", Operator: model.AlertOpGte, Threshold: 2, ForSeconds: 60, Severity: model.AlertSeverityCritical, RepeatMinutes: 30, Enabled: true},
		{Name: "ES 堆内存使用率过高", Metric: "es.heap_used_pct", Operator: model.AlertOpGt, Threshold: 90, ForSeconds: 300, Severity: model.AlertSeverityWarning, RepeatMinutes: 60, Enabled: true},
		{Name: "ES 磁盘使用率过高", Metric: "es.disk_used_pct", Operator: model.AlertOpGt, Threshold: 85, ForSeconds: 300, Severity: model.AlertSeverityWarning, RepeatMinutes: 240, Enabled: true},
	}
}

// ruleSeeds 按 key 分批写入默认规则，后加入的一批在已有部署上也会写入一次
var ruleSeeds = []struct {
	key   string
	rules func() []model.AlertRule
}{
	{model.SettingMonitorRulesSeeded, baseRules},
	{model.SettingMonitorPostgresRulesSeeded, postgresRules},
	{model.SettingMonitorMilvusRulesSeeded, milvusRules},
	{model.SettingMonitorESRulesSeeded, esRules},
}

// Migrate 创建告警表，并在首次迁移时写入默认规则
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(&model.AlertRule{}, &model.AlertEvent{}, &model.Setting{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, seed := range ruleSeeds {
			var count int64
			if err := tx.Model(&model.Setting{}).Where(&model.Setting{Key: seed.key}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				continue
			}
			rules := seed.rules()
			if err := tx.Create(&rules).Error; err != nil {
				return err
			}
			if err := tx.Create(&model.Setting{Key: seed.key, Value: "true"}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// Subject 返回通知标题
func (n Notification) Subject() string {
	prefix := map[string]string{NotifyFiring: "[告警]", NotifyRepeat: "[持续告警]", NotifyResolved: "[已恢复]"}[n.Kind]
	return fmt.Sprintf("%s %s - %s", prefix, n.Event.RuleName, n.Host)
}

// HTML 返回通知正文
func (n Notification) HTML() string {
	metricName, unit := n.Event.Metric, ""
	if m := LookupMetric(n.Event.Metric); m != nil {
		metricName, unit = m.Name, m.Unit
	}
	if n.Event.Series != "" {
		metricName += "（" + n.Event.Series + "）"
	}
	const layout = "2006-01-02 15:04:05"
	rows := [][2]string{
		{"规则", n.Event.RuleName},
		{"主机", n.Host},
		{"指标", metricName},
		{"当前值", FormatValue(n.Event.Value, unit)},
		{"告警条件", n.Event.Operator + " " + FormatValue(n.Event.Threshold, unit)},
		{"级别", map[string]string{model.AlertSeverityInfo: "提示", model.AlertSeverityWarning: "警告", model.AlertSeverityCritical: "严重"}[n.Event.Severity]},
		{"触发时间", n.Event.FiredAt.Format(layout)},
	}
	if n.Event.ResolvedAt != nil {
		rows = append(rows, [2]string{"恢复时间", n.Event.ResolvedAt.Format(layout)},
			[2]string{"持续时长", n.Event.ResolvedAt.Sub(n.Event.FiredAt).Round(time.Second).String()})
	}
	var sb strings.Builder
	sb.WriteString(`<table style="border-collapse:collapse;font-size:14px">`)
	for _, r := range rows {
		fmt.Fprintf(&sb, `<tr><td style="padding:4px 12px 4px 0;color:#909399">%s</td><td style="padding:4px 0">%s</td></tr>`,
			template.HTMLEscapeString(r[0]), template.HTMLEscapeString(r[1]))
	}
	sb.WriteString("</table>")
	return sb.String()
}
