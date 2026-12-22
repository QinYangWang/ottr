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

type blockedLiveWriter struct {
	started chan struct{}
	resume  chan struct{}
	data    []byte
}

func (w *blockedLiveWriter) Write(p []byte) (int, error) {
	if len(w.data) == 0 {
		close(w.started)
		<-w.resume
	}
	w.data = append(w.data, p...)
	return len(p), nil
}

func (w *blockedLiveWriter) Close() error { return nil }

func TestLiveFeedQueuesBurstAndDrainsOnClose(t *testing.T) {
	w := &blockedLiveWriter{started: make(chan struct{}), resume: make(chan struct{})}
	feed := newLiveFeed(func(int, int) (LiveWriter, error) { return w, nil })
	packet := []byte{1, 0, 0, 0}
	feed.write(packet, 16000, 1)
	select {
	case <-w.started:
	case <-time.After(time.Second):
		close(w.resume)
		t.Fatal("writer did not start")
	}
	for i := byte(2); i <= 64; i++ {
		packet[0] = i
		feed.write(packet, 16000, 1)
	}
	packet[0] = 0
	close(w.resume)
	feed.close()
	if len(w.data) != 64*4 {
		t.Fatalf("got %d of 64 packets", len(w.data)/4)
	}
	for i := range 64 {
		if w.data[4*i] != byte(i+1) {
			t.Fatalf("packet %d was reordered or overwritten", i)
		}
	}
}

func TestLiveRecordingAvoidsDuplicateDevicePackets(t *testing.T) {
	w := &countingLiveWriter{}
	feed := newLiveFeed(func(rate, channels int) (LiveWriter, error) {
		if rate != mixRate || channels != 2 {
			t.Errorf("unexpected recording format %d/%d", rate, channels)
		}
		return w, nil
	})
	feed.mixed = true
	feed.writeDevice([]float32{0.1}, 44100, 1)
	feed.writeDevice([]float32{0.2, 0.2}, mixRate, 2)
	feed.writeFloat([]float32{0.3, 0.3}, mixRate, 2)
	feed.close()
	if w.writes.Load() != 1 || w.closed.Load() != 1 {
		t.Fatalf("writes=%d closes=%d", w.writes.Load(), w.closed.Load())
	}
}
