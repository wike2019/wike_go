package mailer

import (
	"encoding/base64"
	"io"
	"mime"
	"net"
	"net/mail"
	"strings"
	"testing"

	"github.com/wike2019/server/mailer/mailertest"
	"github.com/wike2019/server/model"
)

func configFor(s *mailertest.Server) model.MailConfig {
	return model.MailConfig{
		Host: s.Host, Port: s.Port, Encryption: model.MailEncryptionNone,
		From: "noreply@example.com", FromName: "系统通知", Password: "secret",
	}
}

func TestSend(t *testing.T) {
	for _, mech := range []string{"PLAIN", "LOGIN"} {
		t.Run(mech, func(t *testing.T) {
			s := mailertest.NewServer(t, mech)
			s.Password = "secret"
			cfg := configFor(s)
			if mech == "LOGIN" {
				cfg.Username = "account"
			}
			if err := Send(cfg, []string{"a@example.com", "b@example.com"}, "测试标题\r\nBcc: x@evil.com", "<p>你好</p>"); err != nil {
				t.Fatal(err)
			}
			msgs := s.Messages()
			if len(msgs) != 1 {
				t.Fatalf("messages = %+v", msgs)
			}
			got := msgs[0]
			if got.Username != cfg.LoginName() || got.Password != "secret" || got.From != cfg.From ||
				strings.Join(got.To, ",") != "a@example.com,b@example.com" {
				t.Fatalf("message = %+v", got)
			}

			parsed, err := mail.ReadMessage(strings.NewReader(got.Data))
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Header.Get("Bcc") != "" {
				t.Fatal("header injection through subject")
			}
			subject, _ := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject"))
			from, _ := parsed.Header.AddressList("From")
			if subject != "测试标题\r\nBcc: x@evil.com" || len(from) != 1 || from[0].Name != "系统通知" {
				t.Fatalf("subject = %q, from = %v", subject, from)
			}
			body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, parsed.Body))
			if err != nil {
				t.Fatal(err)
			}
			if string(body) != "<p>你好</p>" {
				t.Fatalf("body = %q", body)
			}
		})
	}
}

func TestSendErrors(t *testing.T) {
	s := mailertest.NewServer(t, "PLAIN")
	s.Password = "secret"
	cfg := configFor(s)

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	cases := []struct {
		name   string
		modify func(*model.MailConfig)
		to     []string
		want   string
	}{
		{"未配置", func(c *model.MailConfig) { c.Host = "" }, []string{"a@example.com"}, "未配置发件邮箱"},
		{"无收件人", func(*model.MailConfig) {}, nil, "收件人不能为空"},
		{"收件人格式", func(*model.MailConfig) {}, []string{"a@example.com>\r\nX: y"}, "邮箱地址格式错误"},
		{"连接失败", func(c *model.MailConfig) { c.Port = closedPort }, []string{"a@example.com"}, "连接SMTP服务器失败"},
		{"密码错误", func(c *model.MailConfig) { c.Password = "bad" }, []string{"a@example.com"}, "登录失败"},
		{"不支持STARTTLS", func(c *model.MailConfig) { c.Encryption = model.MailEncryptionStartTLS }, []string{"a@example.com"}, "不支持STARTTLS"},
		{"收件人被拒", func(*model.MailConfig) {}, []string{"reject@example.com"}, "被拒绝"},
	}
	for _, tc := range cases {
		c := cfg
		tc.modify(&c)
		if err := Send(c, tc.to, "s", "b"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want contains %q", tc.name, err, tc.want)
		}
	}
	if len(s.Messages()) != 0 {
		t.Fatalf("no message should be delivered: %+v", s.Messages())
	}

	noAuth := mailertest.NewServer(t, "CRAM-MD5")
	if err := Send(configFor(noAuth), []string{"a@example.com"}, "s", "b"); err == nil || !strings.Contains(err.Error(), "PLAIN 或 LOGIN") {
		t.Errorf("unsupported auth err = %v", err)
	}
}
