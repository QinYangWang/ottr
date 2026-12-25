//go:build darwin && cgo

package capture

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A recorded window that closes stops its ScreenCaptureKit stream with error
// -3815 and delivers no more frames. Reading that as a source that is gone is
// what makes the window finish and keep the recording instead of staying in
// the recording state forever.
func TestClosedWindowEndsTheRecording(t *testing.T) {
	err := sckEndError("找不到任何要捕捉的显示器或窗口", -3815)
	if !errors.Is(err, ErrSourceGone) {
		t.Fatalf("closed window error %v does not wrap ErrSourceGone", err)
	}
	if got := endOfStream(context.Background(), err); got != streamGone {
		t.Errorf("endOfStream(%v) = %v, want streamGone", err, got)
	}
	if got := sckEndError("", 0); !errors.Is(got, ErrSourceGone) {
		t.Errorf("a stream that ended with no message = %v, want ErrSourceGone", got)
	}
}

// The queue a stream hands its frames to wakes a waiting reader with that
// error, so the recorder's stream goroutine sees the window close at once.
func TestStreamEndWakesWaitingReader(t *testing.T) {
	st := &sckStream{queue: newFrameQueue()}
	go st.queue.close(sckEndError("找不到任何要捕捉的显示器或窗口", -3815))
	if _, err := st.Next(context.Background()); !errors.Is(err, ErrSourceGone) {
		t.Fatalf("Next after the window closed = %v, want ErrSourceGone", err)
	}
}

// Every window listed on macOS must be an on-screen, non-helper window, and its
// snapshot (one-shot or stream fallback) must never be a transparent or pure
// black image. Guards against helper-window pollution and black thumbnails.
func TestMacListedWindowsHaveUsableSnapshots(t *testing.T) {
	b := newBackend()
	sb, ok := b.(interface{ ScreenAccess() bool })
	if ok && !sb.ScreenAccess() {
		t.Skip("screen recording permission not granted")
	}
	srcs, err := b.Sources(context.Background())
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	seen := map[string]bool{}
	windows := 0
	snapper := b.(Snapshotter)
	for _, s := range srcs {
		if s.Kind != "window" {
			continue
		}
		windows++
		if seen[s.ID] {
			t.Errorf("duplicate window ID %s", s.ID)
		}
		seen[s.ID] = true
		for _, bad := range []string{"CursorUIViewService", "Open and Save Panel Service", "loginwindow", "CoreServicesUIAgent"} {
			if strings.Contains(s.Name, bad) {
				t.Errorf("helper window leaked into picker list: %q (%s)", s.Name, s.ID)
			}
		}
		img, err := snapper.Snapshot(s.ID, 320)
		if err == nil && !isUsableSnapshot(img) {
			t.Errorf("one-shot snapshot for %q (%s) is black or transparent", s.Name, s.ID)
		}
	}
	if windows == 0 {
		t.Log("no other windows on screen right now")
	}

	// A nonexistent / closed window ID must fail fast rather than hanging or
	// returning a black frame.
	start := time.Now()
	if _, err := snapper.Snapshot("window:4294967290", 320); err == nil {
		t.Errorf("snapshot of nonexistent window unexpectedly succeeded")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("snapshot of nonexistent window took %v", time.Since(start))
	}
}
