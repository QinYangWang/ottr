package capture

import (
	"errors"
	"testing"
	"time"
)

func TestMixerKeepsWritingWithoutSecondSource(t *testing.T) {
	const chunkFrames, chunks = mixRate / 10, 100
	pcm := make([]float32, chunkFrames*2)
	for i := range pcm {
		pcm[i] = 0.25
	}
	for _, tc := range []struct {
		name string
		both int
	}{{"absent at startup", 0}, {"lost mid-session", 5}} {
		t.Run(tc.name, func(t *testing.T) {
			var frames int
			m := newMixer(2, func(out []float32, pts time.Duration) error {
				if want := time.Duration(frames) * time.Second / mixRate; pts != want {
					t.Fatalf("PTS = %v, want %v", pts, want)
				}
				for _, sample := range out {
					if sample != 0.25 {
						t.Fatalf("sample = %v, want healthy input 0.25", sample)
					}
				}
				frames += len(out) / 2
				return nil
			})
			mic := make([]float32, len(pcm))
			for i := range chunks {
				m.write("system", pcm, mixRate, 2)
				if i < tc.both {
					m.write("mic", mic, mixRate, 2)
				}
				for name, src := range m.sources {
					if len(src.pending) > 2*mixRate || cap(src.pending) > 4*mixRate {
						t.Fatalf("chunk %d: %s retained %d/%d floats", i, name, len(src.pending), cap(src.pending))
					}
				}
				if i >= tc.both+mixRate/chunkFrames && frames < (i+1)*chunkFrames-mixRate {
					t.Fatalf("chunk %d: writer has received only %d frames", i, frames)
				}
			}
			m.flush()
			if frames != chunks*chunkFrames {
				t.Fatalf("writer received %d frames, want %d", frames, chunks*chunkFrames)
			}
		})
	}
}

func TestMixerStopsAfterWriterErrorDuringSourceLoss(t *testing.T) {
	want := errors.New("writer failed")
	writes := 0
	m := newMixer(2, func([]float32, time.Duration) error {
		writes++
		return want
	})
	m.flush()
	pcm := make([]float32, 4*mixRate)
	m.write("system", pcm, mixRate, 2)
	m.write("system", pcm, mixRate, 2)
	m.flush()
	if writes != 1 || !errors.Is(m.errLocked(), want) {
		t.Fatalf("writes = %d, error = %v; want one write and %v", writes, m.errLocked(), want)
	}
}

// A 44.1 kHz mono device and a 48 kHz stereo one are brought to the same
// 48 kHz stereo stream, so the writer sees one clock and one channel count.
func TestMixerResamplesAndMixes(t *testing.T) {
	type chunk struct {
		pcm      []float32
		rate     int
		channels int
	}
	var out []float32
	var stamps []time.Duration
	m := newMixer(2, func(pcm []float32, pts time.Duration) error {
		out = append(out, pcm...)
		stamps = append(stamps, pts)
		return nil
	})
	// 100 ms of silence at 44.1 kHz mono and the same at 48 kHz stereo: mixed,
	// a 100 ms stream of stereo silence.
	m.write("system", make([]float32, 4410), 44100, 1)
	m.write("mic", make([]float32, 4800*2), 48000, 2)
	m.flush()

	frames := len(out) / 2
	if frames < 4600 || frames > 5000 {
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
	if want := time.Duration(frames) * time.Second / mixRate; stamps[len(stamps)-1] > want {
		t.Fatalf("a mix is stamped past the clock: %v > %v", stamps[len(stamps)-1], want)
	}
}

// Two devices are summed, and the sum of two loud sources does not clip past
// the range the encoder takes.
func TestMixerSumsWithoutClipping(t *testing.T) {
	var out []float32
	m := newMixer(2, func(pcm []float32, pts time.Duration) error {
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
// chunk may restart the resampler. (Its tail at flush rings down to silence.)
func TestMixerResampleNegativeCarryMonotonic(t *testing.T) {
	var out []float32
	m := newMixer(1, func(pcm []float32, _ time.Duration) error {
		out = append(out, pcm...)
		return nil
	})
	const totalIn = 441 * 5
	for c := 0; c < 5; c++ {
		chunk := make([]float32, 441)
		for i := range chunk {
			chunk[i] = float32(c*441+i) / float32(totalIn)
		}
		m.write("system", chunk, 44100, 1)
	}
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
