package capture

import (
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
)

// mixRate is what a recording's sound is written at: what the AAC encoder takes
// and what the live transcriber works in.
const (
	mixRate = 48000

	// mixCushion holds back this much wall time before mixing, so a device
	// whose packets arrive in bursts (or a few milliseconds late) is not
	// mistaken for a silent device and padded with gaps.
	mixCushion = 20 * time.Millisecond
	// mixMaxBlockFrames bounds one emitted block (20 ms at 48 kHz), keeping
	// writes to the encoder frequent and bounded after a scheduling stall.
	mixMaxBlockFrames = mixRate / 50
	// mixMaxSourceQueue bounds how far one source's unconsumed samples may run
	// ahead of the wall-clock mix position before the oldest audio is dropped.
	mixMaxSourceQueue = mixRate / 4 // 250 ms
)

// mixSource is one capture device's contribution to the mix. Devices report
// their own rate and channel count, and both can differ between the speakers
// and the microphone, so each is brought to 48 kHz stereo first, through MyGo
// audiocapture's windowed-sinc resampler. Sources already at 48 kHz stereo
// bypass the resampler and append straight to their queue.
type mixSource struct {
	pending  []float32 // 48 kHz stereo samples; live samples start at off
	off      int
	work     []float32 // resampler scratch, reused across callbacks
	rate     int
	channels int
	rs       *audiocapture.Resampler
}

func (s *mixSource) availFrames() int {
	return (len(s.pending) - s.off) / 2
}

// compact moves the unconsumed tail to index 0 when the head offset is wasting
// space, so repeated appends reuse one backing array instead of allocating.
func (s *mixSource) compact(extra int) {
	if s.off == 0 {
		return
	}
	if cap(s.pending)-len(s.pending) >= extra && s.off < 4096 {
		return
	}
	rem := copy(s.pending, s.pending[s.off:])
	s.pending = s.pending[:rem]
	s.off = 0
}

func (s *mixSource) push(pcm []float32) {
	if len(pcm) == 0 {
		return
	}
	s.compact(len(pcm))
	s.pending = append(s.pending, pcm...)
}

func (s *mixSource) trimQueue() {
	maxSamples := mixMaxSourceQueue * 2
	if s.availFrames()*2 <= maxSamples {
		return
	}
	drop := (s.availFrames()*2 - maxSamples) / 2 * 2
	s.off += drop
}

func (s *mixSource) advance(frames int) {
	s.off += frames * 2
	if s.off >= len(s.pending) {
		s.pending = s.pending[:0]
		s.off = 0
	}
}

// resample brings one chunk to 48 kHz stereo and queues it. A device that
// changes its rate or channel count flushes the old resampler's tail first.
func (s *mixSource) resample(pcm []float32, rate, channels int) {
	if len(pcm)/channels == 0 || rate <= 0 || channels <= 0 {
		return
	}
	if s.rs != nil && (s.rate != rate || s.channels != channels) {
		s.drain()
	}
	s.rate, s.channels = rate, channels
	if rate == mixRate && channels == 2 {
		s.rs = nil
		s.push(pcm)
		return
	}
	if s.rs == nil {
		s.rs = audiocapture.NewResampler(audiocapture.Format{SampleRate: rate, Channels: channels}, audiocapture.PresetStudio)
	}
	maxOut := s.rs.MaxOutputSamples(len(pcm))
	if cap(s.work) < maxOut {
		s.work = make([]float32, maxOut)
	} else {
		s.work = s.work[:maxOut]
	}
	n := s.rs.Process(s.work, pcm)
	s.push(s.work[:n])
}

// drain adds the frames the resampler still holds back, at the end of the
// device's sound. It is safe to call once the capture stream has stopped.
func (s *mixSource) drain() {
	if s.rs == nil {
		return
	}
	maxOut := s.rs.MaxOutputSamples(0)
	if cap(s.work) < maxOut {
		s.work = make([]float32, maxOut)
	} else {
		s.work = s.work[:maxOut]
	}
	n := s.rs.Flush(s.work)
	s.push(s.work[:n])
	s.rs.Reset()
}

// pcmMixer mixes sources on the recording's active wall clock (wall time minus
// pauses), rather than waiting for every source to produce samples. A source
// that runs dry is zero-filled for the missing frames, so a silent system-audio
// loopback never stalls or stretches the microphone, and the mix clock never
// runs away from the video clock.
type pcmMixer struct {
	mu      sync.Mutex
	emit    func(pcm []float32, pts time.Duration) error
	sources map[string]*mixSource
	scratch []float32
	frames  int64 // 48 kHz frames emitted so far: the audio timeline position
	now     func() time.Time
	start   time.Time

	paused      bool
	pausedAt    time.Time
	pausedTotal time.Duration
	flushed     bool
	err         error

	manual   bool
	stopCh   chan struct{}
	doneCh   chan struct{}
	stopOnce sync.Once
}

func newMixer(emit func(pcm []float32, pts time.Duration) error) *pcmMixer {
	m := newMixerWithClock(emit, time.Now)
	m.manual = false
	m.stopCh = make(chan struct{})
	m.doneCh = make(chan struct{})
	go m.run()
	return m
}

// newMixerWithClock builds a deterministic mixer driven only by write, pump
// and flush, for tests that advance now explicitly.
func newMixerWithClock(emit func(pcm []float32, pts time.Duration) error, now func() time.Time) *pcmMixer {
	done := make(chan struct{})
	close(done)
	return &pcmMixer{
		emit:    emit,
		sources: make(map[string]*mixSource),
		now:     now,
		start:   now(),
		manual:  true,
		doneCh:  done,
	}
}

func (m *pcmMixer) run() {
	defer close(m.doneCh)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.mu.Lock()
			failed := m.err != nil
			if !failed && !m.flushed {
				m.pumpLocked(m.now(), false)
			}
			m.mu.Unlock()
			if failed {
				return
			}
		}
	}
}

// activeElapsedLocked is the wall time spent unpaused since the mixer started.
func (m *pcmMixer) activeElapsedLocked(now time.Time) time.Duration {
	end := now
	if m.paused {
		end = m.pausedAt
	}
	d := end.Sub(m.start) - m.pausedTotal
	if d < 0 {
		return 0
	}
	return d
}

func durationFrames(d time.Duration) int64 {
	sec, rem := d/time.Second, d%time.Second
	return int64(sec)*mixRate + int64(rem)*mixRate/int64(time.Second)
}

func (m *pcmMixer) write(name string, pcm []float32, rate, channels int) {
	if m == nil || len(pcm) == 0 || rate <= 0 || channels <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil || m.flushed || m.paused {
		return // paused audio is dropped; the mix clock stops with the picture
	}
	src := m.sources[name]
	if src == nil {
		src = &mixSource{}
		m.sources[name] = src
	}
	src.resample(pcm, rate, channels)
	src.trimQueue()
	m.pumpLocked(m.now(), false)
}

// setPaused freezes and resumes the audio timeline together with video.
func (m *pcmMixer) setPaused(paused bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.flushed || m.paused == paused {
		return
	}
	now := m.now()
	if paused {
		// Emit what is ready before freezing so the last pre-pause audio is
		// not left stranded behind the cushion.
		m.pumpLocked(now, false)
		m.paused, m.pausedAt = true, now
		return
	}
	m.pausedTotal += now.Sub(m.pausedAt)
	m.paused = false
	m.pumpLocked(now, false)
}

// pump emits frames up to the current clock target. In final mode it also
// drains whatever tail remains queued (bounded by the per-source queue cap).
func (m *pcmMixer) pumpLocked(now time.Time, final bool) {
	if m.err != nil || m.emit == nil || (!final && len(m.sources) == 0) {
		return
	}
	var total int64
	if final {
		wallTarget := durationFrames(m.activeElapsedLocked(now) - mixCushion)
		availMax := 0
		for _, src := range m.sources {
			availMax = max(availMax, src.availFrames())
		}
		total = max(wallTarget-m.frames, int64(availMax))
		total = min(total, int64(mixMaxSourceQueue))
	} else {
		target := max(int64(0), durationFrames(m.activeElapsedLocked(now)-mixCushion))
		total = target - m.frames
	}

	for total > 0 && m.err == nil {
		n := int(min(total, mixMaxBlockFrames))
		size := n * 2
		if cap(m.scratch) < size {
			m.scratch = make([]float32, size)
		}
		mixed := m.scratch[:size]
		clear(mixed)
		for _, src := range m.sources {
			frames := min(src.availFrames(), n)
			if frames == 0 {
				continue // silence for a source that produced no frames
			}
			buf := src.pending[src.off : src.off+frames*2]
			for i, sample := range buf {
				mixed[i] += sample
			}
			src.advance(frames)
		}
		for i := range mixed {
			if mixed[i] > 1 {
				mixed[i] = 1
			} else if mixed[i] < -1 {
				mixed[i] = -1
			}
		}
		pts := time.Duration(m.frames) * time.Second / mixRate
		if err := m.emit(mixed, pts); err != nil {
			m.err = err
			return
		}
		m.frames += int64(n)
		total -= int64(n)
	}
}

// pump advances a deterministic mixer to its clock's current target.
func (m *pcmMixer) pump() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.flushed {
		m.pumpLocked(m.now(), false)
	}
}

func (m *pcmMixer) stopTicker() {
	m.stopOnce.Do(func() {
		if m.stopCh != nil {
			close(m.stopCh)
		}
	})
	<-m.doneCh
}

// flush stops the ticker, drains resampler tails and emits the remaining
// timeline. It is idempotent and must run after the capture streams stop.
func (m *pcmMixer) flush() {
	if m == nil {
		return
	}
	m.stopTicker()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.flushed {
		return
	}
	for _, src := range m.sources {
		src.drain()
	}
	m.pumpLocked(m.now(), true)
	m.flushed = true
}

// abort stops the mixer immediately without writing any more PCM. Used when
// a recording fails to start or fails and its writer is being aborted.
func (m *pcmMixer) abort() {
	if m == nil {
		return
	}
	m.stopTicker()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flushed = true
	for _, src := range m.sources {
		src.pending = nil
		src.off = 0
	}
}

func (m *pcmMixer) errLocked() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}
