package capture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"

	"ottr/internal/media"
)

const (
	wavSampleRate = 48000
	wavChannels   = 2
)

// recordingWriter is the minimal writer surface shared by video+audio MP4
// recordings (*media.Writer) and audio-only WAV recordings (*wavWriter).
type recordingWriter interface {
	WritePCM(pcm []float32, pts time.Duration) error
	Close() (media.Info, error)
	Abort() error
}

// wavWriter streams 48 kHz stereo float32 PCM chunks into a standard 16-bit
// PCM WAV file, through MyGo audiocapture's writer, without opening any video
// capture or hardware encoder.
type wavWriter struct {
	mu     sync.Mutex
	path   string
	f      *os.File
	w      *audiocapture.WAVWriter
	closed bool
}

func newWavWriter(path string) (*wavWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	w, err := audiocapture.NewWAVWriter(f, audiocapture.PresetStudio, audiocapture.WAVPCM16)
	if err != nil {
		f.Close()
		os.Remove(path)
		return nil, err
	}
	return &wavWriter{path: path, f: f, w: w}, nil
}

func (w *wavWriter) WritePCM(pcm []float32, _ time.Duration) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || len(pcm) == 0 {
		return nil
	}
	return w.w.WriteFloat32(pcm)
}

func (w *wavWriter) Close() (media.Info, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return media.Info{}, nil
	}
	w.closed = true
	if err := w.w.Close(); err != nil {
		_ = w.f.Close()
		return media.Info{}, err
	}
	if err := w.f.Close(); err != nil {
		return media.Info{}, err
	}
	return media.Info{
		DurationMs: w.w.FramesWritten() * 1000 / wavSampleRate,
		Size:       w.w.BytesWritten(),
		HasVideo:   false,
		HasAudio:   true,
	}, nil
}

func (w *wavWriter) Abort() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	err := w.f.Close()
	_ = os.Remove(w.path)
	return err
}

// startAudioOnlyLocked starts a pure audio recording (WAV + live speech
// recognition) without opening any screen capture or video encoder. Caller
// holds r.mu.
func (r *Recorder) startAudioOnlyLocked(cfg Config) error {
	if !cfg.SystemAudio && !cfg.Mic {
		return errors.New("select at least one audio source (system audio or microphone)")
	}
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	name := "Audio " + time.Now().Format("2006-01-02 15.04.05") + ".wav"
	file := filepath.Join(r.Dir, name)
	writer, err := newWavWriter(file)
	if err != nil {
		return err
	}
	sink := newLiveFeed(r.Live)
	sink.mixed = true
	if cfg.SkipLive {
		sink.setEnabled(false)
	}
	sources := 0
	if cfg.SystemAudio {
		sources++
	}
	if cfg.Mic {
		sources++
	}
	mix := newMixer(sources, func(pcm []float32, pts time.Duration) error {
		if sink.paused.Load() {
			return nil
		}
		sink.writeFloat(pcm, mixRate, 2)
		return writer.WritePCM(pcm, pts)
	})
	write := mix.write
	if cfg.Levels != nil {
		write = levelTap(cfg.Levels, time.Now, mix.write)
	}
	var audio []*audioStream
	if cfg.SystemAudio {
		as, err := startAudioStream(true, cfg.SpeakerID, sink, write)
		if err != nil {
			stopAudio(audio)
			_ = writer.Abort()
			sink.close()
			return fmt.Errorf("system audio: %w", err)
		}
		audio = append(audio, as)
	}
	if cfg.Mic {
		as, err := startAudioStream(false, cfg.MicrophoneID, sink, write)
		if err != nil {
			stopAudio(audio)
			_ = writer.Abort()
			sink.close()
			return fmt.Errorf("microphone: %w", err)
		}
		audio = append(audio, as)
	}
	_, cancel := context.WithCancel(context.Background())
	sess := &session{
		file:    file,
		started: time.Now(),
		writer:  writer,
		mix:     mix,
		audio:   audio,
		cancel:  cancel,
		sink:    sink,
	}
	r.current = sess
	StateChanged.Broadcast(State{Recording: true, StartedAt: sess.started})
	return nil
}
