package capture

import (
	"context"
	"errors"
	"testing"
	"time"

	"ottr/internal/media"
)

type fallbackBackend struct {
	fakeBackend
	fallbackErr error
}

func (b *fallbackBackend) Open(ctx context.Context, cfg StreamConfig) (Stream, error) {
	if b.opened != 0 {
		b.opened++
		return nil, b.fallbackErr
	}
	return b.fakeBackend.Open(ctx, cfg)
}

func (b *fallbackBackend) OpenWithGPUDevice(context.Context, StreamConfig, uintptr, func(uintptr, int, int, time.Duration)) (Stream, error) {
	return nil, b.fallbackErr
}

type startupScreenWriter struct {
	screenWriter
	aborted int
}

func (*startupScreenWriter) GPUDevice() uintptr { return 0 }
func (w *startupScreenWriter) Abort() error {
	w.aborted++
	return nil
}

type startupLiveWriter struct {
	rec    *Recorder
	closed int
}

func (*startupLiveWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *startupLiveWriter) Close() error {
	w.rec.SetLiveText(&LiveLine{Text: "final", Final: true})
	w.closed++
	return nil
}

func TestRecorderClosesLiveSinkOnScreenStartupFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		mic  bool
	}{{"second audio device", true}, {"fallback capture", false}} {
		t.Run(tc.name, func(t *testing.T) {
			want := errors.New("startup failed")
			backend := &fallbackBackend{fakeBackend: fakeBackend{frames: 1}, fallbackErr: want}
			writer := &startupScreenWriter{}
			rec := &Recorder{Backend: backend, Dir: t.TempDir()}
			live := &startupLiveWriter{rec: rec}
			starts, stops := 0, 0
			rec.Live = func(int, int) (LiveWriter, error) {
				starts++
				return live, nil
			}
			openAudio := func(loopback bool, _ string, sink *liveFeed, _ func(string, []float32, int, int)) (*audioStream, error) {
				if !loopback {
					return nil, want
				}
				sink.writeFloat([]float32{0.25, 0.25}, mixRate, 2)
				return &audioStream{stop: func() { stops++ }}, nil
			}
			err := rec.start(Config{SystemAudio: true, Mic: tc.mic},
				func(string, media.WriterConfig) (screenWriter, error) { return writer, nil }, openAudio)
			if !errors.Is(err, want) {
				t.Fatalf("Start = %v, want %v", err, want)
			}
			if starts != 1 || stops != 1 || live.closed != 1 || writer.aborted != 1 || rec.State().Recording {
				t.Fatalf("starts = %d, stops = %d, sink closes = %d, writer aborts = %d, active = %v",
					starts, stops, live.closed, writer.aborted, rec.State().Recording)
			}
			if !tc.mic && backend.opened != 2 {
				t.Fatalf("capture opened %d times, want probe and fallback", backend.opened)
			}
		})
	}
}
