package model

import (
	"time"

	"gorm.io/gorm"
)

// 邮件正文格式
const (
	MailFormatMarkdown = "markdown"
	MailFormatHTML     = "html"
)

// 邮件发送状态：部分失败指至少一个收件人成功、至少一个失败
const (
	MailStatusSending = "sending"
	MailStatusSuccess = "success"
	MailStatusPartial = "partial"
	MailStatusFailed  = "failed"
)

// 收件人类型
const (
	MailKindTo  = "to"
	MailKindCc  = "cc"
	MailKindBcc = "bcc"
)

// 单个收件人的投递状态；成功表示 SMTP 服务器已接收，不代表已进入对方收件箱
const (
	MailRcptPending = "pending"
	MailRcptSuccess = "success"
	MailRcptFailed  = "failed"
)

// MailAddress 为一个收件地址，UserID 不为 0 表示选自系统用户
type MailAddress struct {
	Email  string `json:"email"`
	Name   string `json:"name"`
	UserID uint   `json:"userId"`
}

// MailMessage 为一次发送记录；发件邮箱、发送人为发送时的快照，HTML 为实际发出的完整文档（已清理）
type MailMessage struct {
	ID              uint       `json:"id" gorm:"primaryKey"`
	CreatedAt       time.Time  `json:"createdAt" gorm:"index"`
	FinishedAt      *time.Time `json:"finishedAt"`
	UserID          uint       `json:"userId" gorm:"index"`
	Username        string     `json:"username"`
	Nickname        string     `json:"nickname"`
	FromAddr        string     `json:"from"`
	FromName        string     `json:"fromName"`
	Subject         string     `json:"subject"`
	Format          string     `json:"format"`
	Content         string     `json:"content,omitempty"`
	HTML            string     `json:"html,omitempty"`
	Text            string     `json:"text,omitempty"`
	IsTest          bool       `json:"isTest"`
	Status          string     `json:"status" gorm:"index"`
	Total           int        `json:"total"`
	SuccessCount    int        `json:"successCount"`
	FailCount       int        `json:"failCount"`
	Error           string     `json:"error"`
	AttachmentCount int        `json:"attachmentCount"`
	AttachmentSize  int64      `json:"attachmentSize"`
}

type MailRecipient struct {
	ID        uint   `json:"id" gorm:"primaryKey"`
	MessageID uint   `json:"-" gorm:"index"`
	Kind      string `json:"kind"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	UserID    uint   `json:"userId"`
	Status    string `json:"status"`
	Error     string `json:"error"`
}

type MailAttachment struct {
	ID          uint   `json:"id" gorm:"primaryKey"`
	MessageID   uint   `json:"-" gorm:"index"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Data        []byte `json:"-"`
}

// MailDraft 为用户自己的草稿，不保存附件
type MailDraft struct {
	ID        uint          `json:"id" gorm:"primaryKey"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt" gorm:"index"`
	UserID    uint          `json:"-" gorm:"index"`
	Subject   string        `json:"subject"`
	Format    string        `json:"format"`
	Content   string        `json:"content,omitempty"`
	To        []MailAddress `json:"to" gorm:"serializer:json"`
	Cc        []MailAddress `json:"cc" gorm:"serializer:json"`
	Bcc       []MailAddress `json:"bcc" gorm:"serializer:json"`
}

func MigrateMail(db *gorm.DB) error {
	return db.AutoMigrate(&MailMessage{}, &MailRecipient{}, &MailAttachment{}, &MailDraft{})
}
