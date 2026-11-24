//go:build windows && cgo

package capture

import "testing"

// Readback memory is reused: distinct slots while frames are in flight, then
// the first slot again, with no new allocation once the size is known.
func TestWGCStreamReusesReadbackBuffers(t *testing.T) {
	s := &wgcStream{}
	width, height, stride := 8, 4, 8*4
	first := s.frameBuffer(width, height, stride)
	if len(first) != width*height*4 {
		t.Fatalf("buffer is %d bytes, want %d", len(first), width*height*4)
	}
	seen := map[*byte]bool{&first[0]: true}
	for i := 1; i < ringFrames; i++ {
		buf := s.frameBuffer(width, height, stride)
		if seen[&buf[0]] {
			t.Fatalf("slot %d reuses a buffer still in flight", i)
		}
		seen[&buf[0]] = true
	}
	again := s.frameBuffer(width, height, stride)
	if &again[0] != &first[0] {
		t.Fatal("the ring did not come back around to the first slot")
	}
	if cap(again) != cap(first) {
		t.Fatalf("the ring grew a buffer: %d then %d", cap(first), cap(again))
	}
}
