package mailer

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"strings"
	"time"

	"github.com/wike2019/server/model"
)

// Attachment 为邮件附件，ContentType 为空时按 application/octet-stream 发送
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// Message 为一封同时带纯文本和 HTML 的邮件；Bcc 只用于投递，不写入邮件头
type Message struct {
	To, Cc, Bcc []string
	Subject     string
	Text        string
	HTML        string
	Attachments []Attachment
}

// Result 为单个收件人的投递结果，Err 为 nil 表示 SMTP 服务器已接收
type Result struct {
	Addr string
	Err  error
}

// SendMessage 在一次 SMTP 会话中投递给全部收件人：被服务器拒绝的收件人记为失败，其余收件人照常投递。
// 返回的结果与 To、Cc、Bcc 依次对应；error 不为 nil 表示没有任何收件人投递成功
func SendMessage(cfg model.MailConfig, msg Message) ([]Result, error) {
	rcpts := make([]string, 0, len(msg.To)+len(msg.Cc)+len(msg.Bcc))
	rcpts = append(append(append(rcpts, msg.To...), msg.Cc...), msg.Bcc...)
	results := make([]Result, len(rcpts))
	for i, addr := range rcpts {
		results[i].Addr = addr
	}
	failAll := func(err error) ([]Result, error) {
		for i := range results {
			if results[i].Err == nil {
				results[i].Err = err
			}
		}
		return results, err
	}
	if !cfg.Configured() {
		return failAll(errors.New("未配置发件邮箱"))
	}
	if len(msg.To) == 0 {
		return failAll(errors.New("收件人不能为空"))
	}
	data, err := buildMIME(cfg, msg, time.Now())
	if err != nil {
		return failAll(err)
	}

	// 基础超时之外，按每个收件人 0.25 秒、正文每 64KB 1 秒放宽，避免大附件或收件人较多时被截断
	timeout := Timeout + time.Duration(len(rcpts))*time.Second/4 + time.Duration(len(data)/(64<<10))*time.Second
	c, err := dial(cfg, time.Now().Add(timeout))
	if err != nil {
		return failAll(err)
	}
	defer c.Close()
	accepted := 0
	for i, addr := range rcpts {
		if err := c.Rcpt(addr); err != nil {
			results[i].Err = fmt.Errorf("收件人被拒绝：%w", err)
			continue
		}
		accepted++
	}
	if accepted == 0 {
		return results, errors.New("全部收件人被服务器拒绝")
	}
	if err := writeData(c, data); err != nil {
		return failAll(err)
	}
	_ = c.Quit()
	return results, nil
}

// buildMIME 生成 multipart/alternative（纯文本 + HTML）邮件，有附件时外层为 multipart/mixed；头部按 RFC 2047 编码，正文 base64 编码
func buildMIME(cfg model.MailConfig, msg Message, now time.Time) ([]byte, error) {
	for _, addr := range append(append(append([]string{cfg.From}, msg.To...), msg.Cc...), msg.Bcc...) {
		if !model.ValidMailAddress(addr) {
			return nil, fmt.Errorf("邮箱地址格式错误：%s", addr)
		}
	}
	var buf bytes.Buffer
	header := func(k, v string) { fmt.Fprintf(&buf, "%s: %s\r\n", k, v) }
	header("From", (&mail.Address{Name: cfg.FromName, Address: cfg.From}).String())
	header("To", strings.Join(msg.To, ", "))
	if len(msg.Cc) > 0 {
		header("Cc", strings.Join(msg.Cc, ", "))
	}
	header("Subject", mime.BEncoding.Encode("UTF-8", msg.Subject))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", messageID(cfg.From))
	header("MIME-Version", "1.0")

	alternative := func(w *multipart.Writer) error {
		if err := writePart(w, "text/plain; charset=UTF-8", nil, []byte(msg.Text)); err != nil {
			return err
		}
		if msg.HTML == "" {
			return nil
		}
		return writePart(w, "text/html; charset=UTF-8", nil, []byte(msg.HTML))
	}

	if len(msg.Attachments) == 0 {
		w := multipart.NewWriter(&buf)
		header("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": w.Boundary()}))
		buf.WriteString("\r\n")
		if err := alternative(w); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}

	mixed := multipart.NewWriter(&buf)
	header("Content-Type", mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": mixed.Boundary()}))
	buf.WriteString("\r\n")
	var alt bytes.Buffer
	altWriter := multipart.NewWriter(&alt)
	if err := alternative(altWriter); err != nil {
		return nil, err
	}
	if err := altWriter.Close(); err != nil {
		return nil, err
	}
	part, err := mixed.CreatePart(textproto.MIMEHeader{
		"Content-Type": {mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": altWriter.Boundary()})},
	})
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(alt.Bytes()); err != nil {
		return nil, err
	}
	for _, a := range msg.Attachments {
		name := attachmentName(a.Name)
		contentType := a.ContentType
		if _, _, err := mime.ParseMediaType(contentType); err != nil || strings.ContainsAny(contentType, "\r\n") {
			contentType = "application/octet-stream"
		}
		mediaType, _, _ := mime.ParseMediaType(contentType)
		extra := textproto.MIMEHeader{
			"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
		}
		// 部分老旧客户端只认 Content-Type 中 RFC 2047 编码的 name 参数
		ct := mediaType + `; name="` + mime.BEncoding.Encode("UTF-8", name) + `"`
		if err := writePart(mixed, ct, extra, a.Data); err != nil {
			return nil, err
		}
	}
	if err := mixed.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writePart(w *multipart.Writer, contentType string, extra textproto.MIMEHeader, data []byte) error {
	h := textproto.MIMEHeader{"Content-Type": {contentType}, "Content-Transfer-Encoding": {"base64"}}
	for k, v := range extra {
		h[k] = v
	}
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	var body strings.Builder
	for len(encoded) > 76 {
		body.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	body.WriteString(encoded + "\r\n")
	_, err = part.Write([]byte(body.String()))
	return err
}

// attachmentName 去掉路径、控制字符和引号，避免破坏邮件头
func attachmentName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return -1
		}
		return r
	}, name)
	if strings.TrimSpace(name) == "" {
		return "attachment"
	}
	return name
}

func messageID(from string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	domain := "localhost"
	if i := strings.LastIndexByte(from, '@'); i >= 0 {
		domain = from[i+1:]
	}
	return "<" + hex.EncodeToString(b) + "." + fmt.Sprint(time.Now().UnixNano()) + "@" + domain + ">"
}
