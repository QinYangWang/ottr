package capture

import (
	"bytes"
	"image/jpeg"
	"testing"
)

// A poster is the recording's first frame, scaled to a card and legible.
func TestEncodePosterScalesTheFirstFrame(t *testing.T) {
	f := Frame{Width: 800, Height: 400}
	f.Data = make([]byte, f.Width*f.Height*4)
	for i := range f.Data {
		f.Data[i] = 90 // opaque, dark grey in every channel
	}
	encoded, err := encodePoster(f)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("the poster is not a JPEG: %v", err)
	}
	if got := img.Bounds().Dx(); got != posterWidth {
		t.Fatalf("poster width = %d, want %d", got, posterWidth)
	}
	if got := img.Bounds().Dy(); got != posterWidth*f.Height/f.Width {
		t.Fatalf("poster height = %d, want the frame's aspect %d",
			got, posterWidth*f.Height/f.Width)
	}
}
