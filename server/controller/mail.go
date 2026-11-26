package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/mailer"
	"github.com/wike2019/server/model"
)

const (
	mailPath        = "/api/v1/mail"
	mailPreviewPath = mailPath + "/preview"
	// mailUploadDeadline 为带附件发送时放宽的读超时
	mailUploadDeadline = 5 * time.Minute
	maxMailNameRunes   = 64
	maxMailDrafts      = 50
	testMailPrefix     = "[测试] "
)

// mailLimits 可通过配置 mail_send.* 调整，未配置时使用默认值
type mailLimits struct {
	MaxRecipients      int   `json:"maxRecipients"`
	MaxSubjectRunes    int   `json:"maxSubjectRunes"`
	MaxContentBytes    int   `json:"maxContentBytes"`
	MaxAttachments     int   `json:"maxAttachments"`
	MaxAttachmentBytes int64 `json:"maxAttachmentBytes"`
	SendsPerMinute     int   `json:"sendsPerMinute"`
	RecipientsPerHour  int   `json:"recipientsPerHour"`
}

func defaultMailLimits() mailLimits {
	return mailLimits{
		MaxRecipients: 100, MaxSubjectRunes: 200, MaxContentBytes: 512 << 10,
		MaxAttachments: 10, MaxAttachmentBytes: 10 << 20, SendsPerMinute: 5, RecipientsPerHour: 500,
	}
}

// MailController 使用系统配置中的发件邮箱发送邮件，并保存发送记录和草稿；普通用户只能查看自己的记录，超级管理员可查看全部
type MailController struct {
	ctl.Controller
	db     *gorm.DB
	logger *zap.Logger
	limits mailLimits
	// sendMu 让频率检查和写入发送记录成为原子操作
	sendMu sync.Mutex
	// deliver 可在测试中替换为同步执行
	deliver func(fn func())
}

func NewMailController(coreDb *kernel.CoreDb, cfg *viper.Viper, logger *zap.Logger) *MailController {
	if err := model.Migrate(coreDb.DB); err != nil {
		panic("failed to migrate mail tables: " + err.Error())
	}
	if err := model.MigrateMail(coreDb.DB); err != nil {
		panic("failed to migrate mail tables: " + err.Error())
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	m := &MailController{db: coreDb.DB, logger: logger, limits: defaultMailLimits(), deliver: func(fn func()) { go fn() }}
	if cfg != nil {
		setPositive := func(key string, target *int) {
			if v := cfg.GetInt("mail_send." + key); v > 0 {
				*target = v
			}
		}
		setPositive("max_recipients", &m.limits.MaxRecipients)
		setPositive("max_subject_runes", &m.limits.MaxSubjectRunes)
		setPositive("max_content_bytes", &m.limits.MaxContentBytes)
		setPositive("max_attachments", &m.limits.MaxAttachments)
		setPositive("sends_per_minute", &m.limits.SendsPerMinute)
		setPositive("recipients_per_hour", &m.limits.RecipientsPerHour)
		if v := cfg.GetInt64("mail_send.max_attachment_bytes"); v > 0 {
			m.limits.MaxAttachmentBytes = v
		}
	}
	// 发送在后台进行，服务重启时仍在发送的记录已无法完成
	now := time.Now()
	ctl.Error(m.db.Model(&model.MailMessage{}).Where("status = ?", model.MailStatusSending).
		Updates(map[string]any{"status": model.MailStatusFailed, "error": "服务重启，发送中断", "finished_at": now}).Error, 500)
	ctl.Error(m.db.Model(&model.MailRecipient{}).Where("status = ?", model.MailRcptPending).
		Updates(map[string]any{"status": model.MailRcptFailed, "error": "服务重启，发送中断"}).Error, 500)
	return m
}

func (m *MailController) Path() string {
	return mailPath
}

func (m *MailController) GroupName() string {
	return "邮件发送"
}

func (m *MailController) Build(r *kernel.Router, g *kernel.GCore) {
	g.BodyLimit(http.MethodPost, mailPath+"/send", m.limits.MaxAttachmentBytes+2*int64(m.limits.MaxContentBytes)+1<<20)

	r.GET("/meta", "获取发件邮箱和发送限制", m.meta)
	r.GET("/recipients/users", "搜索可选收件用户", m.recipientUsers)
	r.GET("/recipients/groups", "获取可选收件部门和角色", m.recipientGroups)
	r.GET("/recipients/expand", "按部门或角色展开收件人", m.expandRecipients)
	r.POST("/preview", "预览邮件正文", m.preview)
	r.POST("/send", "发送邮件", m.send)
	r.GET("/messages", "分页查询发送记录", m.listMessages)
	r.GET("/messages/:id", "获取发送记录详情", m.messageDetail)
	r.GET("/messages/:id/attachments/:attachmentId", "下载发送记录的附件", m.downloadAttachment)
	r.POST("/messages/:id/resend", "重新发送邮件", m.resend)
	r.GET("/drafts", "获取草稿列表", m.listDrafts)
	r.GET("/drafts/:id", "获取草稿详情", m.draftDetail)
	r.POST("/drafts", "新建草稿", m.createDraft)
	r.PUT("/drafts/:id", "保存草稿", m.updateDraft)
	r.DELETE("/drafts/:id", "删除草稿", m.deleteDraft)
}

// mailActor 返回当前用户ID及是否为超级管理员；数据权限约定未设置 operatorKey 的是超级管理员
func mailActor(r *ctl.Controller) (uint, bool, bool) {
	uid := r.GetUint(userIDKey)
	if uid == 0 {
		r.Failed(ctl.UnAuthorized, "请先登录")
		return 0, false, false
	}
	return uid, r.GetUint(operatorKey) == 0, true
}

type mailMetaView struct {
	Configured bool       `json:"configured"`
	From       string     `json:"from"`
	FromName   string     `json:"fromName"`
	SelfEmail  string     `json:"selfEmail"`
	Limits     mailLimits `json:"limits"`
}

// meta 只返回发件地址和名称，不返回服务器、账号和密码
func (m *MailController) meta(c *gin.Context) {
	r := m.SetContext(c)
	uid, _, ok := mailActor(r)
	if !ok {
		return
	}
	cfg, err := loadMailConfig(m.db)
	ctl.Error(err, 500)
	var user model.User
	ctl.Error(m.db.Select("email").First(&user, uid).Error, 500)
	view := mailMetaView{Configured: cfg.Configured(), Limits: m.limits}
	if model.ValidMailAddress(user.Email) {
		view.SelfEmail = user.Email
	}
	if view.Configured {
		view.From, view.FromName = cfg.From, cfg.FromName
	}
	r.OK(view)
}

type mailUserView struct {
	ID       uint   `json:"id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	Email    string `json:"email"`
	HasEmail bool   `json:"hasEmail"`
}

func toMailUserViews(users []model.User) []mailUserView {
	views := make([]mailUserView, 0, len(users))
	for _, u := range users {
		views = append(views, mailUserView{ID: u.ID, Username: u.Username, Nickname: u.Nickname, Email: u.Email, HasEmail: model.ValidMailAddress(u.Email)})
	}
	return views
}

// recipientUsers 在当前用户的数据范围内搜索启用的用户，没有邮箱的用户同样返回，由页面置灰
func (m *MailController) recipientUsers(c *gin.Context) {
	r := m.SetContext(c)
	if _, _, ok := mailActor(r); !ok {
		return
	}
	r.PageInit()
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	query := m.db.Model(&model.User{}).Scopes(scope.users()).Where("enabled = ?", true)
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		query = query.Where("username LIKE ? OR nickname LIKE ? OR email LIKE ?", like, like, like)
	}
	query = query.Session(&gorm.Session{})
	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)
	var users []model.User
	ctl.Error(query.Select("id", "username", "nickname", "email").
		Order("CASE WHEN email = '' THEN 1 ELSE 0 END").Order("id").Offset(r.Offset).Limit(r.Count).Find(&users).Error, 500)
	r.OKWithList(toMailUserViews(users))
}

type mailGroupView struct {
	ID       uint             `json:"id"`
	Name     string           `json:"name"`
	Count    int              `json:"count"`
	Children []*mailGroupView `json:"children,omitempty"`
}

// recipientGroups 返回部门树和角色列表，Count 为数据范围内有邮箱的启用成员数（部门不含子部门）
func (m *MailController) recipientGroups(c *gin.Context) {
	r := m.SetContext(c)
	if _, _, ok := mailActor(r); !ok {
		return
	}
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	visible := m.db.Model(&model.User{}).Select("id").Scopes(scope.users()).Where("enabled = ? AND email <> ''", true)

	countBy := func(table any, column string) map[uint]int {
		var rows []struct {
			GroupID uint
			N       int
		}
		ctl.Error(m.db.Model(table).Select(column+" AS group_id, COUNT(*) AS n").
			Where("user_id IN (?)", visible).Group(column).Scan(&rows).Error, 500)
		out := make(map[uint]int, len(rows))
		for _, row := range rows {
			out[row.GroupID] = row.N
		}
		return out
	}
	deptCounts := countBy(&model.UserDept{}, "dept_id")
	roleCounts := countBy(&model.UserRole{}, "role_id")

	var depts []*model.Dept
	ctl.Error(m.db.Order("sort, id").Find(&depts).Error, 500)
	tree := buildDeptTree(depts)
	var convert func([]*model.Dept) []*mailGroupView
	convert = func(list []*model.Dept) []*mailGroupView {
		out := make([]*mailGroupView, 0, len(list))
		for _, d := range list {
			out = append(out, &mailGroupView{ID: d.ID, Name: d.Name, Count: deptCounts[d.ID], Children: convert(d.Children)})
		}
		return out
	}
	var roles []model.Role
	ctl.Error(m.db.Select("id", "name").Order("id").Find(&roles).Error, 500)
	roleViews := make([]mailGroupView, 0, len(roles))
	for _, role := range roles {
		roleViews = append(roleViews, mailGroupView{ID: role.ID, Name: role.Name, Count: roleCounts[role.ID]})
	}
	r.OK(gin.H{"depts": convert(tree), "roles": roleViews})
}

// expandRecipients 把部门（children=1 时含子部门）和角色展开为数据范围内有邮箱的启用用户
func (m *MailController) expandRecipients(c *gin.Context) {
	r := m.SetContext(c)
	if _, _, ok := mailActor(r); !ok {
		return
	}
	deptIDs, ok1 := parseIDList(r, c.Query("deptIds"), "部门")
	roleIDs, ok2 := parseIDList(r, c.Query("roleIds"), "角色")
	if !ok1 || !ok2 {
		return
	}
	if len(deptIDs) == 0 && len(roleIDs) == 0 {
		r.OK([]mailUserView{})
		return
	}
	if c.Query("children") == "1" && len(deptIDs) > 0 {
		var err error
		deptIDs, err = deptSubtree(m.db, deptIDs)
		ctl.Error(err, 500)
	}
	scope, err := loadDataScope(m.db, c)
	ctl.Error(err, 500)
	query := m.db.Model(&model.User{}).Scopes(scope.users()).Where("enabled = ? AND email <> ''", true)
	switch {
	case len(deptIDs) > 0 && len(roleIDs) > 0:
		query = query.Where("id IN (?) OR id IN (?)",
			m.db.Model(&model.UserDept{}).Select("user_id").Where("dept_id IN ?", deptIDs),
			m.db.Model(&model.UserRole{}).Select("user_id").Where("role_id IN ?", roleIDs))
	case len(deptIDs) > 0:
		query = query.Where("id IN (?)", m.db.Model(&model.UserDept{}).Select("user_id").Where("dept_id IN ?", deptIDs))
	default:
		query = query.Where("id IN (?)", m.db.Model(&model.UserRole{}).Select("user_id").Where("role_id IN ?", roleIDs))
	}
	var users []model.User
	ctl.Error(query.Select("id", "username", "nickname", "email").Order("id").Limit(m.limits.MaxRecipients*5).Find(&users).Error, 500)
	views := toMailUserViews(users)
	out := views[:0]
	for _, v := range views {
		if v.HasEmail {
			out = append(out, v)
		}
	}
	r.OK(out)
}

func parseIDList(r *ctl.Controller, raw, label string) ([]uint, bool) {
	var ids []uint
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		id, err := strconv.ParseUint(part, 10, 64)
		if err != nil || id == 0 {
			r.Failed(ctl.ParamError, label+"ID无效")
			return nil, false
		}
		ids = append(ids, uint(id))
	}
	if len(ids) > 200 {
		r.Failed(ctl.ParamError, label+"一次最多选择200个")
		return nil, false
	}
	return uniqueIDs(ids), true
}

// mailInput 为发送、草稿共用的请求体
type mailInput struct {
	Subject string              `json:"subject"`
	Format  string              `json:"format"`
	Content string              `json:"content"`
	To      []model.MailAddress `json:"to"`
	Cc      []model.MailAddress `json:"cc"`
	Bcc     []model.MailAddress `json:"bcc"`
	// Test 为 true 时忽略收件人，只发给当前用户自己的邮箱
	Test bool `json:"test"`
}

// normalize 规范化并校验；draft 为 true 时允许主题、正文和收件人为空
func (m *MailController) normalize(in *mailInput, draft bool) string {
	in.Subject = strings.TrimSpace(in.Subject)
	if in.Format == "" {
		in.Format = model.MailFormatMarkdown
	}
	switch {
	case in.Format != model.MailFormatMarkdown && in.Format != model.MailFormatHTML:
		return "正文格式无效"
	case !draft && in.Subject == "":
		return "请输入邮件主题"
	case utf8.RuneCountInString(in.Subject) > m.limits.MaxSubjectRunes:
		return fmt.Sprintf("主题不能超过%d个字符", m.limits.MaxSubjectRunes)
	case !draft && strings.TrimSpace(in.Content) == "":
		return "请输入邮件正文"
	case len(in.Content) > m.limits.MaxContentBytes:
		return fmt.Sprintf("正文不能超过%dKB", m.limits.MaxContentBytes>>10)
	case !utf8.ValidString(in.Subject) || !utf8.ValidString(in.Content):
		return "主题或正文包含无效字符"
	}
	// 同一地址只保留一次，优先级为收件人、抄送、密送
	seen := map[string]bool{}
	clean := func(list []model.MailAddress, label string) ([]model.MailAddress, string) {
		out := make([]model.MailAddress, 0, len(list))
		for _, a := range list {
			a.Email = strings.TrimSpace(a.Email)
			if at := strings.LastIndexByte(a.Email, '@'); at > 0 {
				a.Email = a.Email[:at] + strings.ToLower(a.Email[at:])
			}
			if !model.ValidMailAddress(a.Email) {
				return nil, label + "邮箱格式错误：" + truncateRunes(a.Email, 64)
			}
			key := strings.ToLower(a.Email)
			if seen[key] {
				continue
			}
			seen[key] = true
			name := []rune(strings.TrimSpace(strings.Join(strings.FieldsFunc(a.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }), "")))
			a.Name = string(name[:min(len(name), maxMailNameRunes)])
			out = append(out, a)
		}
		return out, ""
	}
	var msg string
	if in.To, msg = clean(in.To, "收件人"); msg != "" {
		return msg
	}
	if in.Cc, msg = clean(in.Cc, "抄送人"); msg != "" {
		return msg
	}
	if in.Bcc, msg = clean(in.Bcc, "密送人"); msg != "" {
		return msg
	}
	if n := len(in.To) + len(in.Cc) + len(in.Bcc); n > m.limits.MaxRecipients {
		return fmt.Sprintf("收件人、抄送和密送合计不能超过%d个（当前%d个）", m.limits.MaxRecipients, n)
	}
	if !draft && !in.Test && len(in.To) == 0 {
		return "请至少添加一个收件人"
	}
	return ""
}

// render 返回实际发送的完整 HTML 文档和纯文本内容
func renderMail(format, content string) (string, string) {
	var body string
	if format == model.MailFormatMarkdown {
		body = mailer.RenderMarkdown(content)
	} else {
		body = mailer.SanitizeHTML(content)
	}
	doc := mailer.Document(body)
	return doc, mailer.HTMLToText(doc)
}

// preview 不写操作日志（见 OperationLogController.record），页面编辑时会频繁调用
func (m *MailController) preview(c *gin.Context) {
	r := m.SetContext(c)
	if _, _, ok := mailActor(r); !ok {
		return
	}
	var in struct {
		Format  string `json:"format"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(r.Data, &in); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return
	}
	if in.Format != model.MailFormatMarkdown && in.Format != model.MailFormatHTML {
		r.Failed(ctl.ParamError, "正文格式无效")
		return
	}
	if len(in.Content) > m.limits.MaxContentBytes {
		r.Failed(ctl.ParamError, fmt.Sprintf("正文不能超过%dKB", m.limits.MaxContentBytes>>10))
		return
	}
	html, text := renderMail(in.Format, in.Content)
	r.OK(gin.H{"html": html, "text": text})
}

// send 接收 JSON，或带附件时的 multipart（payload 字段为 JSON，files 为附件）
func (m *MailController) send(c *gin.Context) {
	var r *ctl.Controller
	var in mailInput
	var files []mailer.Attachment
	if strings.HasPrefix(c.ContentType(), "multipart/") {
		r = &ctl.Controller{Context: c}
		if _, _, ok := mailActor(r); !ok {
			return
		}
		var ok bool
		if files, ok = m.readAttachments(r); !ok {
			return
		}
		if err := json.Unmarshal([]byte(c.PostForm("payload")), &in); err != nil {
			r.Failed(ctl.ParamError, "请求体格式错误")
			return
		}
	} else {
		r = m.SetContext(c)
		if _, _, ok := mailActor(r); !ok {
			return
		}
		if err := json.Unmarshal(r.Data, &in); err != nil {
			r.Failed(ctl.ParamError, "请求体格式错误")
			return
		}
	}
	uid, _, _ := mailActor(r)
	if msg := m.normalize(&in, false); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return
	}
	var user model.User
	ctl.Error(m.db.Select("id", "username", "nickname", "email").First(&user, uid).Error, 500)
	if in.Test {
		if !model.ValidMailAddress(user.Email) {
			r.Failed(ctl.ParamError, "您的账号未填写有效邮箱，无法发送测试邮件")
			return
		}
		in.To, in.Cc, in.Bcc = []model.MailAddress{{Email: user.Email, Name: displayName(user), UserID: user.ID}}, nil, nil
		in.Subject = testMailPrefix + in.Subject
	} else {
		m.verifyUserIDs(&in)
	}
	html, text := renderMail(in.Format, in.Content)
	msg := &model.MailMessage{Subject: in.Subject, Format: in.Format, Content: in.Content, HTML: html, Text: text, IsTest: in.Test}
	id, ok := m.enqueue(r, user, msg, in.To, in.Cc, in.Bcc, files)
	if !ok {
		return
	}
	r.OK(gin.H{"id": id, "msg": "已提交发送"})
}

func displayName(u model.User) string {
	if u.Nickname != "" {
		return u.Nickname
	}
	return u.Username
}

// verifyUserIDs 清除与邮箱不匹配的用户ID，记录中的「系统用户」标记以数据库为准
func (m *MailController) verifyUserIDs(in *mailInput) {
	var ids []uint
	for _, list := range [][]model.MailAddress{in.To, in.Cc, in.Bcc} {
		for _, a := range list {
			if a.UserID != 0 {
				ids = append(ids, a.UserID)
			}
		}
	}
	emails := map[uint]string{}
	if len(ids) > 0 {
		var users []model.User
		ctl.Error(m.db.Select("id", "email").Where("id IN ?", uniqueIDs(ids)).Find(&users).Error, 500)
		for _, u := range users {
			emails[u.ID] = strings.ToLower(u.Email)
		}
	}
	for _, list := range [][]model.MailAddress{in.To, in.Cc, in.Bcc} {
		for i := range list {
			if list[i].UserID != 0 && emails[list[i].UserID] != strings.ToLower(list[i].Email) {
				list[i].UserID = 0
			}
		}
	}
}

func (m *MailController) readAttachments(r *ctl.Controller) ([]mailer.Attachment, bool) {
	c := r.Context
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetReadDeadline(time.Now().Add(mailUploadDeadline))
	_ = rc.SetWriteDeadline(time.Now().Add(mailUploadDeadline))
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			r.Failed(ctl.ParamError, fmt.Sprintf("附件总大小不能超过%s", formatBytes(m.limits.MaxAttachmentBytes)))
			return nil, false
		}
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	defer c.Request.MultipartForm.RemoveAll()
	headers := c.Request.MultipartForm.File["files"]
	if len(headers) > m.limits.MaxAttachments {
		r.Failed(ctl.ParamError, fmt.Sprintf("附件不能超过%d个", m.limits.MaxAttachments))
		return nil, false
	}
	var total int64
	files := make([]mailer.Attachment, 0, len(headers))
	for _, h := range headers {
		total += h.Size
		if total > m.limits.MaxAttachmentBytes {
			r.Failed(ctl.ParamError, fmt.Sprintf("附件总大小不能超过%s", formatBytes(m.limits.MaxAttachmentBytes)))
			return nil, false
		}
		f, err := h.Open()
		if err != nil {
			r.Failed(ctl.ParamError, "附件读取失败")
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(f, m.limits.MaxAttachmentBytes+1))
		f.Close()
		if err != nil {
			r.Failed(ctl.ParamError, "附件读取失败")
			return nil, false
		}
		name := truncateRunes(strings.TrimSpace(h.Filename), 120)
		if name == "" || !utf8.ValidString(name) {
			name = "attachment"
		}
		files = append(files, mailer.Attachment{Name: name, ContentType: h.Header.Get("Content-Type"), Data: data})
	}
	return files, true
}

func formatBytes(n int64) string {
	if n >= 1<<20 {
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', -1, 64) + "MB"
	}
	return strconv.FormatInt(n>>10, 10) + "KB"
}

// enqueue 检查发件邮箱和发送频率，写入发送记录后在后台投递；失败时已写出失败响应
func (m *MailController) enqueue(r *ctl.Controller, user model.User, msg *model.MailMessage, to, cc, bcc []model.MailAddress, files []mailer.Attachment) (uint, bool) {
	cfg, err := loadMailConfig(m.db)
	ctl.Error(err, 500)
	if !cfg.Configured() {
		r.Failed(ctl.ParamError, "未配置发件邮箱，请先在「系统设置 → 系统配置 → 发件邮箱」中配置")
		return 0, false
	}
	total := len(to) + len(cc) + len(bcc)

	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	now := time.Now()
	var recent int64
	ctl.Error(m.db.Model(&model.MailMessage{}).Where("user_id = ? AND created_at > ?", user.ID, now.Add(-time.Minute)).Count(&recent).Error, 500)
	if int(recent) >= m.limits.SendsPerMinute {
		r.Failed(ctl.ParamError, fmt.Sprintf("发送过于频繁，每分钟最多发送%d封，请稍后再试", m.limits.SendsPerMinute))
		return 0, false
	}
	var hourly int64
	ctl.Error(m.db.Model(&model.MailMessage{}).Where("user_id = ? AND created_at > ?", user.ID, now.Add(-time.Hour)).
		Select("COALESCE(SUM(total), 0)").Scan(&hourly).Error, 500)
	if int(hourly)+total > m.limits.RecipientsPerHour {
		r.Failed(ctl.ParamError, fmt.Sprintf("每小时最多发送给%d个收件人，本小时已发送%d个，请稍后再试", m.limits.RecipientsPerHour, hourly))
		return 0, false
	}

	msg.CreatedAt = now
	msg.UserID, msg.Username, msg.Nickname = user.ID, user.Username, user.Nickname
	msg.FromAddr, msg.FromName = cfg.From, cfg.FromName
	msg.Status, msg.Total = model.MailStatusSending, total
	msg.AttachmentCount = len(files)
	for _, f := range files {
		msg.AttachmentSize += int64(len(f.Data))
	}
	var rcpts []model.MailRecipient
	for _, group := range []struct {
		kind string
		list []model.MailAddress
	}{{model.MailKindTo, to}, {model.MailKindCc, cc}, {model.MailKindBcc, bcc}} {
		for _, a := range group.list {
			rcpts = append(rcpts, model.MailRecipient{Kind: group.kind, Email: a.Email, Name: a.Name, UserID: a.UserID, Status: model.MailRcptPending})
		}
	}
	ctl.Error(m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(msg).Error; err != nil {
			return err
		}
		for i := range rcpts {
			rcpts[i].MessageID = msg.ID
		}
		if err := tx.CreateInBatches(rcpts, 100).Error; err != nil {
			return err
		}
		for _, f := range files {
			a := model.MailAttachment{MessageID: msg.ID, Name: f.Name, ContentType: f.ContentType, Size: int64(len(f.Data)), Data: f.Data}
			if err := tx.Create(&a).Error; err != nil {
				return err
			}
		}
		return nil
	}), 500)

	out := mailer.Message{Subject: msg.Subject, Text: msg.Text, HTML: msg.HTML, Attachments: files}
	for _, rc := range rcpts {
		switch rc.Kind {
		case model.MailKindTo:
			out.To = append(out.To, rc.Email)
		case model.MailKindCc:
			out.Cc = append(out.Cc, rc.Email)
		default:
			out.Bcc = append(out.Bcc, rc.Email)
		}
	}
	id := msg.ID
	m.deliver(func() { m.deliverNow(id, cfg, out, rcpts) })
	return id, true
}

// deliverNow 投递并写回每个收件人的结果；rcpts 与 SendMessage 的结果顺序一致（收件人、抄送、密送）
func (m *MailController) deliverNow(id uint, cfg model.MailConfig, out mailer.Message, rcpts []model.MailRecipient) {
	var results []mailer.Result
	var sendErr error
	func() {
		defer func() {
			if p := recover(); p != nil {
				sendErr = fmt.Errorf("发送异常：%v", p)
			}
		}()
		results, sendErr = mailer.SendMessage(cfg, out)
	}()
	success := 0
	err := m.db.Transaction(func(tx *gorm.DB) error {
		for i, rc := range rcpts {
			status, reason := model.MailRcptSuccess, ""
			var rErr error
			if i < len(results) {
				rErr = results[i].Err
			} else {
				rErr = sendErr
			}
			if rErr != nil {
				status, reason = model.MailRcptFailed, truncateRunes(rErr.Error(), 500)
			} else {
				success++
			}
			if err := tx.Model(&model.MailRecipient{}).Where("id = ?", rc.ID).
				Updates(map[string]any{"status": status, "error": reason}).Error; err != nil {
				return err
			}
		}
		status := model.MailStatusSuccess
		switch {
		case success == 0:
			status = model.MailStatusFailed
		case success < len(rcpts):
			status = model.MailStatusPartial
		}
		reason := ""
		if sendErr != nil {
			reason = truncateRunes(sendErr.Error(), 500)
		}
		now := time.Now()
		return tx.Model(&model.MailMessage{}).Where("id = ?", id).Updates(map[string]any{
			"status": status, "success_count": success, "fail_count": len(rcpts) - success, "error": reason, "finished_at": &now,
		}).Error
	})
	if err != nil {
		m.logger.Error("写入邮件发送结果失败", zap.Uint("message_id", id), zap.Error(err))
	}
}

type mailMessageQuery struct {
	Keyword string `form:"keyword"`
	Status  string `form:"status"`
	Sender  string `form:"sender"`
}

func (m *MailController) listMessages(c *gin.Context) {
	r := m.SetContext(c)
	uid, admin, ok := mailActor(r)
	if !ok {
		return
	}
	r.PageInit()
	var q mailMessageQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}
	query := m.db.Model(&model.MailMessage{})
	if !admin {
		query = query.Where("user_id = ?", uid)
	} else if q.Sender = strings.TrimSpace(q.Sender); q.Sender != "" {
		query = query.Where("username LIKE ? OR nickname LIKE ?", "%"+q.Sender+"%", "%"+q.Sender+"%")
	}
	if q.Keyword = strings.TrimSpace(q.Keyword); q.Keyword != "" {
		query = query.Where("subject LIKE ? OR id IN (?)", "%"+q.Keyword+"%",
			m.db.Model(&model.MailRecipient{}).Select("message_id").Where("email LIKE ? OR name LIKE ?", "%"+q.Keyword+"%", "%"+q.Keyword+"%"))
	}
	if q.Status != "" {
		query = query.Where("status = ?", q.Status)
	}
	query = query.Session(&gorm.Session{})
	var total int64
	ctl.Error(query.Count(&total).Error, 500)
	r.FormatTotal(total)
	list := []model.MailMessage{}
	ctl.Error(query.Omit("content", "html", "text").Order("id DESC").Offset(r.Offset).Limit(r.Count).Find(&list).Error, 500)
	r.OKWithList(list)
}

// ownedMessage 普通用户只能访问自己的记录，其他人的记录按不存在处理
func (m *MailController) ownedMessage(r *ctl.Controller) (*model.MailMessage, bool) {
	uid, admin, ok := mailActor(r)
	if !ok {
		return nil, false
	}
	id, ok := parseID(r, "发送记录")
	if !ok {
		return nil, false
	}
	var msg model.MailMessage
	err := m.db.First(&msg, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !admin && msg.UserID != uid) {
		r.Failed(ctl.NotFound, "发送记录不存在")
		return nil, false
	}
	ctl.Error(err, 500)
	return &msg, true
}

type mailMessageDetail struct {
	model.MailMessage
	Recipients  []model.MailRecipient  `json:"recipients"`
	Attachments []model.MailAttachment `json:"attachments"`
}

func (m *MailController) messageDetail(c *gin.Context) {
	r := m.SetContext(c)
	msg, ok := m.ownedMessage(r)
	if !ok {
		return
	}
	detail := mailMessageDetail{MailMessage: *msg, Recipients: []model.MailRecipient{}, Attachments: []model.MailAttachment{}}
	ctl.Error(m.db.Where("message_id = ?", msg.ID).Order("id").Find(&detail.Recipients).Error, 500)
	ctl.Error(m.db.Omit("data").Where("message_id = ?", msg.ID).Order("id").Find(&detail.Attachments).Error, 500)
	r.OK(detail)
}

func (m *MailController) downloadAttachment(c *gin.Context) {
	r := m.SetContext(c)
	msg, ok := m.ownedMessage(r)
	if !ok {
		return
	}
	aid, err := strconv.ParseUint(c.Param("attachmentId"), 10, 64)
	if err != nil || aid == 0 {
		r.Failed(ctl.ParamError, "附件ID无效")
		return
	}
	var a model.MailAttachment
	err = m.db.Where("id = ? AND message_id = ?", aid, msg.ID).First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "附件不存在")
		return
	}
	ctl.Error(err, 500)
	// 一律按二进制下载，避免 HTML 等附件在管理端同源下被浏览器直接渲染
	c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(a.Name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/octet-stream", a.Data)
}

// resend 按原记录的正文、附件重新发送；onlyFailed 为 true 时只发给上次失败的收件人
func (m *MailController) resend(c *gin.Context) {
	r := m.SetContext(c)
	src, ok := m.ownedMessage(r)
	if !ok {
		return
	}
	var body struct {
		OnlyFailed bool `json:"onlyFailed"`
	}
	if len(r.Data) > 0 {
		if err := json.Unmarshal(r.Data, &body); err != nil {
			r.Failed(ctl.ParamError, "请求体格式错误")
			return
		}
	}
	if src.Status == model.MailStatusSending {
		r.Failed(ctl.ParamError, "该邮件仍在发送中")
		return
	}
	uid, _, _ := mailActor(r)
	query := m.db.Where("message_id = ?", src.ID)
	if body.OnlyFailed {
		query = query.Where("status = ?", model.MailRcptFailed)
	}
	var old []model.MailRecipient
	ctl.Error(query.Order("id").Find(&old).Error, 500)
	var to, cc, bcc []model.MailAddress
	for _, rc := range old {
		a := model.MailAddress{Email: rc.Email, Name: rc.Name, UserID: rc.UserID}
		switch rc.Kind {
		case model.MailKindTo:
			to = append(to, a)
		case model.MailKindCc:
			cc = append(cc, a)
		default:
			bcc = append(bcc, a)
		}
	}
	if len(to)+len(cc)+len(bcc) == 0 {
		r.Failed(ctl.ParamError, "没有需要重新发送的收件人")
		return
	}
	// 只重发抄送或密送时，SMTP 邮件仍需要 To 头
	if len(to) == 0 {
		if len(cc) > 0 {
			to, cc = cc, nil
		} else {
			to, bcc = bcc[:1], bcc[1:]
		}
	}
	var stored []model.MailAttachment
	ctl.Error(m.db.Where("message_id = ?", src.ID).Order("id").Find(&stored).Error, 500)
	files := make([]mailer.Attachment, 0, len(stored))
	for _, a := range stored {
		files = append(files, mailer.Attachment{Name: a.Name, ContentType: a.ContentType, Data: a.Data})
	}
	var user model.User
	ctl.Error(m.db.Select("id", "username", "nickname", "email").First(&user, uid).Error, 500)
	msg := &model.MailMessage{Subject: src.Subject, Format: src.Format, Content: src.Content, HTML: src.HTML, Text: src.Text, IsTest: src.IsTest}
	id, ok := m.enqueue(r, user, msg, to, cc, bcc, files)
	if !ok {
		return
	}
	r.OK(gin.H{"id": id, "msg": "已提交重新发送"})
}

func (m *MailController) listDrafts(c *gin.Context) {
	r := m.SetContext(c)
	uid, _, ok := mailActor(r)
	if !ok {
		return
	}
	drafts := []model.MailDraft{}
	ctl.Error(m.db.Omit("content").Where("user_id = ?", uid).Order("updated_at DESC, id DESC").Limit(maxMailDrafts).Find(&drafts).Error, 500)
	r.OK(drafts)
}

// ownedDraft 草稿只属于创建人，超级管理员也不能查看他人的草稿
func (m *MailController) ownedDraft(r *ctl.Controller) (*model.MailDraft, bool) {
	uid, _, ok := mailActor(r)
	if !ok {
		return nil, false
	}
	id, ok := parseID(r, "草稿")
	if !ok {
		return nil, false
	}
	var d model.MailDraft
	err := m.db.Where("id = ? AND user_id = ?", id, uid).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		r.Failed(ctl.NotFound, "草稿不存在")
		return nil, false
	}
	ctl.Error(err, 500)
	return &d, true
}

func (m *MailController) draftDetail(c *gin.Context) {
	r := m.SetContext(c)
	d, ok := m.ownedDraft(r)
	if !ok {
		return
	}
	r.OK(d)
}

func (m *MailController) bindDraft(r *ctl.Controller) (*mailInput, bool) {
	var in mailInput
	if err := json.Unmarshal(r.Data, &in); err != nil {
		r.Failed(ctl.ParamError, "请求体格式错误")
		return nil, false
	}
	if msg := m.normalize(&in, true); msg != "" {
		r.Failed(ctl.ParamError, msg)
		return nil, false
	}
	if in.Subject == "" && strings.TrimSpace(in.Content) == "" && len(in.To)+len(in.Cc)+len(in.Bcc) == 0 {
		r.Failed(ctl.ParamError, "草稿内容为空")
		return nil, false
	}
	return &in, true
}

func (m *MailController) createDraft(c *gin.Context) {
	r := m.SetContext(c)
	uid, _, ok := mailActor(r)
	if !ok {
		return
	}
	in, ok := m.bindDraft(r)
	if !ok {
		return
	}
	var count int64
	ctl.Error(m.db.Model(&model.MailDraft{}).Where("user_id = ?", uid).Count(&count).Error, 500)
	if count >= maxMailDrafts {
		r.Failed(ctl.ParamError, fmt.Sprintf("草稿最多保存%d份，请先删除不需要的草稿", maxMailDrafts))
		return
	}
	d := model.MailDraft{UserID: uid, Subject: in.Subject, Format: in.Format, Content: in.Content, To: in.To, Cc: in.Cc, Bcc: in.Bcc}
	ctl.Error(m.db.Create(&d).Error, 500)
	r.OK(gin.H{"id": d.ID, "updatedAt": d.UpdatedAt})
}

func (m *MailController) updateDraft(c *gin.Context) {
	r := m.SetContext(c)
	d, ok := m.ownedDraft(r)
	if !ok {
		return
	}
	in, ok := m.bindDraft(r)
	if !ok {
		return
	}
	d.Subject, d.Format, d.Content, d.To, d.Cc, d.Bcc = in.Subject, in.Format, in.Content, in.To, in.Cc, in.Bcc
	ctl.Error(m.db.Save(d).Error, 500)
	r.OK(gin.H{"id": d.ID, "updatedAt": d.UpdatedAt})
}

func (m *MailController) deleteDraft(c *gin.Context) {
	r := m.SetContext(c)
	d, ok := m.ownedDraft(r)
	if !ok {
		return
	}
	ctl.Error(m.db.Delete(d).Error, 500)
	r.OKWithMsg("删除成功")
}
