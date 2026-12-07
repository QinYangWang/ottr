package providers

import (
	"net/url"
	"regexp"
	"strings"
)

// Preset is a provider the Translate page offers as a card of its own: where
// its OpenAI-compatible API is, and where its keys are got.
type Preset struct {
	ID      string
	Name    string
	Note    string // one line under the name
	BaseURL string // its OpenAI-compatible base, as Endpoint takes it; its first region's
	KeysURL string // where an API key is got; "" for a local server
	NoKey   bool   // a local server: no key needed
	// Regions are the vendor's stations, its global one first, for a
	// vendor whose China station is a service of its own, with its own
	// address and keys. Its dialog chooses between them.
	Regions []Region
}

// Region is one of a vendor's stations: its name (as the window labels it),
// address and key page.
type Region struct {
	Name, BaseURL, KeysURL string
}

// RegionOf is the region of the preset whose address baseURL is, and
// whether it is one.
func (p Preset) RegionOf(baseURL string) (Region, bool) {
	for _, r := range p.Regions {
		if sameBase(r.BaseURL, baseURL) {
			return r, true
		}
	}
	return Region{}, false
}

// regions makes a preset's stations, the first its default address and keys.
func regions(p Preset, rs ...Region) Preset {
	p.Regions, p.BaseURL, p.KeysURL = rs, rs[0].BaseURL, rs[0].KeysURL
	return p
}

// Catalog lists the providers the Translate page offers, in its order. The
// entries — vendors' OpenAI-compatible bases and key pages — follow magpie's
// provider presets (github.com/yetone/magpie, internal/provider/presets.go,
// MIT), cut to the vendors whose chat models translate.
var Catalog = []Preset{
	{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", KeysURL: "https://platform.openai.com/api-keys"},
	{ID: "google", Name: "Google Gemini", Note: "Gemini Developer API",
		BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", KeysURL: "https://aistudio.google.com/apikey"},
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", KeysURL: "https://platform.deepseek.com/api_keys"},
	{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeysURL: "https://openrouter.ai/keys"},
	{ID: "opencode-go", Name: "OpenCode Go", Note: "open coding models",
		BaseURL: "https://opencode.ai/inference/go/openai/v1", KeysURL: "https://opencode.ai/auth"},
	regions(Preset{ID: "moonshot", Name: "Kimi"},
		Region{"Global", "https://api.moonshot.ai/v1", "https://platform.kimi.ai/console/api-keys"},
		Region{"China", "https://api.moonshot.cn/v1", "https://platform.kimi.com/console/api-keys"}),
	{ID: "zhipu", Name: "Zhipu GLM", BaseURL: "https://open.bigmodel.cn/api/paas/v4", KeysURL: "https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys"},
	regions(Preset{ID: "qwen", Name: "Qwen", Note: "DashScope"},
		Region{"Global", "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
		Region{"China", "https://dashscope.aliyuncs.com/compatible-mode/v1", "https://bailian.console.aliyun.com/?tab=model#/api-key"}),
	{ID: "xiaomi", Name: "Xiaomi MiMo", Note: "pay as you go", BaseURL: "https://api.xiaomimimo.com/v1", KeysURL: "https://platform.xiaomimimo.com"},
	{ID: "xai", Name: "xAI", BaseURL: "https://api.x.ai/v1", KeysURL: "https://console.x.ai"},
	{ID: "mistral", Name: "Mistral", BaseURL: "https://api.mistral.ai/v1", KeysURL: "https://console.mistral.ai/api-keys"},
	{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", KeysURL: "https://console.groq.com/keys"},
	{ID: "ollama", Name: "Ollama", Note: "your local models", BaseURL: "http://localhost:11434/v1", NoKey: true},
}

// PresetOf is the catalog entry a provider's address is, any of its regions',
// and whether it is one.
func PresetOf(baseURL string) (Preset, bool) {
	for _, p := range Catalog {
		if _, ok := p.RegionOf(baseURL); ok || sameBase(p.BaseURL, baseURL) {
			return p, true
		}
	}
	return Preset{}, false
}

func sameBase(a, b string) bool {
	return strings.TrimRight(strings.TrimSpace(a), "/") == strings.TrimRight(strings.TrimSpace(b), "/")
}

// versioned is a path that names its API version, as /v1, /v4 or
// /v1beta/openai do.
var versioned = regexp.MustCompile(`/v\d+[a-z]*(/|$)`)

// Endpoint is the base requests go under: the address as typed when its path
// names a version (/v1, Zhipu's /v4, Gemini's /v1beta/openai), else with /v1
// after it, as a bare host or an older custom address was always asked.
// A trailing /chat/completions is stripped so callers can append it safely.
func Endpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(strings.ToLower(base), "/chat/completions") {
		base = strings.TrimRight(base[:len(base)-len("/chat/completions")], "/")
	}
	if u, err := url.Parse(base); err == nil && versioned.MatchString(u.Path) {
		return base
	}
	return base + "/v1"
}
