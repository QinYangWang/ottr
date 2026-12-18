package translate

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"ottr/internal/providers"
)

func jsonChat(content string) string {
	raw, _ := json.Marshal(content)
	return `{"choices":[{"message":{"role":"assistant","content":` + string(raw) + `}}]}`
}

func messagesOf(t *testing.T, body string) (system, user string) {
	t.Helper()
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("not a chat request: %s", body)
	}
	for _, m := range req.Messages {
		switch m.Role {
		case "system":
			system = m.Content
		case "user":
			user = m.Content
		}
	}
	return system, user
}

func TestCorrectionPromptReturnsCorrectedSourceAndTranslation(t *testing.T) {
	url, h := fakeServer(t, func(string) string {
		return jsonChat(`[{"id":1,"corrected":"我们明天上午十点在三楼会议室开会。","translation":"We will meet in the third-floor meeting room at 10 a.m. tomorrow."}]`)
	})
	tr := NewOpenAICompatibleTranslator(url+"/v1", "k", "m", "")
	tr.correct = true
	lines, err := tr.TranslateLines(context.Background(), []string{"我们明天上午十点在三楼会议室开回。"}, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0].Corrected != "我们明天上午十点在三楼会议室开会。" || lines[0].Translated != "We will meet in the third-floor meeting room at 10 a.m. tomorrow." {
		t.Fatalf("corrected lines = %+v", lines)
	}
	_, _, body := h.last()
	system, user := messagesOf(t, body)
	if !strings.Contains(system, "proofreader") || !strings.Contains(system, "JSON array") || !strings.Contains(system, "speech-recognition errors") {
		t.Errorf("system prompt does not ask for JSON proofreading: %q", system)
	}
	if !strings.Contains(user, "我们明天上午十点在三楼会议室开回。") || !strings.Contains(user, "Correct obvious speech-recognition errors") {
		t.Errorf("user prompt lacks the source or correction instruction: %q", user)
	}
}

func TestCorrectionParsesFormatsAndFallsBack(t *testing.T) {
	cases := []struct {
		name, output, corrected, translated string
	}{
		{"array", `[{"id":1,"corrected":"修好了。","translation":"Fixed."}]`, "修好了。", "Fixed."},
		{"fenced", "```json\n[{\"id\":1,\"corrected\":\"修好了。\",\"translation\":\"Fixed.\"}]\n```", "修好了。", "Fixed."},
		{"wrapped", `{"lines":[{"id":1,"corrected":"修好了。","translation":"Fixed."}]}`, "修好了。", "Fixed."},
		{"fallback", "1. Fixed.", "", "Fixed."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseCorrectedTranslations(tc.output, 1)
			if len(got) != 1 || got[0].Corrected != tc.corrected || got[0].Translated != tc.translated {
				t.Fatalf("parsed %+v, want corrected=%q translated=%q", got, tc.corrected, tc.translated)
			}
		})
	}
}

func TestCorrectionOnlyForAIProvidersAndPersists(t *testing.T) {
	aiURL, ai := fakeServer(t, func(string) string {
		return jsonChat(`[{"id":1,"corrected":"Hello.","translation":"Hola."}]`)
	})
	indexURL, index := fakeServer(t, func(string) string { return chatAnswer("") })
	old := IndexBaseURL
	IndexBaseURL = indexURL + "/v1"
	defer func() { IndexBaseURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	if cfg, err := trSvc.SetCorrectSource(true); err != nil || !cfg.CorrectSource {
		t.Fatalf("SetCorrectSource(true) = %+v, %v", cfg, err)
	}
	db, _ := trSvc.store()
	reopened := NewService(nil, nil, nil)
	reopened.Open(db)
	if !reopened.GetSettings().CorrectSource {
		t.Fatal("CorrectSource did not persist")
	}

	// Index-Translate ignores correction even when the setting is on.
	if lines, err := trSvc.TranslateLiveLines(context.Background(), []string{"Hello."}, "en", "es"); err != nil {
		t.Fatal(err)
	} else if len(lines) != 1 || lines[0].Corrected != "" || lines[0].Translated != "Hello" {
		t.Fatalf("Index-Translate lines = %+v", lines)
	}
	_, _, body := index.last()
	if system, _ := messagesOf(t, body); strings.Contains(system, "proofreader") || strings.Contains(system, "JSON array") {
		t.Errorf("Index-Translate was given the proofreading prompt: %q", system)
	}

	p, err := trSvc.AI().Save(providers.AI{Name: "Proofreader", BaseURL: aiURL + "/v1", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	lines, err := trSvc.TranslateLiveLines(context.Background(), []string{"Hello"}, "en", "es")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0].Corrected != "Hello." || lines[0].Translated != "Hola." {
		t.Fatalf("AI lines = %+v", lines)
	}
	_, _, body = ai.last()
	system, user := messagesOf(t, body)
	if !strings.Contains(system, "JSON array") || !strings.Contains(user, "Correct obvious speech-recognition errors") {
		t.Errorf("AI provider missing correction prompt: system=%q user=%q", system, user)
	}
	if !strings.Contains(body, `"reasoning_effort":"none"`) {
		t.Errorf("live correction was not told not to think: %s", body)
	}
	if cfg, err := trSvc.SetCorrectSource(false); err != nil || cfg.CorrectSource {
		t.Fatalf("SetCorrectSource(false) = %+v, %v", cfg, err)
	}
}

func TestOfflineTranslateStoresCorrectedOriginal(t *testing.T) {
	url, _ := fakeServer(t, func(string) string {
		return jsonChat(`[{"id":1,"corrected":"我们明天开会。","translation":"We will meet tomorrow."}]`)
	})
	trSvc, asrSvc, lib := setupTestTranslate(t)
	db, _ := trSvc.store()
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio, transcript_status)
		VALUES ('demo', 'import', '/tmp/demo.mp4', ?, 1, 'done')`, "2026-12-09T09:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	mediaID, _ := res.LastInsertId()
	trRes, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'zh', ?)`, mediaID, "2026-12-09T09:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	trID, _ := trRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text) VALUES (?, 1, 0, 1500, '我们明天开回。')`, trID); err != nil {
		t.Fatal(err)
	}
	_ = asrSvc
	_ = lib
	p, err := trSvc.AI().Save(providers.AI{Name: "Proofreader", BaseURL: url + "/v1", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.SetCorrectSource(true); err != nil {
		t.Fatal(err)
	}
	tr, err := trSvc.Translate(context.Background(), mediaID, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Segments) != 1 || tr.Segments[0].OriginalText != "我们明天开会。" || tr.Segments[0].TranslatedText != "We will meet tomorrow." {
		t.Fatalf("translation segments = %+v", tr.Segments)
	}
	loaded, err := trSvc.Get(mediaID, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Segments) != 1 || loaded.Segments[0].OriginalText != "我们明天开会。" {
		t.Fatalf("loaded segments = %+v", loaded.Segments)
	}
}

func TestScreenOCRContextAndSettingPersist(t *testing.T) {
	url, h := fakeServer(t, func(string) string {
		return jsonChat(`[{"id":1,"corrected":"Hello.","translation":"Hola."}]`)
	})
	trSvc, _, _ := setupTestTranslate(t)
	if cfg, err := trSvc.SetScreenOCR(true); err != nil || !cfg.ScreenOCR {
		t.Fatalf("SetScreenOCR(true) = %+v, %v", cfg, err)
	}
	db, _ := trSvc.store()
	reopened := NewService(nil, nil, nil)
	reopened.Open(db)
	if !reopened.GetSettings().ScreenOCR {
		t.Fatal("ScreenOCR did not persist")
	}
	p, err := trSvc.AI().Save(providers.AI{Name: "Proofreader", BaseURL: url + "/v1", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.SetCorrectSource(true); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.TranslateLiveLinesWithContext(context.Background(), []string{"Hello"}, "en", "es", "Project Phoenix · release checklist"); err != nil {
		t.Fatal(err)
	}
	_, _, body := h.last()
	_, user := messagesOf(t, body)
	if !strings.Contains(user, "Project Phoenix") || !strings.Contains(user, "Optional screen text context") {
		t.Errorf("OCR context missing from prompt: %q", user)
	}
	if _, err := trSvc.TranslateLiveLines(context.Background(), []string{"Hello"}, "en", "es"); err != nil {
		t.Fatal(err)
	}
	_, _, body = h.last()
	if _, user := messagesOf(t, body); strings.Contains(user, "Project Phoenix") {
		t.Errorf("OCR context leaked into a request without context: %q", user)
	}
	// Local catalog adds Qwen3.5 0.8B/2B/4B while keeping earlier Qwen and
	// dedicated translation models for existing customers.
	offers := trSvc.LocalModels()
	ids := make([]string, len(offers))
	for i, o := range offers {
		ids[i] = o.ID
	}
	for _, want := range []string{"qwen3.5-0.8b-q4_k_m", "qwen3.5-2b-q4_k_m", "qwen3.5-4b-q4_k_m", "qwen3-4b-q4_k_m", "qwen3-8b-q4_k_m", "hy-mt3-1.8b-q4_k_m", "index-translate-2b-q4_k_m"} {
		found := false
		for _, id := range ids {
			if id == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("local offers %v miss %s", ids, want)
		}
	}
}
