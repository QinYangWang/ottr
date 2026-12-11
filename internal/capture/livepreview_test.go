package capture

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"
)

type snapshotBackend struct {
	fakeBackend
	img *image.RGBA
}

func (b *snapshotBackend) Snapshot(string, int) (*image.RGBA, error) { return b.img, nil }

func TestCaptureSnapshotRetriesBlankWindow(t *testing.T) {
	black := image.NewRGBA(image.Rect(0, 0, 1, 1))
	black.SetRGBA(0, 0, color.RGBA{A: 255})
	b := &snapshotBackend{fakeBackend: fakeBackend{frames: 1}, img: black}
	p := NewPreviewer(b)
	img, err := p.CaptureSnapshot(context.Background(), "window:1", 32)
	if err != nil || img == black || img == nil || b.opened != 1 || b.closed != 1 {
		t.Fatalf("blank window should use and close a capture stream: image=%v err=%v opens=%d closes=%d", img != nil, err, b.opened, b.closed)
	}
	if got := img.RGBAAt(0, 0); got.R == 0 {
		t.Fatalf("expected the fallback picture, got %v", got)
	}
	if img, err := p.CaptureSnapshot(context.Background(), "display:1", 32); err != nil || img != black || b.opened != 1 {
		t.Fatalf("a black display should keep its snapshot: err=%v opens=%d", err, b.opened)
	}
	black.SetRGBA(0, 0, color.RGBA{B: 1, A: 255})
	if img, err := p.CaptureSnapshot(context.Background(), "window:1", 32); err != nil || img != black || b.opened != 1 {
		t.Fatalf("a visible window should keep its snapshot: err=%v opens=%d", err, b.opened)
	}
}

func TestCaptureSnapshotReturnsErrorWhenBlankWindowCannotBeCaptured(t *testing.T) {
	b := &snapshotBackend{fakeBackend: fakeBackend{err: ErrNoFrame}, img: image.NewRGBA(image.Rect(0, 0, 1, 1))}
	img, err := NewPreviewer(b).CaptureSnapshot(context.Background(), "window:1", 32)
	if img != nil || !errors.Is(err, ErrNoFrame) {
		t.Fatalf("expected no image when the fallback fails: image=%v err=%v", img != nil, err)
	}
}

func TestScaleFrameIntoReusesBuffer(t *testing.T) {
	f := Frame{
		Width:  1920,
		Height: 1080,
		Data:   make([]byte, 1920*1080*4),
	}
	for i := 0; i < len(f.Data); i += 4 {
		f.Data[i] = 10
		f.Data[i+1] = 20
		f.Data[i+2] = 30
		f.Data[i+3] = 255
	}

	first := scaleFrameInto(nil, f, previewWidth)
	if first.Rect.Dx() != previewWidth || first.Rect.Dy() != 1080*previewWidth/1920 {
		t.Fatalf("unexpected scaled size: %v", first.Rect)
	}
	if first.Pix[0] != 30 || first.Pix[1] != 20 || first.Pix[2] != 10 || first.Pix[3] != 255 {
		t.Fatalf("unexpected RGBA pixel: %v", first.Pix[:4])
	}

	second := scaleFrameInto(first, f, previewWidth)
	if second != first {
		t.Fatalf("expected destination *image.RGBA buffer to be reused")
	}
}

func TestScaleFrameIntoSmallReusesBuffer(t *testing.T) {
	f := Frame{
		Width:  64,
		Height: 32,
		Data:   make([]byte, 64*32*4),
	}
	f.Data[0], f.Data[1], f.Data[2], f.Data[3] = 5, 15, 25, 255
	dst := image.NewRGBA(image.Rect(0, 0, 64, 32))
	got := scaleFrameInto(dst, f, previewWidth)
	if got != dst {
		t.Fatalf("expected small frame to reuse destination buffer")
	}
	if got.Pix[0] != 25 || got.Pix[1] != 15 || got.Pix[2] != 5 || got.Pix[3] != 255 {
		t.Fatalf("unexpected RGBA pixel: %v", got.Pix[:4])
	}
}

// 3120x2080 (non-multiple of 960) must downscale with zero per-frame allocations
// for both RGBA preview scaling and direct strided BGRA readback scaling.
func TestShrinkBGRANonIntegerRatioZeroAlloc(t *testing.T) {
	const sw, sh = 3120, 2080
	const dw, dh = 960, 640
	srcStride := sw*4 + 64 // non-tight row pitch like D3D11 staging textures
	src := make([]byte, srcStride*sh)
	for y := 0; y < sh; y++ {
		row := src[y*srcStride:]
		for x := 0; x < sw; x++ {
			row[x*4+0] = 40
			row[x*4+1] = 80
			row[x*4+2] = 120
			row[x*4+3] = 255
		}
	}
	bgraDst := make([]byte, dw*dh*4)
	if allocs := testing.AllocsPerRun(2, func() {
		shrinkBGRAToBGRA(bgraDst, dw, dh, src, sw, sh, srcStride)
	}); allocs != 0 {
		t.Fatalf("shrinkBGRAToBGRA allocated %v times, want 0", allocs)
	}
	if bgraDst[0] != 40 || bgraDst[1] != 80 || bgraDst[2] != 120 || bgraDst[3] != 255 {
		t.Fatalf("unexpected BGRA pixel: %v", bgraDst[:4])
	}

	tight := make([]byte, sw*sh*4)
	for i := 0; i < len(tight); i += 4 {
		tight[i+0], tight[i+1], tight[i+2], tight[i+3] = 40, 80, 120, 255
	}
	f := Frame{Width: sw, Height: sh, Data: tight}
	rgbaDst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if allocs := testing.AllocsPerRun(2, func() {
		scaleFrameInto(rgbaDst, f, dw)
	}); allocs != 0 {
		t.Fatalf("scaleFrameInto(3120x2080 -> 960x640) allocated %v times, want 0", allocs)
	}
	if rgbaDst.Pix[0] != 120 || rgbaDst.Pix[1] != 80 || rgbaDst.Pix[2] != 40 || rgbaDst.Pix[3] != 255 {
		t.Fatalf("unexpected RGBA pixel: %v", rgbaDst.Pix[:4])
	}
}

func TestPreviewerActiveLifecycle(t *testing.T) {
	backend := &fakeBackend{
		sources: []Source{{ID: "screen", Kind: "screen"}},
		frames:  -1,
		width:   64,
		height:  32,
	}
	pv := NewPreviewer(backend)
	if pv.Active() {
		t.Fatal("new previewer should be inactive")
	}
	pv.Show("screen")
	if !pv.Active() {
		t.Fatal("previewer should be active after Show")
	}
	pv.Stop()
	if pv.Active() {
		t.Fatal("previewer should be inactive after Stop")
	}
}
