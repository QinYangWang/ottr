package asr

import "github.com/egoist/mygo/plugins/audiocapture"

// Converter turns interleaved float32 PCM at any rate and channel count into
// the mono 16 kHz float32 that the recognizer takes. The channels are averaged
// to mono, then MyGo audiocapture's windowed-sinc resampler filters out what
// lies above 8 kHz, so it does not fold back into the speech band. The filter
// keeps its history between calls, so a stream resampled in pieces sounds
// exactly like the same audio resampled in one go; it holds back under a
// millisecond of output, which Flush returns. Empty input changes nothing.
type Converter struct {
	rate  int
	chans int
	mono  []float32
	rs    *audiocapture.Resampler
}

// NewConverter makes a converter for interleaved samples at rate with the
// given channel count.
func NewConverter(rate, channels int) *Converter {
	if rate <= 0 {
		rate = 16000
	}
	if channels <= 0 {
		channels = 1
	}
	return &Converter{
		rate:  rate,
		chans: channels,
		rs:    audiocapture.NewResampler(audiocapture.Format{SampleRate: rate, Channels: 1}, audiocapture.PresetSpeech),
	}
}

// Rate is the input sample rate the converter was made for.
func (c *Converter) Rate() int { return c.rate }

// Feed converts one buffer of interleaved samples and returns the mono 16 kHz
// samples that are now complete.
func (c *Converter) Feed(interleaved []float32) []float32 {
	frames := len(interleaved) / c.chans
	if frames == 0 {
		return nil
	}
	mono := interleaved[:frames]
	if c.chans > 1 {
		if cap(c.mono) < frames {
			c.mono = make([]float32, frames)
		}
		mono = c.mono[:frames]
		for i := range mono {
			var sum float32
			for ch := 0; ch < c.chans; ch++ {
				sum += interleaved[i*c.chans+ch]
			}
			mono[i] = sum / float32(c.chans)
		}
	}
	out := make([]float32, c.rs.MaxOutputSamples(frames))
	return clip(out[:c.rs.Process(out, mono)])
}

// Flush returns the samples still owed for the audio fed so far, so that the
// end of a stream is not cut short. It invents nothing: only positions between
// frames that were really fed produce output.
func (c *Converter) Flush() []float32 {
	out := make([]float32, c.rs.MaxOutputSamples(0))
	out = clip(out[:c.rs.Flush(out)])
	c.rs.Reset()
	return out
}

// clip keeps samples in [-1, 1]: the filter rings past the edges of a loud,
// sharp sound.
func clip(samples []float32) []float32 {
	for i, v := range samples {
		samples[i] = max(-1, min(1, v))
	}
	return samples
}
