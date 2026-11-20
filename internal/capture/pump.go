package capture

import (
	"sync"
	"sync/atomic"
	"time"
)

// framePump paces captured pictures into a recording at recordFPS: native
// capture delivers a picture only when the screen changes, so the newest one is
// repeated to keep the encoder's input fixed-rate and the sound on the same
// clock. A picture is dropped, never waited on: a slow encoder must not stall
// capture.
//
// The frame handed to offer must not be reused by the caller: capture gives a
// fresh slice per frame, and this keeps only a reference to the newest.
type framePump struct {
	write  func(frame []byte, pts time.Duration) error
	paused *atomic.Bool

	mu     sync.Mutex
	latest []byte
	fresh  bool
	frames int64
	err    error

	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// newFramePump starts pacing; it stops when close is called.
func newFramePump(write func(frame []byte, pts time.Duration) error, paused *atomic.Bool) *framePump {
	p := &framePump{write: write, paused: paused, stop: make(chan struct{}), done: make(chan struct{})}
	go p.run()
	return p
}

func (p *framePump) run() {
	defer close(p.done)
	ticker := time.NewTicker(time.Second / recordFPS)
	defer ticker.Stop()
	var last []byte
	for {
		select {
		case <-p.stop:
			return
		case <-ticker.C:
		}
		if p.paused != nil && p.paused.Load() {
			continue // the clock stops with the recording
		}
		p.mu.Lock()
		frame, fresh := p.latest, p.fresh
		p.fresh = false
		p.mu.Unlock()
		if fresh {
			last = frame
		}
		if last == nil || p.err != nil {
			continue // nothing captured yet: the clock starts with frame one
		}
		pts := time.Duration(p.frames) * time.Second / recordFPS
		if err := p.write(last, pts); err != nil {
			p.mu.Lock()
			if p.err == nil {
				p.err = err
			}
			p.mu.Unlock()
			return
		}
		p.frames++
	}
}

// offer hands over the newest picture, replacing one not yet written.
func (p *framePump) offer(frame []byte) {
	p.mu.Lock()
	p.latest, p.fresh = frame, true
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
