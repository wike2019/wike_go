package model

import "time"

const (
	CronJobTypeFunc    = "func"
	CronJobTypeScript  = "script"
	CronJobTypeWebhook = "webhook"
)

// CronJob 分三类，Name 在各类之间也唯一：
//   - func：通过 GCore.Cron 在代码中注册，Cron、Remark、Enabled 首次入库取注册时的值，之后以数据库为准
//   - script：在页面上创建，用 Interpreter 执行 Script
//   - webhook：在页面上创建，用 Method 请求 URL，Headers 为每行一个的「Name: Value」，Body 为请求体
//
// Timeout 为 script、webhook 的超时时间，单位为秒
type CronJob struct {
	ID          uint   `json:"id" gorm:"primaryKey"`
	Name        string `json:"name" gorm:"uniqueIndex"`
	Type        string `json:"type" gorm:"not null;default:func"`
	Remark      string `json:"remark"`
	Func        string `json:"func"`
	Interpreter string `json:"interpreter"`
	Script      string `json:"script"`
	Method      string `json:"method"`
	URL         string `json:"url"`
	Headers     string `json:"headers"`
	Body        string `json:"body"`
	Timeout     int    `json:"timeout"`
	Cron        string `json:"cron"`
	Enabled     bool   `json:"enabled"`
	Fn          func() `json:"-" gorm:"-"`
}

// CronJobLog 为定时任务的一次执行记录，CreatedAt 为开始时间，Duration 单位为毫秒；
// Output 为脚本的标准输出和标准错误，或 Webhook 的响应状态行和响应体
type CronJobLog struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	CreatedAt time.Time `json:"createdAt" gorm:"index"`
	JobID     uint      `json:"jobId" gorm:"index"`
	JobName   string    `json:"jobName"`
	Manual    bool      `json:"manual"`
	Success   bool      `json:"success" gorm:"index"`
	Error     string    `json:"error"`
	Output    string    `json:"output"`
	Duration  int64     `json:"duration"`
}
