package capture

import (
	"sync"
	"sync/atomic"
	"time"
)

// framePump paces captured pictures into a recording. Native capture delivers a
// picture only when the screen changes, so the pump gives each picture the
// length it was on screen: a still desktop is one sample with a long duration
// instead of thirty identical frames a second, which is most of a screen
// recording's work and most of its file.
//
// holdMax bounds that: a picture still up after this long gets a sample of that
// length and is written again, so a crash loses at most this much and a seek
// into a still stretch stays fine-grained.
//
// The frame handed to offer must not be reused by the caller: capture gives a
// fresh slice per frame, and this keeps only a reference to the newest.
type framePump struct {
	write  func(frame []byte, pts, dur time.Duration) error
	paused *atomic.Bool

	mu     sync.Mutex
	latest []byte
	fresh  bool
	err    error

	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// holdMax is the longest one picture is shown before the same picture is written
// again as a new sample.
const holdMax = time.Second

// newFramePump starts pacing; it stops when close is called.
func newFramePump(write func(frame []byte, pts, dur time.Duration) error, paused *atomic.Bool) *framePump {
	p := &framePump{write: write, paused: paused, stop: make(chan struct{}), done: make(chan struct{})}
	go p.run()
	return p
}

func (p *framePump) run() {
	defer close(p.done)
	ticker := time.NewTicker(time.Second / recordFPS)
	defer ticker.Stop()

	var shown []byte          // the picture on screen, not yet written
	var shownAt time.Duration // when it came up
	var clock time.Duration   // the recording's own time
	write := func(until time.Duration) error {
		if shown == nil {
			return nil
		}
		dur := until - shownAt
		if dur < time.Second/recordFPS {
			dur = time.Second / recordFPS
		}
		if err := p.write(shown, shownAt, dur); err != nil {
			return err
		}
		shownAt = until
		return nil
	}
	for {
		select {
		case <-p.stop:
			// The last picture keeps the time it was up until the stop.
			_ = write(clock)
			return
		case <-ticker.C:
		}
		if p.paused != nil && p.paused.Load() {
			continue // the clock stops with the recording
		}
		clock += time.Second / recordFPS

		p.mu.Lock()
		frame, fresh, err := p.latest, p.fresh, p.err
		p.fresh = false
		p.mu.Unlock()
		if err != nil {
			return
		}

		if fresh {
			// The picture that was on screen until now is finished; the new one
			// starts here.
			if err := write(clock); err != nil {
				p.fail(err)
				return
			}
			shown, shownAt = frame, clock
			continue
		}
		// Nothing changed: the picture goes on, unless it has been up too long to
		// leave one sample holding all of it.
		if shown != nil && clock-shownAt >= holdMax {
			if err := write(clock); err != nil {
				p.fail(err)
				return
			}
		}
	}
}

// offer hands over the newest picture, replacing one not yet written.
func (p *framePump) offer(frame []byte) {
	p.mu.Lock()
	p.latest, p.fresh = frame, true
	p.mu.Unlock()
}

// fail records why pacing stopped.
func (p *framePump) fail(err error) {
	p.mu.Lock()
	if p.err == nil {
		p.err = err
	}
	p.mu.Unlock()
}

// close stops pacing and waits for the last picture to be written.
func (p *framePump) close() {
	if p == nil {
		return
	}
	p.once.Do(func() { close(p.stop) })
	<-p.done
}

// errLocked reports why pacing stopped on its own, if it did.
func (p *framePump) errLocked() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}
