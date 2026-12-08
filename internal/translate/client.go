package translate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"ottr/internal/providers"
)

// sharedTransport pools TCP/TLS/HTTP2 connections across translation requests
// so live subtitle lines and parallel batches reuse warm connections.
var sharedTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 64
	t.MaxIdleConnsPerHost = 16
	t.IdleConnTimeout = 90 * time.Second
	return t
}()

var (
	sharedLLMClient     = &http.Client{Transport: sharedTransport, Timeout: 60 * time.Second}
	sharedMachineClient = &http.Client{Transport: sharedTransport, Timeout: 30 * time.Second}
)

// Translator translates a slice of texts from source language to target language.
type Translator interface {
	Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error)
}

// OpenAICompatibleTranslator translates subtitles via any OpenAI-compatible completions endpoint.
type OpenAICompatibleTranslator struct {
	client  *http.Client
	baseURL string
	apiKey  string
	model   string
	prompt  string
	// address is the provider's address as saved, which says how it asks
	// for thinking; thinking is the level to ask for (providers.Thinking*).
	address, thinking string
	// headers are optional custom HTTP headers merged over preset defaults.
	headers map[string]string
	// index is Index-Translate, a translation model: it decodes greedily,
	// as its authors advise, and is asked as its own client asks.
	index bool
	// local is the built-in llama-server sidecar: decodes greedily with
	// KV-cache prompt reuse and strips any <think>...</think> tags.
	local bool
	// capped bounds each reply by the lines asked for (maxTokens), so that
	// a model repeating itself stops; only where it does not think, whose
	// thinking would count against the bound.
	capped bool
}

// ErrEmpty is a reply with no text: an error, not an empty translation,
// which would look translated.
var ErrEmpty = errors.New("the translator answered with no text")

// IndexUserAgent is what Index-Translate's own client sends: the public
// endpoint's firewall has been seen to want it (Tomoru, ADR 004, 2026-11).
const IndexUserAgent = "Index-Translate-Client/1.0"

// maxTokens is the reply a line takes at most: 128 tokens and as many again
// as the line has characters, enough for a long line's translation.
func maxTokens(texts []string) int {
	n := 0
	for _, t := range texts {
		n += 128 + len([]rune(t))
	}
	return n
}

func NewOpenAICompatibleTranslator(baseURL, apiKey, model, prompt string) *OpenAICompatibleTranslator {
	address := baseURL
	baseURL = strings.TrimRight(baseURL, "/")
	baseURL = providers.Endpoint(baseURL)
	if model == "" {
		model = "gpt-4o-mini"
	}
	if prompt == "" {
		prompt = DefaultPrompt
	}
	return &OpenAICompatibleTranslator{
		client:  sharedLLMClient,
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		prompt:  prompt,
		address: address,
	}
}

type chatRequest struct {
	Model              string         `json:"model"`
	Messages           []chatMessage  `json:"messages"`
	Temperature        float64        `json:"temperature"`
	MaxTokens          int            `json:"max_tokens,omitempty"`
	CachePrompt        bool           `json:"cache_prompt,omitempty"`
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Batch bounds keep each chat completions request well below upstream
// gateway timeouts (e.g. Index-Translate's 30s proxy timeout) and model
// output-length limits.
const (
	indexMaxBatchLines    = 10
	indexMaxBatchChars    = 800
	indexBatchConcurrency = 3
	llmMaxBatchLines      = 30
	llmMaxBatchChars      = 3000
	llmBatchConcurrency   = 4
)

func (o *OpenAICompatibleTranslator) Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	maxLines, maxChars, workers := llmMaxBatchLines, llmMaxBatchChars, llmBatchConcurrency
	if o.index || o.local {
		maxLines, maxChars, workers = indexMaxBatchLines, indexMaxBatchChars, indexBatchConcurrency
		if o.local {
			workers = 2 // match llama-server -np 2 parallel slots
		}
	}
	chunks := chunkTexts(texts, maxLines, maxChars)
	if len(chunks) == 1 {
		return o.translateBatch(ctx, chunks[0], sourceLang, targetLang)
	}
	results := make([][]string, len(chunks))
	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	sem := make(chan struct{}, min(workers, len(chunks)))
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	for i, part := range chunks {
		if batchCtx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, lines []string) {
			defer wg.Done()
			defer func() { <-sem }()
			if batchCtx.Err() != nil {
				return
			}
			translated, err := o.translateBatch(batchCtx, lines, sourceLang, targetLang)
			if err != nil {
				errOnce.Do(func() {
					firstErr = err
					cancel()
				})
				return
			}
			results[idx] = translated
		}(i, part)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	out := make([]string, 0, len(texts))
	for _, part := range results {
		out = append(out, part...)
	}
	return out, nil
}

func chunkTexts(texts []string, maxLines, maxChars int) [][]string {
	var chunks [][]string
	start, chars := 0, 0
	for i, t := range texts {
		n := len([]rune(t))
		if i > start && (i-start >= maxLines || chars+n > maxChars) {
			chunks = append(chunks, texts[start:i])
			start, chars = i, 0
		}
		chars += n
	}
	if start < len(texts) {
		chunks = append(chunks, texts[start:])
	}
	return chunks
}

func (o *OpenAICompatibleTranslator) translateBatch(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	out, err := o.translateOnce(ctx, texts, sourceLang, targetLang)
	if err != nil && len(texts) > 1 && ctx.Err() == nil && isSplittableError(err) {
		mid := len(texts) / 2
		left, lerr := o.translateBatch(ctx, texts[:mid], sourceLang, targetLang)
		if lerr != nil {
			return nil, lerr
		}
		right, rerr := o.translateBatch(ctx, texts[mid:], sourceLang, targetLang)
		if rerr != nil {
			return nil, rerr
		}
		return append(left, right...), nil
	}
	return out, err
}

func isSplittableError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var statusErr *providers.StatusError
	if errors.As(err, &statusErr) {
		switch statusErr.Code {
		case http.StatusGatewayTimeout,
			http.StatusBadGateway,
			http.StatusServiceUnavailable,
			http.StatusRequestEntityTooLarge:
			return true
		}
	}
	return false
}

// translateLangName expands short ISO language codes into clear English names
// so general-purpose AI models reliably translate into the requested language
// rather than misreading bare codes like "zh" or "ja".
func translateLangName(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "auto", "und":
		return "the source language"
	case "zh", "zh-cn", "zh-hans":
		return "Simplified Chinese"
	case "zh-tw", "zh-hant":
		return "Traditional Chinese"
	case "en":
		return "English"
	case "ja":
		return "Japanese"
	case "ko":
		return "Korean"
	case "yue":
		return "Cantonese"
	case "es":
		return "Spanish"
	case "fr":
		return "French"
	case "de":
		return "German"
	case "it":
		return "Italian"
	case "pt":
		return "Portuguese"
	case "ru":
		return "Russian"
	case "ar":
		return "Arabic"
	case "hi":
		return "Hindi"
	default:
		return code
	}
}

func (o *OpenAICompatibleTranslator) translateOnce(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	from := translateLangName(sourceLang)
	to := translateLangName(targetLang)
	prompt := strings.ReplaceAll(o.prompt, "{source}", from)
	prompt = strings.ReplaceAll(prompt, "{target}", to)
	prompt += "\n\n"

	for i, t := range texts {
		prompt += fmt.Sprintf("%d. %s\n", i+1, t)
	}

	systemPrompt := fmt.Sprintf(
		"You are a professional subtitle translator. Translate every numbered line faithfully into %s. "+
			"Keep the exact line numbers and output ONLY the translated lines in %s, with no explanations or source text.",
		to, to,
	)
	req := chatRequest{
		Model: o.model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: prompt},
		},
		Temperature: 0.2,
	}
	chat := providers.Chat{
		Client: o.client, URL: o.baseURL + "/chat/completions", APIKey: o.apiKey,
		BaseURL: o.address, Model: o.model, Thinking: o.thinking, Headers: o.headers,
	}
	if o.index {
		req.Temperature, chat.UserAgent = 0, IndexUserAgent
	}
	if o.local {
		req.Temperature, req.CachePrompt = 0, true
		req.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}
	if o.capped {
		req.MaxTokens = maxTokens(texts)
	}
	chat.Body = req
	body, err := providers.Post(ctx, chat)
	if err != nil {
		return nil, fmt.Errorf("llm request failed: %w", err)
	}
	var chatRes chatResponse
	if err := json.Unmarshal(body, &chatRes); err != nil {
		if strings.HasPrefix(strings.TrimSpace(string(body)), "<") {
			return nil, errors.New("decode llm response: endpoint returned HTML instead of JSON")
		}
		return nil, fmt.Errorf("decode llm response: %w", err)
	}
	if chatRes.Error != nil && chatRes.Error.Message != "" {
		return nil, errors.New(chatRes.Error.Message)
	}
	if len(chatRes.Choices) == 0 {
		return nil, errors.New("empty response from translation model")
	}

	raw := stripThinkTags(chatRes.Choices[0].Message.Content)
	if strings.TrimSpace(raw) == "" {
		return nil, ErrEmpty
	}
	return parseNumberedTranslations(raw, len(texts)), nil
}

// stripThinkTags removes optional <think>...</think> reasoning blocks emitted
// by models like Hy-MT2 fast-thinking so only the translation text remains.
func stripThinkTags(s string) string {
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			return s
		}
		end := strings.Index(s[start:], "</think>")
		if end < 0 {
			return strings.TrimSpace(s[:start])
		}
		s = s[:start] + s[start+end+len("</think>"):]
	}
}

func parseNumberedTranslations(output string, count int) []string {
	results := make([]string, count)
	lines := strings.Split(output, "\n")
	matched := 0
	var nonEmpty []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		nonEmpty = append(nonEmpty, l)
		num, rest, ok := splitNumberedLine(l)
		if ok && num >= 1 && num <= count {
			results[num-1] = rest
			matched++
		}
	}
	if count == 1 && results[0] == "" {
		if trimmed := strings.TrimSpace(output); trimmed != "" {
			results[0] = trimmed
		}
	} else if matched == 0 && len(nonEmpty) == count {
		copy(results, nonEmpty)
	}
	return results
}

func splitNumberedLine(l string) (int, string, bool) {
	l = strings.TrimLeft(l, "* ")
	i := 0
	for i < len(l) && l[i] >= '0' && l[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(l) {
		return 0, "", false
	}
	var num int
	if _, err := fmt.Sscanf(l[:i], "%d", &num); err != nil {
		return 0, "", false
	}
	rest := l[i:]
	switch {
	case strings.HasPrefix(rest, "."):
		rest = strings.TrimLeft(rest[1:], "*")
	case strings.HasPrefix(rest, ")"):
		rest = strings.TrimLeft(rest[1:], "*")
	case strings.HasPrefix(rest, ":"):
		rest = strings.TrimLeft(rest[1:], "*")
	case strings.HasPrefix(rest, "、"):
		rest = strings.TrimPrefix(rest, "、")
	case strings.HasPrefix(rest, "："):
		rest = strings.TrimPrefix(rest, "：")
	default:
		return 0, "", false
	}
	return num, strings.TrimSpace(rest), true
}
