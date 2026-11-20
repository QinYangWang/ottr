package capture

import (
	"testing"
	"time"
)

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
