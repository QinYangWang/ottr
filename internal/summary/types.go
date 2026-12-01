package summary

// Chapter represents a timestamped section or topic of the media.
type Chapter struct {
	StartMs int64  `json:"startMs"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// Highlight represents a specific timestamped key moment or quote.
type Highlight struct {
	StartMs int64  `json:"startMs"`
	Note    string `json:"note"`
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
}

// Endpoint is an AI provider as a summary's requests need it, with the
// prompt they start from.
type Endpoint struct {
	BaseURL, APIKey, Model, Prompt string
	Thinking                       string // the provider's level (providers.Thinking*), "" for its default
}

// DefaultPrompt is the summary instruction Ottr ships with.
const DefaultPrompt = "Summarize the transcript into an overview, key points, action items, " +
	"chapters and highlights. Write in {language}."
