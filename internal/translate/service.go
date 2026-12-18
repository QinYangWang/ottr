// Package translate manages subtitle translation, persistence and export.
package translate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/providers"
	"ottr/internal/settings"
)

// TranslationReady is broadcast when a translation completes.
var TranslationReady = mygo.NewEvent[Translation]("translation:ready")

// Service coordinates subtitle translation.
type Service struct {
	mu        sync.Mutex
	saveMu    sync.Mutex // one change of the settings at a time
	db        *sql.DB
	lib       *library.Service
	asr       *asr.Service
	jobs      *jobs.Service
	settings  Settings
	ai        *providers.Store // the AI providers, opened with the database
	modelsDir string
	binDir    string
	llama     *llamaRuntime
}

func NewService(lib *library.Service, asrSvc *asr.Service, js *jobs.Service) *Service {
	return &Service{
		lib:  lib,
		asr:  asrSvc,
		jobs: js,
		settings: Settings{
			Provider: ProviderIndex,
			Prompt:   DefaultPrompt,
		},
		llama: newLlamaRuntime(),
	}
}

// SetDirs configures where local GGUF translation models and the llama-server
// sidecar binary live.
func (s *Service) SetDirs(modelsDir, binDir string) {
	s.mu.Lock()
	s.modelsDir = modelsDir
	s.binDir = binDir
	s.mu.Unlock()
}

// ModelsDir returns the directory where local translation GGUF models live.
func (s *Service) ModelsDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modelsDir
}

// Close shuts down llama-server and prevents future launches.
func (s *Service) Close() {
	if s.llama != nil {
		s.llama.Close()
	}
}

// StopLocalWorker releases the current llama-server without disabling local translation.
func (s *Service) StopLocalWorker() {
	if s.llama != nil {
		s.llama.Stop()
	}
}

// WorkerPIDs returns active llama-server PID(s) for performance monitoring.
func (s *Service) WorkerPIDs() []int {
	if s.llama == nil {
		return nil
	}
	return s.llama.WorkerPIDs()
}

// TrackWorkerPID registers a PID in the translation performance monitor until
// the returned cleanup function is called.
func (s *Service) TrackWorkerPID(pid int) func() {
	if s.llama == nil {
		return func() {}
	}
	return s.llama.TrackWorkerPID(pid)
}

// LocalModels lists all pinned local GGUF translation models and their install state.
func (s *Service) LocalModels() []LocalModelOffer {
	return AvailableLocalModels(s.ModelsDir())
}

// ActiveLocalModel returns the selected installed local GGUF model, or the
// first installed one when none was explicitly chosen.
func (s *Service) ActiveLocalModel() (LocalModelOffer, bool) {
	cfg := s.GetSettings()
	offers := s.LocalModels()
	if cfg.LocalModel != "" {
		for _, o := range offers {
			if o.Installed && o.ID == cfg.LocalModel {
				return o, true
			}
		}
	}
	for _, o := range offers {
		if o.Installed {
			return o, true
		}
	}
	return LocalModelOffer{}, false
}

// ActiveLocalLLM returns the selected installed local Qwen LLM, or the first
// installed local Qwen LLM when none was explicitly chosen. Dedicated
// translation-only models are never returned: they cannot write summaries.
func (s *Service) ActiveLocalLLM() (LocalModelOffer, bool) {
	cfg := s.GetSettings()
	offers := s.LocalModels()
	if cfg.LocalModel != "" {
		for _, o := range offers {
			if o.Installed && o.LLM && o.ID == cfg.LocalModel {
				return o, true
			}
		}
	}
	for _, o := range offers {
		if o.Installed && o.LLM {
			return o, true
		}
	}
	return LocalModelOffer{}, false
}

// LocalSummaryEndpoint ensures llama-server is running with the active local
// Qwen LLM and returns its OpenAI-compatible base URL and model name. Summaries
// call this only when their provider is summary.ProviderLocal.
func (s *Service) LocalSummaryEndpoint(ctx context.Context, modelID string) (string, string, func(), error) {
	if s.llama == nil {
		return "", "", nil, errors.New("local llama-server is unavailable")
	}
	var offer LocalModelOffer
	var ok bool
	if modelID != "" {
		for _, o := range s.LocalModels() {
			if o.Installed && o.LLM && o.ID == modelID {
				offer, ok = o, true
				break
			}
		}
	} else {
		offer, ok = s.ActiveLocalLLM()
	}
	if !ok {
		return "", "", nil, errors.New("no local Qwen model installed; download one in Settings › Translation & summary")
	}
	s.mu.Lock()
	binDir := s.binDir
	s.mu.Unlock()
	binPath := FindLlamaServer(binDir)
	if binPath == "" {
		var err error
		binPath, err = EnsureLlamaServer(ctx, binDir, nil)
		if err != nil {
			return "", "", nil, err
		}
	}
	baseURL, release, err := s.llama.Acquire(ctx, binPath, offer.Path)
	if err != nil {
		return "", "", nil, err
	}
	return baseURL, offer.Name, release, nil
}

// DownloadLocalModel downloads llama-server (if missing) and the chosen local
// GGUF translation model.
func (s *Service) DownloadLocalModel(ctx context.Context, modelID string, progress func(float64)) error {
	s.mu.Lock()
	modelsDir, binDir := s.modelsDir, s.binDir
	s.mu.Unlock()
	return DownloadLocalModel(ctx, binDir, modelsDir, modelID, progress)
}

// UseLocalModel selects an installed local GGUF model and switches translation
// to ProviderLocal.
func (s *Service) UseLocalModel(modelID string) (Settings, error) {
	if _, ok := localModelByID(modelID); !ok {
		return Settings{}, fmt.Errorf("unknown local translation model %q", modelID)
	}
	cfg, err := s.change(func(cfg *Settings) error {
		cfg.LocalModel = modelID
		cfg.Provider = ProviderLocal
		return nil
	})
	if err == nil {
		s.StopLocalWorker()
	}
	return cfg, err
}

// DeleteLocalModel removes an installed local GGUF translation model from disk.
func (s *Service) DeleteLocalModel(modelID string) error {
	s.StopLocalWorker()
	if err := DeleteLocalModel(s.ModelsDir(), modelID); err != nil {
		return err
	}
	cfg := s.GetSettings()
	if cfg.LocalModel == modelID {
		_, _ = s.change(func(c *Settings) error {
			c.LocalModel = ""
			if c.Provider == ProviderLocal {
				if _, hasOther := s.ActiveLocalModel(); !hasOther {
					c.Provider = ProviderIndex
				}
			}
			return nil
		})
	}
	return nil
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
	get := func(key string) string {
		var v string
		_ = s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
		return v
	}
	// MyMemory is no longer offered; a choice of it reads as Index-Translate.
	if provider := get("trans_provider"); provider != "" && provider != "mymemory" {
		s.settings.Provider = provider
	}
	if prompt := get("trans_prompt"); prompt != "" {
		s.settings.Prompt = prompt
	}
	s.settings.CorrectSource = get("trans_correct_source") == "1"
	s.settings.ScreenOCR = get("trans_screen_ocr") == "1"
	s.settings.GoogleKey = get("trans_google_key")
	s.settings.BingKey = get("trans_bing_key")
	s.settings.BingRegion = get("trans_bing_region")
	s.settings.LocalModel = get("trans_local_model")
}

// AI is the store of the AI providers translation can use, which summaries
// share; nil before Open.
func (s *Service) AI() *providers.Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ai
}

// GetSettings returns the current translation configuration.
func (s *Service) GetSettings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// SaveSettings updates and persists translation settings.
func (s *Service) SaveSettings(cfg Settings) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	return s.saveLocked(cfg)
}

// saveLocked persists cfg; saveMu is held, so that a change read from the
// settings is written before the next one reads them.
func (s *Service) saveLocked(cfg Settings) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	correct, screenOCR := "0", "0"
	if cfg.CorrectSource {
		correct = "1"
	}
	if cfg.ScreenOCR {
		screenOCR = "1"
	}
	upsert := `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	for _, kv := range [][2]string{
		{"trans_provider", cfg.Provider},
		{"trans_prompt", cfg.Prompt},
		{"trans_correct_source", correct},
		{"trans_screen_ocr", screenOCR},
		{"trans_google_key", cfg.GoogleKey},
		{"trans_bing_key", cfg.BingKey},
		{"trans_bing_region", cfg.BingRegion},
		{"trans_local_model", cfg.LocalModel},
	} {
		if _, err := tx.Exec(upsert, kv[0], kv[1]); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	s.settings = cfg
	s.mu.Unlock()
	return nil
}

// change applies edit to the saved settings and saves them.
func (s *Service) change(edit func(cfg *Settings) error) (Settings, error) {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	cfg := s.GetSettings()
	if err := edit(&cfg); err != nil {
		return Settings{}, err
	}
	if err := s.saveLocked(cfg); err != nil {
		return Settings{}, err
	}
	return cfg, nil
}

// ErrBingKey is Bing chosen, or asked to translate, without a key.
var ErrBingKey = errors.New("Bing needs a Microsoft Translator key; add one in Settings › Translation")

// InUse is the translator that translates: Provider when it is one of the
// translators that are not AI providers, or an AI provider there is, and
// Index-Translate otherwise (an AI provider since removed).
func (s *Service) InUse() string { return s.inUse(s.GetSettings()) }

func (s *Service) inUse(cfg Settings) string {
	if Offered(cfg.Provider) {
		return cfg.Provider
	}
	if Builtin(cfg.Provider) {
		return ProviderIndex // Google or Bing, not offered for now
	}
	if _, ok := s.AI().Find(cfg.Provider); ok {
		return cfg.Provider
	}
	return ProviderIndex
}

// UseProvider translates with a translator, or an AI provider, from now on.
// Bing takes a key first.
func (s *Service) UseProvider(id string) (Settings, error) {
	return s.change(func(cfg *Settings) error {
		switch {
		case Builtin(id) && !Offered(id):
			return fmt.Errorf("%s is not offered", id)
		case id == ProviderBing && strings.TrimSpace(cfg.BingKey) == "":
			return ErrBingKey
		case !Builtin(id):
			if _, ok := s.AI().Find(id); !ok {
				return fmt.Errorf("no AI provider %q", id)
			}
		}
		cfg.Provider = id
		return nil
	})
}

// SetKeys sets the Google Cloud Translation key, and the Microsoft Translator
// key and region. Without a Bing key, a choice of Bing goes back to
// Index-Translate.
func (s *Service) SetKeys(googleKey, bingKey, bingRegion string) (Settings, error) {
	return s.change(func(cfg *Settings) error {
		cfg.GoogleKey = strings.TrimSpace(googleKey)
		cfg.BingKey, cfg.BingRegion = strings.TrimSpace(bingKey), strings.TrimSpace(bingRegion)
		if cfg.Provider == ProviderBing && cfg.BingKey == "" {
			cfg.Provider = ProviderIndex
		}
		return nil
	})
}

// GetSaved returns the preferred saved translation with subtitles, or the
// most recently saved one if that language is unavailable.
func (s *Service) GetSaved(mediaID int64, preferredLang string) (Translation, error) {
	db, err := s.store()
	if err != nil {
		return Translation{}, err
	}
	var lang string
	err = db.QueryRow(`SELECT target_lang FROM translation AS t
		WHERE media_id = ? AND EXISTS (SELECT 1 FROM translation_segment WHERE translation_id = t.id)
		ORDER BY (target_lang = ?) DESC, id DESC LIMIT 1`, mediaID, preferredLang).Scan(&lang)
	if errors.Is(err, sql.ErrNoRows) {
		return Translation{}, nil
	}
	if err != nil {
		return Translation{}, err
	}
	return s.Get(mediaID, lang)
}

// Get retrieves an existing translation by media ID and target language.
func (s *Service) Get(mediaID int64, targetLang string) (Translation, error) {
	db, err := s.store()
	if err != nil {
		return Translation{}, err
	}
	targetLang = strings.ToLower(strings.TrimSpace(targetLang))
	var tr Translation
	err = db.QueryRow(`SELECT id, media_id, target_lang, source_lang, created_at
		FROM translation WHERE media_id = ? AND target_lang = ?`, mediaID, targetLang).
		Scan(&tr.ID, &tr.MediaID, &tr.TargetLang, &tr.SourceLang, &tr.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Translation{MediaID: mediaID, TargetLang: targetLang}, nil
	}
	if err != nil {
		return Translation{}, err
	}

	rows, err := db.Query(`SELECT id, segment_id, idx, start_ms, end_ms, original_text, translated_text
		FROM translation_segment WHERE translation_id = ? ORDER BY idx ASC`, tr.ID)
	if err != nil {
		return Translation{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var seg TranslationSegment
		if err := rows.Scan(&seg.ID, &seg.SegmentID, &seg.Idx, &seg.StartMs, &seg.EndMs, &seg.OriginalText, &seg.TranslatedText); err != nil {
			return Translation{}, err
		}
		tr.Segments = append(tr.Segments, seg)
	}
	return tr, rows.Err()
}

// StartTranslate translates the transcript in the background and returns the
// job that runs it. The translation is readable with Get when it ends.
func (s *Service) StartTranslate(mediaID int64, targetLang string) (int64, error) {
	return s.jobs.Run(mediaID, jobs.KindTranslate, func(ctx context.Context, _ func(float64)) error {
		_, err := s.Translate(ctx, mediaID, targetLang)
		return err
	})
}

// Translate translates the transcript of the media into targetLang.
func (s *Service) Translate(ctx context.Context, mediaID int64, targetLang string) (Translation, error) {
	targetLang = strings.ToLower(strings.TrimSpace(targetLang))
	if targetLang == "" {
		return Translation{}, errors.New("target language is required")
	}

	orig, err := s.asr.Get(mediaID)
	if err != nil {
		return Translation{}, err
	}
	if len(orig.Segments) == 0 {
		return Translation{}, errors.New("no transcript found for this media; please transcribe first")
	}

	texts := make([]string, len(orig.Segments))
	for i, s := range orig.Segments {
		texts[i] = s.Text
	}

	srcLang := orig.Language
	if srcLang == "" || srcLang == asr.DefaultLanguage {
		srcLang = "auto"
	}

	lines, err := s.translateLines(ctx, texts, srcLang, targetLang, false, "")
	if err != nil {
		return Translation{}, fmt.Errorf("translation failed: %w", err)
	}

	db, err := s.store()
	if err != nil {
		return Translation{}, err
	}

	tx, err := db.Begin()
	if err != nil {
		return Translation{}, err
	}
	defer tx.Rollback()

	// Clear previous translation for this target language if any
	tx.Exec(`DELETE FROM translation WHERE media_id = ? AND target_lang = ?`, mediaID, targetLang)

	res, err := tx.Exec(`INSERT INTO translation (media_id, target_lang, source_lang, created_at)
		VALUES (?, ?, ?, ?)`, mediaID, targetLang, srcLang, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return Translation{}, err
	}
	trID, err := res.LastInsertId()
	if err != nil {
		return Translation{}, err
	}

	stmt, err := tx.Prepare(`INSERT INTO translation_segment
		(translation_id, segment_id, idx, start_ms, end_ms, original_text, translated_text)
		VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return Translation{}, err
	}
	defer stmt.Close()

	var segments []TranslationSegment
	for i, origSeg := range orig.Segments {
		original := origSeg.Text
		if i < len(lines) && lines[i].Corrected != "" {
			original = lines[i].Corrected
		}
		transText := ""
		if i < len(lines) {
			transText = lines[i].Translated
		}
		if transText == "" {
			transText = original // fallback to source if untranslated
		}
		res, err := stmt.Exec(trID, origSeg.ID, origSeg.Idx, origSeg.StartMs, origSeg.EndMs, original, transText)
		if err != nil {
			return Translation{}, err
		}
		segID, _ := res.LastInsertId()
		segments = append(segments, TranslationSegment{
			ID:             segID,
			SegmentID:      origSeg.ID,
			Idx:            origSeg.Idx,
			StartMs:        origSeg.StartMs,
			EndMs:          origSeg.EndMs,
			OriginalText:   original,
			TranslatedText: transText,
		})
	}

	if err := tx.Commit(); err != nil {
		return Translation{}, err
	}

	result := Translation{
		ID:         trID,
		MediaID:    mediaID,
		TargetLang: targetLang,
		SourceLang: srcLang,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		Segments:   segments,
	}
	s.saveSubtitles(db, mediaID, result)
	TranslationReady.Broadcast(result)
	return result, nil
}

// saveSubtitles also writes a finished translation as <name>.<lang>.srt
// beside its video, unless that is turned off; a file that cannot be written
// is logged, as the translation is saved already.
func (s *Service) saveSubtitles(db *sql.DB, mediaID int64, tr Translation) {
	if !settings.SubtitlesOn(settings.Lookup(db, settings.SubtitlesWithVideo)) || s.lib == nil {
		return
	}
	m, err := s.lib.Get(mediaID)
	if err == nil && m.Path != "" {
		path := library.SubtitlePath(m.Path, "."+tr.TargetLang+".srt")
		err = os.WriteFile(path, []byte(FormatSRT(tr.Segments)), 0o644)
	}
	if err != nil {
		log.Printf("save the translated subtitles of media %d: %v", mediaID, err)
	}
}

// TranslateTexts translates plain strings with the provider configured in
// Settings, without storing anything. Live subtitles use it one line at a time.
func (s *Service) TranslateTexts(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	lines, err := s.translateLines(ctx, texts, sourceLang, targetLang, false, "")
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	out := make([]string, len(lines))
	for i := range lines {
		out[i] = lines[i].Translated
	}
	return out, nil
}

// TranslateLive translates live subtitle lines as TranslateTexts does, but
// asks an AI provider not to think, whatever level it was saved with — a
// line would wait for the thinking and be no better for it — and bounds the
// reply by the lines, so that a model repeating itself stops.
func (s *Service) TranslateLive(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	lines, err := s.TranslateLiveLines(ctx, texts, sourceLang, targetLang)
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	out := make([]string, len(lines))
	for i := range lines {
		out[i] = lines[i].Translated
	}
	return out, nil
}

// TranslateLiveLines is TranslateLive returning both the AI provider's
// corrected source (empty when correction is off or not supplied) and its
// translation, so the UI can replace the previous line when it arrives.
func (s *Service) TranslateLiveLines(ctx context.Context, texts []string, sourceLang, targetLang string) ([]TranslatedLine, error) {
	return s.translateLines(ctx, texts, sourceLang, targetLang, true, "")
}

// TranslateLiveLinesWithContext is TranslateLiveLines with optional local OCR
// text passed to AI providers and local Qwen models as context.
func (s *Service) TranslateLiveLinesWithContext(ctx context.Context, texts []string, sourceLang, targetLang, screenText string) ([]TranslatedLine, error) {
	return s.translateLines(ctx, texts, sourceLang, targetLang, true, screenText)
}

// PrepareLocal starts the local llama-server for the selected local translation
// model ahead of the first request, so that the first live line is not held up
// by the model load (several seconds cold). It does nothing unless the local
// provider is in use and its model and binary are installed.
func (s *Service) PrepareLocal() {
	if s.llama == nil {
		return
	}
	cfg := s.GetSettings()
	if cfg.Provider != ProviderLocal {
		return
	}
	offer, ok := s.ActiveLocalModel()
	if !ok {
		return
	}
	s.mu.Lock()
	binDir := s.binDir
	s.mu.Unlock()
	binPath := FindLlamaServer(binDir)
	if binPath == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, _ = s.llama.Ensure(ctx, binPath, offer.Path)
	}()
}

func (s *Service) translateLines(ctx context.Context, texts []string, sourceLang, targetLang string, live bool, screenText string) ([]TranslatedLine, error) {
	targetLang = strings.ToLower(strings.TrimSpace(targetLang))
	if targetLang == "" {
		return nil, errors.New("target language is required")
	}
	if len(texts) == 0 {
		return nil, nil
	}

	cfg := s.GetSettings()
	var translator Translator
	id := cfg.Provider
	var aiProvider providers.AI
	if !Offered(id) {
		if Builtin(id) {
			id = ProviderIndex
		} else if p, ok := s.AI().Find(id); ok {
			aiProvider = p
		} else {
			id = ProviderIndex
		}
	}
	switch id {
	case ProviderLocal:
		offer, ok := s.ActiveLocalModel()
		if !ok {
			return nil, errors.New("no local translation model installed; download one in Settings › Translation")
		}
		s.mu.Lock()
		binDir := s.binDir
		s.mu.Unlock()
		binPath := FindLlamaServer(binDir)
		if binPath == "" {
			var err error
			binPath, err = EnsureLlamaServer(ctx, binDir, nil)
			if err != nil {
				return nil, err
			}
		}
		baseURL, err := s.llama.Ensure(ctx, binPath, offer.Path)
		if err != nil {
			return nil, err
		}
		prompt := DefaultPrompt
		if isLocalLLM(offer.ID) {
			prompt = cfg.Prompt
		}
		localTr := NewOpenAICompatibleTranslator(baseURL, "", offer.ID, prompt)
		localTr.local, localTr.capped = true, live
		localTr.thinking = providers.ThinkingOff
		if isLocalLLM(offer.ID) {
			localTr.correct = cfg.CorrectSource
			localTr.contextText = screenText
		}
		translator = localTr
	case ProviderGoogle:
		translator = NewGoogleTranslator(cfg.GoogleKey)
	case ProviderBing:
		if strings.TrimSpace(cfg.BingKey) == "" {
			return nil, ErrBingKey
		}
		translator = NewBingTranslator(cfg.BingKey, cfg.BingRegion)
	case ProviderIndex:
		// A translation model: it takes Ottr's own instruction, not the
		// prompt the AI providers start from.
		index := NewOpenAICompatibleTranslator(IndexBaseURL, "", IndexModel, DefaultPrompt)
		index.index, index.capped = true, live
		translator = index
	default:
		ai := NewOpenAICompatibleTranslator(aiProvider.BaseURL, aiProvider.APIKey, aiProvider.Model, cfg.Prompt)
		ai.thinking = aiProvider.Thinking
		ai.headers = aiProvider.Headers
		ai.correct = cfg.CorrectSource
		ai.contextText = screenText
		if live {
			ai.thinking, ai.capped = providers.ThinkingOff, true
		}
		translator = ai
	}

	sourceLang = strings.ToLower(strings.TrimSpace(sourceLang))
	if sourceLang == "" || sourceLang == asr.DefaultLanguage {
		sourceLang = "auto"
	}
	if lt, ok := translator.(interface {
		TranslateLines(context.Context, []string, string, string) ([]TranslatedLine, error)
	}); ok {
		return lt.TranslateLines(ctx, texts, sourceLang, targetLang)
	}
	out, err := translator.Translate(ctx, texts, sourceLang, targetLang)
	if err != nil {
		return nil, err
	}
	lines := make([]TranslatedLine, len(out))
	for i := range out {
		lines[i].Translated = out[i]
	}
	return lines, nil
}

// Export saves the translated subtitles to an SRT, VTT, TXT or bilingual SRT file.
func (s *Service) Export(ctx context.Context, mediaID int64, targetLang, format string) (string, error) {
	tr, err := s.Get(mediaID, targetLang)
	if err != nil {
		return "", err
	}
	if len(tr.Segments) == 0 {
		return "", errors.New("no translated subtitles found to export")
	}

	m, err := s.lib.Get(mediaID)
	if err != nil {
		return "", err
	}

	format = strings.ToLower(strings.TrimPrefix(format, "."))
	var content, ext string
	switch format {
	case "srt":
		content = FormatSRT(tr.Segments)
		ext = fmt.Sprintf("%s.srt", targetLang)
	case "bilingual_srt", "bi_srt":
		content = FormatBilingualSRT(tr.Segments)
		ext = fmt.Sprintf("bilingual_%s.srt", targetLang)
	case "vtt":
		content = FormatVTT(tr.Segments)
		ext = fmt.Sprintf("%s.vtt", targetLang)
	case "txt":
		content = FormatTXT(tr.Segments)
		ext = fmt.Sprintf("%s.txt", targetLang)
	default:
		return "", fmt.Errorf("unsupported export format: %s", format)
	}

	defaultName := fmt.Sprintf("%s.%s", m.Name, ext)
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       "Export Translated Subtitles",
		DefaultPath: exportPath(m.Path, defaultName),
	})
	if err != nil || path == "" {
		return "", err
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write subtitle file: %w", err)
	}
	return path, nil
}

// SetPrompt sets the instruction the AI translator starts from.
func (s *Service) SetPrompt(prompt string) (Settings, error) {
	return s.change(func(cfg *Settings) error {
		cfg.Prompt = prompt
		return nil
	})
}

// SetCorrectSource turns AI source proofreading on or off.
func (s *Service) SetCorrectSource(on bool) (Settings, error) {
	return s.change(func(cfg *Settings) error {
		cfg.CorrectSource = on
		return nil
	})
}

// SetScreenOCR turns local on-screen OCR context on or off.
func (s *Service) SetScreenOCR(on bool) (Settings, error) {
	return s.change(func(cfg *Settings) error {
		cfg.ScreenOCR = on
		return nil
	})
}

// exportPath is where an export's save dialog opens with name: the folder
// of the video, where its subtitles are saved.
func exportPath(mediaPath, name string) string {
	if mediaPath == "" {
		return name
	}
	return filepath.Join(filepath.Dir(mediaPath), name)
}
