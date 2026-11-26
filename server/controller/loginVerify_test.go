package controller

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/wike2019/server/mailer/mailertest"
	"github.com/wike2019/server/model"
)

var adminCredentials = `{"username":"admin","password":"` + testAdminPassword + `"}`

func callFrom(t *testing.T, r *gin.Engine, ip, url, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.RemoteAddr = ip + ":1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != http.StatusOK {
		t.Fatalf("POST %s from %s status = %d, body = %q", url, ip, w.Code, w.Body.String())
	}
	return resp
}

func expectFailedFrom(t *testing.T, r *gin.Engine, ip, url, body, msgPart string) {
	t.Helper()
	resp := callFrom(t, r, ip, url, body)
	if resp["code"] != float64(400) || !strings.Contains(resp["msg"].(string), msgPart) {
		t.Fatalf("POST %s from %s resp = %v, want 400 containing %q", url, ip, resp, msgPart)
	}
}

// startVerify 从 ip 登录 admin，返回需要邮箱验证时的 ticket 和邮件中的验证码
func startVerify(t *testing.T, r *gin.Engine, smtp *mailertest.Server, ip string) (string, string) {
	t.Helper()
	before := len(smtp.Messages())
	resp := callFrom(t, r, ip, "/api/v1/auth/login", adminCredentials)
	verify, _ := resp["verify"].(map[string]any)
	if resp["token"] != nil || verify == nil || verify["email"] != "a***@example.com" || verify["expiresIn"] != float64(600) {
		t.Fatalf("login from %s resp = %v, want verify", ip, resp)
	}
	msgs := smtp.Messages()
	if len(msgs) != before+1 || msgs[before].To[0] != "admin@example.com" {
		t.Fatalf("messages = %+v", msgs)
	}
	_, encoded, _ := strings.Cut(msgs[before].Data, "\r\n\r\n")
	html, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(encoded, "\r\n", ""))
	if err != nil || !strings.Contains(string(html), ip) {
		t.Fatalf("mail body = %q, %v", html, err)
	}
	code := regexp.MustCompile(`>(\d{6})</b>`).FindStringSubmatch(string(html))
	if code == nil {
		t.Fatalf("mail body has no code: %s", html)
	}
	return verify["ticket"].(string), code[1]
}

func verifyBody(ticket, code string) string {
	return `{"ticket":"` + ticket + `","code":"` + code + `"}`
}

func expectLoginLog(t *testing.T, db *gorm.DB, ip string, success bool, msgPart string) {
	t.Helper()
	var log model.LoginLog
	if err := db.Where("ip = ?", ip).Order("id DESC").First(&log).Error; err != nil {
		t.Fatal(err)
	}
	if log.Success != success || log.Username != "admin" || !strings.Contains(log.Message, msgPart) {
		t.Fatalf("latest login log from %s = %+v, want success=%v containing %q", ip, log, success, msgPart)
	}
}

func TestNewLocationLoginRequiresMailCode(t *testing.T) {
	r, db, mr := newAuthRouterWithRedis(t)
	const home, away, other = "192.0.2.1", "198.51.100.7", "203.0.113.9"
	const verifyURL = "/api/v1/auth/login/verify"

	// 未配置发件邮箱时新登录地点直接放行
	login(t, r, "admin", testAdminPassword)
	expectLoginLog(t, db, home, true, "登录成功")

	smtp := mailertest.NewServer(t)
	mailCfg, _ := json.Marshal(model.MailConfig{Host: smtp.Host, Port: smtp.Port, Encryption: model.MailEncryptionNone, From: "noreply@example.com"})
	if err := db.Create(&model.Setting{Key: model.SettingMail, Value: string(mailCfg)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.User{}).Where("id = ?", 1).Update("email", "admin@example.com").Error; err != nil {
		t.Fatal(err)
	}

	// 常用地点无需验证
	login(t, r, "admin", testAdminPassword)
	expectLoginLog(t, db, home, true, "登录成功")

	ticket, code := startVerify(t, r, smtp, away)
	expectLoginLog(t, db, away, false, "已发送邮箱验证码")
	expectFailedFrom(t, r, away, verifyURL, verifyBody(ticket, "12345"), "请输入6位验证码")
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	expectFailedFrom(t, r, away, verifyURL, verifyBody(ticket, wrong), "验证码错误")
	expectLoginLog(t, db, away, false, "验证码错误")
	// 冷却期内不能重新发送
	expectFailedFrom(t, r, other, "/api/v1/auth/login", adminCredentials, "过于频繁")

	resp := callFrom(t, r, away, verifyURL, verifyBody(ticket, code))
	token, _ := resp["token"].(string)
	if token == "" {
		t.Fatalf("verify resp = %v", resp)
	}
	expectLoginLog(t, db, away, true, "邮箱验证通过")
	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/auth/profile", token, ""); status != http.StatusOK {
		t.Fatalf("profile status = %d", status)
	}
	expectFailedFrom(t, r, away, verifyURL, verifyBody(ticket, code), "已失效")
	// 验证通过后该地点成为常用地点
	if resp := callFrom(t, r, away, "/api/v1/auth/login", adminCredentials); resp["token"] == nil {
		t.Fatalf("login from verified ip resp = %v", resp)
	}

	// 验证码错误计入登录失败，连续3次后该IP被封禁
	mr.FastForward(time.Minute)
	ticket, code = startVerify(t, r, smtp, other)
	for i := 0; i < 3; i++ {
		expectFailedFrom(t, r, other, verifyURL, verifyBody(ticket, wrong), "验证码错误")
	}
	req := httptest.NewRequest(http.MethodPost, verifyURL, strings.NewReader(verifyBody(ticket, code)))
	req.RemoteAddr = other + ":1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("verify from banned ip status = %d, body = %s", w.Code, w.Body.String())
	}
	mr.FastForward(time.Hour)

	// 同一归属地（此处为内网）视为常用地点
	ticket, code = startVerify(t, r, smtp, "10.0.0.1")
	callFrom(t, r, "10.0.0.1", verifyURL, verifyBody(ticket, code))
	if resp := callFrom(t, r, "10.0.0.2", "/api/v1/auth/login", adminCredentials); resp["token"] == nil {
		t.Fatalf("login from same region resp = %v", resp)
	}

	// 凭据只能由发起登录的IP使用；新发起的验证使旧凭据失效
	mr.FastForward(time.Minute)
	ticket, code = startVerify(t, r, smtp, other)
	expectFailedFrom(t, r, away, verifyURL, verifyBody(ticket, code), "已失效")
	mr.FastForward(time.Minute)
	oldTicket, oldCode := startVerify(t, r, smtp, other)
	mr.FastForward(time.Minute)
	ticket, code = startVerify(t, r, smtp, other)
	expectFailedFrom(t, r, other, verifyURL, verifyBody(oldTicket, oldCode), "已失效")

	// 验证期间密码被重置等导致会话版本变化时拒绝登录
	if err := db.Model(&model.User{}).Where("id = ?", 1).Update("session_version", gorm.Expr("session_version + 1")).Error; err != nil {
		t.Fatal(err)
	}
	expectFailedFrom(t, r, other, verifyURL, verifyBody(ticket, code), "账号状态已变化")

	// 邮件发送失败时拒绝登录，且不占用冷却时间
	mr.FastForward(time.Minute)
	if err := db.Model(&model.User{}).Where("id = ?", 1).Update("email", "reject@example.com").Error; err != nil {
		t.Fatal(err)
	}
	expectFailedFrom(t, r, other, "/api/v1/auth/login", adminCredentials, "验证码发送失败")
	expectLoginLog(t, db, other, false, "发送失败")
	expectFailedFrom(t, r, other, "/api/v1/auth/login", adminCredentials, "验证码发送失败")
}

func TestMaskEmail(t *testing.T) {
	for in, want := range map[string]string{
		"admin@example.com": "a***@example.com",
		"张三@example.com":    "张***@example.com",
		"bad":               "***",
	} {
		if got := maskEmail(in); got != want {
			t.Errorf("maskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}
