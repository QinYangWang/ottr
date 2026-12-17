package native

import (
	"context"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/library"
)

type stubBackend struct{}

func (stubBackend) Sources(context.Context) ([]capture.Source, error) {
	return []capture.Source{{ID: "display-1", Kind: "screen", Name: "Display 1"}}, nil
}

func (stubBackend) Open(ctx context.Context, _ capture.StreamConfig) (capture.Stream, error) {
	return stubStream{ctx: ctx}, nil
}

func (stubBackend) Close() error { return nil }

type stubStream struct{ ctx context.Context }

func (s stubStream) Next(ctx context.Context) (capture.Frame, error) {
	<-ctx.Done()
	return capture.Frame{}, ctx.Err()
}

func (stubStream) Close() error { return nil }

func TestSyncPreviewOnlyRunsOnNewRecording(t *testing.T) {
	pv := capture.NewPreviewer(stubBackend{})
	t.Cleanup(pv.Stop)

	a := &App{
		Preview:  pv,
		sourceID: "display-1",
	}

	// Default landing page is All Media (recorderOpen == false): preview must stay off.
	a.syncPreview()
	if pv.Active() {
		t.Fatal("preview should not start while on All Media")
	}

	// Opening New Recording starts preview.
	a.recorderOpen = true
	a.syncPreview()
	if !pv.Active() {
		t.Fatal("preview should start when New Recording is visible")
	}

	// Opening Settings stops preview and clears cached preview frame.
	a.previewImg = image.NewRGBA(image.Rect(0, 0, 16, 16))
	a.settingsOpen = true
	a.syncPreview()
	if pv.Active() {
		t.Fatal("preview should stop when Settings opens")
	}
	if a.previewImg != nil {
		t.Fatal("cached previewImg should be cleared when preview stops")
	}

	// Returning to New Recording resumes preview.
	a.settingsOpen = false
	a.syncPreview()
	if !pv.Active() {
		t.Fatal("preview should resume when returning to New Recording")
	}

	// Returning to All Media stops preview again.
	a.recorderOpen = false
	a.syncPreview()
	if pv.Active() {
		t.Fatal("preview should stop when returning to All Media")
	}
}

func TestSyncPreviewKeepsRecordingBitmap(t *testing.T) {
	pv := capture.NewPreviewer(stubBackend{})
	t.Cleanup(pv.Stop)

	a := &App{
		Preview:      pv,
		sourceID:     "display-1",
		recorderOpen: true,
	}
	a.syncPreview()
	if !pv.Active() {
		t.Fatal("idle preview should be active before recording")
	}

	// While recording, syncPreview must stop the idle Previewer without
	// clearing a.preview / a.previewImg (owned by Rec.Preview()).
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	a.recording = true
	a.previewImg = img
	a.preview = ui.NewBitmap(img)
	a.syncPreview()
	if pv.Active() {
		t.Fatal("idle preview should stop once recording starts")
	}
	if a.preview == nil || a.previewImg != img {
		t.Fatal("syncPreview must not clear the recording's own preview bitmap")
	}
}

func TestPruneThumbnailsBoundsCache(t *testing.T) {
	a := &App{
		thumbs: make(map[int64]*ui.Bitmap),
	}
	for i := int64(1); i <= maxCachedThumbs+10; i++ {
		a.media = append(a.media, library.Media{ID: i, HasVideo: true})
		a.thumbs[i] = nil
	}
	a.thumbs[9999] = nil // deleted item
	a.pruneThumbnails()
	if len(a.thumbs) != maxCachedThumbs {
		t.Fatalf("thumbs len = %d, want %d", len(a.thumbs), maxCachedThumbs)
	}
	if _, ok := a.thumbs[9999]; ok {
		t.Fatal("deleted media thumbnail was not pruned")
	}
	if _, ok := a.thumbs[maxCachedThumbs+1]; ok {
		t.Fatal("overflow thumbnail beyond maxCachedThumbs was not pruned")
	}
}

func TestPlayButtonClickWithPoster(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	a.posterID = id
	a.poster = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16)))
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("Play"); err != nil {
		t.Fatalf("click with poster: %v", err)
	}
	if !a.playback.loading && a.playback.err == "" && a.playback.video == nil {
		t.Fatalf("click with poster did not start playback")
	}
}

func TestPlayButtonClickAcrossPosterLoad(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	a.posterID = id
	a.poster = nil
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	r, ok := tt.Find("Play")
	if !ok {
		t.Fatal("no Play button")
	}
	tt.Press(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0)
	// Simulate ensurePoster completing between PointerDown and PointerUp.
	a.poster = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16)))
	tt.Release(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	if !a.playback.loading && a.playback.err == "" && a.playback.video == nil {
		t.Fatalf("click across poster load did not start playback")
	}
}

func TestASCIIArtReusesBitmapAcrossFrames(t *testing.T) {
	for _, mode := range []asciiMode{asciiModeSubtitles, asciiModeOnboarding} {
		s := &asciiArtState{}
		s.render(32, 18, 0.0, mode, true)
		first := s.bmp
		if first == nil {
			t.Fatalf("mode=%d: initial bitmap is nil", mode)
		}
		for i := 1; i <= 40; i++ {
			s.render(32, 18, float64(i)*0.05, mode, true)
			if s.bmp != first {
				t.Fatalf("mode=%d frame %d: allocated a new *ui.Bitmap instead of updating in place", mode, i)
			}
		}
	}
}

func TestSourcePickerClearsThumbsOnClose(t *testing.T) {
	a, _ := newTestApp(t)
	a.sourceThumbs = map[string]*ui.Bitmap{
		"display:1": ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16))),
	}
	a.sourcePickerOpen = true
	a.closeSourcePicker()
	if a.sourcePickerOpen {
		t.Fatal("picker still open after closeSourcePicker")
	}
	if len(a.sourceThumbs) != 0 {
		t.Fatalf("sourceThumbs not cleared on close: %d remaining", len(a.sourceThumbs))
	}
}

// frameOnceBackend delivers one picture, then stays quiet until stopped.
type frameOnceBackend struct{}

func (frameOnceBackend) Sources(context.Context) ([]capture.Source, error) {
	return []capture.Source{{ID: "display-1", Kind: "screen", Name: "Display 1"}}, nil
}

func (frameOnceBackend) Open(ctx context.Context, _ capture.StreamConfig) (capture.Stream, error) {
	return &frameOnceStream{ctx: ctx}, nil
}

func (frameOnceBackend) Close() error { return nil }

type frameOnceStream struct {
	ctx  context.Context
	sent bool
}

func (s *frameOnceStream) Next(ctx context.Context) (capture.Frame, error) {
	if !s.sent {
		s.sent = true
		f := capture.Frame{Width: 32, Height: 16, Data: make([]byte, 32*16*4)}
		for i := 3; i < len(f.Data); i += 4 {
			f.Data[i] = 255
		}
		return f, nil
	}
	<-s.ctx.Done()
	return capture.Frame{}, s.ctx.Err()
}

func (s *frameOnceStream) Close() error { return nil }

// The previewer pushes a picture to the window when one lands, so the record
// page no longer redraws on a poll while the preview stands still.
func TestPreviewChangeUpdatesTheBitmapWithoutPolling(t *testing.T) {
	pv := capture.NewPreviewer(frameOnceBackend{})
	t.Cleanup(pv.Stop)
	a := &App{Preview: pv, sourceID: "display-1", recorderOpen: true}
	a.wirePreview()
	tt := ui.NewTester(rooted(func() {
		a.drain()
		a.frame(a.applyTheme())
	}), WideWidth, WideHeight)
	a.syncPreview()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && a.preview == nil {
		time.Sleep(2 * time.Millisecond)
		tt.Frame()
	}
	if a.preview == nil {
		t.Fatalf("a preview frame never reached the bitmap: %q", tt.Texts())
	}
}
