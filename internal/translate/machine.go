package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Google and Bing are machine translation services: they translate each line
// as it is, and take no prompt.

// Their endpoints, variables only so a test can point them at a fake server.
var (
	// GoogleFreeURL is the keyless endpoint Google's own clients use. It is
	// not documented and may refuse or change; a key moves Google to
	// GoogleCloudURL, the Cloud Translation API (v2).
	GoogleFreeURL  = "https://translate.googleapis.com/translate_a/single"
	GoogleCloudURL = "https://translation.googleapis.com/language/translate/v2"
	// BingURL is Microsoft Translator (Azure AI Translator, v3), which takes
	// a key. The keyless token endpoint Edge used answers 404 since August
	// 2026.
	BingURL = "https://api.cognitive.microsofttranslator.com/translate"
)

// batch is the most lines one Cloud Translation or Microsoft Translator
// request carries.
const batch = 100

// GoogleTranslator translates with Google: through the free endpoint, one
// line per request, or with a Cloud Translation key, in batches.
type GoogleTranslator struct {
	client *http.Client
	key    string
}

func NewGoogleTranslator(key string) *GoogleTranslator {
	return &GoogleTranslator{client: sharedMachineClient, key: strings.TrimSpace(key)}
}

func (g *GoogleTranslator) Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	if g.key != "" {
		return inBatches(texts, func(part []string) ([]string, error) { return g.cloud(ctx, part, sourceLang, targetLang) })
	}
	return eachLine(ctx, texts, func(text string) (string, error) { return g.free(ctx, text, sourceLang, targetLang) })
}

// free translates one line through the keyless endpoint, whose answer is
// nested arrays: [[["translated", "original", ...], ...], ...], one inner
// array per sentence.
func (g *GoogleTranslator) free(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
	q := url.Values{"client": {"gtx"}, "dt": {"t"}, "sl": {googleLang(sourceLang)}, "tl": {googleLang(targetLang)}, "q": {text}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, GoogleFreeURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	body, err := send(g.client, req, "google")
	var refused *statusError
	if errors.As(err, &refused) && refused.code == http.StatusTooManyRequests {
		return "", ErrGoogleRefused
	}
	if err != nil {
		return "", err
	}
	var answer []json.RawMessage
	var sentences [][]any
	if err := json.Unmarshal(body, &answer); err != nil || len(answer) == 0 || json.Unmarshal(answer[0], &sentences) != nil {
		return "", fmt.Errorf("google: unexpected answer: %.120s", body)
	}
	var out strings.Builder
	for _, sentence := range sentences {
		if len(sentence) > 0 {
			if s, ok := sentence[0].(string); ok {
				out.WriteString(s)
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

// cloud translates up to batch lines with the Cloud Translation API.
func (g *GoogleTranslator) cloud(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	payload := map[string]any{"q": texts, "target": googleLang(targetLang), "format": "text"}
	if src := googleLang(sourceLang); src != "auto" {
		payload["source"] = src
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleCloudURL+"?key="+url.QueryEscape(g.key), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	body, err := send(g.client, req, "google")
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data struct {
			Translations []struct {
				TranslatedText string `json:"translatedText"`
			} `json:"translations"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("google: %w", err)
	}
	if len(answer.Data.Translations) != len(texts) {
		return nil, fmt.Errorf("google: %d lines translated of %d", len(answer.Data.Translations), len(texts))
	}
	out := make([]string, len(texts))
	for i, t := range answer.Data.Translations {
		out[i] = t.TranslatedText
	}
	return out, nil
}

// googleLang is a language as Google names it: "auto" to detect it.
func googleLang(code string) string {
	switch code = strings.ToLower(strings.TrimSpace(code)); code {
	case "", "auto", "und":
		return "auto"
	case "zh":
		return "zh-CN"
	}
	return code
}

// BingTranslator translates with Microsoft Translator, with its key and the
// region of the resource the key belongs to (none for a global one).
type BingTranslator struct {
	client      *http.Client
	key, region string
}

func NewBingTranslator(key, region string) *BingTranslator {
	return &BingTranslator{client: sharedMachineClient, key: strings.TrimSpace(key), region: strings.TrimSpace(region)}
}

func (b *BingTranslator) Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	if b.key == "" {
		return nil, ErrBingKey
	}
	return inBatches(texts, func(part []string) ([]string, error) { return b.translate(ctx, part, sourceLang, targetLang) })
}

func (b *BingTranslator) translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	q := url.Values{"api-version": {"3.0"}, "to": {bingLang(targetLang)}}
	if src := bingLang(sourceLang); src != "" {
		q.Set("from", src)
	}
	lines := make([]struct{ Text string }, len(texts))
	for i, text := range texts {
		lines[i].Text = text
	}
	raw, _ := json.Marshal(lines)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BingURL+"?"+q.Encode(), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Ocp-Apim-Subscription-Key", b.key)
	if b.region != "" {
		req.Header.Set("Ocp-Apim-Subscription-Region", b.region)
	}
	body, err := send(b.client, req, "bing")
	if err != nil {
		return nil, err
	}
	var answer []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("bing: %w", err)
	}
	if len(answer) != len(texts) {
		return nil, fmt.Errorf("bing: %d lines translated of %d", len(answer), len(texts))
	}
	out := make([]string, len(texts))
	for i, a := range answer {
		if len(a.Translations) > 0 {
			out[i] = a.Translations[0].Text
		}
	}
	return out, nil
}

// bingLang is a language as Microsoft Translator names it: "" to detect it.
func bingLang(code string) string {
	switch code = strings.ToLower(strings.TrimSpace(code)); code {
	case "", "auto", "und":
		return ""
	case "zh":
		return "zh-Hans"
	}
	return code
}

// ErrGoogleRefused is Google's free endpoint turning a request away, as it
// does a client it takes for a bot; a key goes through Cloud Translation.
var ErrGoogleRefused = errors.New("google: the free endpoint refused the request; add a Cloud Translation key in Settings › Translation")

// statusError is a service answering with a status other than 200 OK.
type statusError struct {
	code int
	msg  string
}

func (e *statusError) Error() string { return e.msg }

// send does a request and returns its body, or the error the service gave.
func send(client *http.Client, req *http.Request, service string) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", service, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", service, err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		msg := service + ": " + resp.Status
		if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
			msg = service + ": " + e.Error.Message
		}
		return nil, &statusError{code: resp.StatusCode, msg: msg}
	}
	return body, nil
}

// inBatches translates texts batch lines at a time, running up to 3 batches
// concurrently while preserving line order.
func inBatches(texts []string, translate func(part []string) ([]string, error)) ([]string, error) {
	if len(texts) <= batch {
		return translate(texts)
	}
	var chunks [][]string
	for start := 0; start < len(texts); start += batch {
		chunks = append(chunks, texts[start:min(start+batch, len(texts))])
	}
	results := make([][]string, len(chunks))
	sem := make(chan struct{}, min(3, len(chunks)))
	var wg sync.WaitGroup
	var errOnce sync.Once
	var firstErr error
	for i, part := range chunks {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, p []string) {
			defer wg.Done()
			defer func() { <-sem }()
			got, err := translate(p)
			if err != nil {
				errOnce.Do(func() { firstErr = err })
				return
			}
			results[idx] = got
		}(i, part)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	out := make([]string, 0, len(texts))
	for _, part := range results {
		out = append(out, part...)
	}
	return out, nil
}

// eachLine translates the lines one request each, three at a time, leaving
// blank lines blank; the first error ends it.
func eachLine(ctx context.Context, texts []string, translate func(text string) (string, error)) ([]string, error) {
	out := make([]string, len(texts))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	for i, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			got, err := translate(text)
			if err != nil {
				once.Do(func() { first = err })
				return
			}
			out[i] = got
		}()
	}
	wg.Wait()
	if first == nil {
		first = ctx.Err()
	}
	if first != nil {
		return nil, first
	}
	return out, nil
}
