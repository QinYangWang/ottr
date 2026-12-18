//go:build darwin

package native

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
)

type ocrSnapshotBackend struct{ img *image.RGBA }

func (b ocrSnapshotBackend) Sources(context.Context) ([]capture.Source, error) { return nil, nil }
func (b ocrSnapshotBackend) Open(context.Context, capture.StreamConfig) (capture.Stream, error) {
	return nil, errors.New("no stream")
}
func (b ocrSnapshotBackend) Close() error { return nil }
func (b ocrSnapshotBackend) Snapshot(string, int) (*image.RGBA, error) {
	return b.img, nil
}

func TestLiveOCRSnapshotFeedsContext(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(255, 255, 255))).Children(func() {
			ui.Text("Hello OCR 2026").Style(s.FontSize(48), s.TextColor(s.RGB(0, 0, 0)))
		})
	}, 640, 160)
	tt.Frame()
	src := tt.Image()
	rgba := image.NewRGBA(image.Rect(0, 0, 640, 160))
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)

	a, _ := newTestApp(t)
	a.Preview = capture.NewPreviewer(ocrSnapshotBackend{img: rgba})
	a.sourceID = "display:0"
	if _, err := a.Trans.SetScreenOCR(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.stopLiveOCR)
	a.startLiveOCR()
	deadline := time.Now().Add(20 * time.Second)
	for {
		a.drain()
		if strings.Contains(strings.ToLower(a.liveOCR), "hello") && strings.Contains(a.liveOCR, "2026") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("liveOCR = %q, want recognized screen text", a.liveOCR)
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.stopLiveOCR()
	if a.liveOCR != "" {
		t.Fatalf("stopLiveOCR left %q", a.liveOCR)
	}
}
