package kernel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wike2019/wike_core/model"
	"go.uber.org/zap"
)

func TestParseWebhookHeaders(t *testing.T) {
	h, err := ParseWebhookHeaders("X-Token:  abc \n\n  Accept: text/plain\nX-Empty:\nx-token: def")
	if err != nil || h.Get("Accept") != "text/plain" || h.Get("X-Empty") != "" ||
		strings.Join(h.Values("X-Token"), ",") != "abc,def" {
		t.Fatalf("headers = %v, err = %v", h, err)
	}
	for _, text := range []string{"no colon", ": value", "Bad Name: v"} {
		if _, err := ParseWebhookHeaders(text); err == nil {
			t.Errorf("ParseWebhookHeaders(%q) should fail", text)
		}
	}
}

func TestRunWebhook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/text":
			w.Write([]byte(req.Header.Get("Content-Type")))
		case "/big":
			w.Write([]byte(strings.Repeat("a", MaxScriptOutput+10)))
		case "/slow":
			time.Sleep(time.Second)
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, req)
		}
	}))
	defer srv.Close()

	out, err := RunWebhook("POST", srv.URL+"/text", "Content-Type: text/plain", "hi", 0)
	if err != nil || out != "HTTP/1.1 200 OK\n\ntext/plain" {
		t.Fatalf("custom content type: out = %q, err = %v", out, err)
	}
	if out, err = RunWebhook("DELETE", srv.URL+"/empty", "", "", 0); err != nil || out != "HTTP/1.1 204 No Content" {
		t.Fatalf("empty body: out = %q, err = %v", out, err)
	}
	out, err = RunWebhook("GET", srv.URL+"/missing", "", "", 0)
	if err == nil || err.Error() != "响应状态码 404" || !strings.HasPrefix(out, "HTTP/1.1 404 Not Found\n\n404 page not found") {
		t.Fatalf("not found: out = %q, err = %v", out, err)
	}
	if out, err = RunWebhook("GET", srv.URL+"/big", "", "", 0); err != nil || !strings.HasSuffix(out, "已截断）") {
		t.Fatalf("big: len = %d, err = %v", len(out), err)
	}
	if _, err = RunWebhook("GET", srv.URL+"/slow", "", "", 200*time.Millisecond); err == nil || err.Error() != "请求超时（超过 200ms）" {
		t.Fatalf("slow: err = %v", err)
	}
	if _, err = RunWebhook("TRACE", srv.URL, "", "", 0); err == nil {
		t.Fatal("method outside the whitelist should be rejected")
	}
	if _, err = RunWebhook("GET", "file:///etc/passwd", "", "", 0); err == nil {
		t.Fatal("non-http url should be rejected")
	}
}

func TestDefaultCronWebhookJobs(t *testing.T) {
	chdirWithDBDir(t)
	db := InitDb().DB
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	hook := model.CronJob{Name: "hook", Type: model.CronJobTypeWebhook, Method: "GET", URL: srv.URL, Timeout: 5, Cron: "@every 1s", Enabled: true}
	db.Create(&hook)

	c := NewDefaultCron()
	if err := c.Load(db, zap.NewNop(), nil); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&model.CronJob{}).Where("type = ?", model.CronJobTypeWebhook).Count(&count)
	if count != 1 {
		t.Fatalf("webhook jobs should survive Load, got %d", count)
	}
	if err := c.Load(db, zap.NewNop(), []*model.CronJob{{Name: "hook", Cron: "@daily", Fn: func() {}}}); err == nil {
		t.Fatal("registering a func job with a webhook job's name should fail")
	}

	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	var scheduled model.CronJobLog
	waitFor(t, "scheduled webhook log", func() bool {
		return db.Where("job_id = ? AND manual = ?", hook.ID, false).First(&scheduled).Error == nil
	})
	if !scheduled.Success || scheduled.Output != "HTTP/1.1 200 OK\n\nok" {
		t.Fatalf("scheduled log = %+v", scheduled)
	}
}
