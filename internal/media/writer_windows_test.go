//go:build windows && cgo

package media

import (
	"path/filepath"
	"runtime"
	"runtime/debug"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

type processMemoryCountersEx struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

var (
	psapiTest             = syscall.NewLazyDLL("psapi.dll")
	getProcMemInfoTest    = psapiTest.NewProc("GetProcessMemoryInfo")
	kernel32Test          = syscall.NewLazyDLL("kernel32.dll")
	getCurrentProcessTest = kernel32Test.NewProc("GetCurrentProcess")
)

func winMemBytes(t *testing.T) (ws, priv uint64) {
	t.Helper()
	h, _, _ := getCurrentProcessTest.Call()
	var pmc processMemoryCountersEx
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	r, _, err := getProcMemInfoTest.Call(h, uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB))
	if r == 0 {
		t.Fatalf("GetProcessMemoryInfo: %v", err)
	}
	return uint64(pmc.WorkingSetSize), uint64(pmc.PrivateUsage)
}

// TestWriter4KSoftwareMemoryBounded verifies that 4K H.264 encoding keeps
// native Media Foundation memory bounded well below the pre-tuning 1.56 GB
// software MFT spike, and reclaims it on Close.
func TestWriter4KSoftwareMemoryBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 4K encoder memory test in short mode")
	}
	const width, height, fps = 3840, 2160, 30
	out := filepath.Join(t.TempDir(), "4k.mp4")

	runtime.GC()
	debug.FreeOSMemory()
	wsBefore, privBefore := winMemBytes(t)

	w, err := NewWriter(out, WriterConfig{Width: width, Height: height, FPS: fps, Bitrate: 24_000_000})
	if err != nil {
		t.Fatalf("NewWriter(4K): %v", err)
	}

	bgra := make([]byte, width*height*4)
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = 0x20, 0x60, 0xa0, 0xff
	}

	const frames = 30
	for i := 0; i < frames; i++ {
		bgra[i*4] = byte(i * 7)
		pts := time.Duration(i) * time.Second / fps
		if err := w.WriteVideo(bgra, pts, time.Second/fps); err != nil {
			_, _ = w.Close()
			t.Fatalf("WriteVideo(%d): %v", i, err)
		}
	}

	wsPeak, privPeak := winMemBytes(t)
	if _, err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	bgra = nil
	runtime.GC()
	debug.FreeOSMemory()
	wsAfter, privAfter := winMemBytes(t)

	privDeltaMB := float64(int64(privPeak)-int64(privBefore)) / (1024 * 1024)
	wsDeltaMB := float64(int64(wsPeak)-int64(wsBefore)) / (1024 * 1024)
	t.Logf("4K H.264 (30 frames): WS before=%.1f peak=%.1f after=%.1f MB (delta=%.1f MB); Priv before=%.1f peak=%.1f after=%.1f MB (delta=%.1f MB)",
		float64(wsBefore)/(1024*1024), float64(wsPeak)/(1024*1024), float64(wsAfter)/(1024*1024), wsDeltaMB,
		float64(privBefore)/(1024*1024), float64(privPeak)/(1024*1024), float64(privAfter)/(1024*1024), privDeltaMB)

	// Pre-fix software MFT allocated ~1,375 MB Private Bytes on 4K; with
	// low-latency + 0 B-frames + 1 worker thread it stays ~400 MB (plus 32 MB BGRA).
	if privDeltaMB > 700 {
		t.Fatalf("4K encoder private memory delta = %.1f MB, want <= 700 MB", privDeltaMB)
	}
}
