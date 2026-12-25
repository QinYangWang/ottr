package capture

import (
	"math"
	"path/filepath"
	"testing"
)

// These benchmarks measure the recording's audio DSP on 10 ms packets, what
// WASAPI hands over, under the names the ones before MyGo audiocapture had, for
// benchstat to compare.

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

func leftChannel(x []float32, channels int) []float32 {
	out := make([]float32, len(x)/channels)
	for i := range out {
		out[i] = x[i*channels]
	}
	return out
}

func BenchmarkAudioLevel(b *testing.B) {
	pkt := benchTone(48000, 2, 0, 480, 1000)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	var sink float32
	for b.Loop() {
		sink += pcmLevel(pkt)
	}
	_ = sink
}

// BenchmarkAudioResample44kTo48k brings a 44.1 kHz stereo device to the mix's
// 48 kHz stereo. image-dBc is the image resampling leaves of a 15 kHz tone, at
// 18.9 kHz, against the tone: lower is cleaner.
func BenchmarkAudioResample44kTo48k(b *testing.B) {
	pkt := benchTone(44100, 2, 0, 441, 1000)
	s := &mixSource{rate: 44100}
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	for b.Loop() {
		s.resample(pkt, 44100, 2)
		s.pending = s.pending[:0]
	}
	b.StopTimer()

	b.ReportMetric(imageDBc(), "image-dBc")
}

// imageDBc is how loud the 18.9 kHz image of a 15 kHz tone at 44.1 kHz is in
// the 48 kHz mix, against the tone.
func imageDBc() float64 {
	q := &mixSource{rate: 44100}
	for i := 0; i < 120; i++ {
		q.resample(benchTone(44100, 2, i*441, 441, 15000), 44100, 2)
	}
	out := leftChannel(q.pending, 2)[4800 : 4800+48000]
	return toneDB(out, 48000, 18900) - toneDB(out, 48000, 15000)
}

func BenchmarkAudioWAVWrite(b *testing.B) {
	w, err := newWavWriter(filepath.Join(b.TempDir(), "bench.wav"))
	if err != nil {
		b.Fatal(err)
	}
	defer w.Abort()
	pkt := benchTone(48000, 2, 0, 480, 1000)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	for b.Loop() {
		if err := w.WritePCM(pkt, 0); err != nil {
			b.Fatal(err)
		}
	}
}
