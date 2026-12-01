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
	BaseURL string // its OpenAI-compatible base, as Endpoint takes it
	KeysURL string // where an API key is got; "" for a local server
	NoKey   bool   // a local server: no key needed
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
	{ID: "moonshot", Name: "Kimi", BaseURL: "https://api.moonshot.ai/v1", KeysURL: "https://platform.kimi.ai/console/api-keys"},
	{ID: "moonshot-cn", Name: "Kimi (China)", BaseURL: "https://api.moonshot.cn/v1", KeysURL: "https://platform.kimi.com/console/api-keys"},
	{ID: "zhipu", Name: "Zhipu GLM", BaseURL: "https://open.bigmodel.cn/api/paas/v4", KeysURL: "https://open.bigmodel.cn/usercenter/proj-mgmt/apikeys"},
	{ID: "qwen", Name: "Qwen", Note: "DashScope · intl",
		BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", KeysURL: "https://modelstudio.console.alibabacloud.com/?tab=playground#/api-key"},
	{ID: "qwen-cn", Name: "Qwen (China)", Note: "DashScope · China",
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", KeysURL: "https://bailian.console.aliyun.com/?tab=model#/api-key"},
	{ID: "xiaomi", Name: "Xiaomi MiMo", Note: "pay as you go", BaseURL: "https://api.xiaomimimo.com/v1", KeysURL: "https://platform.xiaomimimo.com"},
	{ID: "siliconflow", Name: "SiliconFlow", BaseURL: "https://api.siliconflow.cn/v1", KeysURL: "https://cloud.siliconflow.cn/account/ak"},
	{ID: "xai", Name: "xAI", BaseURL: "https://api.x.ai/v1", KeysURL: "https://console.x.ai"},
	{ID: "mistral", Name: "Mistral", BaseURL: "https://api.mistral.ai/v1", KeysURL: "https://console.mistral.ai/api-keys"},
	{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", KeysURL: "https://console.groq.com/keys"},
	{ID: "ollama", Name: "Ollama", Note: "your local models", BaseURL: "http://localhost:11434/v1", NoKey: true},
	{ID: "lmstudio", Name: "LM Studio", Note: "local server, port 1234 by default", BaseURL: "http://localhost:1234/v1", NoKey: true},
}

// PresetOf is the catalog entry a provider's address is, and whether it is
// one.
func PresetOf(baseURL string) (Preset, bool) {
	for _, p := range Catalog {
		if sameBase(p.BaseURL, baseURL) {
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
func Endpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if u, err := url.Parse(base); err == nil && versioned.MatchString(u.Path) {
		return base
	}
	return base + "/v1"
}
