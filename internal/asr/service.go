package asr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/settings"
)

// TranscriptReady is broadcast with the media ID once transcription finishes.
var TranscriptReady = mygo.NewEvent[int64]("asr:transcript_ready")

// Progress milestones written to a transcription job.
const (
	PhaseExtracting  = 0.05
	PhaseRecognizing = 0.20
	PhaseSpeakers    = 0.90
	PhaseSaving      = 0.95
)

// Service orchestrates local CrispASR transcription and transcript storage.
type Service struct {
	mu      sync.Mutex
	db      *sql.DB
	lib     *library.Service
	models  *models.Manager
	jobs    *jobs.Service
	rtMu    sync.Mutex
	rtCache Runtime
	pidMu   sync.Mutex
	pids    map[int]struct{}
}

// NewService creates a new ASR service.
func NewService(lib *library.Service, mm *models.Manager, js *jobs.Service) *Service {
	return &Service{
		lib:    lib,
		models: mm,
		jobs:   js,
	}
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
		return nil, errors.New("database not ready")
	}
	return s.db, nil
}

// Get returns the transcript and segments for a media record.
func (s *Service) Get(mediaID int64) (Transcript, error) {
	db, err := s.store()
	if err != nil {
		return Transcript{}, err
	}
	var tr Transcript
	err = db.QueryRow(`SELECT id, media_id, language, created_at FROM transcript WHERE media_id = ?`, mediaID).
		Scan(&tr.ID, &tr.MediaID, &tr.Language, &tr.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Transcript{MediaID: mediaID}, nil
	}
	if err != nil {
		return Transcript{}, err
	}

	rows, err := db.Query(`SELECT id, idx, start_ms, end_ms, text, speaker FROM segment WHERE transcript_id = ? ORDER BY idx ASC`, tr.ID)
	if err != nil {
		return Transcript{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var seg Segment
		if err := rows.Scan(&seg.ID, &seg.Idx, &seg.StartMs, &seg.EndMs, &seg.Text, &seg.Speaker); err != nil {
			return Transcript{}, err
		}
		tr.Segments = append(tr.Segments, seg)
	}
	if err := rows.Err(); err != nil {
		return Transcript{}, err
	}
	tr.SpeakerNames, err = s.speakerNames(mediaID)
	return tr, err
}

// Search searches for segments containing query text.
func (s *Service) Search(mediaID int64, query string) ([]Segment, error) {
	db, err := s.store()
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		tr, err := s.Get(mediaID)
		return tr.Segments, err
	}
	rows, err := db.Query(`SELECT s.id, s.idx, s.start_ms, s.end_ms, s.text, s.speaker
		FROM segment s
		JOIN transcript t ON s.transcript_id = t.id
		WHERE t.media_id = ? AND s.text LIKE ?
		ORDER BY s.idx ASC`, mediaID, "%"+query+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Segment
	for rows.Next() {
		var seg Segment
		if err := rows.Scan(&seg.ID, &seg.Idx, &seg.StartMs, &seg.EndMs, &seg.Text, &seg.Speaker); err != nil {
			return nil, err
		}
		list = append(list, seg)
	}
	return list, rows.Err()
}

func (s *Service) defaultLanguage() string {
	db, err := s.store()
	if err != nil {
		return ""
	}
	return NormalizeLanguage(settings.Lookup(db, settings.TranscriptionLanguage))
}

// Transcribe starts speech recognition for the given media in the background
// using the default spoken language setting and returns the job that runs it.
func (s *Service) Transcribe(mediaID int64) (int64, error) {
	return s.TranscribeIn(mediaID, s.defaultLanguage())
}

// TranscribeIn starts speech recognition for the given media in the background
// with an explicit spoken language hint (or "" / DefaultLanguage for auto).
func (s *Service) TranscribeIn(mediaID int64, lang string) (int64, error) {
	job, err := s.prepare(mediaID, lang)
	if err != nil {
		return 0, err
	}
	jobID, err := s.jobs.Run(mediaID, jobs.KindTranscribe, func(ctx context.Context, progress func(float64)) error {
		return s.recognize(ctx, job, progress)
	})
	if err != nil {
		s.setStatus(mediaID, "error")
		return 0, err
	}
	return jobID, nil
}

// TranscribeNow runs speech recognition synchronously in the caller's goroutine.
func (s *Service) TranscribeNow(ctx context.Context, mediaID int64, progress func(float64)) error {
	return s.TranscribeNowIn(ctx, mediaID, s.defaultLanguage(), progress)
}

// TranscribeNowIn runs speech recognition synchronously with an explicit
// spoken language hint (or "" / DefaultLanguage for auto).
func (s *Service) TranscribeNowIn(ctx context.Context, mediaID int64, lang string, progress func(float64)) error {
	job, err := s.prepare(mediaID, lang)
	if err != nil {
		return err
	}
	return s.recognize(ctx, job, progress)
}

// Release is a no-op because CrispASR runs as a spawn-and-kill subprocess with
// zero idle residency.
func (s *Service) Release() {}

// trackPID registers an active CrispASR subprocess PID until the returned
// cleanup function is called on process exit.
func (s *Service) trackPID(pid int) func() {
	if pid <= 0 {
		return func() {}
	}
	s.pidMu.Lock()
	if s.pids == nil {
		s.pids = map[int]struct{}{}
	}
	s.pids[pid] = struct{}{}
	s.pidMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.pidMu.Lock()
			delete(s.pids, pid)
			s.pidMu.Unlock()
		})
	}
}

// TrackWorkerPID registers a CrispASR worker PID for performance monitoring
// until the returned unregister function is called.
func (s *Service) TrackWorkerPID(pid int) func() { return s.trackPID(pid) }

// WorkerPID returns the first active CrispASR subprocess PID, or 0 when idle.
func (s *Service) WorkerPID() int {
	pids := s.WorkerPIDs()
	if len(pids) == 0 {
		return 0
	}
	return pids[0]
}

// WorkerPIDs returns the PIDs of all currently running CrispASR subprocesses
// (both live streaming and offline transcription).
func (s *Service) WorkerPIDs() []int {
	s.pidMu.Lock()
	defer s.pidMu.Unlock()
	if len(s.pids) == 0 {
		return nil
	}
	out := make([]int, 0, len(s.pids))
	for pid := range s.pids {
		out = append(out, pid)
	}
	slices.Sort(out)
	return out
}

// RecognizedShare maps a job's overall progress into [0, 1] across the
// recognition phase.
func RecognizedShare(p float64) float64 {
	switch {
	case p <= PhaseRecognizing:
		return 0
	case p >= PhaseSpeakers:
		return 1
	}
	return (p - PhaseRecognizing) / (PhaseSpeakers - PhaseRecognizing)
}

// Close releases service resources.
func (s *Service) Close() {}

type recognition struct {
	mediaID    int64
	path       string
	durationMs int64
	crispPath  string
	model      models.ASRModel
	language   string
}

func (s *Service) prepare(mediaID int64, lang string) (recognition, error) {
	m, err := s.lib.Get(mediaID)
	if err != nil {
		return recognition{}, err
	}
	if !m.HasAudio {
		return recognition{}, errors.New("this media file has no audio stream to transcribe")
	}
	crispPath, err := s.readyCrispASR()
	if err != nil {
		return recognition{}, err
	}
	mdl, err := s.models.FindASRModel()
	if err != nil {
		return recognition{}, err
	}
	db, err := s.store()
	if err != nil {
		return recognition{}, err
	}
	if _, err := db.Exec(`UPDATE media SET transcript_status = 'pending' WHERE id = ?`, mediaID); err != nil {
		return recognition{}, err
	}
	library.Changed.Broadcast(struct{}{})
	return recognition{
		mediaID:    mediaID,
		path:       m.Path,
		durationMs: m.DurationMs,
		crispPath:  crispPath,
		model:      *mdl,
		language:   NormalizeLanguage(lang),
	}, nil
}

func (s *Service) recognize(ctx context.Context, r recognition, progress func(float64)) error {
	progress(PhaseRecognizing)
	segments, err := transcribeCrispASR(ctx, r.crispPath, s.VADModel(), r.model, r.language, r.path, s.GetTuning(), func(share float64) {
		progress(PhaseRecognizing + share*(PhaseSaving-PhaseRecognizing))
	}, s.trackPID)
	if err != nil {
		return s.endFailed(r.mediaID, ctx, err)
	}
	progress(PhaseSaving)
	if err := s.saveTranscriptWithLanguage(r.mediaID, r.language, segments); err != nil {
		return s.endFailed(r.mediaID, ctx, err)
	}
	go debug.FreeOSMemory()
	TranscriptReady.Broadcast(r.mediaID)
	library.Changed.Broadcast(struct{}{})
	return nil
}

func (s *Service) endFailed(mediaID int64, ctx context.Context, err error) error {
	if ctx.Err() != nil {
		s.setStatus(mediaID, s.statusFor(mediaID))
		return ctx.Err()
	}
	s.setStatus(mediaID, "error")
	return err
}

func (s *Service) statusFor(mediaID int64) string {
	db, err := s.store()
	if err != nil {
		return "none"
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM transcript WHERE media_id = ?`, mediaID).Scan(&count); err == nil && count > 0 {
		return "done"
	}
	return "none"
}

func (s *Service) setStatus(mediaID int64, status string) {
	db, err := s.store()
	if err != nil {
		return
	}
	_, _ = db.Exec(`UPDATE media SET transcript_status = ? WHERE id = ?`, status, mediaID)
	library.Changed.Broadcast(struct{}{})
}

func (s *Service) saveTranscript(mediaID int64, segments []Segment) error {
	return s.saveTranscriptWithLanguage(mediaID, "", segments)
}

func (s *Service) saveTranscriptWithLanguage(mediaID int64, explicitLang string, segments []Segment) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM transcript WHERE media_id = ?`, mediaID); err != nil {
		return err
	}
	lang := savedLanguage(explicitLang, segments)
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := tx.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, ?, ?)`, mediaID, lang, now)
	if err != nil {
		return err
	}
	tid, err := res.LastInsertId()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text, speaker) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, seg := range segments {
		idx := seg.Idx
		if idx == 0 {
			idx = i + 1
		}
		if _, err := stmt.Exec(tid, idx, seg.StartMs, seg.EndMs, seg.Text, seg.Speaker); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE media SET transcript_status = 'done' WHERE id = ?`, mediaID); err != nil {
		return err
	}
	return tx.Commit()
}

// Export prompts the user where to save a formatted transcript.
func (s *Service) Export(ctx context.Context, mediaID int64, format string) (string, error) {
	return s.ExportWith(ctx, mediaID, format, ExportOptions{})
}

// ExportWith prompts the user where to save a formatted transcript using opts.
func (s *Service) ExportWith(ctx context.Context, mediaID int64, format string, opts ExportOptions) (string, error) {
	m, err := s.lib.Get(mediaID)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(strings.TrimPrefix(format, "."))
	if !slices.Contains(ExportFormats, ext) {
		return "", fmt.Errorf("unsupported export format: %s", format)
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       "Export Transcript",
		DefaultPath: exportPath(m.Path, m.Name+"."+ext),
		Filters: []mygo.FileFilter{
			{Name: strings.ToUpper(ext) + " Files", Extensions: []string{ext}},
		},
	})
	if err != nil || path == "" {
		return "", err
	}
	return path, s.ExportTo(mediaID, ext, opts, path)
}

// ExportTo writes a formatted transcript file to path.
func (s *Service) ExportTo(mediaID int64, format string, opts ExportOptions, path string) error {
	data, err := s.renderExport(mediaID, format, opts)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write transcript file: %w", err)
	}
	return nil
}

// ExportToUnique writes a transcript to path or the first unused numbered variant.
func (s *Service) ExportToUnique(mediaID int64, format string, opts ExportOptions, path string) error {
	data, err := s.renderExport(mediaID, format, opts)
	if err != nil {
		return err
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for n, candidate := 0, path; ; n++ {
		if n > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", base, n, ext)
		}
		f, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("write transcript file: %w", err)
		}
		_, err = f.Write(data)
		if err := errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(candidate)
			return fmt.Errorf("write transcript file: %w", err)
		}
		return nil
	}
}

func (s *Service) renderExport(mediaID int64, format string, opts ExportOptions) ([]byte, error) {
	tr, err := s.Get(mediaID)
	if err != nil {
		return nil, err
	}
	if len(tr.Segments) == 0 {
		return nil, errors.New("no transcript available to export")
	}
	return Render(tr, format, opts)
}

func exportPath(mediaPath, name string) string {
	dir := filepath.Dir(mediaPath)
	if dir == "" || dir == "." {
		return name
	}
	return filepath.Join(dir, name)
}
