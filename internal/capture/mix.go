package capture

import (
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
)

// mixRate is what a recording's sound is written at: what the AAC encoder takes
// and what the live transcriber works in.
const (
	mixRate             = 48000
	maxMixPendingFrames = mixRate
)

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
// stream the writer takes. It waits up to maxMixPendingFrames for a slow source
// before emitting what is available.
type pcmMixer struct {
	mu      sync.Mutex
	emit    func(pcm []float32, pts time.Duration) error
	expect  int // sources the recording has
	sources map[string]*mixSource
	frames  int64 // frames mixed so far, the recording's audio clock
	err     error
}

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
	m.mixLocked(maxMixPendingFrames)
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

func (m *pcmMixer) mixLocked(maxPending int) {
	ready, longest := -1, 0
	for _, src := range m.sources {
		n := len(src.pending) / 2
		if ready < 0 || n < ready {
			ready = n
		}
		longest = max(longest, n)
	}
	if len(m.sources) < m.expect {
		ready = 0
	}
	ready = max(ready, longest-maxPending)
	if ready <= 0 {
		return
	}
	mixed := make([]float32, ready*2)
	for _, src := range m.sources {
		n := min(len(src.pending), len(mixed))
		for i, sample := range src.pending[:n] {
			mixed[i] += sample
		}
		if cap(src.pending) > 4*maxMixPendingFrames {
			src.pending = slices.Clone(src.pending[n:])
		} else {
			src.pending = src.pending[n:]
		}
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
	for _, src := range m.sources {
		src.drain()
	}
	m.mixLocked(0)
}

// err reports why mixing stopped, if it did.
func (m *pcmMixer) errLocked() error {
	if m == nil {
		return nil
	}
	return m.err
}
