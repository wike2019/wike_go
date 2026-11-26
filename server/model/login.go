package model

import "time"

// LoginLog 为账号密码登录的尝试记录，成功和失败都会记录；用户名为提交时的原值，不存在的账号 UserID 为 0
type LoginLog struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	CreatedAt time.Time `json:"createdAt" gorm:"index"`
	UserID    uint      `json:"userId" gorm:"index"`
	Username  string    `json:"username" gorm:"index"`
	IP        string    `json:"ip"`
	Success   bool      `json:"success" gorm:"index"`
	Message   string    `json:"message"`
	UserAgent string    `json:"userAgent"`
}
