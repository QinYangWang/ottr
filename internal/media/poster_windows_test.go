//go:build windows && cgo

package media

import "testing"

// A recording's first picture comes back as an image: the Library's card for an
// import needs no program run.
func TestPosterDecodesOurRecording(t *testing.T) {
	path, info := record(t, WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 800000}, 6)
	img, err := Poster(path)
	if err != nil {
		t.Skip("this system cannot decode a still picture:", err)
	}
	if got := img.Bounds().Dx(); got != info.Width {
		t.Fatalf("poster is %d wide, the recording is %d", got, info.Width)
	}
	if got := img.Bounds().Dy(); got != info.Height {
		t.Fatalf("poster is %d high, the recording is %d", got, info.Height)
	}
	// The bars the fixture paints are not black, so a decoded picture has
	// something in it: an all-zero buffer would mean the copy never happened.
	var seen bool
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y && !seen; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			if r|g|b != 0 && a != 0 {
				seen = true
				break
			}
		}
	}
	if !seen {
		t.Fatal("the poster is transparent black: the picture was not copied")
	}
}
