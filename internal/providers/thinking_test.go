package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// Each provider is asked for a level as its documentation says, offers only
// the levels it can express, and Default asks for nothing.
func TestThinkingFields(t *testing.T) {
	for _, c := range []struct {
		base, level string
		want        string // the fields as JSON; "" for none
	}{
		{"https://api.openai.com/v1", ThinkingOff, `{"reasoning_effort":"none"}`},
		{"https://api.openai.com/v1", ThinkingMax, `{"reasoning_effort":"max"}`},
		{"https://api.x.ai/v1", ThinkingMax, `{"reasoning_effort":"xhigh"}`},
		{"https://api.deepseek.com/v1", ThinkingOff, `{"reasoning_effort":"none"}`},
		{"https://api.deepseek.com/v1", ThinkingMedium, ""},
		{"https://open.bigmodel.cn/api/paas/v4", ThinkingOff, `{"thinking":{"type":"disabled"}}`},
		{"https://api.moonshot.ai/v1", ThinkingHigh, `{"reasoning_effort":"high"}`},
		{"https://dashscope-intl.aliyuncs.com/compatible-mode/v1", ThinkingOff, `{"enable_thinking":false}`},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", ThinkingMedium, `{"enable_thinking":true,"thinking_budget":8192}`},
		{"https://openrouter.ai/api/v1", ThinkingLow, `{"reasoning":{"effort":"low"}}`},
		{"https://mine.example.com/v1", ThinkingHigh, `{"reasoning_effort":"high"}`},
		{"https://mine.example.com/v1", ThinkingMax, ""},
		{"https://api.openai.com/v1", ThinkingDefault, ""},
	} {
		got := ""
		if f := ThinkingFields(c.base, c.level); f != nil {
			b, _ := json.Marshal(f)
			got = string(b)
		}
		if got != c.want {
			t.Errorf("%s at %q: %s, want %s", c.base, c.level, got, c.want)
		}
	}
	if got, want := ThinkingStops("https://api.deepseek.com/v1"), []string{"", "off", "low", "high", "max"}; !reflect.DeepEqual(got, want) {
		t.Errorf("DeepSeek's stops: %q, want %q", got, want)
	}
}

// A model that refuses the level is asked again without it, the refusal is
// remembered, and the next request goes without it at once.
func TestPostLeavesOutARejectedLevel(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "reasoning_effort") {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"reasoning_effort 'low' is not supported"}}`))
			return
		}
		w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()
	chat := Chat{Client: srv.Client(), URL: srv.URL + "/v1/chat/completions", BaseURL: srv.URL + "/v1",
		Model: "m", Thinking: ThinkingLow, Body: map[string]any{"model": "m"}}

	body, err := Post(context.Background(), chat)
	if err != nil || string(body) != `{"choices":[]}` || requests.Load() != 2 {
		t.Fatalf("answered %q, %v, after %d requests", body, err, requests.Load())
	}
	if msg, ok := RejectedThinking(chat.BaseURL, "m", ThinkingLow); !ok || !strings.Contains(msg, "not supported") {
		t.Errorf("the refusal was not remembered: %q, %v", msg, ok)
	}
	if _, ok := RejectedThinking(chat.BaseURL, "m", ThinkingHigh); ok {
		t.Error("a level never asked for is remembered as refused")
	}
	if _, err := Post(context.Background(), chat); err != nil || requests.Load() != 3 {
		t.Errorf("the next request took %d requests in all, %v", requests.Load(), err)
	}
}

// A 400 that leaving the level out does not cure is the model's answer, and
// the level is not blamed.
func TestPostKeepsALevelThatWasNotTheProblem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"bad prompt"}}`))
	}))
	defer srv.Close()
	chat := Chat{Client: srv.Client(), URL: srv.URL + "/v1/chat/completions", BaseURL: srv.URL + "/v1",
		Model: "m", Thinking: ThinkingHigh, Body: map[string]any{"model": "m"}}
	body, err := Post(context.Background(), chat)
	if err != nil || !strings.Contains(string(body), "bad prompt") {
		t.Fatalf("answered %q, %v", body, err)
	}
	if _, ok := RejectedThinking(chat.BaseURL, "m", ThinkingHigh); ok {
		t.Error("the level was blamed for an error leaving it out did not cure")
	}
}

// Non-JSON HTTP error responses (e.g. HTML 504 gateway timeouts) surface as a
// StatusError rather than leaving callers to fail JSON decoding on '<'.
func TestPostReturnsStatusErrorOnNonJSONError(t *testing.T) {
	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusGatewayTimeout)
		w.Write([]byte("<html><head><title>504 Gateway Time-out</title></head></html>"))
	}))
	defer htmlSrv.Close()

	_, err := Post(context.Background(), Chat{
		Client: htmlSrv.Client(), URL: htmlSrv.URL + "/v1/chat/completions",
		BaseURL: htmlSrv.URL + "/v1", Model: "m", Body: map[string]any{"model": "m"},
	})
	var se *StatusError
	if err == nil || !strings.Contains(err.Error(), "504") || strings.Contains(err.Error(), "<html>") {
		t.Fatalf("expected clean 504 error, got: %v", err)
	}
	if !strings.HasPrefix(err.Error(), "HTTP 504") {
		t.Errorf("unexpected error format: %v", err)
	}
	if ok := func() bool {
		var target *StatusError
		if err != nil {
			target, _ = err.(*StatusError)
		}
		se = target
		return se != nil && se.Code == http.StatusGatewayTimeout
	}(); !ok {
		t.Errorf("expected *StatusError with code 504, got %T (%v)", err, err)
	}
}
