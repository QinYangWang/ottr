package capture

import (
	"errors"
	"image"
	"testing"
	"time"
)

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

// The previewer tells its listener when a picture lands and when its stream
// fails, so a window can redraw on that instead of polling for frames.
func TestPreviewerNotifiesOnChange(t *testing.T) {
	backend := &fakeBackend{
		sources: []Source{{ID: "screen", Kind: "screen"}},
		frames:  -1,
		width:   64,
		height:  48,
	}
	pv := NewPreviewer(backend)
	got := make(chan struct{}, 4)
	pv.SetOnChange(func() {
		select {
		case got <- struct{}{}:
		default:
		}
	})
	pv.Show("screen")
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("no change notification when a picture landed")
	}
	pv.Stop()

	bad := &fakeBackend{sources: []Source{{ID: "screen", Kind: "screen"}}, err: errors.New("no screen")}
	pv2 := NewPreviewer(bad)
	notified := make(chan struct{}, 1)
	pv2.SetOnChange(func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	pv2.Show("screen")
	select {
	case <-notified:
	case <-time.After(2 * time.Second):
		t.Fatal("no change notification when the stream failed")
	}
}
