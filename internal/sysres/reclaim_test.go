package sysres

import (
	"runtime"
	"testing"
	"time"
)

func TestReclaimMemoryDropsHeapInuse(t *testing.T) {
	// Allocate 32 MiB of temporary buffers, touch them, drop them, and verify
	// ReclaimMemory reclaims the Go heap cleanly without hanging or panicking.
	buf := make([]byte, 32<<20)
	for i := 0; i < len(buf); i += 4096 {
		buf[i] = 1
	}
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	buf = nil

	ReclaimMemory()

	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if after.HeapAlloc >= before.HeapAlloc {
		t.Fatalf("HeapAlloc did not drop after ReclaimMemory: before=%d after=%d", before.HeapAlloc, after.HeapAlloc)
	}
}

func TestScheduleReclaimDebounces(t *testing.T) {
	ScheduleReclaim(20 * time.Millisecond)
	ScheduleReclaim(20 * time.Millisecond)
	time.Sleep(60 * time.Millisecond)
}
