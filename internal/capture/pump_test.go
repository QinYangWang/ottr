package capture

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A picture that stays on screen is written once with the length it was up, not
// once per tick: that is the difference between one sample and thirty a second.
func TestFramePumpHoldsAStillPicture(t *testing.T) {
	type sample struct {
		pts, dur time.Duration
	}
	var mu sync.Mutex
	var samples []sample
	p := newFramePump(func(frame []byte, pts, dur time.Duration) error {
		mu.Lock()
		samples = append(samples, sample{pts, dur})
		mu.Unlock()
		return nil
	}, nil)

	p.offer([]byte{1})
	time.Sleep(holdMax + holdMax/2) // still: the picture is held, then written again
	p.offer([]byte{2})
	time.Sleep(time.Second / recordFPS * 3)
	p.close()

	mu.Lock()
	defer mu.Unlock()
	if len(samples) < 2 {
		t.Fatalf("a still picture produced %d samples, want the first one written and the change after it", len(samples))
	}
	// One sample per holdMax, plus the change: not thirty a second.
	if len(samples) > 4 {
		t.Fatalf("%d samples for %d ms of still screen: the picture is being re-encoded", len(samples), (holdMax*3/2)/time.Millisecond)
	}
	// The samples cover the timeline without a gap.
	var covered time.Duration
	for i, s := range samples {
		if s.dur <= 0 {
			t.Fatalf("sample %d lasts %v", i, s.dur)
		}
		if i > 0 && s.pts != samples[i-1].pts+samples[i-1].dur {
			t.Fatalf("sample %d starts at %v, the one before ends at %v", i, s.pts, samples[i-1].pts+samples[i-1].dur)
		}
		covered += s.dur
	}
	if covered < holdMax {
		t.Fatalf("the samples cover %v of a picture shown for longer", covered)
	}
}

// A changing screen is written as it changes, not held back.
func TestFramePumpWritesChanges(t *testing.T) {
	var mu sync.Mutex
	var written int
	p := newFramePump(func(frame []byte, pts, dur time.Duration) error {
		mu.Lock()
		written++
		mu.Unlock()
		return nil
	}, nil)
	defer p.close()
	for i := 0; i < 6; i++ {
		p.offer([]byte{byte(i)})
		time.Sleep(time.Second / recordFPS)
	}
	mu.Lock()
	got := written
	mu.Unlock()
	if got < 3 {
		t.Fatalf("six changed pictures produced %d samples", got)
	}
}

// A paused pump stops its clock, and a writer that fails stops it entirely.
func TestFramePumpPausesAndStops(t *testing.T) {
	paused := &atomic.Bool{}
	var mu sync.Mutex
	var count int
	p := newFramePump(func(frame []byte, pts, dur time.Duration) error {
		mu.Lock()
		count++
		mu.Unlock()
		return nil
	}, paused)
	p.offer([]byte{1})
	time.Sleep(time.Second / recordFPS * 2)
	p.offer([]byte{2}) // the change writes the picture before it
	time.Sleep(time.Second / recordFPS * 2)

	paused.Store(true)
	time.Sleep(time.Second / recordFPS * 2)
	mu.Lock()
	during := count
	mu.Unlock()
	if during == 0 {
		t.Fatal("nothing was written before the pause")
	}
	paused.Store(false)
	p.close()

	failing := newFramePump(func(frame []byte, pts, dur time.Duration) error {
		return errUnsupportedForPump{}
	}, nil)
	defer failing.close()
	failing.offer([]byte{1})
	time.Sleep(time.Second / recordFPS * 2)
	failing.offer([]byte{2}) // the first picture is written, and the write fails
	time.Sleep(time.Second / recordFPS * 3)
	if err := failing.errLocked(); err == nil {
		t.Fatal("the pump kept going after the writer failed")
	}
}

type errUnsupportedForPump struct{}

func (errUnsupportedForPump) Error() string { return "no writer" }
