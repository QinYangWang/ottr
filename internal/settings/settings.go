// Package settings reads and writes the app's key-value settings, the table
// migration 0006 created. The services whose configuration lives there keep
// their own keys; this is for what belongs to the window itself.
package settings

import (
	"database/sql"
	"errors"
	"sync"
)

// Keys the window reads.
const (
	// Theme is "system", "light" or "dark"; empty is dark, the designed look.
	// The key changed with the Night desk redesign, so that it starts dark once.
	Theme = "ui_theme_v2"
	// Language is the interface locale: "en" or "zh".
	Language = "ui_language"
	// TranscriptionLanguage is the default spoken language, or "" for Auto.
	TranscriptionLanguage = "transcription_language"
	// SubtitleFontSize is the subtitle text size in DIPs.
	SubtitleFontSize = "subtitle_font_size"
	// LiveSubtitleSize is the Live Subtitles overlay's text size in DIPs.
	LiveSubtitleSize = "live_subtitle_size"
	// LiveSubtitleOriginalColor and LiveSubtitleTranslationColor are the
	// overlay's two lines' colours, as #RRGGBB.
	LiveSubtitleOriginalColor    = "live_subtitle_original_color"
	LiveSubtitleTranslationColor = "live_subtitle_translation_color"
	// LiveSubtitleX, LiveSubtitleWidth and LiveSubtitleBottom are where the
	// overlay's lines were left: their centre and width as shares of the
	// screen's width, and their bottom's height over the work area's, DIPs.
	LiveSubtitleX      = "live_subtitle_x"
	LiveSubtitleWidth  = "live_subtitle_width"
	LiveSubtitleBottom = "live_subtitle_bottom"
	// RecordingsDir is the folder recordings are written to, when one was
	// chosen.
	RecordingsDir = "recordings_dir"
	// SubtitlesWithVideo is "off" when finished transcripts and translations
	// are not saved as .srt beside their video; anything else, or nothing,
	// saves them (SubtitlesOn).
	SubtitlesWithVideo = "subtitles_with_video"
	// PerfMonitor is "on" when the top bar shows the app's CPU and memory usage.
	PerfMonitor = "perf_monitor"
)

// Service reads and writes settings.
type Service struct {
	mu sync.Mutex
	db *sql.DB
}

// Open connects the service to the database.
func (s *Service) Open(db *sql.DB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = db
}

func (s *Service) store() (*sql.DB, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, errors.New("settings are not ready")
	}
	return s.db, nil
}

// SubtitlesOn says whether a value of SubtitlesWithVideo saves subtitles.
func SubtitlesOn(value string) bool { return value != "off" }

// Lookup reads a key from a settings table, "" when it was never set: for
// the services that hold the database themselves.
func Lookup(db *sql.DB, key string) string {
	var value string
	if db == nil || db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value) != nil {
		return ""
	}
	return value
}

// Get returns the value of a key, or "" when it was never set.
func (s *Service) Get(key string) string {
	db, err := s.store()
	if err != nil {
		return ""
	}
	var value string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value); err != nil {
		return ""
	}
	return value
}

// Set stores a value, replacing what the key held.
func (s *Service) Set(key, value string) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
