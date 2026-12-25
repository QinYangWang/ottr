// Package capture records the screen and audio into media files.
//
// Video comes from the platform's native capture — Windows Graphics Capture on
// Windows — as raw BGRA frames, encoded by internal/media's H.264 encoder and
// muxed by its MP4 writer: no media program runs. Audio comes in-process from
// `audiocapture` (Process Tap / CoreAudio / WASAPI) with native SCK and WASAPI
// fallbacks, is mixed to 48 kHz stereo and
// encoded by the same writer. The live sink hears the same PCM, so speech is
// recognized while the recording runs.
//
// ADR-0006 governs audio capture (`audiocapture` with native fallbacks) and
// the active wall-clock audio mixer; ADR-0004 governs the GPU video pipeline.
package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygonative "github.com/egoist/mygo/native"

	"ottr/internal/library"
	"ottr/internal/media"
	"ottr/internal/sysres"
)

// AudioDevice is an active speaker or microphone endpoint.
type AudioDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Config selects what to record.
type Config struct {
	SourceID     string `json:"sourceId"`
	AudioOnly    bool   `json:"audioOnly,omitempty"`
	SystemAudio  bool   `json:"systemAudio"`
	Mic          bool   `json:"mic"`
	SpeakerID    string `json:"speakerId,omitempty"`
	MicrophoneID string `json:"microphoneId,omitempty"`
	// SkipLive leaves live speech recognition idle until SetLiveEnabled(true)
	// is called (e.g. when the user opens the live captions panel), avoiding
	// loading the ~330 MB ASR worker during plain screen recordings.
	SkipLive bool `json:"skipLive,omitempty"`
	// Levels, when set, hears the level of each audio stream it records
	// ("system", "mic") at most 20 times a second, so a window can show what is
	// being captured without opening a second stream. It is called off the
	// UI thread.
	Levels func(name string, level float32) `json:"-"`
}

// State is the recording status, broadcast on StateChanged.
type State struct {
	Recording bool      `json:"recording"`
	Paused    bool      `json:"paused,omitempty"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	// Name is the file being written, so a window can show where the
	// recording is going while it is still going there.
	Name  string `json:"name,omitempty"`
	Error string `json:"error,omitempty"`
	// Live is the current line of live text, as the live sink last revised
	// it. Nil when there is none.
	Live *LiveLine `json:"live,omitempty"`

	// Gone is set when the source disappeared on its own — a recorded window
	// that closed. Nothing more will arrive, so the window stops the
	// recording and keeps what was written.
	Gone bool `json:"gone,omitempty"`
}

// LiveLine is one revision of the line being spoken, mirrored from the live
// sink so that a window polling State sees the same line it would see from the
// event: the utterance number says which line it is, and Final says whether it
// will change again.
type LiveLine struct {
	Utterance int64  `json:"utterance"`
	StartMs   int64  `json:"startMs"`
	Text      string `json:"text"`
	Final     bool   `json:"final"`

	// Warn explains, when it is set, why live text is behind or stopped.
	Warn string `json:"warn,omitempty"`
}

// recordFPS is the rate a recording is written at. Native capture delivers a
// frame only when the screen changes, so the sink repeats the newest frame to
// keep the encoder's input fixed-rate: a still screen still records, and audio
// stays on the same clock.
const (
	recordFPS = 30
	// recordAudioBitrate is what the AAC track is asked to hold, in bits a
	// second; 160k is transparent enough for speech and light music.
	recordAudioBitrate = 160000
)

// StateChanged is broadcast when recording starts, stops or fails.
var StateChanged = mygo.NewEvent[State]("recording:state")

// Transcriber starts speech recognition on a media record and returns the
// job that runs it.
type Transcriber interface {
	Transcribe(mediaID int64) (int64, error)
}

// Recorder records one session at a time. It is bound to the frontend as
// "Recorder".
type Recorder struct {
	Backend Backend          // the platform's capture; Sources reads it
	Dir     string           // where recordings are written
	Lib     *library.Service // finished recordings land here
	ASR     Transcriber      // optional auto-transcriber

	// Live opens the sink that transcribes the audio as it records, or
	// returns nil when there is none. It is called when a recording starts;
	// nil keeps live text off.
	Live LiveStarter

	mu       sync.Mutex
	current  *session
	starting bool
}

type session struct {
	file       string
	started    time.Time
	poster     []byte
	writer     recordingWriter
	pump       *framePump
	mix        *pcmMixer
	audio      []*audioStream
	preview    *preview
	previewTex *mygonative.Texture // GPU preview frames, nil on the CPU path
	cancel     context.CancelFunc
	stopGPU    func()
	gone       atomic.Bool
	errMu      sync.Mutex
	errCause   error
	sink       *liveFeed
	live       *LiveLine
}

// SetLiveText records the current live subtitle for State, called by the live
// sink as it recognizes one. An empty text with a warning replaces the line
// with that warning instead.
func (r *Recorder) SetLiveText(line *LiveLine) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != nil {
		r.current.live = line
	}
}

// Sources lists what can be recorded.
func (r *Recorder) Sources() ([]Source, error) {
	if r.Backend == nil {
		return nil, errors.New("no capture backend is configured")
	}
	return r.Backend.Sources(context.Background())
}

// ScreenAccess reports whether the OS allows screen capture, never prompting.
// Backends without a permission gate always allow it.
func (r *Recorder) ScreenAccess() bool {
	if sa, ok := r.Backend.(ScreenAccessor); ok {
		return sa.ScreenAccess()
	}
	return true
}

// RequestScreenAccess asks the OS for screen capture permission, which on
// macOS shows the system prompt once and lists Ottr in System Settings.
func (r *Recorder) RequestScreenAccess() bool {
	if sa, ok := r.Backend.(ScreenAccessor); ok {
		return sa.RequestScreenAccess()
	}
	return true
}

// AudioDevices lists active speakers and microphones, default device first.
func (r *Recorder) AudioDevices() (speakers, microphones []AudioDevice, err error) {
	return audioDevices()
}

// State returns the current recording status.
func (r *Recorder) State() State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stateLocked()
}

func (r *Recorder) stateLocked() State {
	if r.current == nil {
		return State{}
	}
	return State{
		Recording: true,
		Paused:    r.current.sink.paused.Load(),
		StartedAt: r.current.started,
		Name:      filepath.Base(r.current.file),
		Live:      r.current.live,
		Gone:      r.current.gone.Load(),
	}
}

// SetPaused suspends encoded video and audio while leaving the source preview
// live. Resume continues into the same file.
func (r *Recorder) SetPaused(paused bool) {
	r.mu.Lock()
	sess := r.current
	r.mu.Unlock()
	if sess != nil {
		sess.sink.paused.Store(paused)
		sess.mix.setPaused(paused)
		StateChanged.Broadcast(r.State())
	}
}

// SetLiveEnabled turns live speech recognition on or off during an active
// recording so the ASR worker only runs while captions are shown.
func (r *Recorder) SetLiveEnabled(on bool) {
	r.mu.Lock()
	sess := r.current
	r.mu.Unlock()
	if sess != nil {
		sess.sink.setEnabled(on)
	}
}

// Start begins a recording. It fails without side effects when a device is
// unavailable or another recording is active.
func (r *Recorder) Start(cfg Config) error {
	return r.start(cfg, func(path string, cfg media.WriterConfig) (screenWriter, error) {
		return media.NewWriter(path, cfg)
	}, startAudioStream)
}

type screenWriter interface {
	recordingWriter
	GPUDevice() uintptr
	WriteVideo([]byte, time.Duration, time.Duration) error
	WriteVideoTexture(uintptr, int, int, time.Duration, time.Duration) error
}

func (r *Recorder) start(cfg Config, openWriter func(string, media.WriterConfig) (screenWriter, error),
	openAudio func(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != nil || r.starting {
		return errors.New("a recording is already in progress")
	}
	if cfg.AudioOnly {
		return r.startAudioOnlyLocked(cfg)
	}
	if r.Backend == nil {
		return errors.New("no capture backend is configured")
	}
	// The stream is opened before anything else, so that a permission denial
	// or a disappeared source fails without side effects.
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := r.Backend.Open(ctx, StreamConfig{SourceID: cfg.SourceID, FPS: recordFPS, Cursor: true})
	if err != nil {
		cancel()
		return err
	}
	frame, err := stream.Next(ctx)
	if err != nil {
		cancel()
		stream.Close()
		return fmt.Errorf("capture: %w", err)
	}
	width, height := evenSize(frame.Width, frame.Height)
	stopCapture := func() {
		cancel()
		if stream != nil {
			stream.Close()
		}
	}
	// The Library's card shows this frame: encoded now, written with the file.
	poster, _ := encodePoster(frame)

	// On backends that support GPU zero-copy handoff (Windows WGC + D3D11),
	// close the initial probe stream BEFORE opening the hardware encoder so
	// two D3D11 devices and two full-resolution WGC frame pools never coexist.
	type gpuZeroCopyBackend interface {
		OpenWithGPUDevice(ctx context.Context, cfg StreamConfig, d3dDevice uintptr, onTex func(tex uintptr, width, height int, pts time.Duration)) (Stream, error)
	}
	zb, canZeroCopy := r.Backend.(gpuZeroCopyBackend)
	if canZeroCopy {
		stream.Close()
		stream = nil
	}

	sink := newLiveFeed(r.Live)
	if cfg.SkipLive {
		sink.setEnabled(false)
	}
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		stopCapture()
		return err
	}
	name := "Recording " + time.Now().Format("2006-01-02 15.04.05") + ".mp4"
	file := filepath.Join(r.Dir, name)
	writer, err := openWriter(file, media.WriterConfig{
		Width: width, Height: height, FPS: recordFPS,
		Bitrate:      recordBitrate(width, height),
		Audio:        cfg.SystemAudio || cfg.Mic,
		AudioBitrate: recordAudioBitrate,
	})
	if err != nil {
		stopCapture()
		return err
	}
	// The sound of every device is mixed to 48 kHz stereo and handed to the
	// writer; the same chunks go to the live sink for subtitles.
	mix := newMixer(func(pcm []float32, pts time.Duration) error {
		return writer.WritePCM(pcm, pts)
	})
	var audio []*audioStream
	stopAll := func() {
		stopAudio(audio)
		mix.abort()
		stopCapture()
		_ = writer.Abort()
		// Closing ASR can publish one more subtitle via SetLiveText.
		r.starting = true
		r.mu.Unlock()
		sink.close()
		r.mu.Lock()
		r.starting = false
	}
	write := mix.write
	if cfg.Levels != nil {
		write = levelTap(cfg.Levels, time.Now, mix.write)
	}
	if cfg.SystemAudio {
		as, err := openAudio(true, cfg.SpeakerID, sink, write)
		if err != nil {
			stopAll()
			return fmt.Errorf("system audio: %w", err)
		}
		audio = append(audio, as)
	}
	if cfg.Mic {
		as, err := openAudio(false, cfg.MicrophoneID, sink, write)
		if err != nil {
			stopAll()
			return fmt.Errorf("microphone: %w", err)
		}
		audio = append(audio, as)
	}
	// Share the recording's own capture stream with the preview instead of
	// opening a second full-resolution WGC session + D3D11 staging buffer +
	// Go BGRA ring on the same display.
	preview := newPreview(nil)
	preview.offer(frame)
	// A source that dies ends the recording the same way a failing writer does
	// — one owner, one outcome, never a partial file reported as a success.
	var fail func(error)
	// When the hardware H.264 encoder exposes its ID3D11Device (ADR-0004) and
	// the capture backend supports shared-device zero-copy handoff, open the
	// capture stream on that device so 30 FPS encoding never touches CPU RAM.
	zeroCopy := false
	var gpuMu sync.Mutex
	var gpuStopped bool
	var gpuBasePTS, gpuLastPTS time.Duration
	var gpuHasBase bool
	var gpuPaused bool
	var gpuPauseAt time.Duration
	var stopGPU func()
	var previewTex *mygonative.Texture
	if d3dDev := writer.GPUDevice(); d3dDev != 0 && canZeroCopy {
		onTex := func(tex uintptr, w, h int, pts time.Duration) {
			gpuMu.Lock()
			defer gpuMu.Unlock()
			if gpuStopped {
				return
			}
			if sink.paused.Load() {
				if !gpuPaused {
					gpuPaused = true
					gpuPauseAt = pts
				}
				return
			}
			if gpuPaused {
				gpuPaused = false
				if gpuHasBase && pts > gpuPauseAt {
					gap := pts - gpuPauseAt
					gpuBasePTS += gap
					gpuLastPTS += gap
				}
			}
			if !gpuHasBase {
				gpuHasBase = true
				gpuBasePTS = pts
				gpuLastPTS = pts
			}
			rel := pts - gpuBasePTS
			if rel < 0 {
				rel = 0
			}
			dur := pts - gpuLastPTS
			if dur <= 0 {
				dur = time.Second / recordFPS
			}
			gpuLastPTS = pts
			if err := writer.WriteVideoTexture(tex, w, h, rel, dur); err != nil && fail != nil {
				fail(err)
			}
		}
		candidate := mygonative.NewTexture()
		if zstream, zerr := zb.OpenWithGPUDevice(ctx, StreamConfig{SourceID: cfg.SourceID, FPS: recordFPS, Cursor: true, MaxWidth: previewWidth, PreviewTexture: candidate}, d3dDev, onTex); zerr == nil {
			if stream != nil {
				stream.Close()
			}
			stream = zstream
			previewTex = candidate
			zeroCopy = true
			stopGPU = func() {
				gpuMu.Lock()
				gpuStopped = true
				gpuMu.Unlock()
				_ = zstream.Close()
			}
		} else {
			candidate.Clear()
		}
	}
	if stream == nil {
		// Software fallback: reopen capture stream now that GPU handoff was unavailable.
		reopened, rerr := r.Backend.Open(ctx, StreamConfig{SourceID: cfg.SourceID, FPS: recordFPS, Cursor: true})
		if rerr != nil {
			stopAll()
			return rerr
		}
		stream = reopened
	}
	var pump *framePump
	var fitCanvas *canvas
	if !zeroCopy {
		pump = newFramePump(func(bgra []byte, pts, dur time.Duration) error {
			err := writer.WriteVideo(bgra, pts, dur)
			if err != nil && fail != nil {
				fail(err)
			}
			return err
		}, &sink.paused)
		fitCanvas = newCanvas(width, height)
		pump.offer(fitCanvas.fit(frame))
	}
	frame = Frame{} // release the initial probe frame buffer immediately
	sess := &session{
		file: file, started: time.Now(), poster: poster, writer: writer, pump: pump,
		mix: mix, audio: audio, preview: preview, previewTex: previewTex,
		cancel: cancel, stopGPU: stopGPU, sink: sink,
	}
	fail = sess.fail
	sess.watchAudio(ctx)
	r.current = sess
	// The stream feeds the pump from a goroutine of its own: a picture the
	// writer has no room for is dropped, not waited on.
	go func() {
		defer stream.Close()
		for {
			f, err := stream.Next(ctx)
			if err != nil {
				switch endOfStream(ctx, err) {
				case streamGone:
					// The window being recorded closed. Nothing more will
					// arrive, so the window stops the session and the file it
					// has written is the recording.
					sess.gone.Store(true)
					StateChanged.Broadcast(State{Recording: true, Gone: true, StartedAt: sess.started})
				case streamFailed:
					sess.fail(fmt.Errorf("capture stopped: %w", err))
				}
				return
			}
			preview.offer(f)
			if !zeroCopy && !sess.sink.paused.Load() {
				pump.offer(fitCanvas.fit(f))
			}
		}
	}()
	StateChanged.Broadcast(State{Recording: true, StartedAt: sess.started})
	return nil
}

// Stop finishes the recording, verifies the file and adds it to the
// library.
func (r *Recorder) Stop() (library.Media, error) {
	r.mu.Lock()
	sess := r.current
	r.current = nil
	r.mu.Unlock()
	if sess == nil {
		return library.Media{}, errors.New("not recording")
	}
	defer sess.cleanup()
	if sess.previewTex != nil {
		// Let go of the preview's frames before the stream closes the shared
		// texture handles they came from.
		sess.previewTex.Clear()
	}

	stopAudio(sess.audio)
	if sess.stopGPU != nil {
		sess.stopGPU()
	}
	sess.cancel()
	if sess.pump != nil {
		sess.pump.close()
	}
	sess.mix.flush()
	if cause := sess.cause(); cause != nil {
		_ = sess.writer.Abort()
		return library.Media{}, cause
	}
	info, err := sess.writer.Close()
	sysres.ScheduleReclaim(400 * time.Millisecond)
	if err != nil {
		os.Remove(sess.file)
		return library.Media{}, err
	}
	if st, err := os.Stat(sess.file); err != nil || st.Size() == 0 {
		os.Remove(sess.file)
		return library.Media{}, errors.New("recording produced no playable file")
	}
	// The writer knows the file's length and size: nothing has to probe it.
	m, err := r.Lib.AddNativeRecording(library.Record{
		Path:       sess.file,
		DurationMs: info.DurationMs,
		Width:      info.Width,
		Height:     info.Height,
		Size:       info.Size,
		HasVideo:   info.HasVideo,
		HasAudio:   info.HasAudio,
	})
	if err != nil {
		os.Remove(sess.file)
		return library.Media{}, err
	}
	if len(sess.poster) > 0 {
		// A poster that cannot be written is a missing picture, not a lost
		// recording.
		_ = os.WriteFile(library.PosterPath(m.Path), sess.poster, 0o644)
	}
	StateChanged.Broadcast(State{})
	return m, nil
}

// streamEnd is how a capture stream ended.
type streamEnd int

const (
	streamStopped streamEnd = iota // we asked it to stop
	streamGone                     // the source went away: a window closed
	streamFailed                   // the source or the backend broke
)

// endOfStream reads a stream error: a cancelled context and an EOF are a
// normal stop, a vanished source is the end of the recording rather than a
// failure, and anything else is a failure.
func endOfStream(ctx context.Context, err error) streamEnd {
	switch {
	case ctx.Err() != nil, errors.Is(err, io.EOF):
		return streamStopped
	case errors.Is(err, ErrSourceGone):
		return streamGone
	}
	return streamFailed
}

// fail records why the session ended and stops the encoder, whose exit the
// watchdog then reports.
func (s *session) fail(cause error) {
	s.errMu.Lock()
	if s.errCause == nil {
		s.errCause = cause
	}
	s.errMu.Unlock()
}

// cause is why the session broke by itself, if it did: a source that
// disappeared is not a failure, it is the end of the recording.
func (s *session) cause() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	if s.errCause != nil {
		return fmt.Errorf("recording stopped: %w", s.errCause)
	}
	return nil
}

// watchAudio turns a capture device's asynchronous failure into the session's
// recorded failure cause, until ctx ends on a normal stop or cleanup.
func (s *session) watchAudio(ctx context.Context) {
	for _, a := range s.audio {
		if a.failCh == nil {
			continue
		}
		go func(ch <-chan error) {
			select {
			case err := <-ch:
				s.fail(err)
			case <-ctx.Done():
			}
		}(a.failCh)
	}
}

func (s *session) cleanup() {
	stopAudio(s.audio)
	if s.mix != nil {
		s.mix.abort()
	}
	s.cancel()
	if s.previewTex != nil {
		s.previewTex.Clear()
	}
	if s.preview != nil {
		s.preview.close()
	}
	s.sink.close()
	// Return the 4K WGC BGRA ring and canvas buffers to the OS promptly once
	// the recording ends instead of waiting for Go's background scavenger.
	sysres.ScheduleReclaim(400 * time.Millisecond)
}

func stopAudio(streams []*audioStream) {
	for _, a := range streams {
		a.stop()
	}
}

// recordBitrate picks the picture bitrate for a canvas: about a tenth of a bit
// per pixel a second, floored at 2 Mbit/s so a small window still looks clean.
//
// shortcut: one number for every kind of content; a slides-only recording could
// use a third of it and a game twice as much.

func recordBitrate(width, height int) int {
	bits := int(float64(width*height*recordFPS) / 10.0)
	if bits < 2_000_000 {
		return 2_000_000
	}
	return bits
}

// Preview returns the latest JPEG frame of the active recording's preview, nil
// before the first frame or when nothing records.
func (r *Recorder) Preview() *image.RGBA {
	pv := r.previewOf()
	if pv == nil {
		return nil
	}
	return pv.Frame()
}

// PreviewTexture returns the GPU texture the active recording presents its
// preview frames into, or nil when the preview uses the CPU path (Preview).
func (r *Recorder) PreviewTexture() *mygonative.Texture {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return nil
	}
	return r.current.previewTex
}

// previewOf returns the preview of the active recording, if any.
func (r *Recorder) previewOf() *preview {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return nil
	}
	return r.current.preview
}
