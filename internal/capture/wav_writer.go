package capture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ottr/internal/media"
)

const (
	wavSampleRate = 48000
	wavChannels   = 2
	wavBits       = 16
)

// recordingWriter is the minimal writer surface shared by video+audio MP4
// recordings (*media.Writer) and audio-only WAV recordings (*wavWriter).
type recordingWriter interface {
	WritePCM(pcm []float32, pts time.Duration) error
	Close() (media.Info, error)
	Abort() error
}

// wavWriter streams 48 kHz stereo float32 PCM chunks into a standard 16-bit
// PCM WAV file without opening any video capture or hardware encoder.
type wavWriter struct {
	mu        sync.Mutex
	path      string
	f         *os.File
	dataBytes uint32
	closed    bool
}

func newWavWriter(path string) (*wavWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	var hdr [44]byte
	if _, err := f.Write(hdr[:]); err != nil {
		f.Close()
		os.Remove(path)
		return nil, err
	}
	return &wavWriter{path: path, f: f}, nil
}

func (w *wavWriter) WritePCM(pcm []float32, _ time.Duration) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || len(pcm) == 0 {
		return nil
	}
	buf := make([]byte, len(pcm)*2)
	for i, s := range pcm {
		v := math.Max(-1, math.Min(1, float64(s)))
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(int16(v*32767)))
	}
	n, err := w.f.Write(buf)
	w.dataBytes += uint32(n)
	return err
}

func (w *wavWriter) Close() (media.Info, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return media.Info{}, nil
	}
	w.closed = true

	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], 36+w.dataBytes)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(hdr[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(hdr[22:24], wavChannels)
	binary.LittleEndian.PutUint32(hdr[24:28], wavSampleRate)
	byteRate := uint32(wavSampleRate * wavChannels * (wavBits / 8))
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	blockAlign := uint16(wavChannels * (wavBits / 8))
	binary.LittleEndian.PutUint16(hdr[32:34], blockAlign)
	binary.LittleEndian.PutUint16(hdr[34:36], wavBits)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], w.dataBytes)

	if _, err := w.f.WriteAt(hdr[:], 0); err != nil {
		_ = w.f.Close()
		return media.Info{}, err
	}
	if err := w.f.Close(); err != nil {
		return media.Info{}, err
	}
	frames := int64(w.dataBytes) / int64(blockAlign)
	durMs := frames * 1000 / wavSampleRate
	return media.Info{
		DurationMs: durMs,
		Size:       int64(44) + int64(w.dataBytes),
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
