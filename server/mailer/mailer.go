package mailer

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wike2019/server/model"
)

// Timeout 为一次发送（含连接、认证、投递）的总时长上限
var Timeout = 12 * time.Second

// Send 通过发件邮箱发送一封 HTML 邮件，to 需为已校验的邮箱地址
func Send(cfg model.MailConfig, to []string, subject, html string) error {
	if !cfg.Configured() {
		return errors.New("未配置发件邮箱")
	}
	if len(to) == 0 {
		return errors.New("收件人不能为空")
	}
	msg, err := buildMessage(cfg, to, subject, html)
	if err != nil {
		return err
	}
	c, err := dial(cfg, time.Now().Add(Timeout))
	if err != nil {
		return err
	}
	defer c.Close()
	for _, addr := range to {
		if err := c.Rcpt(addr); err != nil {
			return fmt.Errorf("收件人 %s 被拒绝：%w", addr, err)
		}
	}
	if err := writeData(c, msg); err != nil {
		return err
	}
	return c.Quit()
}

// dial 连接、加密并登录 SMTP 服务器，成功时已发出 MAIL FROM
func dial(cfg model.MailConfig, deadline time.Time) (*smtp.Client, error) {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := &net.Dialer{Deadline: deadline}
	tlsConfig := &tls.Config{ServerName: cfg.Host}
	var conn net.Conn
	var err error
	if cfg.Encryption == model.MailEncryptionSSL {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("连接SMTP服务器失败：%w", err)
	}
	_ = conn.SetDeadline(deadline)
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("连接SMTP服务器失败：%w", err)
	}
	fail := func(err error) (*smtp.Client, error) {
		c.Close()
		return nil, err
	}
	if cfg.Encryption == model.MailEncryptionStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fail(errors.New("SMTP服务器不支持STARTTLS，请更换加密方式"))
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return fail(fmt.Errorf("STARTTLS失败：%w", err))
		}
	}
	if ok, _ := c.Extension("AUTH"); ok && cfg.Password != "" {
		if err := c.Auth(&auth{username: cfg.LoginName(), password: cfg.Password}); err != nil {
			return fail(fmt.Errorf("登录失败，请检查账号和密码（授权码）：%w", err))
		}
	}
	if err := c.Mail(cfg.From); err != nil {
		return fail(fmt.Errorf("发件人被拒绝：%w", err))
	}
	return c, nil
}

func writeData(c *smtp.Client, msg []byte) error {
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("发送失败：%w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("发送失败：%w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("发送失败：%w", err)
	}
	return nil
}

// buildMessage 生成邮件原文，标题和发件人名称按 RFC 2047 编码，正文 base64 编码，避免头部注入
func buildMessage(cfg model.MailConfig, to []string, subject, html string) ([]byte, error) {
	for _, addr := range append([]string{cfg.From}, to...) {
		if !model.ValidMailAddress(addr) {
			return nil, fmt.Errorf("邮箱地址格式错误：%s", addr)
		}
	}
	var buf bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&buf, "%s: %s\r\n", k, v) }
	header("From", (&mail.Address{Name: cfg.FromName, Address: cfg.From}).String())
	header("To", strings.Join(to, ", "))
	header("Subject", mime.BEncoding.Encode("UTF-8", subject))
	header("Date", time.Now().Format(time.RFC1123Z))
	header("MIME-Version", "1.0")
	header("Content-Type", "text/html; charset=UTF-8")
	header("Content-Transfer-Encoding", "base64")
	buf.WriteString("\r\n")
	body := base64.StdEncoding.EncodeToString([]byte(html))
	for len(body) > 76 {
		buf.WriteString(body[:76] + "\r\n")
		body = body[76:]
	}
	buf.WriteString(body + "\r\n")
	return buf.Bytes(), nil
}

// auth 按服务器支持的方式选择 PLAIN 或 LOGIN 认证。与 smtp.PlainAuth 不同，它允许在未加密连接上认证，
// 是否加密由配置的加密方式决定
type auth struct {
	username, password string
	mechanism          string
}

func (a *auth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	switch {
	case slices.Contains(server.Auth, "PLAIN"):
		a.mechanism = "PLAIN"
		return a.mechanism, []byte("\x00" + a.username + "\x00" + a.password), nil
	case slices.Contains(server.Auth, "LOGIN"):
		a.mechanism = "LOGIN"
		return a.mechanism, nil, nil
	}
	return "", nil, fmt.Errorf("服务器不支持 PLAIN 或 LOGIN 认证（支持：%s）", strings.Join(server.Auth, " "))
}

func (a *auth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if a.mechanism == "LOGIN" {
		switch strings.ToLower(strings.TrimSpace(string(fromServer))) {
		case "username:":
			return []byte(a.username), nil
		case "password:":
			return []byte(a.password), nil
		}
	}
	return nil, fmt.Errorf("意外的服务器认证响应：%s", fromServer)
}
