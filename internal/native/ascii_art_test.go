package native

import (
	"bytes"
	"testing"
)

// The onboarding otter is pixel art: every lit cell is a solid square block
// with a 1 px seam, holding warm fur and the cyan sound orb, and it moves from
// frame to frame on the same bitmap.
func TestOnboardingOtterDrawsPixelBlocks(t *testing.T) {
	const cols, rows = 60, 96
	s := &asciiArtState{}
	s.render(cols, rows, 0, asciiModeOnboarding, true)
	w, h := cols*pixelCell, rows*pixelCell
	if len(s.pix) != w*h*4 {
		t.Fatalf("pixel buffer = %d bytes, want %d", len(s.pix), w*h*4)
	}
	bg := [3]uint8{12, 15, 23}
	blocks, warm, cyan := 0, false, false
	for row := 0; row < rows; row++ {
		for col := 0; col < cols; col++ {
			baseX, baseY := col*pixelCell, row*pixelCell
			at := func(x, y int) [3]uint8 {
				off := (y*w + x) * 4
				return [3]uint8{s.pix[off], s.pix[off+1], s.pix[off+2]}
			}
			c := at(baseX, baseY)
			for by := 0; by < pixelCell; by++ {
				for bx := 0; bx < pixelCell; bx++ {
					got := at(baseX+bx, baseY+by)
					if bx < pixelCell-1 && by < pixelCell-1 {
						if got != c {
							t.Fatalf("block %d,%d is not a solid square at %d,%d: %v vs %v", row, col, bx, by, got, c)
						}
					} else if got != bg {
						t.Fatalf("seam of block %d,%d at %d,%d is %v, want background %v", row, col, bx, by, got, bg)
					}
				}
			}
			if c == bg {
				continue // an unlit cell
			}
			blocks++
			if c[0] > 120 && c[1] > 70 && c[2] < 120 {
				warm = true
			}
			if c[2] > 200 && c[1] > 180 {
				cyan = true
			}
		}
	}
	if blocks < 500 {
		t.Fatalf("only %d lit pixel blocks", blocks)
	}
	if !warm || !cyan {
		t.Fatalf("pixel otter lacks fur or orb: warm=%v cyan=%v", warm, cyan)
	}
	before := append([]byte(nil), s.pix...)
	firstBmp := s.bmp
	s.render(cols, rows, 1.0, asciiModeOnboarding, true)
	if bytes.Equal(before, s.pix) {
		t.Fatal("the pixel otter did not animate")
	}
	if s.bmp != firstBmp {
		t.Fatal("the pixel otter allocated a new bitmap instead of updating it")
	}
}
