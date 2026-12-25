package capture

import (
	"errors"
	"testing"
	"time"
)

type mixerFakeClock struct{ t time.Time }

func (c *mixerFakeClock) now() time.Time          { return c.t }
func (c *mixerFakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newManualMixer(emit func([]float32, time.Duration) error) (*pcmMixer, *mixerFakeClock) {
	c := &mixerFakeClock{t: time.Unix(1_700_000_000, 0)}
	return newMixerWithClock(emit, c.now), c
}

func TestMixerKeepsWritingWithoutSecondSource(t *testing.T) {
	const chunkFrames, chunks = mixRate / 50, 100 // 20 ms chunks, 2 s total
	pcm := make([]float32, chunkFrames*2)
	for i := range pcm {
		pcm[i] = 0.25
	}
	quiet := make([]float32, len(pcm))
	for _, tc := range []struct {
		name string
		both int
	}{{"absent at startup", 0}, {"lost mid-session", 5}} {
		t.Run(tc.name, func(t *testing.T) {
			frames := int64(0)
			m, clock := newManualMixer(func(out []float32, pts time.Duration) error {
				if want := time.Duration(frames) * time.Second / mixRate; pts != want {
					t.Fatalf("PTS = %v, want %v", pts, want)
				}
				for _, sample := range out {
					if sample != 0.25 {
						t.Fatalf("sample = %v, want healthy input 0.25", sample)
					}
				}
				frames += int64(len(out) / 2)
				return nil
			})
			defer m.flush()

			for i := 0; i < chunks; i++ {
				m.write("system", pcm, mixRate, 2)
				if i < tc.both {
					m.write("mic", quiet, mixRate, 2)
				}
				clock.advance(20 * time.Millisecond)
				m.pump()
				wantFrames := durationFrames(time.Duration(i+1)*20*time.Millisecond - mixCushion)
				if frames != wantFrames {
					t.Fatalf("chunk %d: emitted %d frames, want wall-clock target %d", i, frames, wantFrames)
				}
				for name, src := range m.sources {
					if src.availFrames() > mixMaxSourceQueue || cap(src.pending) > 4*mixMaxSourceQueue {
						t.Fatalf("chunk %d: %s retained %d frames in cap %d floats", i, name, src.availFrames(), cap(src.pending))
					}
				}
			}
			m.flush()
			if frames != chunks*chunkFrames {
				t.Fatalf("writer received %d frames, want exact %d (no pause-gap stretch)", frames, chunks*chunkFrames)
			}
		})
	}
}

func TestMixerStopsAfterWriterErrorDuringSourceLoss(t *testing.T) {
	want := errors.New("writer failed")
	writes := 0
	m, clock := newManualMixer(func([]float32, time.Duration) error {
		writes++
		return want
	})
	pcm := make([]float32, mixRate/10*2)
	m.write("system", pcm, mixRate, 2)
	clock.advance(50 * time.Millisecond)
	m.pump()
	m.write("system", pcm, mixRate, 2)
	m.flush()
	if writes != 1 || !errors.Is(m.errLocked(), want) {
		t.Fatalf("writes = %d, error = %v; want one write and %v", writes, m.errLocked(), want)
	}
}

// A 44.1 kHz mono device and a 48 kHz stereo one are brought to the same
// 48 kHz stereo stream, so the writer sees one clock and one channel count.
func TestMixerResamplesAndMixes(t *testing.T) {
	var out []float32
	var stamps []time.Duration
	m, clock := newManualMixer(func(pcm []float32, pts time.Duration) error {
		out = append(out, pcm...)
		stamps = append(stamps, pts)
		return nil
	})
	m.write("system", make([]float32, 4410), 44100, 1)
	m.write("mic", make([]float32, 4800*2), 48000, 2)
	clock.advance(100 * time.Millisecond)
	m.pump()
	m.flush()

	frames := len(out) / 2
	if frames < 4700 || frames > 5100 {
		t.Fatalf("mixed %d frames of 100 ms, want about 4800", frames)
	}
	for _, v := range out {
		if v != 0 {
			t.Fatalf("silence mixed to %v", v)
		}
	}
	if len(stamps) == 0 || stamps[0] != 0 {
		t.Fatalf("first mix at %v, want 0", stamps)
	}
	prevEnd := time.Duration(0)
	for i, stamp := range stamps {
		if stamp != prevEnd {
			t.Fatalf("stamp %d = %v, want contiguous %v", i, stamp, prevEnd)
		}
		// Every block except possibly the last is a fixed block; derive its
		// length from the next stamp or from total frames for the final block.
		if i+1 < len(stamps) {
			prevEnd = stamps[i+1]
		} else {
			prevEnd = time.Duration(frames) * time.Second / mixRate
		}
	}
}

// Two devices are summed, and the sum of two loud sources does not clip past
// the range the encoder takes.
func TestMixerSumsWithoutClipping(t *testing.T) {
	var out []float32
	m := newMixer(func(pcm []float32, _ time.Duration) error {
		out = append(out, pcm...)
		return nil
	})
	loud := make([]float32, 480*2)
	for i := range loud {
		loud[i] = 0.8
	}
	m.write("system", loud, 48000, 2)
	m.write("mic", loud, 48000, 2)
	m.flush()
	if len(out) == 0 {
		t.Fatal("nothing was mixed")
	}
	for _, v := range out {
		if v < -1 || v > 1 {
			t.Fatalf("mixed sample %v is outside [-1, 1]", v)
		}
	}
	if out[0] != 1 {
		t.Fatalf("two 0.8 sources mixed to %v, want 1", out[0])
	}
}

// Resampling a non-48kHz ramp across chunk boundaries must stay monotonic: no
// chunk may restart the resampler. (The tail at flush rings down to silence.)
func TestMixerResampleNegativeCarryMonotonic(t *testing.T) {
	var out []float32
	m, clock := newManualMixer(func(pcm []float32, _ time.Duration) error {
		out = append(out, pcm...)
		return nil
	})
	defer m.flush()
	const totalIn = 441 * 6
	for c := 0; c < 6; c++ {
		chunk := make([]float32, 441)
		for i := range chunk {
			chunk[i] = float32(c*441+i) / float32(totalIn)
		}
		m.write("system", chunk, 44100, 1)
	}
	clock.advance(70 * time.Millisecond) // 50 ms of post-cushion output, tail not flushed
	m.pump()
	if len(out) < 4000 {
		t.Fatalf("resampled too few samples: %d", len(out))
	}
	for i := 2; i < len(out); i += 2 {
		if out[i]+1e-4 < out[i-2] {
			t.Fatalf("non-monotonic sample at frame %d: %v < %v", i/2, out[i], out[i-2])
		}
	}
}

// A 44.1 kHz device must leave no images in the 48 kHz mix.
func TestMixerResampleLeavesNoImages(t *testing.T) {
	if got := imageDBc(); got > -60 {
		t.Fatalf("a 15 kHz tone leaves an 18.9 kHz image at %.1f dBc, want below -60", got)
	}
}
