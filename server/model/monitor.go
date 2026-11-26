package model

import "time"

// 告警比较方式
const (
	AlertOpGt  = ">"
	AlertOpGte = ">="
	AlertOpLt  = "<"
	AlertOpLte = "<="
)

// 告警级别
const (
	AlertSeverityInfo     = "info"
	AlertSeverityWarning  = "warning"
	AlertSeverityCritical = "critical"
)

// 告警事件状态
const (
	AlertStatusFiring   = "firing"
	AlertStatusResolved = "resolved"
)

// SettingMonitorRulesSeeded 标记默认告警规则已创建，之后删除默认规则不会再被重建
const SettingMonitorRulesSeeded = "monitor_rules_seeded"

// SettingMonitorPostgresRulesSeeded 标记 PostgreSQL 默认告警规则已创建
const SettingMonitorPostgresRulesSeeded = "monitor_postgres_rules_seeded"

// SettingMonitorMilvusRulesSeeded 标记 Milvus 默认告警规则已创建
const SettingMonitorMilvusRulesSeeded = "monitor_milvus_rules_seeded"

// SettingMonitorESRulesSeeded 标记 Elasticsearch 默认告警规则已创建
const SettingMonitorESRulesSeeded = "monitor_es_rules_seeded"

// AlertRule 为指标阈值告警规则：指标持续 ForSeconds 秒满足条件后触发，恢复后自动解除
type AlertRule struct {
	ID            uint      `json:"id" gorm:"primaryKey"`
	Name          string    `json:"name"`
	Metric        string    `json:"metric"`
	Series        string    `json:"series"` // 为空时指标的每条序列（如每个磁盘）分别判断
	Operator      string    `json:"operator"`
	Threshold     float64   `json:"threshold"`
	ForSeconds    int       `json:"forSeconds"`
	Severity      string    `json:"severity"`
	RepeatMinutes int       `json:"repeatMinutes"` // 持续告警时重复通知的间隔，0 表示不重复
	Receivers     string    `json:"receivers"`     // 逗号分隔的邮箱，为空时通知全部填写了邮箱的超级管理员
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// AlertEvent 为一次告警从触发到恢复的记录
type AlertEvent struct {
	ID          uint       `json:"id" gorm:"primaryKey"`
	RuleID      uint       `json:"ruleId" gorm:"index"`
	RuleName    string     `json:"ruleName"`
	Metric      string     `json:"metric"`
	Series      string     `json:"series"`
	Severity    string     `json:"severity"`
	Operator    string     `json:"operator"`
	Threshold   float64    `json:"threshold"`
	Value       float64    `json:"value"` // 最近一次评估时的值
	Status      string     `json:"status" gorm:"index"`
	FiredAt     time.Time  `json:"firedAt" gorm:"index"`
	ResolvedAt  *time.Time `json:"resolvedAt"`
	NotifiedAt  *time.Time `json:"notifiedAt"`
	NotifyError string     `json:"notifyError"`
	AckBy       string     `json:"ackBy"`
	AckAt       *time.Time `json:"ackAt"`
}
