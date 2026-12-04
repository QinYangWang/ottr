package capture

import (
	"image"
	"testing"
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
