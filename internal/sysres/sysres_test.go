package sysres

import (
	"os"
	"runtime"
	"testing"
)

func TestProcessAndCPUBySelfPID(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("darwin /proc is unavailable without cgo")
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
