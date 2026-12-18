package summary

import "encoding/json"

// Chapter represents a timestamped section or topic of the media.
type Chapter struct {
	StartMs int64  `json:"startMs"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// UnmarshalJSON accepts both start_ms (as prompted to LLMs) and startMs (as stored in SQLite).
func (c *Chapter) UnmarshalJSON(data []byte) error {
	var raw struct {
		StartMs      *int64 `json:"startMs"`
		StartMsSnake *int64 `json:"start_ms"`
		Title        string `json:"title"`
		Summary      string `json:"summary"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.Title = raw.Title
	c.Summary = raw.Summary
	switch {
	case raw.StartMsSnake != nil:
		c.StartMs = *raw.StartMsSnake
	case raw.StartMs != nil:
		c.StartMs = *raw.StartMs
	}
	return nil
}

// Highlight represents a specific timestamped key moment or quote.
type Highlight struct {
	StartMs int64  `json:"startMs"`
	Note    string `json:"note"`
}

// UnmarshalJSON accepts both start_ms (as prompted to LLMs) and startMs (as stored in SQLite).
func (h *Highlight) UnmarshalJSON(data []byte) error {
	var raw struct {
		StartMs      *int64 `json:"startMs"`
		StartMsSnake *int64 `json:"start_ms"`
		Note         string `json:"note"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	h.Note = raw.Note
	switch {
	case raw.StartMsSnake != nil:
		h.StartMs = *raw.StartMsSnake
	case raw.StartMs != nil:
		h.StartMs = *raw.StartMs
	}
	return nil
}

// Summary stores the complete AI-generated structured summary of a media file.
type Summary struct {
	ID              int64       `json:"id"`
	MediaID         int64       `json:"mediaId"`
	Overview        string      `json:"overview"`
	KeyPoints       []string    `json:"keyPoints"`
	ActionItems     []string    `json:"actionItems"`
	Chapters        []Chapter   `json:"chapters"`
	Highlights      []Highlight `json:"highlights"`
	ContentMarkdown string      `json:"contentMarkdown"`
	Model           string      `json:"model"`
	CreatedAt       string      `json:"createdAt"`
}

// Settings stores how summaries are written.
type Settings struct {
	// Provider is the ID of the AI provider summaries are written with
	// (internal/providers); with none, there are no summaries.
	Provider string `json:"provider"`
	// Prompt is the instruction the summarizer starts from; {transcript} and
	// {language} are filled in. Empty means DefaultPrompt.
	Prompt string `json:"prompt"`
	// Language is the target language code for summaries, or "" to follow the
	// transcript's language.
	Language string `json:"language"`
	// LocalModel is the local Qwen LLM used when Provider is ProviderLocal;
	// empty picks the active/first installed local Qwen LLM.
	LocalModel string `json:"localModel,omitempty"`
}

// Endpoint is an AI provider as a summary's requests need it, with the
// prompt they start from.
type Endpoint struct {
	BaseURL, APIKey, Model, Prompt string
	Language                       string            // target language code, "" to follow transcript
	Thinking                       string            // the provider's level (providers.Thinking*), "" for its default
	Headers                        map[string]string // optional custom HTTP headers
	release                        func()            // local llama-server pin, if any
}

// DefaultPrompt is the summary instruction Ottr ships with.
const DefaultPrompt = "Summarize the transcript into an overview, key points, action items, " +
	"chapters and highlights. Write in {language}."
