package capture

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The pump writes at the recording's rate, repeating the newest picture while
// the screen stays still, and stops its clock while paused.
func TestFramePumpPacesAndPauses(t *testing.T) {
	paused := &atomic.Bool{}
	var mu sync.Mutex
	var stamps []time.Duration
	var frames int
	p := newFramePump(func(frame []byte, pts time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		stamps = append(stamps, pts)
		frames++
		return nil
	}, paused)
	defer p.close()

	p.offer([]byte{1})
	time.Sleep(time.Second / recordFPS * 4)
	mu.Lock()
	got := frames
	mu.Unlock()
	if got < 3 {
		t.Fatalf("the pump wrote %d frames in four intervals", got)
	}

	paused.Store(true)
	time.Sleep(time.Second / recordFPS * 2)
	mu.Lock()
	during := frames
	mu.Unlock()
	paused.Store(false)
	time.Sleep(time.Second / recordFPS * 2)
	mu.Lock()
	after := frames
	mu.Unlock()
	if during != got {
		t.Fatalf("paused, the pump still wrote: %d -> %d", got, during)
	}
	if after <= during {
		t.Fatalf("resumed, the pump wrote nothing: %d -> %d", during, after)
	}
	for i, pts := range stamps {
		if want := time.Duration(i) * time.Second / recordFPS; pts != want {
			t.Fatalf("frame %d stamped %v, want %v", i, pts, want)
		}
	}
}

// A writer that fails stops the pump and reports why.
func TestFramePumpStopsOnWriteError(t *testing.T) {
	failure := errUnsupportedForPump{}
	p := newFramePump(func(frame []byte, pts time.Duration) error { return failure }, nil)
	defer p.close()
	p.offer([]byte{1})
	time.Sleep(time.Second / recordFPS * 3)
	if err := p.errLocked(); err == nil {
		t.Fatal("the pump kept going after the writer failed")
	}
}

type errUnsupportedForPump struct{}

func (errUnsupportedForPump) Error() string { return "no writer" }
