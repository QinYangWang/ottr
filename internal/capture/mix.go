package capture

import (
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
)

// mixRate is what a recording's sound is written at: what the AAC encoder takes
// and what the live transcriber works in.
const mixRate = 48000

// mixSource is one capture device's contribution to the mix. Devices report
// their own rate and channel count, and both can differ between the speakers
// and the microphone, so each is brought to 48 kHz stereo first, through MyGo
// audiocapture's windowed-sinc resampler: a 44.1 kHz device leaves no images
// in the mix.
type mixSource struct {
	pending  []float32 // 48 kHz stereo frames not yet mixed
	rate     int
	channels int
	rs       *audiocapture.Resampler
}

// pcmMixer sums the sound of several capture devices into the 48 kHz stereo
// stream the writer takes. It mixes whole frames only: a source that is behind
// holds the mix back rather than being read past its end, so nothing is
// invented.
type pcmMixer struct {
	mu      sync.Mutex
	emit    func(pcm []float32, pts time.Duration) error
	expect  int // sources the recording has, so that no source starts the mix alone
	sources map[string]*mixSource
	frames  int64 // frames mixed so far, the recording's audio clock
	err     error
}

// newMixer mixes expect devices; the mix waits until they have all spoken, so
// that a device that starts a moment later is not written a moment out of step.
func newMixer(expect int, emit func(pcm []float32, pts time.Duration) error) *pcmMixer {
	if expect < 1 {
		expect = 1
	}
	return &pcmMixer{emit: emit, expect: expect, sources: map[string]*mixSource{}}
}

// write adds one chunk from a device. pcm is interleaved float samples at rate
// and channels, as WASAPI hands them over.
func (m *pcmMixer) write(name string, pcm []float32, rate, channels int) {
	if m == nil || len(pcm) == 0 || rate <= 0 || channels <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return
	}
	src := m.sources[name]
	if src == nil {
		src = &mixSource{rate: rate}
		m.sources[name] = src
	}
	src.resample(pcm, channels)
	m.mixLocked()
}

// resample brings one chunk to 48 kHz stereo. A device that changes its
// channel count starts a new resampler, after the old one's tail.
func (s *mixSource) resample(pcm []float32, channels int) {
	if len(pcm)/channels == 0 {
		return
	}
	if s.rs == nil || channels != s.channels {
		s.drain()
		s.channels = channels
		s.rs = audiocapture.NewResampler(audiocapture.Format{SampleRate: s.rate, Channels: channels}, audiocapture.PresetStudio)
	}
	n := len(s.pending)
	s.pending = slices.Grow(s.pending, s.rs.MaxOutputSamples(len(pcm)))
	s.pending = s.pending[:n+s.rs.Process(s.pending[n:cap(s.pending)], pcm)]
}

// drain adds the frames the resampler still holds back, at the end of the
// device's sound.
func (s *mixSource) drain() {
	if s.rs == nil {
		return
	}
	n := len(s.pending)
	s.pending = slices.Grow(s.pending, s.rs.MaxOutputSamples(0))
	s.pending = s.pending[:n+s.rs.Flush(s.pending[n:cap(s.pending)])]
	s.rs.Reset()
}

// mixLocked emits as many whole frames as every source has ready; with a single
// source that is everything it produced.
func (m *pcmMixer) mixLocked() {
	if len(m.sources) < m.expect {
		return // a device has not sent anything yet
	}
	ready := -1
	for _, src := range m.sources {
		n := len(src.pending) / 2
		if ready < 0 || n < ready {
			ready = n
		}
	}
	if ready <= 0 {
		return
	}
	mixed := make([]float32, ready*2)
	for _, src := range m.sources {
		for i := 0; i < ready*2; i++ {
			mixed[i] += src.pending[i]
		}
		src.pending = src.pending[ready*2:]
	}
	for i := range mixed {
		if mixed[i] > 1 {
			mixed[i] = 1
		} else if mixed[i] < -1 {
			mixed[i] = -1
		}
	}
	pts := time.Duration(m.frames) * time.Second / mixRate
	m.frames += int64(ready)
	if err := m.emit(mixed, pts); err != nil {
		m.err = err
	}
}

// flush emits the tail a source had left when the recording stopped.
func (m *pcmMixer) flush() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return
	}
	m.expect = len(m.sources)
	for _, src := range m.sources {
		src.drain()
	}
	m.mixLocked()
}

// err reports why mixing stopped, if it did.
func (m *pcmMixer) errLocked() error {
	if m == nil {
		return nil
	}
	return m.err
}
