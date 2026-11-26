package model

import "time"

// OperationLog 为登录用户发起的增删改请求记录，操作人和 API 信息均为操作发生时的快照
type OperationLog struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	CreatedAt time.Time `json:"createdAt" gorm:"index"`
	UserID    uint      `json:"userId" gorm:"index"`
	Username  string    `json:"username"`
	Nickname  string    `json:"nickname"`
	IP        string    `json:"ip"`
	Method    string    `json:"method" gorm:"size:16"`
	Path      string    `json:"path"`
	ApiGroup  string    `json:"apiGroup"`
	ApiDesc   string    `json:"apiDesc"`
	Status    int       `json:"status" gorm:"index"` // 业务失败时为业务错误码，否则为 HTTP 状态码
	ErrorMsg  string    `json:"errorMsg"`
	Latency   int64     `json:"latency"` // 毫秒
	TraceID   string    `json:"traceId"`
	UserAgent string    `json:"userAgent"`
	Request   string    `json:"request,omitempty"`  // 已脱敏，超长时截断
	Response  string    `json:"response,omitempty"` // 超长时截断
}
