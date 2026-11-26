package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wike2019/server/model"
)

func TestStreamChat(t *testing.T) {
	var gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		gotModel = string(body)
		if strings.Contains(gotModel, `"stream-json"`) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"整段回复","reasoning_content":"想过"}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"先想\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	cfg := model.AIModelConfig{BaseURL: srv.URL + "/v1", APIKey: "sk-test", Model: "deepseek-chat"}

	var parts []Delta
	err := Stream(context.Background(), cfg, []Message{{Role: "user", Content: "hi"}}, func(d Delta) error {
		parts = append(parts, d)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0].Reasoning != "先想" || parts[1].Content != "你好" {
		t.Fatalf("deltas = %+v", parts)
	}
	if !strings.Contains(gotModel, `"model":"deepseek-chat"`) || !strings.Contains(gotModel, `"stream":true`) {
		t.Fatalf("request = %s", gotModel)
	}

	cfg.Model = "stream-json"
	parts = nil
	if err := Stream(context.Background(), cfg, []Message{{Role: "user", Content: "hi"}}, func(d Delta) error {
		parts = append(parts, d)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || parts[0].Content != "整段回复" || parts[0].Reasoning != "想过" {
		t.Fatalf("json delta = %+v", parts)
	}

	cfg.APIKey = "wrong"
	err = Stream(context.Background(), cfg, []Message{{Role: "user", Content: "hi"}}, func(Delta) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "Incorrect API key") {
		t.Fatalf("err = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = Stream(ctx, cfg, []Message{{Role: "user", Content: "hi"}}, func(Delta) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v", err)
	}
}

func TestStreamRequiresCompletionMarker(t *testing.T) {
	for _, ending := range []string{"", "data: [DONE]\n\n", "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"} {
		t.Run(ending, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"+ending)
			}))
			t.Cleanup(srv.Close)
			err := Stream(context.Background(), model.AIModelConfig{BaseURL: srv.URL, Model: "test"}, []Message{{Role: "user", Content: "test"}}, func(Delta) error { return nil })
			if (err != nil) != (ending == "") {
				t.Fatalf("ending %q: %v", ending, err)
			}
		})
	}
}
