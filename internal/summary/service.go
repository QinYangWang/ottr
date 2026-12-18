// Package summary coordinates AI summarization of media transcripts.
package summary

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/providers"
)

// SummaryReady is broadcast when an AI summary is generated.
var SummaryReady = mygo.NewEvent[Summary]("summary:ready")

// Service coordinates summary generation and persistence.
type Service struct {
	mu       sync.Mutex
	db       *sql.DB
	lib      *library.Service
	asr      *asr.Service
	jobs     *jobs.Service
	settings Settings
	ai       *providers.Store // the AI providers, opened with the database
	local    func(context.Context, string) (baseURL, model string, release func(), err error)
}

// ProviderLocal is the Provider value that writes summaries with the local
// Qwen LLM through llama-server. It is not an AI provider ID.
const ProviderLocal = "local"

// ErrNoLocal is a local summary requested with no local Qwen model installed.
var ErrNoLocal = errors.New("no local Qwen model installed; download one in Settings › Translation & summary")

// SetLocalEndpoint tells summaries how to reach the local Qwen llama-server.
// The function returns the OpenAI-compatible base URL and model name.
func (s *Service) SetLocalEndpoint(fn func(context.Context, string) (baseURL, model string, release func(), err error)) {
	s.mu.Lock()
	s.local = fn
	s.mu.Unlock()
}

func NewService(lib *library.Service, asrSvc *asr.Service, js *jobs.Service) *Service {
	return &Service{
		lib:      lib,
		asr:      asrSvc,
		jobs:     js,
		settings: Settings{Prompt: DefaultPrompt},
	}
}

// Open connects the database and loads saved settings.
func (s *Service) Open(db *sql.DB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = db
	s.loadSettingsLocked()
}

func (s *Service) store() (*sql.DB, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, errors.New("database not ready")
	}
	return s.db, nil
}

func (s *Service) loadSettingsLocked() {
	if s.db == nil {
		return
	}
	s.ai = providers.Open(s.db)
	get := func(key string) (string, bool) {
		var v string
		err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
		return v, err == nil
	}
	if prompt, _ := get("llm_prompt"); prompt != "" {
		s.settings.Prompt = prompt
	}
	if lang, ok := get("llm_language"); ok {
		s.settings.Language = asr.NormalizeLanguage(lang)
	}
	if localModel, ok := get("llm_local_model"); ok {
		s.settings.LocalModel = localModel
	}
	if provider, ok := get("llm_provider"); ok {
		s.settings.Provider = provider
		return
	}
	// Before the AI providers, summaries kept one endpoint under llm_*; it is
	// one of the providers now (providers.Store), and summaries use it.
	baseURL, _ := get("llm_base_url")
	if strings.TrimSpace(baseURL) == "" {
		return
	}
	apiKey, _ := get("llm_api_key")
	model, _ := get("llm_model")
	old := providers.AI{BaseURL: strings.TrimSpace(baseURL), APIKey: strings.TrimSpace(apiKey), Model: strings.TrimSpace(model)}
	list, _ := s.ai.List()
	for _, p := range list {
		if providers.Same(p, old) {
			s.settings.Provider = p.ID
			return
		}
	}
}

// AI is the store of the AI providers summaries can use, which translation
// shares; nil before Open.
func (s *Service) AI() *providers.Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ai
}

// GetSettings returns how summaries are written.
func (s *Service) GetSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// SaveSettings updates and persists how summaries are written.
func (s *Service) SaveSettings(cfg Settings) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	upsert := `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := tx.Exec(upsert, "llm_provider", cfg.Provider); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "llm_prompt", cfg.Prompt); err != nil {
		return err
	}
	cfg.Language = asr.NormalizeLanguage(cfg.Language)
	if _, err := tx.Exec(upsert, "llm_language", cfg.Language); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "llm_local_model", cfg.LocalModel); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = cfg
	s.mu.Unlock()
	return nil
}

// ErrNoProvider is a summary asked for with no AI provider to write it.
var ErrNoProvider = errors.New("no AI provider is chosen for summaries; choose one in Settings › Translation")

// UseProvider writes summaries with an AI provider or the local Qwen model
// from now on, or, for "", with none.
func (s *Service) UseProvider(id string) (Settings, error) {
	if id != "" && id != ProviderLocal {
		if _, ok := s.AI().Find(id); !ok {
			return Settings{}, fmt.Errorf("no AI provider %q", id)
		}
	}
	cfg := s.GetSettings()
	cfg.Provider = id
	return cfg, s.SaveSettings(cfg)
}

// UseLocalModel writes summaries with the local Qwen LLM modelID from now on.
// An empty modelID lets the local endpoint pick the active/first installed Qwen
// LLM.
func (s *Service) UseLocalModel(modelID string) (Settings, error) {
	cfg := s.GetSettings()
	cfg.Provider = ProviderLocal
	cfg.LocalModel = modelID
	return cfg, s.SaveSettings(cfg)
}

// SetLocalModel keeps the summary provider and changes only its local Qwen
// model.
func (s *Service) SetLocalModel(modelID string) (Settings, error) {
	cfg := s.GetSettings()
	cfg.LocalModel = modelID
	return cfg, s.SaveSettings(cfg)
}

// SetPrompt sets the instruction summaries start from.
func (s *Service) SetPrompt(prompt string) (Settings, error) {
	cfg := s.GetSettings()
	cfg.Prompt = prompt
	return cfg, s.SaveSettings(cfg)
}

// SetLanguage sets the target language summaries are written in, or "" to
// follow the transcript's language.
func (s *Service) SetLanguage(lang string) (Settings, error) {
	cfg := s.GetSettings()
	cfg.Language = asr.NormalizeLanguage(lang)
	return cfg, s.SaveSettings(cfg)
}

// InUse is the AI provider summaries are written with, and whether there is
// one: none was chosen, or the one chosen was removed.
func (s *Service) InUse() (providers.AI, bool) {
	return s.AI().Find(s.GetSettings().Provider)
}

// endpoint is the AI provider or local Qwen model in use, as a summary's
// requests need it.
func (s *Service) endpoint(ctx context.Context) (Endpoint, error) {
	cfg := s.GetSettings()
	if cfg.Provider == ProviderLocal {
		s.mu.Lock()
		local := s.local
		s.mu.Unlock()
		if local == nil {
			return Endpoint{}, ErrNoLocal
		}
		baseURL, model, release, err := local(ctx, cfg.LocalModel)
		if err != nil {
			return Endpoint{}, err
		}
		return Endpoint{BaseURL: baseURL, Model: model, Prompt: cfg.Prompt, Language: cfg.Language, Thinking: providers.ThinkingOff, release: release}, nil
	}
	p, ok := s.InUse()
	if !ok {
		return Endpoint{}, ErrNoProvider
	}
	return Endpoint{BaseURL: p.BaseURL, APIKey: p.APIKey, Model: p.Model, Prompt: cfg.Prompt, Language: cfg.Language, Thinking: p.Thinking, Headers: p.Headers}, nil
}

// Get retrieves an existing summary for a media item.
func (s *Service) Get(mediaID int64) (Summary, error) {
	db, err := s.store()
	if err != nil {
		return Summary{}, err
	}
	var sum Summary
	var kpJSON, aiJSON, chJSON, hlJSON string
	err = db.QueryRow(`SELECT id, media_id, content_markdown, overview,
		key_points_json, action_items_json, chapters_json, highlights_json,
		model, created_at FROM summary WHERE media_id = ?`, mediaID).
		Scan(&sum.ID, &sum.MediaID, &sum.ContentMarkdown, &sum.Overview,
			&kpJSON, &aiJSON, &chJSON, &hlJSON, &sum.Model, &sum.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Summary{MediaID: mediaID}, nil
	}
	if err != nil {
		return Summary{}, err
	}

	_ = json.Unmarshal([]byte(kpJSON), &sum.KeyPoints)
	_ = json.Unmarshal([]byte(aiJSON), &sum.ActionItems)
	_ = json.Unmarshal([]byte(chJSON), &sum.Chapters)
	_ = json.Unmarshal([]byte(hlJSON), &sum.Highlights)

	return sum, nil
}

// StartGenerate summarizes the media's transcript in the background and
// returns the job that runs it. The summary is readable with Get when it ends.
func (s *Service) StartGenerate(mediaID int64) (int64, error) {
	return s.jobs.Run(mediaID, jobs.KindSummarize, func(ctx context.Context, progress func(float64)) error {
		_, err := s.generate(ctx, mediaID, progress)
		return err
	})
}

// Generate generates a structured summary using the remote AI API.
func (s *Service) Generate(ctx context.Context, mediaID int64) (Summary, error) {
	return s.generate(ctx, mediaID, nil)
}

// generate does the work, reporting progress when it is called from a job.
func (s *Service) generate(ctx context.Context, mediaID int64, progress func(float64)) (Summary, error) {
	m, err := s.lib.Get(mediaID)
	if err != nil {
		return Summary{}, err
	}

	tr, err := s.asr.Get(mediaID)
	if err != nil {
		return Summary{}, err
	}
	if len(tr.Segments) == 0 {
		return Summary{}, errors.New("no transcript found; please transcribe the media first")
	}

	cfg, err := s.endpoint(ctx)
	if err != nil {
		return Summary{}, err
	}
	if cfg.release != nil {
		defer cfg.release()
	}

	db, err := s.store()
	if err != nil {
		return Summary{}, err
	}

	db.Exec(`UPDATE media SET summary_status = 'pending' WHERE id = ?`, mediaID)
	library.Changed.Broadcast(struct{}{})

	res, err := generateSummary(ctx, cfg, m.Name, tr, progress)
	if err != nil {
		status := "error"
		if ctx.Err() != nil {
			status = "none" // cancelled: nothing was produced, so nothing failed
		}
		db.Exec(`UPDATE media SET summary_status = ? WHERE id = ?`, status, mediaID)
		library.Changed.Broadcast(struct{}{})
		return Summary{}, err
	}

	res.MediaID = mediaID

	kpJSON, _ := json.Marshal(res.KeyPoints)
	aiJSON, _ := json.Marshal(res.ActionItems)
	chJSON, _ := json.Marshal(res.Chapters)
	hlJSON, _ := json.Marshal(res.Highlights)

	tx, err := db.Begin()
	if err != nil {
		return Summary{}, err
	}
	defer tx.Rollback()

	tx.Exec(`DELETE FROM summary WHERE media_id = ?`, mediaID)
	insertRes, err := tx.Exec(`INSERT INTO summary
		(media_id, content_markdown, overview, key_points_json, action_items_json, chapters_json, highlights_json, model, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		mediaID, res.ContentMarkdown, res.Overview, string(kpJSON), string(aiJSON), string(chJSON), string(hlJSON),
		res.Model, res.CreatedAt)
	if err != nil {
		return Summary{}, err
	}
	res.ID, _ = insertRes.LastInsertId()

	if _, err := tx.Exec(`UPDATE media SET summary_status = 'done' WHERE id = ?`, mediaID); err != nil {
		return Summary{}, err
	}
	if err := tx.Commit(); err != nil {
		return Summary{}, err
	}

	SummaryReady.Broadcast(*res)
	library.Changed.Broadcast(struct{}{})
	return *res, nil
}

// Export saves the Markdown summary to a local .md file.
func (s *Service) Export(ctx context.Context, mediaID int64) (string, error) {
	sum, err := s.Get(mediaID)
	if err != nil {
		return "", err
	}
	if sum.ContentMarkdown == "" {
		return "", errors.New("no summary available to export")
	}

	m, err := s.lib.Get(mediaID)
	if err != nil {
		return "", err
	}

	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       "Export Markdown Summary",
		DefaultPath: fmt.Sprintf("%s — Summary.md", m.Name),
		Filters: []mygo.FileFilter{
			{Name: "Markdown Files", Extensions: []string{"md", "markdown"}},
		},
	})
	if err != nil || path == "" {
		return "", err
	}

	if err := os.WriteFile(path, []byte(sum.ContentMarkdown), 0o644); err != nil {
		return "", fmt.Errorf("write summary file: %w", err)
	}
	return path, nil
}
