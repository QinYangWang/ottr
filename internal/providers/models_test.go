package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The endpoint's data array becomes the list, the key rides as a bearer
// token, a non-2xx answer and a non-list answer are errors, and a provider
// with no address is refused without a request.
func TestListModels(t *testing.T) {
	var gotAuth, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"id": "model-a"}, {"id": ""}, {"id": "model-b"}},
		})
	}))
	defer server.Close()

	ids, err := ListModels(context.Background(), server.URL+"/v1/", "sk-x")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "model-a" || ids[1] != "model-b" {
		t.Errorf("listed %v", ids)
	}
	if gotAuth != "Bearer sk-x" || gotPath != "/v1/models" {
		t.Errorf("the request went %s %s", gotAuth, gotPath)
	}

	if _, err := ListModels(context.Background(), "", ""); err == nil {
		t.Error("no address fetched")
	}
}

// An endpoint that refuses or answers something that is not a model list
// reports it rather than listing nothing.
func TestListModelsErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	if _, err := ListModels(context.Background(), server.URL, "bad"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("a 401 listed no error: %v", err)
	}
}

// An address whose path names its version, as Zhipu's /v4, is listed there,
// not under /v4/v1.
func TestListModelsAtAVersionedAddress(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"data":[{"id":"glm-4-flash"}]}`))
	}))
	defer server.Close()
	if _, err := ListModels(context.Background(), server.URL+"/api/paas/v4", "k"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/paas/v4/models" {
		t.Errorf("listed at %s", gotPath)
	}
}
