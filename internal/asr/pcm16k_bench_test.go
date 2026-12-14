package asr

import (
	"math"
	"testing"
)

// benchTone is frames of interleaved PCM at rate: every channel the sum of the
// given tones, each at amplitude 0.4, starting at frame start.
func benchTone(rate, channels, start, frames int, freqs ...float64) []float32 {
	out := make([]float32, frames*channels)
	for i := range frames {
		var v float64
		for _, f := range freqs {
			v += 0.4 * math.Sin(2*math.Pi*f*float64(start+i)/float64(rate))
		}
		for ch := range channels {
			out[i*channels+ch] = float32(v)
		}
	}
	return out
}

// toneDB is the Hann-windowed amplitude of freq in mono samples at rate, in dB.
func toneDB(x []float32, rate int, freq float64) float64 {
	n := len(x)
	w := 2 * math.Pi * freq / float64(rate)
	var re, im, norm float64
	for i, v := range x {
		h := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
		re += h * float64(v) * math.Cos(w*float64(i))
		im -= h * float64(v) * math.Sin(w*float64(i))
		norm += h
	}
	return 20 * math.Log10(2*math.Hypot(re, im)/norm+1e-12)
}

// BenchmarkAudioResample48kTo16kMono is what live and offline recognition
// take: 48 kHz stereo to 16 kHz mono. alias-dBc is how loud a 10 kHz tone,
// above the 8 kHz the output can hold, comes back folded to 6 kHz, against a
// 1 kHz tone of the same level: lower is cleaner.
func BenchmarkAudioResample48kTo16kMono(b *testing.B) {
	pkt := benchTone(48000, 2, 0, 480, 1000)
	c := NewConverter(48000, 2)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	for b.Loop() {
		_ = c.Feed(pkt)
	}
	b.StopTimer()
	b.ReportMetric(aliasDBc(), "alias-dBc")
}

// aliasDBc is how loud a 10 kHz tone at 48 kHz comes back folded to 6 kHz at
// 16 kHz, against a 1 kHz tone of the same level.
func aliasDBc() float64 {
	q := NewConverter(48000, 2)
	var out []float32
	for i := 0; i < 120; i++ {
		out = append(out, q.Feed(benchTone(48000, 2, i*480, 480, 1000, 10000))...)
	}
	out = out[1600 : 1600+16000]
	return toneDB(out, 16000, 6000) - toneDB(out, 16000, 1000)
}
