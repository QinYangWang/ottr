package translate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ottr/internal/providers"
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
	// index is Index-Translate, a translation model: it decodes greedily,
	// as its authors advise, and is asked as its own client asks.
	index bool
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
		client:  &http.Client{Timeout: 60 * time.Second},
		baseURL: baseURL,
		apiKey:  apiKey,
		model:   model,
		prompt:  prompt,
		address: address,
	}
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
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
	indexMaxBatchLines = 10
	indexMaxBatchChars = 800
	llmMaxBatchLines   = 30
	llmMaxBatchChars   = 3000
)

func (o *OpenAICompatibleTranslator) Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	maxLines, maxChars := llmMaxBatchLines, llmMaxBatchChars
	if o.index {
		maxLines, maxChars = indexMaxBatchLines, indexMaxBatchChars
	}
	out := make([]string, 0, len(texts))
	for _, part := range chunkTexts(texts, maxLines, maxChars) {
		translated, err := o.translateBatch(ctx, part, sourceLang, targetLang)
		if err != nil {
			return nil, err
		}
		out = append(out, translated...)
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

func (o *OpenAICompatibleTranslator) translateOnce(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	from := sourceLang
	if from == "auto" || from == "" {
		from = "the source language"
	}
	prompt := strings.ReplaceAll(o.prompt, "{source}", from)
	prompt = strings.ReplaceAll(prompt, "{target}", targetLang)
	prompt += "\n\n"

	for i, t := range texts {
		prompt += fmt.Sprintf("%d. %s\n", i+1, t)
	}

	req := chatRequest{
		Model: o.model,
		Messages: []chatMessage{
			{Role: "system", Content: "You are a professional subtitle translator. Output only the numbered translations."},
			{Role: "user", Content: prompt},
		},
		Temperature: 0.2,
	}
	chat := providers.Chat{
		Client: o.client, URL: o.baseURL + "/chat/completions", APIKey: o.apiKey,
		BaseURL: o.address, Model: o.model, Thinking: o.thinking,
	}
	if o.index {
		req.Temperature, chat.UserAgent = 0, IndexUserAgent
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

	raw := chatRes.Choices[0].Message.Content
	if strings.TrimSpace(raw) == "" {
		return nil, ErrEmpty
	}
	return parseNumberedTranslations(raw, len(texts)), nil
}

func parseNumberedTranslations(output string, count int) []string {
	results := make([]string, count)
	lines := strings.Split(output, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		var num int
		var text string
		if n, _ := fmt.Sscanf(l, "%d. %s", &num, &text); n >= 1 {
			prefix := fmt.Sprintf("%d.", num)
			content := strings.TrimSpace(strings.TrimPrefix(l, prefix))
			if num >= 1 && num <= count {
				results[num-1] = content
			}
		}
	}
	return results
}
