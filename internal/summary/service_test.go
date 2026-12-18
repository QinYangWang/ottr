package summary

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/providers"
	"ottr/internal/storage"
)

func setupTestSummary(t *testing.T) (*Service, *asr.Service, *library.Service) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	lib := &library.Service{}
	lib.Open(db)

	js := &jobs.Service{}
	js.Open(db)
	mm := models.NewManager(t.TempDir(), t.TempDir())
	asrSvc := asr.NewService(lib, mm, js)
	asrSvc.Open(db)

	sumSvc := NewService(lib, asrSvc, js)
	sumSvc.Open(db)

	return sumSvc, asrSvc, lib
}

// useServer adds an AI provider at baseURL and writes summaries with it.
func useServer(t *testing.T, sumSvc *Service, baseURL string) providers.AI {
	t.Helper()
	p, err := sumSvc.AI().Save(providers.AI{Name: "Test", BaseURL: baseURL, APIKey: "test-key", Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sumSvc.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	return p
}

// The AI provider chosen and the prompt are kept across a reopening.
func TestSettingsPersist(t *testing.T) {
	sumSvc, _, _ := setupTestSummary(t)
	p := useServer(t, sumSvc, "https://api.deepseek.com/v1")
	if _, err := sumSvc.SetPrompt("Sum up {transcript} in {language}."); err != nil {
		t.Fatal(err)
	}
	if _, err := sumSvc.SetLanguage("JA"); err != nil {
		t.Fatal(err)
	}
	db, _ := sumSvc.store()
	reopened := NewService(nil, nil, nil)
	reopened.Open(db)
	if got := reopened.GetSettings(); got.Provider != p.ID || got.Prompt != "Sum up {transcript} in {language}." || got.Language != "ja" {
		t.Fatalf("settings mismatch: %+v", got)
	}
	if got, ok := reopened.InUse(); !ok || !reflect.DeepEqual(got, p) {
		t.Errorf("in use: %+v, %v", got, ok)
	}
	if _, err := reopened.UseProvider("nope"); err == nil {
		t.Error("an AI provider never added was chosen")
	}
}

// With no AI provider, or the one chosen removed, a summary is refused
// before anything is marked pending.
func TestNoProviderNoSummary(t *testing.T) {
	sumSvc, _, lib := setupTestSummary(t)
	db, _ := sumSvc.store()
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio, transcript_status)
		VALUES ('demo', 'import', '/tmp/demo.mp4', ?, 1, 'done')`, now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	tr, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'en', ?)`, id, now)
	if err != nil {
		t.Fatal(err)
	}
	trID, _ := tr.LastInsertId()
	if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text) VALUES (?, 1, 0, 1000, 'Hello')`, trID); err != nil {
		t.Fatal(err)
	}
	if _, err := sumSvc.Generate(context.Background(), id); !errors.Is(err, ErrNoProvider) {
		t.Errorf("with no provider: %v", err)
	}
	p := useServer(t, sumSvc, "https://api.example.com/v1")
	if err := sumSvc.AI().Remove(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := sumSvc.Generate(context.Background(), id); !errors.Is(err, ErrNoProvider) {
		t.Errorf("with the provider removed: %v", err)
	}
	if m, _ := lib.Get(id); m.SummaryStatus == "pending" || m.SummaryStatus == "error" {
		t.Errorf("a refused summary marked the media %q", m.SummaryStatus)
	}
}

// The endpoint summaries kept before the AI providers is the provider they
// use, the same one translation's endpoint became when the two were one.
func TestLegacySummaryEndpointIsChosen(t *testing.T) {
	sumSvc, _, _ := setupTestSummary(t)
	db, _ := sumSvc.store()
	for k, v := range map[string]string{
		"trans_base_url": "https://api.deepseek.com/v1", "trans_api_key": "sk", "trans_model": "deepseek-chat",
		"llm_base_url": "https://api.deepseek.com/v1", "llm_api_key": "sk", "llm_model": "deepseek-chat", "llm_prompt": "Old {transcript}",
	} {
		if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	reopened := NewService(nil, nil, nil)
	reopened.Open(db)
	if got := reopened.GetSettings(); got.Provider != "custom" || got.Prompt != "Old {transcript}" {
		t.Errorf("the old endpoint became %+v", got)
	}
}

func TestSummaryLifecycle(t *testing.T) {
	sumSvc, asrSvc, lib := setupTestSummary(t)

	// Mock LLM server
	resJSON, _ := json.Marshal(llmSummaryResponse{
		Overview:    "Overview text",
		KeyPoints:   []string{"Point 1", "Point 2"},
		ActionItems: []string{"Action 1"},
		Chapters:    []Chapter{{StartMs: 0, Title: "Ch 1", Summary: "Intro"}},
		Highlights:  []Highlight{{StartMs: 2000, Note: "Key quote"}},
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := chatResponse{
			Choices: []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			}{
				{
					Message: struct {
						Content string `json:"content"`
					}{Content: string(resJSON)},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	useServer(t, sumSvc, server.URL+"/v1")

	// Create media & transcript
	db, _ := sumSvc.store()
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio, transcript_status)
		VALUES ('demo', 'import', '/tmp/demo.mp4', ?, 1, 'done')`, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	mediaID, _ := res.LastInsertId()

	resTr, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'zh', ?)`,
		mediaID, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	trID, _ := resTr.LastInsertId()
	_, err = db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text) VALUES (?, 1, 0, 3000, '测试文本')`, trID)
	if err != nil {
		t.Fatal(err)
	}

	// Generate summary
	sum, err := sumSvc.Generate(context.Background(), mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Overview != "Overview text" {
		t.Errorf("overview: %s", sum.Overview)
	}
	if len(sum.KeyPoints) != 2 || len(sum.ActionItems) != 1 || len(sum.Chapters) != 1 || len(sum.Highlights) != 1 {
		t.Fatalf("unexpected summary items: %+v", sum)
	}

	// Verify media status updated to done
	m, err := lib.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if m.SummaryStatus != "done" {
		t.Errorf("summary_status: %s", m.SummaryStatus)
	}

	// Fetch via Get
	fetched, err := sumSvc.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if fetched.Overview != sum.Overview || len(fetched.Chapters) != 1 || fetched.Chapters[0].Title != "Ch 1" {
		t.Fatalf("fetched summary mismatch: %+v", fetched)
	}
	_ = asrSvc
}

// The local Qwen model can write summaries: ProviderLocal reaches the
// configured local endpoint without any API key, and its model name is kept.
func TestLocalSummaryProvider(t *testing.T) {
	sumSvc, _, lib := setupTestSummary(t)
	db, _ := sumSvc.store()
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio, transcript_status)
		VALUES ('local demo', 'import', '/tmp/local-demo.mp4', ?, 1, 'done')`, now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	tr, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'zh', ?)`, id, now)
	if err != nil {
		t.Fatal(err)
	}
	trID, _ := tr.LastInsertId()
	if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text) VALUES (?, 1, 0, 1000, '今天开会讨论发布计划')`, trID); err != nil {
		t.Fatal(err)
	}

	var calls int
	var modelSeen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		modelSeen = body.Model
		if r.Header.Get("Authorization") != "" {
			t.Errorf("a local summary sent Authorization: %q", r.Header.Get("Authorization"))
		}
		content, _ := json.Marshal(llmSummaryResponse{
			Overview:  "本地摘要",
			KeyPoints: []string{"发布计划"},
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(content)}}},
		})
	}))
	defer server.Close()

	sumSvc.SetLocalEndpoint(func(context.Context, string) (string, string, func(), error) {
		return server.URL + "/v1", "Qwen3.5 2B (Q4_K_M)", nil, nil
	})
	if _, err := sumSvc.UseProvider(ProviderLocal); err != nil {
		t.Fatalf("use local summary: %v", err)
	}
	if _, ok := sumSvc.InUse(); ok {
		t.Fatal("local provider was treated as a cloud AI provider")
	}
	sum, err := sumSvc.Generate(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || modelSeen != "Qwen3.5 2B (Q4_K_M)" || sum.Model != "Qwen3.5 2B (Q4_K_M)" {
		t.Fatalf("calls=%d modelSeen=%q summary model=%q", calls, modelSeen, sum.Model)
	}
	if sum.Overview != "本地摘要" || !strings.Contains(sum.ContentMarkdown, "发布计划") {
		t.Fatalf("summary = %+v", sum)
	}
	if m, _ := lib.Get(id); m.SummaryStatus != "done" {
		t.Fatalf("media status = %q", m.SummaryStatus)
	}

	if _, err := sumSvc.UseProvider(""); err != nil {
		t.Fatal(err)
	}
	sumSvc.SetLocalEndpoint(nil)
	if _, err := sumSvc.UseProvider(ProviderLocal); err != nil {
		t.Fatal(err)
	}
	if _, err := sumSvc.Generate(context.Background(), id); !errors.Is(err, ErrNoLocal) {
		t.Errorf("local summary with no endpoint: %v", err)
	}
}
