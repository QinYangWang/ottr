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
}

func NewOpenAICompatibleTranslator(baseURL, apiKey, model, prompt string) *OpenAICompatibleTranslator {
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
	}
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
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

func (o *OpenAICompatibleTranslator) Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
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

	reqBody, _ := json.Marshal(chatRequest{
		Model: o.model,
		Messages: []chatMessage{
			{Role: "system", Content: "You are a professional subtitle translator. Output only the numbered translations."},
			{Role: "user", Content: prompt},
		},
		Temperature: 0.2,
	})

	url := o.baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.apiKey)
	}

	resp, err := o.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("llm request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var chatRes chatResponse
	if err := json.Unmarshal(body, &chatRes); err != nil {
		return nil, fmt.Errorf("decode llm response: %w", err)
	}
	if chatRes.Error != nil && chatRes.Error.Message != "" {
		return nil, errors.New(chatRes.Error.Message)
	}
	if len(chatRes.Choices) == 0 {
		return nil, errors.New("empty response from translation model")
	}

	raw := chatRes.Choices[0].Message.Content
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
