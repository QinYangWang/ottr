package translate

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
	"time"
	"unicode"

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
	// correct asks an AI provider to proofread obvious transcription errors
	// in the source and return both the corrected source and the translation.
	correct bool
	// contextText is optional local OCR text attached for terminology/context.
	contextText string
}

// ErrEmpty is a reply with no text: an error, not an empty translation,
// which would look translated.
var ErrEmpty = errors.New("the translator answered with no text")

// ErrWrongLanguage is a local model repeatedly answering in the source
// language instead of the requested target. It must not become a subtitle.
var ErrWrongLanguage = errors.New("the local model did not translate into the requested language")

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

// maxCorrectedTokens is maxTokens with room for the corrected source and the
// JSON object around each translated line when proofreading is on.
func maxCorrectedTokens(texts []string) int {
	n := 0
	for _, t := range texts {
		n += 384 + 4*len([]rune(t))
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
	Choices []chatChoice    `json:"choices"`
	Error   json.RawMessage `json:"error,omitempty"`
	Message string          `json:"message,omitempty"`
	Detail  string          `json:"detail,omitempty"`
}

type chatChoice struct {
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Delta struct {
		Content json.RawMessage `json:"content"`
	} `json:"delta"`
	Text string `json:"text"`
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

// Translate translates texts into targetLang for callers that only need the
// translated strings. It keeps the original Translator interface.
func (o *OpenAICompatibleTranslator) Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	lines, err := o.TranslateLines(ctx, texts, sourceLang, targetLang)
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	out := make([]string, len(lines))
	for i := range lines {
		out[i] = lines[i].Translated
	}
	return out, nil
}

// TranslateLines translates texts into targetLang. When o.correct is set (an
// AI provider with source proofreading enabled), each result also carries the
// corrected source text returned by the model.
func (o *OpenAICompatibleTranslator) TranslateLines(ctx context.Context, texts []string, sourceLang, targetLang string) ([]TranslatedLine, error) {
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
	results := make([][]TranslatedLine, len(chunks))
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
	out := make([]TranslatedLine, 0, len(texts))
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

func (o *OpenAICompatibleTranslator) translateBatch(ctx context.Context, texts []string, sourceLang, targetLang string) ([]TranslatedLine, error) {
	out, err := o.translateOnce(ctx, texts, sourceLang, targetLang)
	if err == nil && o.local {
		out, err = o.retryLocalWrongLanguage(ctx, texts, out, sourceLang, targetLang)
	}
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
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if strings.Contains(err.Error(), "unexpected end of JSON input") {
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

func (o *OpenAICompatibleTranslator) translateOnce(ctx context.Context, texts []string, sourceLang, targetLang string) ([]TranslatedLine, error) {
	return o.translateOnceMode(ctx, texts, sourceLang, targetLang, false)
}

func (o *OpenAICompatibleTranslator) translateOnceMode(ctx context.Context, texts []string, sourceLang, targetLang string, retryWrongLanguage bool) ([]TranslatedLine, error) {
	from := translateLangName(sourceLang)
	to := translateLangName(targetLang)
	basePrompt := o.prompt
	if o.correct && basePrompt == DefaultPrompt {
		basePrompt = "Proofread and translate the following subtitles from {source} to {target}. First fix only obvious speech-recognition errors in the source, then translate the corrected line faithfully."
	}
	prompt := strings.ReplaceAll(basePrompt, "{source}", from)
	prompt = strings.ReplaceAll(prompt, "{target}", to)
	if o.correct {
		prompt += "\nCorrect obvious speech-recognition errors in each source line before translating, preserving names, numbers, and meaning; then translate the corrected line. Follow the JSON format required by the system prompt."
	}
	if screen := strings.TrimSpace(o.contextText); screen != "" {
		prompt += "\n\nOptional screen text context from local OCR. It may contain unrelated UI text; use it only to resolve names, terminology, and context in the source lines. Do not translate or quote the screen text unless it clarifies the source:\n" + screen
	}
	prompt += "\n\n"

	for i, t := range texts {
		prompt += fmt.Sprintf("%d. %s\n", i+1, t)
	}

	systemPrompt := fmt.Sprintf(
		"You are a professional subtitle translator. Translate every numbered line faithfully into %s. "+
			"Keep the exact line numbers and output ONLY the translated lines in %s, with no explanations or source text.",
		to, to,
	)
	if retryWrongLanguage {
		prompt = fmt.Sprintf("Correct your previous wrong-language answer. Return every numbered line only in %s.\n", to) + prompt
	}
	if o.correct {
		systemPrompt = fmt.Sprintf("You are a professional subtitle translator and proofreader. For every numbered source line:\n"+
			"1. Correct only obvious speech-recognition errors in the source language (homophones, misheard words, missing punctuation, duplicated fragments). Preserve the speaker's meaning, names, numbers, and proper nouns; do not rewrite, summarize, add, or omit content. If a line is already correct, keep it unchanged.\n"+
			"2. Translate the corrected line faithfully into %s.\n"+
			"Return ONLY a JSON array with exactly one object per input line, in the same order:\n"+
			`[{"id":1,"corrected":"...","translation":"..."}]`+"\n"+
			"The JSON format is required even if the user instruction mentions another output format. Do not use Markdown fences or add explanations.", to)
	}
	if retryWrongLanguage {
		systemPrompt += fmt.Sprintf(" The source language is %s and the required target language is %s. Your previous answer repeated the source or used the wrong language. Translate the meaning into %s; do not copy the source lines.", from, to, to)
	}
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
		if o.correct {
			req.MaxTokens = maxCorrectedTokens(texts)
		} else {
			req.MaxTokens = maxTokens(texts)
		}
	}
	chat.Body = req
	body, err := providers.Post(ctx, chat)
	if err != nil {
		return nil, fmt.Errorf("llm request failed: %w", err)
	}
	content, err := decodeChatCompletion(body)
	if err != nil {
		return nil, err
	}

	raw := stripThinkTags(content)
	if strings.TrimSpace(raw) == "" {
		return nil, ErrEmpty
	}
	if o.correct {
		return parseCorrectedTranslations(raw, len(texts)), nil
	}
	translations := parseNumberedTranslations(raw, len(texts))
	lines := make([]TranslatedLine, len(translations))
	for i, t := range translations {
		lines[i].Translated = t
	}
	return lines, nil
}

// retryLocalWrongLanguage gives a local model one stricter chance for lines
// it obviously did not translate. Small GGUF models occasionally echo the
// numbered input; accepting that as a translation makes a live subtitle look
// successful while showing the transcription language.
func (o *OpenAICompatibleTranslator) retryLocalWrongLanguage(ctx context.Context, texts []string, lines []TranslatedLine, sourceLang, targetLang string) ([]TranslatedLine, error) {
	if len(lines) != len(texts) || translateLangName(sourceLang) == translateLangName(targetLang) {
		return lines, nil
	}
	var bad []int
	var retryTexts []string
	for i, line := range lines {
		if localTranslationWrongLanguage(texts[i], line.Translated, sourceLang, targetLang) {
			bad = append(bad, i)
			retryTexts = append(retryTexts, texts[i])
		}
	}
	if len(bad) == 0 {
		return lines, nil
	}
	retried, err := o.translateOnceMode(ctx, retryTexts, sourceLang, targetLang, true)
	if err != nil {
		return nil, err
	}
	if len(retried) != len(bad) {
		return nil, ErrWrongLanguage
	}
	for i, at := range bad {
		translated := strings.TrimSpace(retried[i].Translated)
		if translated == "" {
			return nil, ErrEmpty
		}
		if localTranslationWrongLanguage(texts[at], translated, sourceLang, targetLang) {
			return nil, fmt.Errorf("%w: %s", ErrWrongLanguage, translateLangName(targetLang))
		}
		if retried[i].Corrected != "" {
			lines[at].Corrected = retried[i].Corrected
		}
		lines[at].Translated = translated
	}
	return lines, nil
}

// localTranslationWrongLanguage recognizes only clear failures, not whether
// a translation is idiomatic. A one-word Latin name may legitimately stay as
// it is; a sentence copied verbatim or written wholly in the wrong script may
// not. Han-only Chinese/Japanese output stays ambiguous and is not rejected.
func localTranslationWrongLanguage(source, translated, sourceLang, targetLang string) bool {
	translated = strings.TrimSpace(translated)
	if translated == "" || translateLangName(sourceLang) == translateLangName(targetLang) {
		return false
	}
	hasLetter := false
	for _, r := range translated {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return false
	}
	has := func(script *unicode.RangeTable) bool {
		for _, r := range translated {
			if unicode.Is(script, r) {
				return true
			}
		}
		return false
	}
	latin, han := has(unicode.Latin), has(unicode.Han)
	kana := has(unicode.Hiragana) || has(unicode.Katakana)
	oneLatinName := singleLatinWord(translated)
	cjk := func(code string) bool {
		switch strings.ToLower(strings.TrimSpace(code)) {
		case "zh", "zh-cn", "zh-hans", "zh-tw", "zh-hant", "yue", "ja":
			return true
		default:
			return false
		}
	}
	ambiguousHan := han && !kana && cjk(sourceLang) && cjk(targetLang)
	if normalizedTranslationText(source) == normalizedTranslationText(translated) && !oneLatinName && !ambiguousHan {
		return true
	}

	switch strings.ToLower(strings.TrimSpace(targetLang)) {
	case "zh", "zh-cn", "zh-hans", "zh-tw", "zh-hant", "yue":
		return kana || !han && !oneLatinName
	case "ja":
		return !han && !kana && !oneLatinName
	case "ko":
		return !has(unicode.Hangul) && !oneLatinName
	case "ru":
		return !has(unicode.Cyrillic) && !oneLatinName
	case "ar":
		return !has(unicode.Arabic) && !oneLatinName
	case "hi":
		return !has(unicode.Devanagari) && !oneLatinName
	case "en", "es", "fr", "de", "it", "pt":
		return !latin
	default:
		return false
	}
}

func normalizedTranslationText(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func singleLatinWord(s string) bool {
	if len(strings.Fields(s)) != 1 {
		return false
	}
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return false
		}
	}
	return true
}

// decodeChatCompletion extracts assistant text from OpenAI-compatible chat
// completion responses, tolerating real-world proxy quirks: UTF-8 BOM, SSE
// streams ("data: {...}"), string or object error payloads, content-part
// arrays, legacy choice.text, and trailing non-JSON text.
func decodeChatCompletion(body []byte) (string, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf}))
	if len(trimmed) == 0 {
		return "", ErrEmpty
	}
	if trimmed[0] == '<' {
		return "", errors.New("decode llm response: endpoint returned HTML instead of JSON")
	}
	if isSSEResponse(trimmed) {
		return decodeSSECompletion(trimmed)
	}

	var chatRes chatResponse
	if err := json.Unmarshal(trimmed, &chatRes); err != nil {
		// Retry decoding from the first '{' in case a gateway prepended logs
		// or appended trailing non-JSON data after the closing brace.
		if idx := bytes.IndexByte(trimmed, '{'); idx >= 0 {
			var fallback chatResponse
			if decErr := json.NewDecoder(bytes.NewReader(trimmed[idx:])).Decode(&fallback); decErr == nil {
				chatRes = fallback
				err = nil
			}
		}
		if err != nil {
			return "", fmt.Errorf("decode llm response: %w", err)
		}
	}
	if msg := extractChatError(chatRes); msg != "" {
		return "", errors.New(msg)
	}
	if len(chatRes.Choices) == 0 {
		return "", errors.New("empty response from translation model")
	}
	return extractChoiceText(chatRes.Choices[0]), nil
}

func isSSEResponse(b []byte) bool {
	return bytes.HasPrefix(b, []byte("data:")) || bytes.HasPrefix(b, []byte("event:"))
}

func decodeSSECompletion(body []byte) (string, error) {
	var sb strings.Builder
	parsedAny := false
	for _, rawLine := range bytes.Split(body, []byte("\n")) {
		line := bytes.TrimSpace(rawLine)
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}
		var chunk chatResponse
		if err := json.Unmarshal(payload, &chunk); err != nil {
			continue
		}
		parsedAny = true
		if msg := extractChatError(chunk); msg != "" {
			return "", errors.New(msg)
		}
		if len(chunk.Choices) > 0 {
			sb.WriteString(extractChoiceText(chunk.Choices[0]))
		}
	}
	if !parsedAny {
		return "", errors.New("decode llm response: invalid SSE stream")
	}
	if sb.Len() == 0 {
		return "", ErrEmpty
	}
	return sb.String(), nil
}

func extractChatError(res chatResponse) string {
	raw := bytes.TrimSpace(res.Error)
	if len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &obj) == nil && obj.Message != "" {
			return obj.Message
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		return string(raw)
	}
	if len(res.Choices) == 0 {
		if strings.TrimSpace(res.Message) != "" {
			return strings.TrimSpace(res.Message)
		}
		if strings.TrimSpace(res.Detail) != "" {
			return strings.TrimSpace(res.Detail)
		}
	}
	return ""
}

func extractChoiceText(ch chatChoice) string {
	if s := extractContentText(ch.Message.Content); s != "" {
		return s
	}
	if s := extractContentText(ch.Delta.Content); s != "" {
		return s
	}
	return ch.Text
}

func extractContentText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(trimmed, &parts) == nil {
		var sb strings.Builder
		for _, p := range parts {
			if p.Text != "" {
				sb.WriteString(p.Text)
			}
		}
		return sb.String()
	}
	return ""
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

type correctedLine struct {
	ID          int    `json:"id"`
	Corrected   string `json:"corrected"`
	Translation string `json:"translation"`
}

// parseCorrectedTranslations parses the JSON array the AI proofreading prompt
// asks for, tolerating Markdown fences and an object wrapper. If the reply is
// not usable JSON, it falls back to plain numbered translations (with no
// correction) so a translation still appears instead of failing outright.
func parseCorrectedTranslations(output string, count int) []TranslatedLine {
	lines := make([]TranslatedLine, count)
	text := strings.TrimSpace(stripCodeFence(output))
	parseJSON := func(data []byte) bool {
		var entries []correctedLine
		if err := json.Unmarshal(data, &entries); err != nil {
			var wrapped struct {
				Lines        []correctedLine `json:"lines"`
				Translations []correctedLine `json:"translations"`
				Results      []correctedLine `json:"results"`
			}
			if json.Unmarshal(data, &wrapped) != nil {
				return false
			}
			entries = wrapped.Lines
			if len(entries) == 0 {
				entries = wrapped.Translations
			}
			if len(entries) == 0 {
				entries = wrapped.Results
			}
		}
		filled := 0
		for i, e := range entries {
			idx := i
			if e.ID >= 1 && e.ID <= count {
				idx = e.ID - 1
			}
			if idx < 0 || idx >= count {
				continue
			}
			translated := strings.TrimSpace(e.Translation)
			if translated == "" {
				continue
			}
			lines[idx].Corrected = strings.TrimSpace(e.Corrected)
			lines[idx].Translated = translated
			filled++
		}
		return filled > 0
	}
	if start := strings.IndexByte(text, '['); start >= 0 {
		if end := strings.LastIndexByte(text, ']'); end > start && parseJSON([]byte(text[start:end+1])) {
			return lines
		}
	}
	if start := strings.IndexByte(text, '{'); start >= 0 {
		if end := strings.LastIndexByte(text, '}'); end > start && parseJSON([]byte(text[start:end+1])) {
			return lines
		}
	}
	for i, t := range parseNumberedTranslations(output, count) {
		lines[i].Translated = t
	}
	return lines
}

func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "```"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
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
