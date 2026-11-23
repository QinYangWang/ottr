//go:build windows

package media

import (
	"fmt"
	"math/rand"
	"testing"
)

// The shader produces the same picture as the CPU conversion: within rounding,
// pixel for pixel. That is what lets a recording convert on the GPU without
// changing what it looks like.
func TestGPUConvertMatchesCPU(t *testing.T) {
	if err := gpuConvertAvailable(); err != nil {
		t.Skip("no GPU conversion here:", err)
	}
	defer gpuConvertClose()
	for _, size := range [][2]int{{16, 8}, {322, 242}, {1920, 1080}} {
		width, height := size[0], size[1]
		src := make([]byte, width*height*4)
		rand.New(rand.NewSource(int64(width * height))).Read(src)
		gpu := make([]byte, width*height*3/2)
		cpu := make([]byte, width*height*3/2)
		if err := gpuConvertReadback(gpu, src, width, height); err != nil {
			t.Fatal(err)
		}
		bgraToNV12Go(cpu, src, width, height)
		worst := 0
		worstAt := 0
		for i := range cpu {
			diff := int(gpu[i]) - int(cpu[i])
			if diff < 0 {
				diff = -diff
			}
			if diff > worst {
				worst, worstAt = diff, i
			}
		}
		if worst > 2 {
			t.Fatalf("%dx%d: plane byte %d is %d on the GPU and %d on the CPU",
				width, height, worstAt, gpu[worstAt], cpu[worstAt])
		}
	}
}

// What the conversion costs without the readback a test does: the number to
// compare against the 2.4 ms the CPU version takes at 1080p.
func BenchmarkGPUConvert(b *testing.B) {
	if err := gpuConvertAvailable(); err != nil {
		b.Skip("no GPU conversion here:", err)
	}
	defer gpuConvertClose()
	for _, size := range [][2]int{{1920, 1080}, {3840, 2160}} {
		width, height := size[0], size[1]
		src := make([]byte, width*height*4)
		b.Run(fmt.Sprintf("%dx%d", width, height), func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if err := gpuConvertInto(src, width, height); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
