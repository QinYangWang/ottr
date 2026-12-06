package translate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A fresh install translates through Index-Translate's free API: its chat
// completions endpoint, its model, and no key.
func TestDefaultProviderIsIndexTranslate(t *testing.T) {
	var path, model, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		var body struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		model = body.Model
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"1. Hello world"}}]}`))
	}))
	defer srv.Close()
	old := IndexBaseURL
	IndexBaseURL = srv.URL + "/v1"
	defer func() { IndexBaseURL = old }()

	trSvc, _, _ := setupTestTranslate(t)
	if got := trSvc.GetSettings().Provider; got != "index" {
		t.Fatalf("the default provider is %q, not index", got)
	}
	out, err := trSvc.TranslateTexts(context.Background(), []string{"你好世界"}, "zh", "en")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/chat/completions" || model != IndexModel {
		t.Errorf("the request went to %q for model %q", path, model)
	}
	if auth != "" {
		t.Errorf("the free API was sent a key: %q", auth)
	}
	if len(out) != 1 || out[0] != "Hello world" {
		t.Errorf("translated %q", out)
	}
}
