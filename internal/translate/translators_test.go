package translate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ottr/internal/providers"
)

// heard is what a fake server was asked: the requests' paths with their
// queries, their headers and bodies, the last one last.
type heard struct {
	mu       sync.Mutex
	urls     []string
	headers  []http.Header
	bodies   []string
	requests int
}

func (h *heard) add(r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.urls = append(h.urls, r.URL.String())
	h.headers = append(h.headers, r.Header.Clone())
	h.bodies = append(h.bodies, string(body))
	h.requests++
}

func (h *heard) last() (url string, header http.Header, body string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.requests == 0 {
		return "", nil, ""
	}
	return h.urls[h.requests-1], h.headers[h.requests-1], h.bodies[h.requests-1]
}

// fakeServer answers every request with answer(request body), and remembers
// what it was asked.
func fakeServer(t *testing.T, answer func(body string) string) (string, *heard) {
	t.Helper()
	h := &heard{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.add(r)
		_, _, body := h.last()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(answer(body)))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, h
}

func chatAnswer(string) string {
	return `{"choices":[{"message":{"role":"assistant","content":"1. Hello"}}]}`
}

// userPrompt is the user message of a chat completions request.
func userPrompt(t *testing.T, body string) string {
	t.Helper()
	var req chatRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("not a chat request: %s", body)
	}
	for _, m := range req.Messages {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}

// An AI provider translates with its key and model, starting from the prompt;
// Index-Translate, the default, takes Ottr's own instruction and no prompt.
func TestOnlyAIProvidersTakeThePrompt(t *testing.T) {
	aiURL, ai := fakeServer(t, chatAnswer)
	indexURL, index := fakeServer(t, chatAnswer)
	old := IndexBaseURL
	IndexBaseURL = indexURL + "/v1"
	defer func() { IndexBaseURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	if _, err := trSvc.SetPrompt("CUSTOM {source} to {target}."); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.TranslateTexts(context.Background(), []string{"你好"}, "zh", "en"); err != nil {
		t.Fatal(err)
	}
	if _, _, body := index.last(); strings.Contains(userPrompt(t, body), "CUSTOM") || !strings.HasPrefix(userPrompt(t, body), "Translate the following subtitles from Simplified Chinese to English.") {
		t.Errorf("Index-Translate was asked: %q", userPrompt(t, body))
	}
	if _, _, body := index.last(); strings.Contains(body, "reasoning_effort") {
		t.Errorf("Index-Translate was asked to think: %s", body)
	}

	p, err := trSvc.AI().Save(providers.AI{Name: "Mine", BaseURL: aiURL + "/v1", APIKey: "sk-mine", Model: "my-model", Thinking: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.TranslateTexts(context.Background(), []string{"你好"}, "zh", "en"); err != nil {
		t.Fatal(err)
	}
	url, header, body := ai.last()
	if url != "/v1/chat/completions" || header.Get("Authorization") != "Bearer sk-mine" || !strings.HasPrefix(userPrompt(t, body), "CUSTOM Simplified Chinese to English.") {
		t.Errorf("the AI provider was asked at %s with %q: %q", url, header.Get("Authorization"), userPrompt(t, body))
	}
	if !strings.Contains(body, "Translate every numbered line faithfully into English") {
		t.Errorf("system prompt did not enforce target language: %s", body)
	}
	if !strings.Contains(body, `"reasoning_effort":"high"`) {
		t.Errorf("the AI provider was not asked to think as it was saved: %s", body)
	}
	if !strings.Contains(body, `"model":"my-model"`) {
		t.Errorf("the AI provider was not asked for its model: %s", body)
	}

	// Removed, it no longer translates: Index-Translate does.
	if err := trSvc.AI().Remove(p.ID); err != nil {
		t.Fatal(err)
	}
	if got := trSvc.InUse(); got != ProviderIndex {
		t.Errorf("a removed provider is still in use: %q", got)
	}
	before := index.requests
	if _, err := trSvc.TranslateTexts(context.Background(), []string{"你好"}, "zh", "en"); err != nil {
		t.Fatal(err)
	}
	if index.requests != before+1 {
		t.Error("Index-Translate did not take over from the removed provider")
	}
	if _, err := trSvc.UseProvider("nope"); err == nil {
		t.Error("an AI provider never added was chosen")
	}
}

// Without a key Google translates line by line through its free endpoint,
// blank lines left blank; its sentences are joined.
func TestGoogleFree(t *testing.T) {
	offerKeyed(t)
	url, h := fakeServer(t, func(string) string {
		return `[[["Hello world. ","你好世界。",null,null,10],["Today is good.","今天很好。",null,null,3]],null,"zh-CN"]`
	})
	old := GoogleFreeURL
	GoogleFreeURL = url + "/translate_a/single"
	defer func() { GoogleFreeURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	if _, err := trSvc.UseProvider(ProviderGoogle); err != nil {
		t.Fatal(err)
	}
	out, err := trSvc.TranslateTexts(context.Background(), []string{"你好世界。今天很好。", " "}, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0] != "Hello world. Today is good." || out[1] != "" {
		t.Errorf("translated %q", out)
	}
	asked, _, _ := h.last()
	if h.requests != 1 || !strings.Contains(asked, "client=gtx") || !strings.Contains(asked, "sl=zh-CN") || !strings.Contains(asked, "tl=en") {
		t.Errorf("%d requests, the last %s", h.requests, asked)
	}
}

// With a key Google translates with the Cloud Translation API, all lines in
// one request, the source detected when it is not known.
func TestGoogleCloudWithKey(t *testing.T) {
	offerKeyed(t)
	url, h := fakeServer(t, func(string) string {
		return `{"data":{"translations":[{"translatedText":"Hello"},{"translatedText":"World"}]}}`
	})
	old := GoogleCloudURL
	GoogleCloudURL = url + "/language/translate/v2"
	defer func() { GoogleCloudURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	if _, err := trSvc.SetKeys(" gk-1 ", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(ProviderGoogle); err != nil {
		t.Fatal(err)
	}
	out, err := trSvc.TranslateTexts(context.Background(), []string{"你好", "世界"}, "auto", "en")
	if err != nil {
		t.Fatal(err)
	}
	asked, _, body := h.last()
	if len(out) != 2 || out[0] != "Hello" || out[1] != "World" {
		t.Errorf("translated %q", out)
	}
	if !strings.Contains(asked, "key=gk-1") || !strings.Contains(body, `"q":["你好","世界"]`) || !strings.Contains(body, `"target":"en"`) || strings.Contains(body, `"source"`) {
		t.Errorf("asked %s with %s", asked, body)
	}
}

// Bing takes a Microsoft Translator key before it can be chosen; with one it
// sends the key and region, a hundred lines a request. Without the key again,
// translation goes back to Index-Translate.
func TestBingNeedsAKey(t *testing.T) {
	offerKeyed(t)
	url, h := fakeServer(t, func(body string) string {
		var lines []struct{ Text string }
		json.Unmarshal([]byte(body), &lines)
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = `{"translations":[{"text":"EN ` + l.Text + `","to":"en"}]}`
		}
		return "[" + strings.Join(out, ",") + "]"
	})
	old := BingURL
	BingURL = url + "/translate"
	defer func() { BingURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	if _, err := trSvc.UseProvider(ProviderBing); !errors.Is(err, ErrBingKey) {
		t.Fatalf("Bing was chosen without a key: %v", err)
	}
	if _, err := trSvc.SetKeys("", "bk-1", "eastasia"); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(ProviderBing); err != nil {
		t.Fatal(err)
	}
	texts := make([]string, 250)
	for i := range texts {
		texts[i] = "行"
	}
	out, err := trSvc.TranslateTexts(context.Background(), texts, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	asked, header, _ := h.last()
	if len(out) != 250 || out[249] != "EN 行" || h.requests != 3 {
		t.Errorf("%d lines in %d requests, the last %q", len(out), h.requests, out[len(out)-1])
	}
	if header.Get("Ocp-Apim-Subscription-Key") != "bk-1" || header.Get("Ocp-Apim-Subscription-Region") != "eastasia" ||
		!strings.Contains(asked, "from=zh-Hans") || !strings.Contains(asked, "to=en") || !strings.Contains(asked, "api-version=3.0") {
		t.Errorf("asked %s with key %q region %q", asked, header.Get("Ocp-Apim-Subscription-Key"), header.Get("Ocp-Apim-Subscription-Region"))
	}
	cfg, err := trSvc.SetKeys("", "", "")
	if err != nil || cfg.Provider != ProviderIndex {
		t.Errorf("without its key Bing stays chosen: %+v, %v", cfg, err)
	}
}

// A service's error message is what the error says.
func TestMachineTranslationErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"code":401000,"message":"The request is not authorized."}}`))
	}))
	defer srv.Close()
	old := BingURL
	BingURL = srv.URL
	defer func() { BingURL = old }()
	_, err := NewBingTranslator("bad", "").Translate(context.Background(), []string{"x"}, "auto", "en")
	if err == nil || err.Error() != "bing: The request is not authorized." {
		t.Errorf("the error is %v", err)
	}
}

// What was saved before: MyMemory reads as Index-Translate, and the custom
// endpoint, chosen as "custom", is the AI provider in use.
func TestLegacyChoices(t *testing.T) {
	trSvc, _, _ := setupTestTranslate(t)
	db, _ := trSvc.store()
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('trans_provider', 'mymemory')`); err != nil {
		t.Fatal(err)
	}
	reopened := NewService(nil, nil, nil)
	reopened.Open(db)
	if got := reopened.InUse(); got != ProviderIndex {
		t.Errorf("MyMemory reads as %q", got)
	}
	for k, v := range map[string]string{"trans_provider": "custom", "trans_base_url": "https://api.deepseek.com/v1", "trans_api_key": "sk", "trans_model": "deepseek-chat"} {
		if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	again := NewService(nil, nil, nil)
	again.Open(db)
	if got := again.InUse(); got != "custom" {
		t.Errorf("the custom endpoint reads as %q", got)
	}
}

// Google's free endpoint turning a request away says how to get through: a
// Cloud Translation key.
func TestGoogleFreeRefusedSaysAddAKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte("<html><title>Sorry...</title></html>"))
	}))
	defer srv.Close()
	old := GoogleFreeURL
	GoogleFreeURL = srv.URL
	defer func() { GoogleFreeURL = old }()
	if _, err := NewGoogleTranslator("").Translate(context.Background(), []string{"你好"}, "zh", "en"); !errors.Is(err, ErrGoogleRefused) {
		t.Errorf("the refusal reads %v", err)
	}
}

// offerKeyed offers Google and Bing for one test: they are not offered for
// now, but their translators are kept and tested for when they come back.
func offerKeyed(t *testing.T) {
	t.Helper()
	KeyedTranslators = true
	t.Cleanup(func() { KeyedTranslators = false })
}

// With Google and Bing not offered, choosing either is refused and a choice
// of one saved before translates with Index-Translate.
func TestOnlyIndexTranslateIsOffered(t *testing.T) {
	url, h := fakeServer(t, func(string) string {
		return `{"choices":[{"message":{"content":"1. Hello"}}]}`
	})
	old := IndexBaseURL
	IndexBaseURL = url + "/v1"
	defer func() { IndexBaseURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	for _, id := range []string{ProviderGoogle, ProviderBing} {
		if _, err := trSvc.UseProvider(id); err == nil {
			t.Errorf("%s was chosen", id)
		}
	}
	if err := trSvc.SaveSettings(Settings{Provider: ProviderGoogle}); err != nil {
		t.Fatal(err)
	}
	if got := trSvc.InUse(); got != ProviderIndex {
		t.Errorf("a saved choice of Google reads as %q", got)
	}
	out, err := trSvc.TranslateTexts(context.Background(), []string{"你好"}, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	asked, _, _ := h.last()
	if len(out) != 1 || out[0] != "Hello" || !strings.Contains(asked, "/v1/chat/completions") {
		t.Errorf("translated %q, asking %s", out, asked)
	}
}

// An AI provider at an address whose path names its version, as Zhipu's
// /api/paas/v4, is asked there, not under /v4/v1.
func TestAIProviderAtAVersionedAddress(t *testing.T) {
	url, h := fakeServer(t, chatAnswer)
	out, err := NewOpenAICompatibleTranslator(url+"/api/paas/v4", "k", "glm-4-flash", "").
		Translate(context.Background(), []string{"你好"}, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	asked, _, _ := h.last()
	if len(out) != 1 || out[0] != "Hello" || !strings.Contains(asked, "/api/paas/v4/chat/completions") {
		t.Errorf("translated %q, asking %s", out, asked)
	}
}

// Long transcripts are translated in bounded batches so upstream proxies do
// not time out and reply with HTML 504 pages.
func TestOpenAICompatibleBatchesLongTranscripts(t *testing.T) {
	url, h := fakeServer(t, func(body string) string {
		prompt := userPrompt(t, body)
		var out []string
		for _, line := range strings.Split(prompt, "\n") {
			line = strings.TrimSpace(line)
			if len(line) > 0 && line[0] >= '1' && line[0] <= '9' && strings.Contains(line, ". ") {
				parts := strings.SplitN(line, ". ", 2)
				out = append(out, parts[0]+". ZH:"+parts[1])
			}
		}
		resp, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": strings.Join(out, "\n")}},
			},
		})
		return string(resp)
	})

	tr := NewOpenAICompatibleTranslator(url+"/v1", "", IndexModel, DefaultPrompt)
	tr.index = true
	texts := make([]string, 25)
	for i := range texts {
		texts[i] = "line " + string(rune('A'+i))
	}
	got, err := tr.Translate(context.Background(), texts, "en", "zh")
	if err != nil {
		t.Fatal(err)
	}
	if h.requests != 3 {
		t.Errorf("expected 3 batches for 25 Index-Translate lines, got %d requests", h.requests)
	}
	if len(got) != 25 || got[0] != "ZH:line A" || got[24] != "ZH:line Y" {
		t.Fatalf("unexpected batched translation: len=%d first=%q last=%q", len(got), got[0], got[len(got)-1])
	}
}

// If a batch still hits a gateway timeout (HTTP 504 HTML), the translator
// splits it in half and retries so translation completes cleanly.
func TestOpenAICompatibleSplitsBatchOnGatewayTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		prompt := userPrompt(t, string(body))
		var lines []string
		for _, line := range strings.Split(prompt, "\n") {
			line = strings.TrimSpace(line)
			if len(line) > 0 && line[0] >= '1' && line[0] <= '9' && strings.Contains(line, ". ") {
				lines = append(lines, line)
			}
		}
		if len(lines) > 3 {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusGatewayTimeout)
			w.Write([]byte("<html><head><title>504 Gateway Time-out</title></head><body>openresty</body></html>"))
			return
		}
		var out []string
		for _, line := range lines {
			parts := strings.SplitN(line, ". ", 2)
			out = append(out, parts[0]+". OK:"+parts[1])
		}
		resp, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": strings.Join(out, "\n")}},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		w.Write(resp)
	}))
	defer srv.Close()

	tr := NewOpenAICompatibleTranslator(srv.URL+"/v1", "k", "m", DefaultPrompt)
	texts := []string{"one", "two", "three", "four", "five", "six"}
	got, err := tr.Translate(context.Background(), texts, "en", "zh")
	if err != nil {
		t.Fatalf("expected split retry to succeed, got: %v", err)
	}
	if len(got) != 6 || got[0] != "OK:one" || got[5] != "OK:six" {
		t.Fatalf("unexpected split translation: %q", got)
	}
}

// HTML responses on single-line requests report the HTTP status or an HTML
// response error instead of a raw JSON syntax error on '<'.
func TestOpenAICompatibleHTMLResponsesReportClearErrors(t *testing.T) {
	srv504 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusGatewayTimeout)
		w.Write([]byte("<html><head><title>504 Gateway Time-out</title></head></html>"))
	}))
	defer srv504.Close()

	_, err := NewOpenAICompatibleTranslator(srv504.URL+"/v1", "k", "m", "").
		Translate(context.Background(), []string{"Hi"}, "en", "zh")
	if err == nil || !strings.Contains(err.Error(), "HTTP 504") || strings.Contains(err.Error(), "invalid character '<'") {
		t.Errorf("expected HTTP 504 error, got: %v", err)
	}

	srv200HTML := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<!DOCTYPE html><html><body>Login</body></html>"))
	}))
	defer srv200HTML.Close()

	_, err = NewOpenAICompatibleTranslator(srv200HTML.URL+"/v1", "k", "m", "").
		Translate(context.Background(), []string{"Hi"}, "en", "zh")
	if err == nil || !strings.Contains(err.Error(), "HTML instead of JSON") || strings.Contains(err.Error(), "invalid character '<'") {
		t.Errorf("expected HTML-instead-of-JSON error, got: %v", err)
	}
}

func TestDecodeChatCompletionToleratesProxyQuirks(t *testing.T) {
	// UTF-8 BOM + content-part array.
	bomArray := append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"choices":[{"message":{"content":[{"type":"text","text":"1. 你好"}]}}]}`)...)
	got, err := decodeChatCompletion(bomArray)
	if err != nil || got != "1. 你好" {
		t.Fatalf("BOM + content array = (%q, %v), want (%q, nil)", got, err, "1. 你好")
	}

	// SSE streaming response even when non-streaming was requested.
	sse := "data: {\"choices\":[{\"delta\":{\"content\":\"1. 你\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\ndata: [DONE]\n"
	got, err = decodeChatCompletion([]byte(sse))
	if err != nil || got != "1. 你好" {
		t.Fatalf("SSE stream = (%q, %v), want (%q, nil)", got, err, "1. 你好")
	}

	// Trailing non-JSON text after valid JSON object.
	trailing := `{"choices":[{"message":{"content":"1. 世界"}}]} trailing-log`
	got, err = decodeChatCompletion([]byte(trailing))
	if err != nil || got != "1. 世界" {
		t.Fatalf("trailing text = (%q, %v), want (%q, nil)", got, err, "1. 世界")
	}

	// String error payload (instead of {"error":{"message":...}}).
	_, err = decodeChatCompletion([]byte(`{"error":"quota exceeded"}`))
	if err == nil || err.Error() != "quota exceeded" {
		t.Fatalf("string error = %v, want %q", err, "quota exceeded")
	}

	// Top-level detail error payload.
	_, err = decodeChatCompletion([]byte(`{"detail":"invalid api key"}`))
	if err == nil || err.Error() != "invalid api key" {
		t.Fatalf("detail error = %v, want %q", err, "invalid api key")
	}
}

func TestOpenAICompatibleTranslatesChunksConcurrently(t *testing.T) {
	var active, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := active.Add(1)
		for {
			prev := peak.Load()
			if cur <= prev || peak.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
		defer active.Add(-1)
		body, _ := io.ReadAll(r.Body)
		prompt := userPrompt(t, string(body))
		var out []string
		for _, line := range strings.Split(prompt, "\n") {
			line = strings.TrimSpace(line)
			if len(line) > 0 && line[0] >= '1' && line[0] <= '9' && strings.Contains(line, ". ") {
				parts := strings.SplitN(line, ". ", 2)
				out = append(out, parts[0]+". T:"+parts[1])
			}
		}
		resp, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"content": strings.Join(out, "\n")}},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	}))
	defer srv.Close()

	tr := NewOpenAICompatibleTranslator(srv.URL+"/v1", "", IndexModel, DefaultPrompt)
	tr.index = true
	texts := make([]string, 30)
	for i := range texts {
		texts[i] = "seg-" + string(rune('A'+i%26))
	}
	got, err := tr.Translate(context.Background(), texts, "en", "zh")
	if err != nil {
		t.Fatal(err)
	}
	if peak.Load() < 2 {
		t.Errorf("expected concurrent chunk translation (peak >= 2), got peak=%d", peak.Load())
	}
	if len(got) != 30 || got[0] != "T:seg-A" || got[29] != "T:seg-D" {
		t.Errorf("unexpected ordered output: len=%d first=%q last=%q", len(got), got[0], got[len(got)-1])
	}
}

func TestParseNumberedTranslationsFallbacks(t *testing.T) {
	if got := parseNumberedTranslations("你好，世界", 1); len(got) != 1 || got[0] != "你好，世界" {
		t.Errorf("unnumbered single-line fallback failed: %q", got)
	}
	if got := parseNumberedTranslations("1) 第一行\n2、第二行", 2); len(got) != 2 || got[0] != "第一行" || got[1] != "第二行" {
		t.Errorf("alternate numbering failed: %q", got)
	}
	if got := stripThinkTags("<think>internal reasoning</think>\n1. 你好"); strings.TrimSpace(got) != "1. 你好" {
		t.Errorf("stripThinkTags failed: %q", got)
	}
}

func TestLocalTranslationModelsAndPIDTracking(t *testing.T) {
	trSvc, _, _ := setupTestTranslate(t)
	modelsDir := t.TempDir()
	binDir := t.TempDir()
	trSvc.SetDirs(modelsDir, binDir)

	if _, ok := trSvc.ActiveLocalModel(); ok {
		t.Fatal("expected no active local model in empty dir")
	}
	// Simulate an installed HY-MT2 Q4_K_M GGUF model.
	modelDir := filepath.Join(modelsDir, "hy-mt2-1.8b-q4_k_m")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "Hy-MT2-1.8B-Q4_K_M.gguf"), []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	offer, ok := trSvc.ActiveLocalModel()
	if !ok || offer.ID != "hy-mt2-1.8b-q4_k_m" {
		t.Fatalf("ActiveLocalModel = %+v, %v", offer, ok)
	}
	cfg, err := trSvc.UseLocalModel(offer.ID)
	if err != nil || cfg.Provider != ProviderLocal || cfg.LocalModel != offer.ID {
		t.Fatalf("UseLocalModel = %+v, %v", cfg, err)
	}
	if trSvc.InUse() != ProviderLocal {
		t.Errorf("InUse = %q, want %q", trSvc.InUse(), ProviderLocal)
	}

	drop := trSvc.TrackWorkerPID(4321)
	if pids := trSvc.WorkerPIDs(); len(pids) != 1 || pids[0] != 4321 {
		t.Fatalf("WorkerPIDs = %v, want [4321]", pids)
	}
	drop()
	if pids := trSvc.WorkerPIDs(); len(pids) != 0 {
		t.Fatalf("after drop WorkerPIDs = %v, want empty", pids)
	}

	if err := trSvc.DeleteLocalModel(offer.ID); err != nil {
		t.Fatal(err)
	}
	if trSvc.InUse() != ProviderIndex {
		t.Errorf("deleting active local model left InUse=%q, want %q", trSvc.InUse(), ProviderIndex)
	}
}
