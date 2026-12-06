//go:build darwin && cgo

package media

import "testing"

// TestPosterDecodesOurRecording verifies AVAssetImageGenerator decodes the
// first picture of a macOS-encoded MP4 with non-zero pixels.
func TestPosterDecodesOurRecording(t *testing.T) {
	path, info := record(t, WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 800000}, 6)
	img, err := Poster(path)
	if err != nil {
		t.Fatalf("Poster(%s): %v", path, err)
	}
	if got := img.Bounds().Dx(); got != info.Width {
		t.Fatalf("poster width = %d, want %d", got, info.Width)
	}
	if got := img.Bounds().Dy(); got != info.Height {
		t.Fatalf("poster height = %d, want %d", got, info.Height)
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			if r|g|b != 0 && a != 0 {
				return
			}
		}
	}
	t.Fatal("poster is all black/transparent")
}
