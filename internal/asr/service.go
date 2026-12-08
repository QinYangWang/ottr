// Package asr provides automated speech recognition, transcript persistence and export.
package asr

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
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

// TranscriptReady is broadcast when a media file finishes transcribing.
var TranscriptReady = mygo.NewEvent[int64]("transcript:ready")

// LiveEvent is broadcast during live recording transcription.
var LiveEvent = mygo.NewEvent[LiveSubtitle]("transcript:live")

// Service manages speech recognition and transcripts.
type Service struct {
	mu        sync.Mutex
	db        *sql.DB
	lib       *library.Service
	models    *models.Manager
	jobs      *jobs.Service
	speakerMu sync.Mutex
	rtMu      sync.Mutex
	rtCache   Runtime
	pool      recognizers
	livePool  recognizers
}

// Close releases any pooled recognizer or worker subprocess so all native
// memory is returned to the OS.
func (s *Service) Close() {
	s.pool.release()
	s.livePool.release()
}

// WorkerPIDs returns the PIDs of any currently active ASR worker subprocesses.
func (s *Service) WorkerPIDs() []int {
	var pids []int
	if p := s.pool.workerPID(); p > 0 {
		pids = append(pids, p)
	}
	if p := s.livePool.workerPID(); p > 0 && !slices.Contains(pids, p) {
		pids = append(pids, p)
	}
	return pids
}

// NewService creates a transcription service.
func NewService(lib *library.Service, mm *models.Manager, js *jobs.Service) *Service {
	return &Service{
		lib:      lib,
		models:   mm,
		jobs:     js,
		livePool: recognizers{threads: liveThreads(), idleTimeout: liveRecognizerIdle},
	}
}

func (s *Service) setLibPath(path string) {
	s.pool.setLibPath(path)
	s.livePool.setLibPath(path)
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
// The transcript and its segments replace any earlier ones when it ends;
// TranscriptReady says so.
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

// TranscribeNow does the same work in the caller's goroutine and context, for
// work that is already a job of its own — importing a file, which goes on to
// translate and summarize it.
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

// The progress a transcription job reports at the start of each of its
// phases. Recognition moves linearly from PhaseRecognizing to PhaseSpeakers
// as the audio is read, so a window can turn a job's progress back into how
// much of the recording has been transcribed (RecognizedShare).
const (
	PhaseExtracting  = 0.05
	PhaseRecognizing = 0.15
	PhaseSpeakers    = 0.7
	PhaseSaving      = 0.9
)

// RecognizedShare is the share of the audio a transcription job had read when
// it reported progress p: 0 before recognition starts, 1 once it is over.
func RecognizedShare(p float64) float64 {
	switch {
	case p <= PhaseRecognizing:
		return 0
	case p >= PhaseSpeakers:
		return 1
	}
	return (p - PhaseRecognizing) / (PhaseSpeakers - PhaseRecognizing)
}

// recognition is what one transcription needs: where the media is, which
// model reads it, and what spoken language hint (empty for auto) was chosen.
type recognition struct {
	mediaID    int64
	path       string
	durationMs int64
	libPath    string
	crispPath  string
	model      models.ASRModel
	language   string
}

// prepare checks that the media can be transcribed and marks it pending, so
// that the window shows the work before it starts.
func (s *Service) prepare(mediaID int64, lang string) (recognition, error) {
	m, err := s.lib.Get(mediaID)
	if err != nil {
		return recognition{}, err
	}
	if !m.HasAudio {
		return recognition{}, errors.New("this media file has no audio stream to transcribe")
	}
	if _, err := s.readyLib(); err != nil {
		return recognition{}, err
	}
	mdl, err := s.models.FindASRModel()
	if err != nil {
		return recognition{}, err
	}
	libPath, crispPath, err := s.readyFor(*mdl)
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
		libPath:    libPath,
		crispPath:  crispPath,
		model:      *mdl,
		language:   NormalizeLanguage(lang),
	}, nil
}

// recognize turns the audio into segments and stores them.
func (s *Service) recognize(ctx context.Context, r recognition, progress func(float64)) error {
	// Reclaim any idle live-subtitle worker subprocess before loading the
	// offline recognizer so two copies of ONNX Runtime never overlap in RAM.
	s.livePool.freeIfIdle()
	_, _, diarErr := s.models.DiarizationModels()
	hasDiarization := diarErr == nil && r.libPath != ""

	var segments []Segment
	if r.model.IsCrispASR() {
		// Single-task spawn-and-kill: no dual pools, no idle residency, and no
		// cross-recording speaker voiceprint matching.
		s.pool.freeIfIdle()
		s.livePool.freeIfIdle()
		progress(PhaseRecognizing)
		var err error
		segments, err = transcribeCrispASR(ctx, r.crispPath, r.model, r.language, r.path, func(share float64) {
			progress(PhaseRecognizing + share*(PhaseSaving-PhaseRecognizing))
		})
		if err != nil {
			return s.endFailed(r.mediaID, ctx, err)
		}
	} else if !hasDiarization {
		// Stream 16 kHz PCM directly into the piece cutter and batch decoder:
		// no temporary WAV file and O(1) audio memory regardless of duration.
		progress(PhaseRecognizing)
		var err error
		segments, err = recognizeMediaStream(ctx, &s.pool, r.model, r.language, r.path, r.durationMs, s.VADModel(), func(share float64) {
			progress(PhaseRecognizing + share*(PhaseSpeakers-PhaseRecognizing))
		})
		if err != nil {
			return s.endFailed(r.mediaID, ctx, err)
		}
		progress(PhaseSpeakers)
	} else {
		progress(PhaseExtracting)
		// Stream 16 kHz PCM into a temporary raw float32 file so the main
		// process stays O(1) memory (~64 KB) even for multi-hour recordings,
		// while diarization and ASR still run in parallel.
		pcmPath, totalSamples, err := writePCMFloat32File(ctx, r.path)
		if err != nil {
			return s.endFailed(r.mediaID, ctx, err)
		}
		defer os.Remove(pcmPath)

		progress(PhaseRecognizing)
		diarCtx, cancelDiar := context.WithCancel(ctx)
		defer cancelDiar()
		diar := make(chan diarization, 1)
		go func() {
			found, _ := s.diarizeFile(diarCtx, r.libPath, pcmPath)
			diar <- found
		}()
		segments, err = recognizePCMStream(ctx, &s.pool, r.model, r.language, int(totalSamples), s.VADModel(), func(onChunk func([]float32) error) error {
			return streamPCMFloat32File(ctx, pcmPath, onChunk)
		}, func(share float64) {
			progress(PhaseRecognizing + share*(PhaseSpeakers-PhaseRecognizing))
		})
		if err != nil {
			cancelDiar()
			<-diar
			return s.endFailed(r.mediaID, ctx, err)
		}
		progress(PhaseSpeakers)
		if found := <-diar; len(found.ranges) > 0 {
			// Speaker labels enrich the transcript; failing to place them must not
			// throw the recognized text away.
			if labeled, err := s.assignSpeakersFromFile(r.libPath, pcmPath, totalSamples, found, segments); err == nil {
				segments = labeled
			}
		}
		go debug.FreeOSMemory()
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

// endFailed records why recognition stopped, and leaves the record as it was
// when the user cancelled rather than failed.
func (s *Service) endFailed(mediaID int64, ctx context.Context, err error) error {
	status := "error"
	if ctx.Err() != nil {
		status = "none"
	}
	s.setStatus(mediaID, status)
	return err
}

func (s *Service) setStatus(mediaID int64, status string) {
	db, err := s.store()
	if err != nil {
		return
	}
	if _, err := db.Exec(`UPDATE media SET transcript_status = ? WHERE id = ?`, status, mediaID); err != nil {
		return
	}
	library.Changed.Broadcast(struct{}{})
}

func (s *Service) saveTranscript(mediaID int64, segments []Segment) error {
	return s.saveTranscriptWithLanguage(mediaID, "", segments)
}

func (s *Service) saveTranscriptWithLanguage(mediaID int64, lang string, segments []Segment) error {
	db, err := s.store()
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Clear old transcript if present
	if _, err := tx.Exec(`DELETE FROM transcript WHERE media_id = ?`, mediaID); err != nil {
		return err
	}

	res, err := tx.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, ?, ?)`,
		mediaID, savedLanguage(lang, segments), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}
	trID, err := res.LastInsertId()
	if err != nil {
		return err
	}

	stmt, err := tx.Prepare(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text, speaker) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for i, seg := range segments {
		if _, err := stmt.Exec(trID, i+1, seg.StartMs, seg.EndMs, seg.Text, seg.Speaker); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`UPDATE media SET transcript_status = 'done' WHERE id = ?`, mediaID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.saveSubtitles(db, mediaID, segments)
	return nil
}

// saveSubtitles also writes a finished transcript as .srt beside its video,
// with its name, unless that is turned off. The transcript is saved already,
// so a file that cannot be written is logged, not a failed transcription.
func (s *Service) saveSubtitles(db *sql.DB, mediaID int64, segments []Segment) {
	if !settings.SubtitlesOn(settings.Lookup(db, settings.SubtitlesWithVideo)) || s.lib == nil {
		return
	}
	m, err := s.lib.Get(mediaID)
	if err == nil && m.Path != "" {
		err = os.WriteFile(library.SubtitlePath(m.Path, ".srt"), []byte(FormatSRT(segments)), 0o644)
	}
	if err != nil {
		log.Printf("save the subtitles of media %d: %v", mediaID, err)
	}
}

// Export prompts the user to save the transcript as SRT, VTT or TXT.
func (s *Service) Export(ctx context.Context, mediaID int64, format string) (string, error) {
	return s.ExportWith(ctx, mediaID, format, ExportOptions{})
}

// ExportWith prompts the user for a path and saves the transcript there in one
// of ExportFormats, shaped by opts. An empty path means the user cancelled.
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

// ExportTo saves the transcript of a media file at path, without asking.
func (s *Service) ExportTo(mediaID int64, format string, opts ExportOptions, path string) error {
	tr, err := s.Get(mediaID)
	if err != nil {
		return err
	}
	if len(tr.Segments) == 0 {
		return errors.New("no transcript available to export")
	}
	data, err := Render(tr, format, opts)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write transcript file: %w", err)
	}
	return nil
}

// exportPath is where an export's save dialog opens with name: the folder
// of the video, where its subtitles are saved.
func exportPath(mediaPath, name string) string {
	if mediaPath == "" {
		return name
	}
	return filepath.Join(filepath.Dir(mediaPath), name)
}
