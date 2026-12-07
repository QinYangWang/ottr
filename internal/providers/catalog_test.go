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
		"https://api.openai.com/v1/chat/completions":              "https://api.openai.com/v1",
		"https://open.bigmodel.cn/api/paas/v4/chat/completions/":  "https://open.bigmodel.cn/api/paas/v4",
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

// A vendor with a China station is one entry: either station's address is
// it, the global one by default, and each has its own key page.
func TestRegionsAreOnePreset(t *testing.T) {
	for _, c := range []struct{ base, id, region string }{
		{"https://api.moonshot.ai/v1", "moonshot", "Global"},
		{"https://api.moonshot.cn/v1/", "moonshot", "China"},
		{"https://dashscope-intl.aliyuncs.com/compatible-mode/v1", "qwen", "Global"},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen", "China"},
	} {
		p, ok := PresetOf(c.base)
		if !ok || p.ID != c.id {
			t.Errorf("%s is preset %q, %v", c.base, p.ID, ok)
			continue
		}
		if r, ok := p.RegionOf(c.base); !ok || r.Name != c.region || r.KeysURL == "" {
			t.Errorf("%s is region %+v, %v", c.base, r, ok)
		}
		if p.BaseURL != p.Regions[0].BaseURL {
			t.Errorf("%s defaults to %s, not its global station", p.ID, p.BaseURL)
		}
	}
	for _, gone := range []string{"https://api.siliconflow.cn/v1", "http://localhost:1234/v1"} {
		if p, ok := PresetOf(gone); ok {
			t.Errorf("%s is still preset %q", gone, p.ID)
		}
	}
}
