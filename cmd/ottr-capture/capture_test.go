package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ottr/internal/capture"
	"ottr/internal/media"
)

type fakeBackend struct {
	mu      sync.Mutex
	sources []capture.Source
	polls   int
	reveal  int // reveal sources after this many polls
	frames  []capture.Frame
	openEnd bool
}

func (b *fakeBackend) Sources(context.Context) ([]capture.Source, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.polls++
	if b.polls < b.reveal {
		return nil, nil
	}
	return append([]capture.Source(nil), b.sources...), nil
}

func (b *fakeBackend) Open(ctx context.Context, cfg capture.StreamConfig) (capture.Stream, error) {
	return &fakeStream{
		ctx:     ctx,
		frames:  append([]capture.Frame(nil), b.frames...),
		openEnd: b.openEnd,
		done:    make(chan struct{}),
	}, nil
}

func (b *fakeBackend) Close() error { return nil }

type fakeStream struct {
	ctx     context.Context
	frames  []capture.Frame
	idx     int
	openEnd bool
	done    chan struct{}
	once    sync.Once
}

func (s *fakeStream) Next(ctx context.Context) (capture.Frame, error) {
	if s.idx < len(s.frames) {
		f := s.frames[s.idx]
		s.idx++
		return f, nil
	}
	if !s.openEnd {
		return capture.Frame{}, io.EOF
	}
	select {
	case <-ctx.Done():
		return capture.Frame{}, ctx.Err()
	case <-s.done:
		return capture.Frame{}, io.EOF
	}
}

func (s *fakeStream) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}

type fakeWriter struct {
	path    string
	cfg     media.WriterConfig
	mu      sync.Mutex
	ptsList []time.Duration
	sizes   []int
	closed  atomic.Bool
	aborted atomic.Bool
}

func (w *fakeWriter) WriteVideo(bgra []byte, pts, dur time.Duration) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ptsList = append(w.ptsList, pts)
	w.sizes = append(w.sizes, len(bgra))
	return nil
}

func (w *fakeWriter) Close() (media.Info, error) {
	w.closed.Store(true)
	return media.Info{Width: w.cfg.Width, Height: w.cfg.Height}, os.WriteFile(w.path, []byte("fake-mp4"), 0o644)
}

func (w *fakeWriter) Abort() error {
	w.aborted.Store(true)
	return nil
}

func solidFrame(w, h int, b, g, r byte) capture.Frame {
	buf := make([]byte, w*h*4)
	for i := 0; i < len(buf); i += 4 {
		buf[i+0] = b
		buf[i+1] = g
		buf[i+2] = r
		buf[i+3] = 0xff
	}
	return capture.Frame{Data: buf, Width: w, Height: h}
}

func TestSelectSourcePrefersWindowMatch(t *testing.T) {
	sources := []capture.Source{
		{ID: "display:1", Kind: "display", Name: "Display 1"},
		{ID: "window:42", Kind: "window", Name: "Ottr", Detail: "1280x800"},
		{ID: "window:99", Kind: "window", Name: "Terminal", Detail: "Ottr logs"},
	}

	got, ok := SelectSource(sources, Options{WindowMatch: "ottr"})
	if !ok || got.ID != "window:42" {
		t.Fatalf("SelectSource(window=ottr) = (%+v, %v), want window:42", got, ok)
	}

	got, ok = SelectSource(sources, Options{Display: true, WindowMatch: "ottr"})
	if !ok || got.ID != "display:1" {
		t.Fatalf("SelectSource(display=true) = (%+v, %v), want display:1", got, ok)
	}

	got, ok = SelectSource(sources, Options{SourceID: "window:99"})
	if !ok || got.ID != "window:99" {
		t.Fatalf("SelectSource(source-id=window:99) = (%+v, %v), want window:99", got, ok)
	}

	multi := []capture.Source{
		{ID: "window:10", Kind: "window", Name: "OttrE2E", Detail: "32x32"},
		{ID: "window:11", Kind: "window", Name: "OttrE2E", Detail: "1280x800"},
		{ID: "window:12", Kind: "window", Name: "OttrE2E", Detail: "200x100"},
	}
	got, ok = SelectSource(multi, Options{WindowMatch: "Ottr"})
	if !ok || got.ID != "window:11" {
		t.Fatalf("SelectSource(largest window) = (%+v, %v), want window:11", got, ok)
	}
}

func TestRecordWaitsForWindowAndStopsOnStopFile(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "walkthrough.mp4")
	stopFile := filepath.Join(dir, "stop")
	readyFile := filepath.Join(dir, "ready.json")

	backend := &fakeBackend{
		sources: []capture.Source{
			{ID: "window:7", Kind: "window", Name: "Ottr", Detail: "1281x801"},
		},
		reveal:  3,
		frames:  []capture.Frame{solidFrame(65, 49, 10, 20, 30), solidFrame(80, 50, 40, 50, 60)},
		openEnd: true,
	}

	var fw *fakeWriter
	factory := func(path string, cfg media.WriterConfig) (VideoWriter, error) {
		fw = &fakeWriter{path: path, cfg: cfg}
		return fw, nil
	}

	go func() {
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(readyFile); err == nil {
				time.Sleep(40 * time.Millisecond)
				_ = os.WriteFile(stopFile, []byte("done"), 0o644)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	summary, err := Record(context.Background(), backend, factory, Options{
		OutPath:     outPath,
		WindowMatch: "Ottr",
		FPS:         30,
		Cursor:      true,
		WaitTimeout: 2 * time.Second,
		MaxDuration: 5 * time.Second,
		StopFile:    stopFile,
		ReadyFile:   readyFile,
		PollEvery:   10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Record failed: %v", err)
	}
	if summary.StopReason != "stop_file" {
		t.Fatalf("StopReason = %q, want stop_file", summary.StopReason)
	}
	if summary.Width != 64 || summary.Height != 48 {
		t.Fatalf("even dimensions = %dx%d, want 64x48", summary.Width, summary.Height)
	}
	if !fw.closed.Load() || fw.aborted.Load() {
		t.Fatalf("writer closed=%v aborted=%v, want closed=true aborted=false", fw.closed.Load(), fw.aborted.Load())
	}
	if summary.Frames < 2 || summary.Bytes == 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}

	// Verify ready file contains valid JSON metadata.
	rawReady, err := os.ReadFile(readyFile)
	if err != nil {
		t.Fatalf("read ready file: %v", err)
	}
	var ready map[string]any
	if err := json.Unmarshal(rawReady, &ready); err != nil {
		t.Fatalf("ready JSON invalid: %v", err)
	}

	// Verify every written frame had exact even-canvas BGRA size and strictly increasing PTS.
	need := 64 * 48 * 4
	for i, sz := range fw.sizes {
		if sz != need {
			t.Fatalf("frame %d size=%d, want %d", i, sz, need)
		}
		if i > 0 && fw.ptsList[i] <= fw.ptsList[i-1] {
			t.Fatalf("frame %d PTS %v <= prev %v", i, fw.ptsList[i], fw.ptsList[i-1])
		}
	}
}

func TestRecordFinishesCleanlyWhenWindowCloses(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "closed.mp4")

	backend := &fakeBackend{
		sources: []capture.Source{{ID: "window:1", Kind: "window", Name: "Ottr"}},
		frames:  []capture.Frame{solidFrame(64, 48, 1, 2, 3), solidFrame(64, 48, 4, 5, 6)},
		openEnd: false,
	}

	var fw *fakeWriter
	factory := func(path string, cfg media.WriterConfig) (VideoWriter, error) {
		fw = &fakeWriter{path: path, cfg: cfg}
		return fw, nil
	}

	summary, err := Record(context.Background(), backend, factory, Options{
		OutPath:     outPath,
		WindowMatch: "Ottr",
		WaitTimeout: time.Second,
		MaxDuration: 2 * time.Second,
		PollEvery:   10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Record failed: %v", err)
	}
	if summary.StopReason != "source_closed" {
		t.Fatalf("StopReason = %q, want source_closed", summary.StopReason)
	}
	if !fw.closed.Load() {
		t.Fatalf("expected writer Close() on source EOF")
	}
}
