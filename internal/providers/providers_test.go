package providers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"ottr/internal/storage"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// A provider is saved with an ID, named for its host when it has no name,
// edited in place, seen by another store over the database, and removed.
func TestSaveListRemove(t *testing.T) {
	db := testDB(t)
	s := Open(db)
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Fatalf("a fresh database lists %+v, %v", list, err)
	}
	for _, p := range []AI{{Name: "x", Model: "m"}, {Name: "x", BaseURL: "https://api.example.com/v1"}} {
		if _, err := s.Save(p); !errors.Is(err, ErrIncomplete) {
			t.Errorf("%+v saved: %v", p, err)
		}
	}
	p, err := s.Save(AI{BaseURL: " https://api.example.com/v1 ", APIKey: "sk-1", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || p.Name != "api.example.com" || p.BaseURL != "https://api.example.com/v1" {
		t.Errorf("saved %+v", p)
	}
	p.Model = "m2"
	if _, err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	other := Open(db)
	if got, ok := other.Find(p.ID); !ok || !reflect.DeepEqual(got, p) {
		t.Errorf("another store finds %+v, %v; want %+v", got, ok, p)
	}
	if list, _ := other.List(); len(list) != 1 {
		t.Errorf("editing added a provider: %+v", list)
	}
	if err := s.Remove(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Find(p.ID); ok {
		t.Error("the removed provider is still found")
	}
}

func TestCustomHeadersAndPresetDefaults(t *testing.T) {
	// OpenCode Go preset sends User-Agent and a stable x-opencode-session for
	// both the zen/go and legacy inference/go routes.
	for _, base := range []string{"https://opencode.ai/zen/go/v1", "https://opencode.ai/inference/go/openai/v1"} {
		hdrs := PresetDefaultHeaders(base)
		if hdrs["User-Agent"] == "" || !strings.HasPrefix(hdrs["x-opencode-session"], "ottr-") {
			t.Fatalf("OpenCode Go (%s) default headers = %v", base, hdrs)
		}
	}
	// OpenRouter preset sends attribution headers.
	orHdrs := PresetDefaultHeaders("https://openrouter.ai/api/v1")
	if orHdrs["HTTP-Referer"] == "" || orHdrs["X-OpenRouter-Title"] != "Ottr" {
		t.Fatalf("OpenRouter default headers = %v", orHdrs)
	}

	// Custom headers override preset defaults case-insensitively.
	merged := ResolvedHeaders("https://opencode.ai/zen/go/v1", map[string]string{
		"user-agent": "my-custom-agent/2.0",
		"X-Team":     "alpha",
	})
	if merged["user-agent"] != "my-custom-agent/2.0" || merged["User-Agent"] != "" || merged["X-Team"] != "alpha" || merged["x-opencode-session"] == "" {
		t.Fatalf("ResolvedHeaders mismatch: %v", merged)
	}

	// ParseHeaders / FormatHeaders round-trip and persist via Store.Save.
	parsed := ParseHeaders("X-Foo: bar\n# comment\nX-Custom: baz:1\ninvalid\n")
	if parsed["X-Foo"] != "bar" || parsed["X-Custom"] != "baz:1" || len(parsed) != 2 {
		t.Fatalf("ParseHeaders = %v", parsed)
	}
	if formatted := FormatHeaders(parsed); formatted != "X-Custom: baz:1\nX-Foo: bar" {
		t.Fatalf("FormatHeaders = %q", formatted)
	}
	db := testDB(t)
	saved, err := Open(db).Save(AI{BaseURL: "https://opencode.ai/zen/go/v1", APIKey: "k", Model: "m", Headers: parsed})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := Open(db).Find(saved.ID)
	if !ok || !reflect.DeepEqual(got.Headers, parsed) {
		t.Fatalf("persisted headers = %v, want %v", got.Headers, parsed)
	}

	// Both Post and ListModelsWithHeaders forward custom headers on the wire.
	var gotPostHdr, gotListHdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			gotListHdr = r.Header.Clone()
			_, _ = w.Write([]byte(`{"data":[{"id":"m1"}]}`))
			return
		}
		gotPostHdr = r.Header.Clone()
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	custom := map[string]string{"X-Custom-Auth": "abc", "x-opencode-session": "sess-1"}
	if _, err := ListModelsWithHeaders(context.Background(), srv.URL+"/v1", "k", custom); err != nil {
		t.Fatal(err)
	}
	if gotListHdr.Get("X-Custom-Auth") != "abc" || gotListHdr.Get("x-opencode-session") != "sess-1" {
		t.Errorf("ListModelsWithHeaders headers = %v", gotListHdr)
	}
	if _, err := Post(context.Background(), Chat{
		Client: srv.Client(), URL: srv.URL + "/v1/chat/completions", APIKey: "k",
		BaseURL: srv.URL + "/v1", Model: "m1", Headers: custom, Body: map[string]any{"model": "m1"},
	}); err != nil {
		t.Fatal(err)
	}
	if gotPostHdr.Get("X-Custom-Auth") != "abc" || gotPostHdr.Get("x-opencode-session") != "sess-1" {
		t.Errorf("Post headers = %v", gotPostHdr)
	}
}

// Saves made at once each land: none reads the list another is writing.
func TestConcurrentSavesKeepEvery(t *testing.T) {
	db := testDB(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Open(db).Save(AI{BaseURL: "https://api.example.com/v1", Model: "m"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if list, _ := Open(db).List(); len(list) != 20 {
		t.Errorf("20 saves kept %d providers", len(list))
	}
}

// What translation and summaries saved before the list becomes its providers
// once: the added translation providers, the custom translation endpoint as
// "custom" and the summaries' endpoint as "llm", the same endpoint only once.
// Removing them afterwards does not bring them back.
func TestLegacyEndpointsBecomeProviders(t *testing.T) {
	db := testDB(t)
	for k, v := range map[string]string{
		"trans_providers": `[{"id":"p1","name":"Mine","baseUrl":"https://mine.example.com/v1","apiKey":"k","model":"m"}]`,
		"trans_base_url":  "https://api.deepseek.com/v1", "trans_api_key": "sk-d", "trans_model": "deepseek-chat",
		"llm_base_url": "https://api.deepseek.com/v1/", "llm_api_key": "sk-d", "llm_model": "deepseek-chat",
	} {
		if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	list, err := Open(db).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "p1" || list[1].ID != "custom" || list[1].Name != "api.deepseek.com" {
		t.Fatalf("the old endpoints became %+v", list)
	}
	if _, err := db.Exec(`UPDATE settings SET value = 'https://other.example.com/v1' WHERE key = 'llm_base_url'`); err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if err := Open(db).Remove(p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := Open(db).List(); len(list) != 0 {
		t.Errorf("removed providers came back: %+v", list)
	}
}

// A summaries endpoint unlike translation's becomes a provider of its own.
func TestLegacySummaryEndpointIsItsOwnProvider(t *testing.T) {
	db := testDB(t)
	for k, v := range map[string]string{"llm_base_url": "http://localhost:11434/v1", "llm_model": "qwen"} {
		if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := Open(db).List(); len(list) != 1 || list[0].ID != "llm" || list[0].Name != "localhost:11434" {
		t.Errorf("the summaries' endpoint became %+v", list)
	}
}
