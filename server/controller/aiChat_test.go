package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/wike2019/wike_core/kernel"
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
	"github.com/wike2019/server/search"
)

func newAIChatRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "chat.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(operatorFromHeader())
	kernel.BuildController(r, NewAIChatController(&kernel.CoreDb{DB: db}, nil, nil), nil)
	return r, db
}

func chatCall(t *testing.T, r *gin.Engine, uid uint, method, url, body string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	if uid != 0 {
		req.Header.Set("X-User-Id", strconv.Itoa(int(uid)))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

func chatJSON[T any](t *testing.T, r *gin.Engine, uid uint, method, url, body string) T {
	t.Helper()
	status, raw := chatCall(t, r, uid, method, url, body)
	if status != http.StatusOK {
		t.Fatalf("%s %s status = %d, body = %s", method, url, status, raw)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s %s invalid json %s", method, url, raw)
	}
	return out
}

func chatCode(t *testing.T, r *gin.Engine, uid uint, method, url, body string) map[string]any {
	t.Helper()
	return chatJSON[map[string]any](t, r, uid, method, url, body)
}

func sseData(t *testing.T, raw []byte, event string) map[string]any {
	t.Helper()
	for block := range strings.SplitSeq(string(raw), "\n\n") {
		if !strings.Contains(block, "event: "+event) {
			continue
		}
		for line := range strings.SplitSeq(block, "\n") {
			if rest, ok := strings.CutPrefix(line, "data: "); ok {
				var data map[string]any
				if err := json.Unmarshal([]byte(rest), &data); err != nil {
					t.Fatalf("event %s data %s", event, rest)
				}
				return data
			}
		}
	}
	t.Fatalf("missing event %s in %s", event, raw)
	return nil
}

func saveChatModel(t *testing.T, db *gorm.DB, base string) {
	t.Helper()
	raw, err := json.Marshal(model.AIConfig{Chat: model.AIModelConfig{BaseURL: base, APIKey: "sk-test", Model: "deepseek-chat"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Setting{Key: model.SettingAI, Value: string(raw)}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestChatTitleAndHistory(t *testing.T) {
	if chatTitle("  你好\n世界  ") != "你好 世界" {
		t.Fatalf("title = %q", chatTitle("  你好\n世界  "))
	}
	long := strings.Repeat("字", 30)
	if chatTitle(long) != strings.Repeat("字", autoTitleRunes)+"…" {
		t.Fatalf("long title = %q", chatTitle(long))
	}
	history := []model.ChatMessage{{Role: model.ChatRoleUser, Content: strings.Repeat("问", maxHistoryRunes)}}
	for range 3 {
		history = append(history,
			model.ChatMessage{Role: model.ChatRoleAssistant, Content: "答"},
			model.ChatMessage{Role: model.ChatRoleUser, Content: "继续"},
		)
	}
	msgs := buildChatMessages(history)
	if msgs[0].Role != "system" || msgs[len(msgs)-1].Content != "继续" {
		t.Fatalf("history = %+v", msgs)
	}
	if len(msgs) >= len(history)+1 {
		t.Fatalf("history was not trimmed: %d", len(msgs))
	}
}

func TestAIChat(t *testing.T) {
	r, db := newAIChatRouter(t)
	expectCode(t, chatCode(t, r, 0, http.MethodGet, "/api/v1/ai-chats/meta", ""), 401, "请先登录")
	meta := chatJSON[map[string]any](t, r, 1, http.MethodGet, "/api/v1/ai-chats/meta", "")
	if meta["configured"] != false || meta["model"] != "" {
		t.Fatalf("meta = %v", meta)
	}
	expectCode(t, chatCode(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"content":"你好"}`), 400, "请先在系统配置中启用查询模型")

	var requests [][]byte
	var mu sync.Mutex
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(release) }) }
	t.Cleanup(stop)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided"}}`))
			return
		}
		raw, _ := io.ReadAll(req.Body)
		mu.Lock()
		requests = append(requests, raw)
		mu.Unlock()
		if strings.Contains(string(raw), "等一下") {
			close(started)
			<-release
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"想\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"好的\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	t.Cleanup(srv.Close)
	saveChatModel(t, db, srv.URL+"/v1")
	meta = chatJSON[map[string]any](t, r, 1, http.MethodGet, "/api/v1/ai-chats/meta", "")
	if meta["configured"] != true || meta["model"] != "deepseek-chat" {
		t.Fatalf("meta = %v", meta)
	}

	expectCode(t, chatCode(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"content":" "}`), 400, "请输入内容")
	expectCode(t, chatCode(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"content":"`+strings.Repeat("字", maxChatInputRunes+1)+`"}`), 400, "不能超过")

	status, raw := chatCall(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"content":"帮我写一首关于春天的短诗"}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d %s", status, raw)
	}
	sessionEvent := sseData(t, raw, "session")
	sessionID := int(sessionEvent["id"].(float64))
	if sessionEvent["title"] != "帮我写一首关于春天的短诗" {
		t.Fatalf("session = %v", sessionEvent)
	}
	if sseData(t, raw, "done")["messageId"] == nil || !strings.Contains(string(raw), `"reasoning":"想"`) || !strings.Contains(string(raw), `"content":"好的"`) {
		t.Fatalf("stream = %s", raw)
	}

	sessions := chatJSON[[]model.ChatSession](t, r, 1, http.MethodGet, "/api/v1/ai-chats", "")
	if len(sessions) != 1 || sessions[0].ID != uint(sessionID) {
		t.Fatalf("sessions = %+v", sessions)
	}
	if other := chatJSON[[]model.ChatSession](t, r, 2, http.MethodGet, "/api/v1/ai-chats", ""); len(other) != 0 {
		t.Fatalf("other sessions = %+v", other)
	}
	expectCode(t, chatCode(t, r, 2, http.MethodGet, "/api/v1/ai-chats/"+strconv.Itoa(sessionID)+"/messages", ""), 404, "对话不存在")

	msgs := chatJSON[[]model.ChatMessage](t, r, 1, http.MethodGet, "/api/v1/ai-chats/"+strconv.Itoa(sessionID)+"/messages", "")
	if len(msgs) != 2 || msgs[0].Role != model.ChatRoleUser || msgs[1].Content != "好的" || msgs[1].Reasoning != "想" {
		t.Fatalf("messages = %+v", msgs)
	}

	status, raw = chatCall(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"sessionId":`+strconv.Itoa(sessionID)+`,"content":"再短一点"}`)
	if status != http.StatusOK || sseData(t, raw, "done")["messageId"] == nil {
		t.Fatalf("follow up %d %s", status, raw)
	}
	mu.Lock()
	second := string(requests[1])
	mu.Unlock()
	if !strings.Contains(second, "帮我写一首关于春天的短诗") || !strings.Contains(second, "好的") || !strings.Contains(second, "再短一点") {
		t.Fatalf("second request did not include history: %s", second)
	}

	status, raw = chatCall(t, r, 1, http.MethodPost, "/api/v1/ai-chats/"+strconv.Itoa(sessionID)+"/regenerate", `{}`)
	if status != http.StatusOK || !strings.Contains(string(raw), `"content":"好的"`) {
		t.Fatalf("regenerate %d %s", status, raw)
	}
	msgs = chatJSON[[]model.ChatMessage](t, r, 1, http.MethodGet, "/api/v1/ai-chats/"+strconv.Itoa(sessionID)+"/messages", "")
	if len(msgs) != 4 || msgs[3].Role != model.ChatRoleAssistant || msgs[2].Content != "再短一点" {
		t.Fatalf("after regenerate = %+v", msgs)
	}

	busy := make(chan struct{})
	go func() {
		defer close(busy)
		chatCall(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"sessionId":`+strconv.Itoa(sessionID)+`,"content":"等一下"}`)
	}()
	<-started
	expectCode(t, chatCode(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"sessionId":`+strconv.Itoa(sessionID)+`,"content":"插队"}`), 400, "正在生成")
	expectCode(t, chatCode(t, r, 1, http.MethodDelete, "/api/v1/ai-chats/"+strconv.Itoa(sessionID), ""), 400, "正在生成")
	stop()
	<-busy

	expectCode(t, chatCode(t, r, 1, http.MethodPut, "/api/v1/ai-chats/"+strconv.Itoa(sessionID), `{"title":" "}`), 400, "标题不能为空")
	expectCode(t, chatCode(t, r, 1, http.MethodPut, "/api/v1/ai-chats/"+strconv.Itoa(sessionID), `{"title":"春天"}`), 200, "保存成功")
	expectCode(t, chatCode(t, r, 2, http.MethodDelete, "/api/v1/ai-chats/"+strconv.Itoa(sessionID), ""), 404, "对话不存在")
	expectCode(t, chatCode(t, r, 1, http.MethodDelete, "/api/v1/ai-chats/"+strconv.Itoa(sessionID), ""), 200, "删除成功")
	if left := chatJSON[[]model.ChatSession](t, r, 1, http.MethodGet, "/api/v1/ai-chats", ""); len(left) != 0 {
		t.Fatalf("left = %+v", left)
	}
	var n int64
	if err := db.Model(&model.ChatMessage{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("messages left = %d, err = %v", n, err)
	}
}

func TestAIChatWebSearch(t *testing.T) {
	var prompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		prompt = string(raw)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"根据搜索，今天晴\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(srv.Close)

	old := chatWebSearch
	chatWebSearch = func(_ context.Context, query string) ([]search.Result, error) {
		if !strings.Contains(query, "天气") {
			t.Errorf("query = %q", query)
		}
		return []search.Result{{Title: "天气网", URL: "https://example.com/weather", Snippet: "今天晴"}}, nil
	}
	t.Cleanup(func() { chatWebSearch = old })

	r, db := newAIChatRouter(t)
	saveChatModel(t, db, srv.URL+"/v1")
	_, raw := chatCall(t, r, 1, http.MethodPost, "/api/v1/ai-chats/completions", `{"content":"今天天气怎么样","search":true}`)
	found := sseData(t, raw, "search")
	results, _ := found["results"].([]any)
	if len(results) != 1 || !strings.Contains(prompt, "天气网") || !strings.Contains(prompt, "https://example.com/weather") {
		t.Fatalf("search = %v, prompt = %s", found, prompt)
	}
	msgs := chatJSON[[]model.ChatMessage](t, r, 1, http.MethodGet, "/api/v1/ai-chats/1/messages", "")
	if len(msgs) != 2 || !msgs[0].WebSearch || len(msgs[1].Citations) != 1 || msgs[1].Citations[0].URL != "https://example.com/weather" {
		t.Fatalf("messages = %+v", msgs)
	}

	chatWebSearch = func(context.Context, string) ([]search.Result, error) {
		return nil, context.DeadlineExceeded
	}
	_, raw = chatCall(t, r, 1, http.MethodPost, "/api/v1/ai-chats/1/regenerate", `{"search":true}`)
	if msg, _ := sseData(t, raw, "search")["message"].(string); !strings.Contains(msg, "联网搜索失败") || !strings.Contains(prompt, "联网搜索失败") {
		t.Fatalf("failed search = %s", raw)
	}
}
