package capture

import (
	"image"
	"testing"
)

// Wall-time benchmarks for the preview downscale; see docs/performance.md for
// the reference table and how to compare runs with benchstat.

func BenchmarkPreviewScale4KParallel(b *testing.B) {
	f := Frame{Width: 3840, Height: 2160, Data: make([]byte, 3840*2160*4)}
	var dst *image.RGBA
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst = scaleFrameParallel(dst, f, previewWidth)
	}
	_ = dst
}

func BenchmarkPreviewScale4KSequential(b *testing.B) {
	f := Frame{Width: 3840, Height: 2160, Data: make([]byte, 3840*2160*4)}
	var dst *image.RGBA
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst = scaleFrameInto(dst, f, previewWidth)
	}
	_ = dst
}
