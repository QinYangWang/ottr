package sysres

import (
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

var (
	reclaimMu    sync.Mutex
	reclaimTimer *time.Timer
)

// ReclaimMemory runs GC, returns unused Go heap spans to the OS, and on
// Windows trims the process heap and working set so RSS drops promptly after
// recording, previewing, or media playback stops.
func ReclaimMemory() {
	runtime.GC()
	debug.FreeOSMemory()
	trimOSMemory()
}

// ScheduleReclaim coalesces rapid resource-release events and runs
// ReclaimMemory once after delay so asynchronous native teardowns (capture
// streams, hardware encoders, video players) finish before memory is trimmed.
func ScheduleReclaim(delay time.Duration) {
	if delay <= 0 {
		delay = 350 * time.Millisecond
	}
	reclaimMu.Lock()
	defer reclaimMu.Unlock()
	if reclaimTimer != nil {
		reclaimTimer.Stop()
	}
	reclaimTimer = time.AfterFunc(delay, func() {
		reclaimMu.Lock()
		reclaimTimer = nil
		reclaimMu.Unlock()
		ReclaimMemory()
	})
}
