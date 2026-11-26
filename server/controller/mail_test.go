package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/wike2019/wike_core/kernel"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/wike2019/server/mailer/mailertest"
	"github.com/wike2019/server/model"
)

type mailFixture struct {
	r     *gin.Engine
	db    *gorm.DB
	smtp  *mailertest.Server
	ctl   *MailController
	admin model.User
	alice model.User // 普通用户，数据范围为全部
	bob   model.User // 普通用户，数据范围为仅本人
	carol model.User // 没有邮箱
}

// newMailFixture 通过请求头 X-User-Id 模拟登录用户，超级管理员与鉴权中间件一致不设置 operatorKey
func newMailFixture(t *testing.T) *mailFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "mail.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	core, g := &kernel.CoreDb{DB: db}, kernel.God()
	g.Zap = zap.NewNop()
	logCtl := NewOperationLogController(core, g, zap.NewNop())
	f := &mailFixture{db: db, smtp: mailertest.NewServer(t, "PLAIN")}
	f.smtp.Password = "auth-code"
	f.ctl = NewMailController(core, nil, zap.NewNop())
	f.ctl.deliver = func(fn func()) { fn() }

	r := gin.New()
	r.Use(kernel.CustomRecover(g), func(c *gin.Context) {
		if id, err := strconv.ParseUint(c.GetHeader("X-User-Id"), 10, 64); err == nil && id > 0 {
			c.Set(userIDKey, uint(id))
			var u model.User
			if db.First(&u, id).Error == nil && !u.IsAdmin {
				c.Set(operatorKey, uint(id))
			}
		}
		c.Next()
	}, logCtl.record)
	var routes []kernel.ApiRoute
	for _, ctrl := range []kernel.Controller{logCtl, NewSettingController(core), f.ctl} {
		routes = append(routes, kernel.BuildController(r, ctrl, g)...)
	}
	if _, err := g.SyncApis(db, routes); err != nil {
		t.Fatal(err)
	}
	f.r = r

	users := []*model.User{
		{Username: "admin", Nickname: "管理员", Email: "admin@example.com", Enabled: true, IsAdmin: true},
		{Username: "alice", Nickname: "爱丽丝", Email: "alice@example.com", Enabled: true},
		{Username: "bob", Nickname: "鲍勃", Email: "bob@example.com", Enabled: true},
		{Username: "carol", Nickname: "卡罗尔", Enabled: true},
		{Username: "dave", Email: "dave@example.com", Enabled: false},
	}
	for _, u := range users {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.admin, f.alice, f.bob, f.carol = *users[0], *users[1], *users[2], *users[3]
	all := model.Role{Name: "全部", DataScope: model.DataScopeAll}
	self := model.Role{Name: "本人", DataScope: model.DataScopeSelf}
	dept := model.Dept{Name: "研发部"}
	for _, v := range []any{&all, &self, &dept} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []any{
		&model.UserRole{UserID: f.alice.ID, RoleID: all.ID}, &model.UserRole{UserID: f.bob.ID, RoleID: self.ID},
		&model.UserDept{UserID: f.alice.ID, DeptID: dept.ID}, &model.UserDept{UserID: f.bob.ID, DeptID: dept.ID},
		&model.UserDept{UserID: f.carol.ID, DeptID: dept.ID}, &model.UserDept{UserID: users[4].ID, DeptID: dept.ID},
	} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *mailFixture) configure(t *testing.T) {
	t.Helper()
	body := fmt.Sprintf(`{"host":"127.0.0.1","port":%d,"encryption":"none","from":"noreply@example.com","fromName":"系统通知","password":"auth-code"}`, f.smtp.Port)
	expectCode(t, f.call(t, f.admin.ID, http.MethodPut, "/api/v1/settings/mail", body), 200, "保存成功")
}

func (f *mailFixture) call(t *testing.T, uid uint, method, url, body string) map[string]any {
	t.Helper()
	return callAs(t, f.r, uid, method, url, body)
}

func (f *mailFixture) detail(t *testing.T, uid uint, id any) mailMessageDetail {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/mail/messages/%v", id), nil)
	req.Header.Set("X-User-Id", strconv.Itoa(int(uid)))
	w := httptest.NewRecorder()
	f.r.ServeHTTP(w, req)
	var d mailMessageDetail
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatalf("detail %q", w.Body.String())
	}
	return d
}

func TestMailMetaAndRecipients(t *testing.T) {
	f := newMailFixture(t)
	meta := f.call(t, f.alice.ID, http.MethodGet, "/api/v1/mail/meta", "")
	if meta["configured"] != false || meta["from"] != "" || meta["selfEmail"] != "alice@example.com" {
		t.Fatalf("meta before configured = %v", meta)
	}
	f.configure(t)
	meta = f.call(t, f.alice.ID, http.MethodGet, "/api/v1/mail/meta", "")
	raw, _ := json.Marshal(meta)
	if meta["configured"] != true || meta["from"] != "noreply@example.com" || strings.Contains(string(raw), "auth-code") || strings.Contains(string(raw), "127.0.0.1") {
		t.Fatalf("meta = %s", raw)
	}

	page := f.call(t, f.alice.ID, http.MethodGet, "/api/v1/mail/recipients/users?keyword=", "")
	users := page["data"].([]any)
	if len(users) != 4 || users[3].(map[string]any)["username"] != "carol" || users[3].(map[string]any)["hasEmail"] != false {
		t.Fatalf("users for alice = %v", users)
	}
	// 数据范围为仅本人时只能选到自己
	page = f.call(t, f.bob.ID, http.MethodGet, "/api/v1/mail/recipients/users", "")
	if users := page["data"].([]any); len(users) != 1 || users[0].(map[string]any)["username"] != "bob" {
		t.Fatalf("users for bob = %v", users)
	}

	groups := f.call(t, f.alice.ID, http.MethodGet, "/api/v1/mail/recipients/groups", "")
	depts := groups["depts"].([]any)
	if len(depts) != 1 || depts[0].(map[string]any)["count"] != 2.0 {
		t.Fatalf("groups = %v", groups)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/mail/recipients/expand?deptIds=1&children=1", nil)
	req.Header.Set("X-User-Id", strconv.Itoa(int(f.alice.ID)))
	f.r.ServeHTTP(w, req)
	var expanded []mailUserView
	_ = json.Unmarshal(w.Body.Bytes(), &expanded)
	if len(expanded) != 2 || expanded[0].Email != "alice@example.com" || expanded[1].Email != "bob@example.com" {
		t.Fatalf("expanded = %s", w.Body.String())
	}
	expectCode(t, f.call(t, f.alice.ID, http.MethodGet, "/api/v1/mail/recipients/expand?deptIds=x", ""), 400, "部门ID无效")
}

func TestMailSendMarkdownWithPerRecipientResult(t *testing.T) {
	f := newMailFixture(t)
	body := `{"subject":"周报","format":"markdown","content":"# 本周\n\n- 完成 **邮件**\n\n<script>alert(1)</script>",` +
		`"to":[{"email":"Bob@Example.com","name":"鲍勃","userId":%d},{"email":"x@example.com","userId":%d}],` +
		`"cc":[{"email":"bob@example.com"},{"email":"reject@example.com"}],"bcc":[{"email":"secret@example.com"}]}`
	body = fmt.Sprintf(body, f.bob.ID, f.alice.ID)
	expectCode(t, f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/send", body), 400, "未配置发件邮箱")
	f.configure(t)

	resp := f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/send", body)
	if resp["id"] == nil {
		t.Fatalf("send = %v", resp)
	}
	d := f.detail(t, f.alice.ID, resp["id"])
	if d.Status != model.MailStatusPartial || d.Total != 4 || d.SuccessCount != 3 || d.FailCount != 1 || d.FromAddr != "noreply@example.com" {
		t.Fatalf("detail = %+v", d.MailMessage)
	}
	// 同一地址只保留一次；与邮箱不匹配的用户ID被清除
	if len(d.Recipients) != 4 || d.Recipients[0].Email != "Bob@example.com" || d.Recipients[0].UserID != f.bob.ID || d.Recipients[1].UserID != 0 ||
		d.Recipients[2].Email != "reject@example.com" || d.Recipients[2].Status != model.MailRcptFailed || d.Recipients[3].Kind != model.MailKindBcc {
		t.Fatalf("recipients = %+v", d.Recipients)
	}
	if strings.Contains(d.HTML, "<script") || !strings.Contains(d.HTML, "<strong>邮件</strong>") || !strings.Contains(d.Text, "- 完成 邮件") {
		t.Fatalf("html = %s\ntext = %s", d.HTML, d.Text)
	}
	msgs := f.smtp.Messages()
	if len(msgs) != 1 || len(msgs[0].To) != 3 {
		t.Fatalf("smtp = %+v", msgs)
	}
	parsed, _ := mail.ReadMessage(strings.NewReader(msgs[0].Data))
	if parsed.Header.Get("Bcc") != "" || strings.Contains(msgs[0].Data, "secret@example.com") || !strings.HasPrefix(parsed.Header.Get("Content-Type"), "multipart/alternative") {
		t.Fatalf("mime header = %v", parsed.Header)
	}

	// 普通用户看不到他人的记录，超级管理员可以
	expectCode(t, f.call(t, f.bob.ID, http.MethodGet, fmt.Sprintf("/api/v1/mail/messages/%v", resp["id"]), ""), 404, "不存在")
	if page := f.call(t, f.bob.ID, http.MethodGet, "/api/v1/mail/messages", ""); len(page["data"].([]any)) != 0 {
		t.Fatalf("bob list = %v", page)
	}
	page := f.call(t, f.admin.ID, http.MethodGet, "/api/v1/mail/messages?keyword=reject", "")
	if list := page["data"].([]any); len(list) != 1 || list[0].(map[string]any)["html"] != nil {
		t.Fatalf("admin list = %v", page)
	}

	// 只重发失败的收件人
	resend := f.call(t, f.alice.ID, http.MethodPost, fmt.Sprintf("/api/v1/mail/messages/%v/resend", resp["id"]), `{"onlyFailed":true}`)
	d = f.detail(t, f.alice.ID, resend["id"])
	if d.Total != 1 || d.Recipients[0].Email != "reject@example.com" || d.Recipients[0].Kind != model.MailKindTo || d.Status != model.MailStatusFailed {
		t.Fatalf("resend = %+v %+v", d.MailMessage, d.Recipients)
	}

	// 操作日志不记录邮件正文
	var logs []model.OperationLog
	f.db.Where("path LIKE ?", "/api/v1/mail/%").Find(&logs)
	if len(logs) != 3 {
		t.Fatalf("logs = %d", len(logs))
	}
	for _, l := range logs {
		if l.Request != mailLogBody || strings.Contains(l.Response, "本周") {
			t.Fatalf("log = %+v", l)
		}
	}
}

func TestMailSendHTMLWithAttachmentAndTest(t *testing.T) {
	f := newMailFixture(t)
	f.configure(t)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("payload", `{"subject":"通知","format":"html","content":"<p style=\"color:red\" onclick=\"x()\">hi</p><a href=\"javascript:alert(1)\">x</a>","to":[{"email":"a@example.com"}]}`)
	fw, _ := w.CreateFormFile("files", "说明.txt")
	_, _ = fw.Write([]byte("附件"))
	_ = w.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mail/send", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-User-Id", strconv.Itoa(int(f.alice.ID)))
	rec := httptest.NewRecorder()
	f.r.ServeHTTP(rec, req)
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["id"] == nil {
		t.Fatalf("multipart send = %s", rec.Body.String())
	}
	d := f.detail(t, f.alice.ID, resp["id"])
	if d.Status != model.MailStatusSuccess || len(d.Attachments) != 1 || d.Attachments[0].Name != "说明.txt" || d.Attachments[0].Size != int64(len("附件")) {
		t.Fatalf("detail = %+v %+v", d.MailMessage, d.Attachments)
	}
	if strings.Contains(d.HTML, "onclick") || strings.Contains(d.HTML, "javascript:") || !strings.Contains(d.HTML, "color: red") {
		t.Fatalf("html = %s", d.HTML)
	}
	msgs := f.smtp.Messages()
	parsed, _ := mail.ReadMessage(strings.NewReader(msgs[0].Data))
	if !strings.HasPrefix(parsed.Header.Get("Content-Type"), "multipart/mixed") {
		t.Fatalf("content type = %s", parsed.Header.Get("Content-Type"))
	}

	dl := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/mail/messages/%v/attachments/%d", resp["id"], d.Attachments[0].ID), nil)
	dl.Header.Set("X-User-Id", strconv.Itoa(int(f.alice.ID)))
	rec = httptest.NewRecorder()
	f.r.ServeHTTP(rec, dl)
	if rec.Body.String() != "附件" || rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download = %v %s", rec.Header(), rec.Body.String())
	}
	var logs []model.OperationLog
	f.db.Where("path = ?", "/api/v1/mail/send").Find(&logs)
	if len(logs) != 1 || logs[0].Request != mailLogBody {
		t.Fatalf("multipart log = %+v", logs)
	}

	// 测试邮件只发给自己；没有邮箱的用户不能发送
	resp = f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/send", `{"subject":"草拟","content":"hi","to":[{"email":"other@example.com"}],"test":true}`)
	d = f.detail(t, f.alice.ID, resp["id"])
	if !d.IsTest || d.Subject != "[测试] 草拟" || len(d.Recipients) != 1 || d.Recipients[0].Email != "alice@example.com" {
		t.Fatalf("test mail = %+v %+v", d.MailMessage, d.Recipients)
	}
	expectCode(t, f.call(t, f.carol.ID, http.MethodPost, "/api/v1/mail/send", `{"subject":"s","content":"c","test":true}`), 400, "未填写有效邮箱")
}

func TestMailValidationAndRateLimit(t *testing.T) {
	f := newMailFixture(t)
	f.configure(t)
	f.ctl.limits.MaxRecipients = 3
	f.ctl.limits.SendsPerMinute = 2
	send := func(fields string) map[string]any {
		return f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/send", `{"subject":"s","content":"c"`+fields+`}`)
	}
	for fields, msg := range map[string]string{
		`,"to":[]`:                "请至少添加一个收件人",
		`,"to":[{"email":"bad"}]`: "收件人邮箱格式错误",
		`,"to":[{"email":"a@b.c>\r\nBcc: x@y.z"}]`:         "邮箱格式错误",
		`,"format":"doc","to":[{"email":"a@example.com"}]`: "正文格式无效",
		`,"to":[{"email":"a@example.com"},{"email":"b@example.com"}],"bcc":[{"email":"c@example.com"},{"email":"d@example.com"}]`: "不能超过3个",
	} {
		expectCode(t, send(fields), 400, msg)
	}
	expectCode(t, f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/send", `{"subject":" ","content":"c","to":[{"email":"a@example.com"}]}`), 400, "请输入邮件主题")
	expectCode(t, f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/send", `{"subject":"`+strings.Repeat("长", 201)+`","content":"c","to":[{"email":"a@example.com"}]}`), 400, "主题不能超过")

	for i := 0; i < 2; i++ {
		if resp := send(`,"to":[{"email":"a@example.com"}]`); resp["id"] == nil {
			t.Fatalf("send %d = %v", i, resp)
		}
	}
	expectCode(t, send(`,"to":[{"email":"a@example.com"}]`), 400, "发送过于频繁")
	// 频率限制按用户计算
	if resp := f.call(t, f.bob.ID, http.MethodPost, "/api/v1/mail/send", `{"subject":"s","content":"c","to":[{"email":"a@example.com"}]}`); resp["id"] == nil {
		t.Fatalf("bob send = %v", resp)
	}
}

func TestMailPreviewAndDrafts(t *testing.T) {
	f := newMailFixture(t)
	preview := f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/preview", `{"format":"markdown","content":"**粗体**"}`)
	if !strings.Contains(preview["html"].(string), "<strong>粗体</strong>") || preview["text"] != "粗体" {
		t.Fatalf("preview = %v", preview)
	}
	var count int64
	f.db.Model(&model.OperationLog{}).Where("path = ?", mailPreviewPath).Count(&count)
	if count != 0 {
		t.Fatal("preview should not be logged")
	}

	expectCode(t, f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/drafts", `{}`), 400, "草稿内容为空")
	created := f.call(t, f.alice.ID, http.MethodPost, "/api/v1/mail/drafts", `{"subject":"未完成","content":"正文","to":[{"email":"a@example.com","name":"A"}]}`)
	id := created["id"]
	if resp := f.call(t, f.alice.ID, http.MethodPut, fmt.Sprintf("/api/v1/mail/drafts/%v", id), `{"subject":"改过","format":"html","content":"<p>x</p>"}`); resp["id"] != id {
		t.Fatalf("update draft = %v", resp)
	}
	draft := f.call(t, f.alice.ID, http.MethodGet, fmt.Sprintf("/api/v1/mail/drafts/%v", id), "")
	if draft["subject"] != "改过" || draft["format"] != "html" || len(draft["to"].([]any)) != 0 {
		t.Fatalf("draft = %v", draft)
	}
	// 草稿只属于创建人
	expectCode(t, f.call(t, f.admin.ID, http.MethodGet, fmt.Sprintf("/api/v1/mail/drafts/%v", id), ""), 404, "草稿不存在")
	expectCode(t, f.call(t, f.alice.ID, http.MethodDelete, fmt.Sprintf("/api/v1/mail/drafts/%v", id), ""), 200, "删除成功")
}
