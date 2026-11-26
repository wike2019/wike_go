package mailer

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"github.com/wike2019/server/mailer/mailertest"
)

type mimePart struct {
	contentType string
	filename    string
	body        string
}

// readParts 递归展开 multipart，返回全部叶子节点
func readParts(t *testing.T, contentType string, body io.Reader) []mimePart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(mediaType, "multipart/") {
		t.Fatalf("not multipart: %s", contentType)
	}
	var out []mimePart
	r := multipart.NewReader(body, params["boundary"])
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		ct := p.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/") {
			out = append(out, readParts(t, ct, p)...)
			continue
		}
		data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, mimePart{contentType: ct, filename: p.FileName(), body: string(data)})
	}
}

func TestSendMessage(t *testing.T) {
	s := mailertest.NewServer(t, "PLAIN")
	s.Password = "secret"
	results, err := SendMessage(configFor(s), Message{
		To: []string{"a@example.com"}, Cc: []string{"b@example.com"}, Bcc: []string{"hidden@example.com", "reject@example.com"},
		Subject: "周报", Text: "纯文本", HTML: "<p>你好</p>",
		Attachments: []Attachment{{Name: "../报告\r\n.txt", ContentType: "text/plain", Data: []byte("附件内容")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 || results[0].Err != nil || results[2].Err != nil || results[3].Err == nil || !strings.Contains(results[3].Err.Error(), "被拒绝") {
		t.Fatalf("results = %+v", results)
	}
	msgs := s.Messages()
	if len(msgs) != 1 || strings.Join(msgs[0].To, ",") != "a@example.com,b@example.com,hidden@example.com" {
		t.Fatalf("messages = %+v", msgs)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(msgs[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header.Get("Bcc") != "" || strings.Contains(msgs[0].Data, "hidden@example.com") {
		t.Fatal("bcc leaked into message")
	}
	if parsed.Header.Get("Cc") != "b@example.com" || parsed.Header.Get("To") != "a@example.com" || parsed.Header.Get("Message-ID") == "" {
		t.Fatalf("header = %v", parsed.Header)
	}
	parts := readParts(t, parsed.Header.Get("Content-Type"), parsed.Body)
	if len(parts) != 3 {
		t.Fatalf("parts = %+v", parts)
	}
	if !strings.HasPrefix(parts[0].contentType, "text/plain") || parts[0].body != "纯文本" ||
		!strings.HasPrefix(parts[1].contentType, "text/html") || parts[1].body != "<p>你好</p>" {
		t.Fatalf("alternative parts = %+v", parts[:2])
	}
	if parts[2].filename != "报告.txt" || parts[2].body != "附件内容" {
		t.Fatalf("attachment = %+v", parts[2])
	}
}

func TestSendMessageFailures(t *testing.T) {
	s := mailertest.NewServer(t, "PLAIN")
	s.Password = "secret"
	cfg := configFor(s)
	results, err := SendMessage(cfg, Message{To: []string{"reject1@example.com"}, Cc: []string{"reject2@example.com"}, Subject: "s", Text: "t"})
	if err == nil || len(results) != 2 || results[0].Err == nil || results[1].Err == nil {
		t.Fatalf("all rejected: %v %+v", err, results)
	}
	cfg.Password = "bad"
	results, err = SendMessage(cfg, Message{To: []string{"a@example.com"}, Bcc: []string{"b@example.com"}, Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "登录失败") || results[1].Err == nil {
		t.Fatalf("auth failure: %v %+v", err, results)
	}
	if len(s.Messages()) != 0 {
		t.Fatalf("nothing should be delivered: %+v", s.Messages())
	}
}

func TestSanitizeHTML(t *testing.T) {
	got := SanitizeHTML(`<script>alert(1)</script><p style="color:red;position:fixed" onclick="x()">hi</p>` +
		`<a href="javascript:alert(1)">bad</a><a href="https://example.com">ok</a><img src="x" onerror="alert(1)">` +
		`<table width="100%" border="1"><tr><td bgcolor="#eee" style="padding:4px">c</td></tr></table><iframe src="https://x"></iframe>`)
	for _, bad := range []string{"<script", "alert(1)</script>", "onclick", "javascript:", "onerror", "position", "<iframe"} {
		if strings.Contains(got, bad) {
			t.Errorf("sanitized html contains %q: %s", bad, got)
		}
	}
	for _, keep := range []string{`style="color: red"`, `href="https://example.com"`, `width="100%"`, `bgcolor="#eee"`, `padding: 4px`} {
		if !strings.Contains(got, keep) {
			t.Errorf("sanitized html lost %q: %s", keep, got)
		}
	}
}

func TestRenderMarkdown(t *testing.T) {
	got := RenderMarkdown("# 标题\n\n第一行\n第二行\n\n[危险](javascript:alert(1)) [官网](https://example.com)\n\n<b onclick=x>raw</b>\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```\ncode\n```")
	for _, want := range []string{`<h1 style="font-size:24px`, "第一行<br", `<th style=`, `<pre style=`, `href="https://example.com"`} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered markdown lacks %q: %s", want, got)
		}
	}
	for _, bad := range []string{"javascript:", "onclick", "<b "} {
		if strings.Contains(got, bad) {
			t.Errorf("rendered markdown contains %q: %s", bad, got)
		}
	}
}

func TestHTMLToText(t *testing.T) {
	got := HTMLToText(Document(`<h1>标题</h1><p>你好，<a href="https://example.com/x">详情</a> 与 <a href="https://example.com">https://example.com</a></p>` +
		`<ul><li>一</li><li>二</li></ul><script>bad()</script>` + "<pre>a  b\nc</pre>"))
	want := "标题\n\n你好，详情 (https://example.com/x) 与 https://example.com\n\n- 一\n- 二\n\na  b\nc"
	if got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
}
