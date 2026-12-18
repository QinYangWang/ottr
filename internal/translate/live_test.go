package translate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ottr/internal/providers"
)

// A live line asks an AI provider not to think, whatever level it was saved
// with, and bounds the reply by the line; a file's lines keep the saved level
// and no bound.
func TestLiveLinesAskNotToThink(t *testing.T) {
	url, h := fakeServer(t, func(string) string { return `{"choices":[{"message":{"content":"1. Hola"}}]}` })
	trSvc, _, _ := setupTestTranslate(t)
	p, err := trSvc.AI().Save(providers.AI{Name: "Mine", BaseURL: url + "/v1", APIKey: "k", Model: "m", Thinking: providers.ThinkingHigh})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]any {
		_, _, body := h.last()
		var m map[string]any
		_ = json.Unmarshal([]byte(body), &m)
		return m
	}
	if _, err := trSvc.TranslateLive(context.Background(), []string{"Hello"}, "en", "es"); err != nil {
		t.Fatal(err)
	}
	if m := read(); m["reasoning_effort"] != "none" || m["max_tokens"] != float64(128+5) {
		t.Errorf("a live line asked reasoning_effort %v, max_tokens %v", m["reasoning_effort"], m["max_tokens"])
	}
	if _, err := trSvc.TranslateTexts(context.Background(), []string{"Hello"}, "en", "es"); err != nil {
		t.Fatal(err)
	}
	if m := read(); m["reasoning_effort"] != "high" || m["max_tokens"] != nil {
		t.Errorf("a file's line asked reasoning_effort %v, max_tokens %v", m["reasoning_effort"], m["max_tokens"])
	}
}

// Index-Translate decodes greedily and is asked as its own client asks.
func TestIndexTranslateIsAskedAsItsAuthorsAdvise(t *testing.T) {
	url, h := fakeServer(t, func(string) string { return `{"choices":[{"message":{"content":"1. Hola"}}]}` })
	old := IndexBaseURL
	IndexBaseURL = url + "/v1"
	defer func() { IndexBaseURL = old }()
	trSvc, _, _ := setupTestTranslate(t)
	if _, err := trSvc.TranslateLive(context.Background(), []string{"Hello"}, "en", "es"); err != nil {
		t.Fatal(err)
	}
	_, header, body := h.last()
	var m map[string]any
	_ = json.Unmarshal([]byte(body), &m)
	if m["temperature"] != float64(0) || header.Get("User-Agent") != IndexUserAgent {
		t.Errorf("Index-Translate was asked at temperature %v by %q", m["temperature"], header.Get("User-Agent"))
	}
}

// A local model that echoes a source sentence gets one explicit retry in the
// requested language; only the bad lines are sent again.
func TestLocalTranslatorRetriesOnlyWrongLanguageLines(t *testing.T) {
	url, h := fakeServer(t, func(body string) string {
		if strings.Contains(userPrompt(t, body), "Correct your previous wrong-language answer") {
			return `{"choices":[{"message":{"content":"1. Hello"}}]}`
		}
		return `{"choices":[{"message":{"content":"1. 你好\n2. Second line"}}]}`
	})
	tr := NewOpenAICompatibleTranslator(url+"/v1", "", "local-qwen", "")
	tr.local = true
	got, err := tr.Translate(context.Background(), []string{"你好", "第二行"}, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "Hello" || got[1] != "Second line" {
		t.Fatalf("translated %q", got)
	}
	if h.requests != 2 {
		t.Fatalf("wrong-language retry made %d requests, want 2", h.requests)
	}
	_, _, retryBody := h.last()
	retryPrompt := userPrompt(t, retryBody)
	if !strings.Contains(retryPrompt, "1. 你好") || strings.Contains(retryPrompt, "第二行") {
		t.Errorf("retry did not isolate the bad line: %q", retryPrompt)
	}
	if !strings.Contains(retryBody, "source language is Simplified Chinese") || !strings.Contains(retryBody, "required target language is English") {
		t.Errorf("retry does not enforce both languages: %s", retryBody)
	}
}

// A repeated source-language response is an error, never a source-text
// fallback presented as a successful translation. Names that can legitimately
// stay unchanged do not spend a retry.
func TestLocalTranslatorRejectsPersistentSourceEcho(t *testing.T) {
	url, h := fakeServer(t, func(string) string {
		return `{"choices":[{"message":{"content":"1. Hello world."}}]}`
	})
	tr := NewOpenAICompatibleTranslator(url+"/v1", "", "local-qwen", "")
	tr.local = true
	if _, err := tr.Translate(context.Background(), []string{"Hello world."}, "en", "zh"); !errors.Is(err, ErrWrongLanguage) {
		t.Fatalf("persistent source echo gave %v, want ErrWrongLanguage", err)
	}
	if h.requests != 2 {
		t.Fatalf("persistent source echo made %d requests, want one retry", h.requests)
	}

	nameURL, names := fakeServer(t, func(string) string {
		return `{"choices":[{"message":{"content":"1. OpenAI"}}]}`
	})
	nameTr := NewOpenAICompatibleTranslator(nameURL+"/v1", "", "local-qwen", "")
	nameTr.local = true
	got, err := nameTr.Translate(context.Background(), []string{"OpenAI"}, "en", "zh")
	if err != nil || len(got) != 1 || got[0] != "OpenAI" {
		t.Fatalf("unchanged product name = %q, %v", got, err)
	}
	if names.requests != 1 {
		t.Errorf("unchanged product name caused %d requests", names.requests)
	}
}

// A reply with no text is an error, and a 429 says the translator asks to
// slow down.
func TestEmptyAndLimitedReplies(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"  "}}]}`))
	}))
	defer empty.Close()
	if _, err := NewOpenAICompatibleTranslator(empty.URL+"/v1", "k", "m", "").Translate(context.Background(), []string{"Hi"}, "en", "es"); !errors.Is(err, ErrEmpty) {
		t.Errorf("an empty reply gave %v", err)
	}
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer limited.Close()
	if _, err := NewOpenAICompatibleTranslator(limited.URL+"/v1", "k", "m", "").Translate(context.Background(), []string{"Hi"}, "en", "es"); !errors.Is(err, providers.ErrLimited) {
		t.Errorf("a 429 gave %v", err)
	}
}
