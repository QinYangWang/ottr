package providers

import (
	"net/url"
	"testing"
)

// Requests go under an address whose path names its version as typed, and
// under /v1 after one that does not.
func TestEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.deepseek.com":                                "https://api.deepseek.com/v1",
		"https://api.deepseek.com/v1/":                            "https://api.deepseek.com/v1",
		"https://open.bigmodel.cn/api/paas/v4":                    "https://open.bigmodel.cn/api/paas/v4",
		"https://generativelanguage.googleapis.com/v1beta/openai": "https://generativelanguage.googleapis.com/v1beta/openai",
		"https://api.groq.com/openai/v1":                          "https://api.groq.com/openai/v1",
		"https://relay.example.com/openai":                        "https://relay.example.com/openai/v1",
		"https://vendor.example.com/v1x/api":                      "https://vendor.example.com/v1x/api",
		" http://localhost:11434 ":                                "http://localhost:11434/v1",
	} {
		if got := Endpoint(in); got != want {
			t.Errorf("Endpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every catalog entry has an ID, a name and an address asked as typed; a key
// page unless it is a local server; and the IDs are unique.
func TestCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Catalog {
		if p.ID == "" || p.Name == "" || seen[p.ID] {
			t.Errorf("entry %+v", p)
		}
		seen[p.ID] = true
		if Endpoint(p.BaseURL) != p.BaseURL {
			t.Errorf("%s: %s would be asked at %s", p.ID, p.BaseURL, Endpoint(p.BaseURL))
		}
		if u, err := url.Parse(p.BaseURL); err != nil || u.Host == "" {
			t.Errorf("%s: address %q", p.ID, p.BaseURL)
		}
		if p.NoKey == (p.KeysURL != "") {
			t.Errorf("%s: a key page %q with NoKey %v", p.ID, p.KeysURL, p.NoKey)
		}
	}
	if p, ok := PresetOf("https://api.deepseek.com/v1/"); !ok || p.ID != "deepseek" {
		t.Errorf("DeepSeek's address is %+v, %v", p, ok)
	}
	if _, ok := PresetOf("https://relay.example.com/v1"); ok {
		t.Error("a custom address is a catalog entry")
	}
}
