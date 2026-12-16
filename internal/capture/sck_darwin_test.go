//go:build darwin && cgo

package capture

import (
	"context"
	"errors"
	"testing"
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
