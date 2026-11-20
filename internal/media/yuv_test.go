package media

import (
	"math/rand"
	"testing"
)

// The fast conversion and the Go reference agree, pixel for pixel: the C loop is
// the one a recording runs, and this is what says it is the same arithmetic.
func TestBGRAToNV12MatchesTheGoReference(t *testing.T) {
	for _, size := range [][2]int{{2, 2}, {16, 8}, {322, 242}, {64, 2}} {
		width, height := size[0], size[1]
		src := make([]byte, width*height*4)
		rng := rand.New(rand.NewSource(int64(width * height)))
		rng.Read(src)
		fast := make([]byte, width*height*3/2)
		want := make([]byte, width*height*3/2)
		bgraToNV12(fast, src, width, height)
		bgraToNV12Go(want, src, width, height)
		for i := range want {
			if fast[i] != want[i] {
				t.Fatalf("%dx%d: byte %d is %d, the reference says %d", width, height, i, fast[i], want[i])
			}
		}
	}
}

// The conversion is the one step that touches every pixel of every frame, so its
// cost is worth knowing: measured at about 1 ms a frame for 1080p here against
// 5.4 ms in Go.
func BenchmarkBGRAToNV12(b *testing.B) {
	for _, size := range [][2]int{{1920, 1080}, {3840, 2160}} {
		width, height := size[0], size[1]
		src := make([]byte, width*height*4)
		dst := make([]byte, width*height*3/2)
		b.Run(string(rune('0'+width/1000))+"k", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				bgraToNV12(dst, src, width, height)
			}
		})
	}
}

func BenchmarkBGRAToNV12Go(b *testing.B) {
	src := make([]byte, 1920*1080*4)
	dst := make([]byte, 1920*1080*3/2)
	b.SetBytes(int64(len(src)))
	for i := 0; i < b.N; i++ {
		bgraToNV12Go(dst, src, 1920, 1080)
	}
}
