package sysres

import (
	"os"
	"runtime"
	"testing"
)

func TestProcessAndCPUBySelfPID(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		if _, err := os.Stat("/proc/self/status"); err != nil {
			t.Skip("/proc is unavailable")
		}
	}
	pid := os.Getpid()
	u := ProcessByPID(pid)
	if u.RSS == 0 {
		t.Fatalf("ProcessByPID(%d).RSS = 0, want > 0", pid)
	}
	if ProcessByPID(0).RSS != 0 || ProcessByPID(-1).RSS != 0 {
		t.Fatal("invalid PID must return zero Usage")
	}
	if CPUTimeByPID(0) != 0 || CPUTimeByPID(-1) != 0 {
		t.Fatal("invalid PID must return zero CPUTime")
	}
	_ = CPUTimeByPID(pid)
}

func TestCPUTimeAdvancesWithWork(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("covered by /proc on other platforms")
	}
	before := CPUTime()
	x := 0
	for i := 0; i < 200_000_000; i++ {
		x += i
	}
	_ = x
	after := CPUTime()
	if after <= before {
		t.Fatalf("CPUTime did not advance: before=%d after=%d", before, after)
	}
	// 200M additions take tens of ms, well under 10 s; the bounds catch a
	// missing or doubled mach timebase conversion.
	if d := after - before; d < 5*10_000 || d > 10*10_000_000 {
		t.Fatalf("CPUTime advanced implausibly: %d (100 ns units)", after-before)
	}
	if u := Process(); u.RSS < 1<<20 {
		t.Fatalf("Process().RSS = %d, want at least 1 MiB", u.RSS)
	}
}
