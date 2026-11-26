package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeAssistModel 按顺序返回 replies，最后一条重复使用，并记录每次请求的内容
func fakeAssistModel(t *testing.T, replies ...string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		mu.Lock()
		reply := replies[min(len(prompts), len(replies)-1)]
		prompts = append(prompts, string(raw))
		mu.Unlock()
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": reply}, "finish_reason": "stop"}}})
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: " + string(chunk) + "\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), prompts...)
	}
}

const assistCurrent = `"graph":{"nodes":[{"id":"start","type":"wf-start","x":160,"y":200,"text":"开始","properties":{}},
	{"id":"approve","type":"wf-approve","x":400,"y":200,"text":"部门审批","properties":{"approverType":"deptLeader","deptLevel":1}},
	{"id":"success","type":"wf-success","x":640,"y":200,"text":"成功","properties":{}}],
	"edges":[{"id":"e1","type":"wf-flow","sourceNodeId":"start","targetNodeId":"approve","properties":{}},
	{"id":"e2","type":"wf-flow","sourceNodeId":"approve","targetNodeId":"success","properties":{}}]},"form":{"fields":[]}`

func TestWorkflowAssistRetriesInvalidOutput(t *testing.T) {
	invalid := `{"reply":"加了通知","graph":{"nodes":[{"id":"start","type":"wf-start"},{"id":"approve","type":"wf-approve"},
		{"id":"notify","type":"wf-notify"},{"id":"success","type":"wf-success"}],
		"edges":[{"source":"start","target":"approve"},{"source":"approve","target":"notify"},{"source":"notify","target":"success"}]}}`
	valid := "```json\n" + `{"reply":"在部门审批后加了财务审批","graph":{"nodes":[{"id":"start","type":"wf-start","name":"开始"},
		{"id":"approve","type":"wf-approve","name":"部门审批","properties":{"approverType":"deptLeader","deptLevel":1}},
		{"id":"finance","type":"wf-approve","name":"财务审批","properties":{"approverType":"role","roleIds":[3],"notify":true}},
		{"id":"success","type":"wf-success","name":"成功"}],
		"edges":[{"source":"start","target":"approve"},{"source":"approve","target":"finance"},{"source":"finance","target":"success"}]}}` + "\n```"
	srv, prompts := fakeAssistModel(t, invalid, valid)
	r, db := newWorkflowRouter(t)
	url := "/api/v1/workflow/definitions/assistant"

	expectCode(t, callAs(t, r, 1, http.MethodPost, url, `{"messages":[{"role":"user","content":"加个财务审批"}],`+assistCurrent+`}`), 400, "请先在系统配置中启用查询模型")
	saveChatModel(t, db, srv.URL+"/v1")
	expectCode(t, callAs(t, r, 1, http.MethodPost, url, `{"messages":[],`+assistCurrent+`}`), 400, "请描述")
	expectCode(t, callAs(t, r, 1, http.MethodPost, url, `{"messages":[{"role":"system","content":"x"}]}`), 400, "角色无效")
	expectCode(t, callAs(t, r, 1, http.MethodPost, url, `{"messages":[{"role":"user","content":"x"}],"graph":"bad"}`), 400, "流程图格式错误")

	body := `{"name":"报销","messages":[{"role":"user","content":"设计报销流程"},{"role":"assistant","content":"已设计"},
		{"role":"user","content":"在部门审批后加一个财务审批"}],` + assistCurrent + `}`
	raw := wfRaw(t, r, 1, http.MethodPost, url, body)
	if att := sseData(t, []byte(raw), "attempt"); att["attempt"] != float64(2) {
		t.Fatalf("attempt = %v", att)
	}
	res := sseData(t, []byte(raw), "result")
	if res["reply"] != "在部门审批后加了财务审批" || res["attempts"] != float64(2) || len(res["problems"].([]any)) != 0 {
		t.Fatalf("result = %v", res)
	}
	nodes := res["graph"].(map[string]any)["nodes"].([]any)
	approve, finance := nodes[1].(map[string]any), nodes[2].(map[string]any)
	if approve["x"] != float64(400) || finance["x"] != float64(600) || finance["text"] != "财务审批" {
		t.Fatalf("nodes = %v", nodes)
	}
	if edges := res["graph"].(map[string]any)["edges"].([]any); edges[0].(map[string]any)["id"] != "e1" {
		t.Fatalf("edges = %v", edges)
	}

	sent := prompts()
	if len(sent) != 2 {
		t.Fatalf("model calls = %d", len(sent))
	}
	for _, want := range []string{"设计报销流程", "在部门审批后加一个财务审批", `\"id\":\"approve\"`, "部门审批", "流程名称：报销", `\"name\":\"本部门\"`} {
		if !strings.Contains(sent[0], want) {
			t.Errorf("first prompt missing %s", want)
		}
	}
	if strings.Contains(sent[0], "不是超级管理员") {
		t.Error("admin prompt should allow http nodes")
	}
	if !strings.Contains(sent[1], "wf-notify") || !strings.Contains(sent[1], "不存在") {
		t.Fatalf("retry prompt missing feedback: %s", sent[1])
	}
}

func TestWorkflowAssistGivesUpAfterRetries(t *testing.T) {
	withHTTP := `{"reply":"","graph":{"nodes":[{"id":"start","type":"wf-start"},{"id":"h","type":"wf-http","properties":{"method":"GET","url":"https://example.com"}},
		{"id":"ok","type":"wf-success"}],"edges":[{"source":"start","target":"h"},{"source":"h","target":"ok"}]}}`
	srv, prompts := fakeAssistModel(t, withHTTP)
	r, db := newWorkflowRouter(t)
	saveChatModel(t, db, srv.URL+"/v1")
	raw := wfRaw(t, r, 6, http.MethodPost, "/api/v1/workflow/definitions/assistant", `{"messages":[{"role":"user","content":"调用接口"}],`+assistCurrent+`}`)
	if msg, _ := sseData(t, []byte(raw), "error")["message"].(string); !strings.Contains(msg, "HTTP") {
		t.Fatalf("error = %s", raw)
	}
	sent := prompts()
	if len(sent) != maxAssistAttempts || !strings.Contains(sent[0], "不是超级管理员") {
		t.Fatalf("calls = %d, prompt = %s", len(sent), sent[0])
	}
}

func TestAssistHistoryTrims(t *testing.T) {
	var in []assistMessage
	for range 15 {
		in = append(in, assistMessage{Role: "user", Content: strings.Repeat("长", 3000)}, assistMessage{Role: "assistant", Content: " "})
	}
	in = append(in, assistMessage{Role: "user", Content: "最后"})
	out, msg := assistHistory(in)
	if msg != "" || out[len(out)-1].Content != "最后" || len(out) > 6 {
		t.Fatalf("history = %d msgs, msg = %q", len(out), msg)
	}
	if _, msg := assistHistory([]assistMessage{{Role: "user", Content: "a"}, {Role: "assistant", Content: "b"}}); msg == "" {
		t.Fatal("last message must be from user")
	}
}
