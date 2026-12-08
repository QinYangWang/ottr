package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// The thinking levels a provider's model can be asked for, from the least.
// Default sends nothing, so the model thinks as it does by default; Off asks
// it not to think. Not every provider takes every level (ThinkingStops).
const (
	ThinkingDefault = ""
	ThinkingOff     = "off"
	ThinkingLow     = "low"
	ThinkingMedium  = "medium"
	ThinkingHigh    = "high"
	ThinkingMax     = "max"
)

// ThinkingLevels are every level, from the least.
var ThinkingLevels = []string{ThinkingDefault, ThinkingOff, ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingMax}

// dialect is how one provider's chat requests ask for a level: the levels
// it can express, past Default, and the fields that ask for one.
type dialect struct {
	levels []string
	fields func(level string) map[string]any
}

// effort asks with reasoning_effort, OpenAI's field: the level's own name,
// or the provider's name for it in names.
func effort(names map[string]string) func(string) map[string]any {
	return func(level string) map[string]any {
		if name, ok := names[level]; ok {
			level = name
		}
		return map[string]any{"reasoning_effort": level}
	}
}

// The dialects, after each provider's documentation of its OpenAI-compatible
// chat completions (as of 2026-11). Within a provider the levels a model
// takes still differ; a level one rejects is left out (Post).
var (
	offIsNone = map[string]string{ThinkingOff: "none"}
	upToHigh  = []string{ThinkingOff, ThinkingLow, ThinkingMedium, ThinkingHigh}
	upToMax   = []string{ThinkingOff, ThinkingLow, ThinkingMedium, ThinkingHigh, ThinkingMax}

	// generic is a provider Ottr knows nothing of, and OpenAI-compatible
	// servers that take reasoning_effort's common levels.
	generic = dialect{upToHigh, effort(offIsNone)}

	// thinkingType switches thinking with a thinking object, then sets its
	// effort with reasoning_effort: Zhipu GLM and Kimi.
	thinkingType = dialect{
		levels: []string{ThinkingOff, ThinkingLow, ThinkingHigh, ThinkingMax},
		fields: func(level string) map[string]any {
			if level == ThinkingOff {
				return map[string]any{"thinking": map[string]any{"type": "disabled"}}
			}
			return map[string]any{"reasoning_effort": level}
		},
	}

	// budget switches thinking with enable_thinking and bounds it with a
	// token budget, which DashScope requires while thinking is on: Qwen, at
	// either station. The budgets are Google's for the same levels.
	budget = dialect{
		levels: upToHigh,
		fields: func(level string) map[string]any {
			tokens := map[string]int{ThinkingLow: 1024, ThinkingMedium: 8192, ThinkingHigh: 24576}[level]
			if tokens == 0 {
				return map[string]any{"enable_thinking": false}
			}
			return map[string]any{"enable_thinking": true, "thinking_budget": tokens}
		},
	}

	dialects = map[string]dialect{
		"openai":  {upToMax, effort(offIsNone)},
		"mistral": {upToMax, effort(offIsNone)},
		"ollama":  {upToMax, effort(offIsNone)},
		"google":  generic, // Off holds on Gemini 2.5 Flash only
		"groq":    generic,
		"xai":     {upToMax, effort(map[string]string{ThinkingOff: "none", ThinkingMax: "xhigh"})},
		// DeepSeek maps medium to high itself, so it is not offered.
		"deepseek": {[]string{ThinkingOff, ThinkingLow, ThinkingHigh, ThinkingMax}, effort(offIsNone)},
		"zhipu":    thinkingType,
		"moonshot": thinkingType,
		"qwen":     budget,
		"openrouter": {upToMax, func(level string) map[string]any {
			if level == ThinkingOff {
				level = "none"
			}
			return map[string]any{"reasoning": map[string]any{"effort": level}}
		}},
	}
)

func dialectOf(baseURL string) dialect {
	if preset, ok := PresetOf(baseURL); ok {
		if d, ok := dialects[preset.ID]; ok {
			return d
		}
	}
	return generic
}

// ThinkingStops are the levels the provider at baseURL can be asked for,
// Default first.
func ThinkingStops(baseURL string) []string {
	return append([]string{ThinkingDefault}, dialectOf(baseURL).levels...)
}

// ThinkingFields are the fields a chat request to the provider at baseURL
// carries to ask for level: nil for Default and for a level it does not take.
func ThinkingFields(baseURL, level string) map[string]any {
	d := dialectOf(baseURL)
	for _, l := range d.levels {
		if l == level {
			return d.fields(level)
		}
	}
	return nil
}

// rejected remembers, for this run, the levels a model refused: the
// provider's message, by the model and the level. shortcut: it is not saved,
// so the first request after a restart asks again; save it with the provider
// if the extra request shows up.
var rejected = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

func rejectedKey(baseURL, model, level string) string {
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") + "\x00" + model + "\x00" + level
}

// RejectedThinking is the provider's message when the model refused to be
// asked for level, which its requests then go without, and whether it did.
func RejectedThinking(baseURL, model, level string) (string, bool) {
	rejected.Lock()
	defer rejected.Unlock()
	msg, ok := rejected.m[rejectedKey(baseURL, model, level)]
	return msg, ok
}

// Chat is one chat completions request to an AI provider.
type Chat struct {
	Client   *http.Client
	URL      string // the chat completions URL
	APIKey   string
	BaseURL  string // the provider's address, which says how it asks for thinking
	Model    string
	Thinking string // the level to ask for
	Body     any    // the request without thinking: model, messages, temperature
	// UserAgent replaces Go's for a service that wants its own clients'.
	UserAgent string
	// Headers are custom HTTP headers merged over any preset defaults.
	Headers map[string]string
}

// ErrLimited is a provider answering 429: too many requests for now.
var ErrLimited = errors.New("the provider asks to slow down")

// StatusError is a provider answering with an HTTP error status and a
// non-JSON body, such as an HTML gateway timeout or reverse-proxy error page.
type StatusError struct {
	Code   int
	Status string
	Body   string
}

func (e *StatusError) Error() string {
	status := strings.TrimSpace(e.Status)
	if status == "" {
		status = strings.TrimSpace(fmt.Sprintf("%d %s", e.Code, http.StatusText(e.Code)))
	}
	snippet := strings.TrimSpace(e.Body)
	if snippet == "" || strings.HasPrefix(snippet, "<") {
		return fmt.Sprintf("HTTP %s", status)
	}
	if len(snippet) > 160 {
		snippet = snippet[:160] + "..."
	}
	return fmt.Sprintf("HTTP %s: %s", status, snippet)
}

// Post sends the request and returns the response body, whatever its
// status when the body is JSON, and ErrLimited with it for a 429. Non-JSON
// HTTP error responses (e.g. HTML 504/502/404 pages) return a *StatusError.
// A provider that answers 400 to a request asking for a thinking level is
// asked once more without it; when that answer is not refused too, the
// model is remembered as not taking the level (RejectedThinking), and later
// requests go without it.
func Post(ctx context.Context, r Chat) ([]byte, error) {
	fields := ThinkingFields(r.BaseURL, r.Thinking)
	if _, refused := RejectedThinking(r.BaseURL, r.Model, r.Thinking); refused {
		fields = nil
	}
	status, statusText, body, err := post(ctx, r, fields)
	if err == nil && status == http.StatusBadRequest && fields != nil {
		var retryBody []byte
		if status, statusText, retryBody, err = post(ctx, r, nil); err != nil {
			return nil, err
		}
		if status < http.StatusBadRequest {
			rejected.Lock()
			rejected.m[rejectedKey(r.BaseURL, r.Model, r.Thinking)] = errorMessage(body)
			rejected.Unlock()
		}
		body = retryBody
	}
	if err == nil {
		switch {
		case status == http.StatusTooManyRequests:
			err = ErrLimited
		case status >= http.StatusBadRequest && !json.Valid(body):
			err = &StatusError{Code: status, Status: statusText, Body: string(body)}
		}
	}
	return body, err
}

func post(ctx context.Context, r Chat, fields map[string]any) (int, string, []byte, error) {
	payload, err := withFields(r.Body, fields)
	if err != nil {
		return 0, "", nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.URL, bytes.NewReader(payload))
	if err != nil {
		return 0, "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.APIKey)
	}
	for k, v := range ResolvedHeaders(r.BaseURL, r.Headers) {
		req.Header.Set(k, v)
	}
	if r.UserAgent != "" {
		req.Header.Set("User-Agent", r.UserAgent)
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return 0, "", nil, fmt.Errorf("AI request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Status, body, err
}

// withFields is body as JSON with fields added at its top level.
func withFields(body any, fields map[string]any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil || len(fields) == 0 {
		return payload, err
	}
	var m map[string]any
	if err := json.Unmarshal(payload, &m); err != nil {
		return nil, err
	}
	for k, v := range fields {
		m[k] = v
	}
	return json.Marshal(m)
}

// errorMessage is the message of an OpenAI-style error body, or the body.
func errorMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return strings.TrimSpace(string(body))
}
