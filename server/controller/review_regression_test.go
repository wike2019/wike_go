package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wike2019/server/model"
	"github.com/wike2019/wike_core/kernel"
	"github.com/xuri/excelize/v2"
)

func TestCredentialLogRedaction(t *testing.T) {
	for _, key := range []string{"apiKey", "API_KEY", "api-key", "Authorization", "credential", "accessToken", "password"} {
		got := formatLogBody([]byte(fmt.Sprintf(`{"nested":[{"%s":"review-credential"}],"name":"visible"}`, key)))
		if strings.Contains(got, "review-credential") || !strings.Contains(got, maskedLogValue) || !strings.Contains(got, "visible") {
			t.Fatalf("key %s: %s", key, got)
		}
	}
}

func TestSettingsLogsOmitBodiesAndProtectHistoricalDetails(t *testing.T) {
	r, db := newOperationLogRouter(t)
	kernel.BuildController(r, NewSettingController(&kernel.CoreDb{DB: db}), nil)
	_, resp := doAs(t, r, 1, http.MethodPut, "/api/v1/settings/ai", `{"chat":{"baseUrl":"https://example.com/v1","model":"test","apiKey":"review-credential"}}`)
	expectCode(t, resp, 200, "")
	var setting model.Setting
	if err := db.First(&setting, "key = ?", model.SettingAI).Error; err != nil || !strings.Contains(setting.Value, "review-credential") {
		t.Fatalf("logging consumed the settings request: %v", err)
	}
	var row model.OperationLog
	if err := db.Last(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Request != settingLogBody || row.Response != settingLogBody {
		t.Fatalf("settings body recorded: %+v", row)
	}
	// 历史正文可能已经截断为无效 JSON；配置接口仍不得返回其中的凭据。
	row.ID = 0
	row.Request, row.Response = `{"chat":{"apiKey":"review-credential`, `{"apiKey":"review-credential"}`
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	detail := getAs[model.OperationLog](t, r, fmt.Sprintf("/api/v1/operation-logs/%d", row.ID))
	if detail.Request != settingLogBody || detail.Response != settingLogBody {
		t.Fatalf("historical credentials exposed: %+v", detail)
	}
}

func TestRegeneratePreservesAnswerUntilSuccessfulCommit(t *testing.T) {
	for _, scenario := range []string{"invalid_json", "unavailable_kb", "http_error", "partial_error", "early_eof", "empty", "save_error", "success"} {
		t.Run(scenario, func(t *testing.T) {
			r, db := newAIChatRouter(t)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				body, _ := io.ReadAll(req.Body)
				if strings.Contains(string(body), "valuable old answer") {
					t.Error("old answer was included in regeneration prompt")
				}
				if scenario == "http_error" {
					w.WriteHeader(503)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if scenario != "empty" {
					_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"new answer\"}}]}\n\n")
				}
				if scenario == "partial_error" {
					_, _ = io.WriteString(w, "data: {\"error\":{\"message\":\"upstream failed\"}}\n\n")
					return
				}
				if scenario == "early_eof" {
					return
				}
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			t.Cleanup(upstream.Close)
			saveChatModel(t, db, upstream.URL)
			session := model.ChatSession{UserID: 1, Title: "test"}
			if err := db.Create(&session).Error; err != nil {
				t.Fatal(err)
			}
			original := []model.ChatMessage{
				{SessionID: session.ID, Role: model.ChatRoleUser, Content: "question", WebSearch: true},
				{SessionID: session.ID, Role: model.ChatRoleAssistant, Content: "valuable old answer"},
			}
			if err := db.Create(&original).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "save_error" {
				if err := db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_question_update BEFORE UPDATE ON chat_messages WHEN OLD.id = %d BEGIN SELECT RAISE(ABORT, 'save failed'); END`, original[0].ID)).Error; err != nil {
					t.Fatal(err)
				}
			}
			body := `{}`
			if scenario == "invalid_json" {
				body = `{`
			}
			if scenario == "unavailable_kb" {
				body = `{"kbId":999}`
			}
			_, raw := chatCall(t, r, 1, http.MethodPost, fmt.Sprintf("/api/v1/ai-chats/%d/regenerate", session.ID), body)
			var messages []model.ChatMessage
			if err := db.Where("session_id = ?", session.ID).Order("id").Find(&messages).Error; err != nil {
				t.Fatal(err)
			}
			if len(messages) != 2 {
				t.Fatalf("messages lost or duplicated: %+v; response=%s", messages, raw)
			}
			if scenario == "success" {
				if messages[1].Content != "new answer" || messages[1].ID == original[1].ID || messages[0].WebSearch || !strings.Contains(string(raw), "event: done") {
					t.Fatalf("replacement failed: %+v; %s", messages, raw)
				}
			} else if messages[1].ID != original[1].ID || messages[1].Content != original[1].Content || !messages[0].WebSearch {
				t.Fatalf("failed regeneration modified original conversation: %+v; %s", messages, raw)
			}
		})
	}
}

func TestCancelledRegenerationPreservesAnswer(t *testing.T) {
	r, db := newAIChatRouter(t)
	started := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		close(started)
		<-req.Context().Done()
	}))
	t.Cleanup(upstream.Close)
	saveChatModel(t, db, upstream.URL)
	session := model.ChatSession{UserID: 1, Title: "test"}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	messages := []model.ChatMessage{{SessionID: session.ID, Role: model.ChatRoleUser, Content: "ask"}, {SessionID: session.ID, Role: model.ChatRoleAssistant, Content: "original"}}
	if err := db.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/ai-chats/%d/regenerate", session.ID), strings.NewReader(`{}`)).WithContext(ctx)
	req.Header.Set("X-User-Id", "1")
	done := make(chan struct{})
	go func() { defer close(done); r.ServeHTTP(httptest.NewRecorder(), req) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("regeneration did not stop")
	}
	var after []model.ChatMessage
	if err := db.Where("session_id = ?", session.ID).Order("id").Find(&after).Error; err != nil {
		t.Fatal(err)
	}
	if len(after) != 2 || after[1].ID != messages[1].ID || after[1].Content != "original" {
		t.Fatalf("cancel lost original: %+v", after)
	}
}

// 在真实 TCP 连接上延迟首次写入，覆盖 ResponseRecorder 无法模拟的服务器写超时。
type delayedHTTPWriter struct {
	http.ResponseWriter
	once sync.Once
}

func (w *delayedHTTPWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *delayedHTTPWriter) Write(b []byte) (int, error) {
	w.once.Do(func() { time.Sleep(120 * time.Millisecond) })
	return w.ResponseWriter.Write(b)
}

func TestSQLResponsesOutliveDefaultWriteTimeout(t *testing.T) {
	r, db := newSqlTemplateRouter(t, 0)
	tpl := model.SqlTemplate{Name: "test", SQL: "SELECT 1 AS value"}
	if err := db.Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeHTTP(&delayedHTTPWriter{ResponseWriter: w}, req)
	}))
	srv.Config.WriteTimeout = 40 * time.Millisecond
	srv.Start()
	t.Cleanup(srv.Close)
	client := &http.Client{Timeout: 3 * time.Second}
	for _, action := range []string{"preview", "export", "columns"} {
		path, body := fmt.Sprintf("/api/v1/sql-templates/%d/%s", tpl.ID, action), `{}`
		if action == "columns" {
			path, body = "/api/v1/sql-templates/columns", `{"sql":"SELECT 1 AS value"}`
		}
		resp, err := client.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("%s lost response at server write deadline: %v", action, err)
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %d %v", action, resp.StatusCode, err)
		}
		if action == "export" {
			file, err := excelize.OpenReader(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("invalid xlsx: %v", err)
			}
			file.Close()
		} else if !bytes.Contains(raw, []byte("value")) {
			t.Fatalf("%s: %s", action, raw)
		}
	}
}
