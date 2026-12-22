package capture

import (
	"encoding/binary"
	"io"
	"math"
	"sync"
	"sync/atomic"
)

// LiveWriter receives the recorded audio as it comes, interleaved f32le, at
// the rate and channel count it was opened for.
type LiveWriter interface {
	io.WriteCloser
}

// LiveStarter opens the live sink of a recording, or returns nil when there
// is none: no model installed, or live text turned off.
type LiveStarter func(rate, channels int) (LiveWriter, error)

// A recording feeds ASR from the mixer. Standalone listening takes device
// packets directly. Both use one ordered worker per enabled session.
type liveFeed struct {
	starter LiveStarter
	mixed   bool

	mu      sync.Mutex
	session *liveSession
	stop    bool
	enabled atomic.Bool
	paused  atomic.Bool
}

type liveSession struct {
	rate, channels int
	packets        chan []byte
	done           chan struct{}
	dropped        atomic.Int64 // bytes not accepted by the capture queue
}

func (s *liveSession) run(w LiveWriter) {
	defer close(s.done)
	defer w.Close()
	report := func() {
		if n := s.dropped.Swap(0); n > 0 {
			if observer, ok := w.(interface{ CaptureDropped(int64) }); ok {
				observer.CaptureDropped(n * 1000 / int64(4*s.rate*s.channels))
			}
		}
	}
	for packet := range s.packets {
		report()
		if _, err := w.Write(packet); err != nil {
			return
		}
	}
	report()
}

func newLiveFeed(starter LiveStarter) *liveFeed {
	f := &liveFeed{starter: starter}
	f.enabled.Store(true)
	return f
}

// setEnabled turns live speech recognition on or off without stopping the
// recording. A detached worker drains queued packets before closing.
func (f *liveFeed) setEnabled(on bool) {
	if f == nil {
		return
	}
	f.enabled.Store(on)
	if on {
		return
	}
	f.mu.Lock()
	f.detach()
	f.mu.Unlock()
}

// detach closes admission under mu. The worker owns the writer until drained.
func (f *liveFeed) detach() *liveSession {
	s := f.session
	if s != nil {
		close(s.packets)
		f.session = nil
	}
	return s
}

func (f *liveFeed) enqueue(pcm []byte, rate, channels int) {
	if f == nil || f.starter == nil || rate <= 0 || channels <= 0 || len(pcm) == 0 || f.paused.Load() {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stop || !f.enabled.Load() {
		return
	}
	if f.session == nil {
		w, err := f.starter(rate, channels)
		if err != nil || w == nil {
			f.stop = true
			return
		}
		f.session = &liveSession{rate: rate, channels: channels, packets: make(chan []byte, 128), done: make(chan struct{})}
		go f.session.run(w)
	}
	s := f.session
	if rate != s.rate || channels != s.channels {
		return
	}
	select {
	case s.packets <- pcm:
	default:
		s.dropped.Add(int64(len(pcm)))
	}
}

func (f *liveFeed) close() {
	if f == nil {
		return
	}
	f.enabled.Store(false)
	f.mu.Lock()
	f.stop = true
	s := f.detach()
	f.mu.Unlock()
	if s != nil {
		<-s.done
	}
}

// Device callbacks still use the feed's pause state during recording.
func (f *liveFeed) writeDevice(pcm []float32, rate, channels int) {
	if !f.mixed {
		f.writeFloat(pcm, rate, channels)
	}
}

// write copies caller-owned bytes. writeFloat already allocated its packet.
func (f *liveFeed) write(pcm []byte, rate, channels int) {
	f.enqueue(append([]byte(nil), pcm...), rate, channels)
}

// writeFloat is write for the float samples the capture hands the mixer, so
// that the live sink hears exactly what the recording does.
func (f *liveFeed) writeFloat(pcm []float32, rate, channels int) {
	if f == nil || f.starter == nil || !f.enabled.Load() || len(pcm) == 0 || f.paused.Load() {
		return
	}
	raw := make([]byte, len(pcm)*4)
	for i, v := range pcm {
		binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(v))
	}
	f.enqueue(raw, rate, channels)
}
