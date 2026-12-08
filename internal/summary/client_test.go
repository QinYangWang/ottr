package summary

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ottr/internal/asr"
)

func TestFormatMarkdown(t *testing.T) {
	title := "Team Standup"
	overview := "Daily sync on product progress."
	keyPoints := []string{"Phase 1 done", "Phase 2 in review"}
	actionItems := []string{"Fix issue #12"}
	chapters := []Chapter{
		{StartMs: 0, Title: "Intro", Summary: "Greetings"},
		{StartMs: 60000, Title: "Updates", Summary: "Dev updates"},
	}
	highlights := []Highlight{
		{StartMs: 120000, Note: "Great launch stats"},
	}

	md := FormatMarkdown(title, overview, keyPoints, actionItems, chapters, highlights)
	if !strings.Contains(md, "# Team Standup — AI Summary") {
		t.Errorf("title missing: %s", md)
	}
	if !strings.Contains(md, "Daily sync on product progress.") {
		t.Errorf("overview missing: %s", md)
	}
	if !strings.Contains(md, "- Phase 1 done") {
		t.Errorf("key point missing: %s", md)
	}
	if !strings.Contains(md, "- [ ] Fix issue #12") {
		t.Errorf("action item missing: %s", md)
	}
	if !strings.Contains(md, "- **[01:00] Updates**: Dev updates") {
		t.Errorf("chapter missing or wrong time format: %s", md)
	}
	if !strings.Contains(md, "- **[02:00]**: Great launch stats") {
		t.Errorf("highlight missing or wrong time format: %s", md)
	}
}

func TestGenerateSummaryWithServer(t *testing.T) {
	expectedRes := llmSummaryResponse{
		Overview:    "Discussion on release plan.",
		KeyPoints:   []string{"Scope fixed", "Release next week"},
		ActionItems: []string{"QA testing"},
		Chapters: []Chapter{
			{StartMs: 0, Title: "Kickoff", Summary: "Welcome"},
		},
		Highlights: []Highlight{
			{StartMs: 5000, Note: "Ready to ship"},
		},
	}
	resJSON, _ := json.Marshal(expectedRes)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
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

	cfg := Endpoint{
		BaseURL: server.URL + "/v1",
		APIKey:  "test-key",
		Model:   "mock-model",
	}

	tr := asr.Transcript{
		Segments: []asr.Segment{
			{Idx: 1, StartMs: 0, EndMs: 4000, Text: "Hello team, let's talk about the release."},
		},
	}

	sum, err := GenerateSummary(context.Background(), cfg, "Release Sync", tr)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Overview != expectedRes.Overview {
		t.Errorf("overview: got %q, want %q", sum.Overview, expectedRes.Overview)
	}
	if len(sum.KeyPoints) != 2 || sum.KeyPoints[0] != "Scope fixed" {
		t.Errorf("key points: %+v", sum.KeyPoints)
	}
	if len(sum.Chapters) != 1 || sum.Chapters[0].Title != "Kickoff" {
		t.Errorf("chapters: %+v", sum.Chapters)
	}
	if !strings.Contains(sum.ContentMarkdown, "Discussion on release plan.") {
		t.Errorf("markdown missing overview: %s", sum.ContentMarkdown)
	}
}

func TestGenerateSummaryRequiresAPIKey(t *testing.T) {
	cfg := Endpoint{
		BaseURL: "https://api.deepseek.com/v1",
		APIKey:  "",
	}
	tr := asr.Transcript{
		Segments: []asr.Segment{{Text: "Hi"}},
	}
	_, err := GenerateSummary(context.Background(), cfg, "Demo", tr)
	if err == nil || !strings.Contains(err.Error(), "has no API key") {
		t.Fatalf("expected API Key error, got: %v", err)
	}
}

// The instruction shown in Settings fills its variables, and a template that
// asks for {transcript} does not get the transcript twice.
func TestUserPromptFillsVariables(t *testing.T) {
	c := &completer{prompt: "Summarize in {language}."}
	got := c.userPrompt("Demo", "1. hello", "zh")
	if !strings.Contains(got, "Summarize in Chinese.") {
		t.Errorf("language variable not filled: %q", got)
	}
	if !strings.Contains(got, "1. hello") || strings.Count(got, "1. hello") != 1 {
		t.Errorf("transcript missing or doubled: %q", got)
	}

	c = &completer{prompt: "Only this: {transcript}"}
	got = c.userPrompt("Demo", "1. hello", "en")
	if strings.Count(got, "1. hello") != 1 {
		t.Errorf("transcript doubled: %q", got)
	}
}

// The provider's thinking level goes out as reasoning_effort, and none goes
// out for a provider without one.
func TestSummaryAsksToThinkAsSaved(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		b, _ := json.Marshal(req["reasoning_effort"])
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"overview\":\"o\"}"}}]}`))
	}))
	defer server.Close()
	tr := asr.Transcript{Segments: []asr.Segment{{Idx: 1, EndMs: 1000, Text: "Hi"}}}
	for _, thinking := range []string{"medium", ""} {
		cfg := Endpoint{BaseURL: server.URL + "/v1", APIKey: "k", Model: "m", Thinking: thinking}
		if _, err := GenerateSummary(context.Background(), cfg, "Demo", tr); err != nil {
			t.Fatal(err)
		}
	}
	if len(bodies) != 2 || bodies[0] != `"medium"` || bodies[1] != "null" {
		t.Errorf("reasoning_effort sent: %v", bodies)
	}
}

func TestGenerateSummaryUsesConfiguredLanguage(t *testing.T) {
	var prompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) >= 2 {
			prompts = append(prompts, req.Messages[1].Content)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"overview\":\"o\"}"}}]}`))
	}))
	defer server.Close()

	tr := asr.Transcript{
		Language: "en",
		Segments: []asr.Segment{{Idx: 1, EndMs: 1000, Text: "Hello team."}},
	}
	// Explicit target language overrides transcript language.
	cfg := Endpoint{BaseURL: server.URL + "/v1", APIKey: "k", Model: "m", Language: "zh"}
	if _, err := GenerateSummary(context.Background(), cfg, "Demo", tr); err != nil {
		t.Fatal(err)
	}
	// Empty target language follows transcript language.
	cfg.Language = ""
	if _, err := GenerateSummary(context.Background(), cfg, "Demo", tr); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 2 || !strings.Contains(prompts[0], "Write in Chinese.") || !strings.Contains(prompts[1], "Write in English.") {
		t.Fatalf("unexpected prompts: %q", prompts)
	}
	if got := rollupUserPrompt("Demo", []*llmSummaryResponse{{Overview: "o"}}, "ja"); !strings.Contains(got, "Write in Japanese.") {
		t.Errorf("rollup prompt missing language instruction: %q", got)
	}
}

func TestChapterAndHighlightUnmarshalSnakeAndCamelStartMs(t *testing.T) {
	raw := `{
		"overview": "o",
		"chapters": [
			{"start_ms": 12500, "title": "Snake", "summary": "s1"},
			{"startMs": 45000, "title": "Camel", "summary": "s2"}
		],
		"highlights": [
			{"start_ms": 9100, "note": "n1"},
			{"startMs": 30200, "note": "n2"}
		]
	}`
	var got llmSummaryResponse
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.Chapters) != 2 || got.Chapters[0].StartMs != 12500 || got.Chapters[1].StartMs != 45000 {
		t.Fatalf("unexpected chapters: %+v", got.Chapters)
	}
	if len(got.Highlights) != 2 || got.Highlights[0].StartMs != 9100 || got.Highlights[1].StartMs != 30200 {
		t.Fatalf("unexpected highlights: %+v", got.Highlights)
	}
}
