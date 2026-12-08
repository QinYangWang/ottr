package capture

import (
	"sync/atomic"
	"testing"
	"time"
)

type countingLiveWriter struct {
	writes atomic.Int32
	closed atomic.Int32
}

func (w *countingLiveWriter) Write(p []byte) (int, error) {
	w.writes.Add(1)
	return len(p), nil
}

func (w *countingLiveWriter) Close() error {
	w.closed.Add(1)
	return nil
}

// A disabled liveFeed (e.g. recording with Captions panel closed) must never
// invoke the starter or spawn the ASR worker; enabling it mid-recording opens
// the writer on demand, and disabling it closes the writer promptly.
func TestLiveFeedLazyToggle(t *testing.T) {
	var starts atomic.Int32
	var last *countingLiveWriter
	feed := newLiveFeed(func(rate, channels int) (LiveWriter, error) {
		starts.Add(1)
		w := &countingLiveWriter{}
		last = w
		return w, nil
	})
	feed.setEnabled(false)

	pcm := make([]float32, 480*2)
	feed.writeFloat(pcm, 48000, 2)
	if starts.Load() != 0 {
		t.Fatalf("disabled liveFeed started %d times, want 0", starts.Load())
	}

	// Opening Captions mid-recording starts live ASR on the next audio chunk.
	feed.setEnabled(true)
	feed.writeFloat(pcm, 48000, 2)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && (last == nil || last.writes.Load() == 0) {
		time.Sleep(5 * time.Millisecond)
	}
	if starts.Load() != 1 || last == nil || last.writes.Load() == 0 {
		t.Fatalf("enabling liveFeed did not start/write: starts=%d writer=%v", starts.Load(), last)
	}

	// Closing Captions mid-recording closes the active writer.
	first := last
	feed.setEnabled(false)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && first.closed.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if first.closed.Load() != 1 {
		t.Fatalf("disabling liveFeed did not close writer: closed=%d", first.closed.Load())
	}
	feed.close()
}
