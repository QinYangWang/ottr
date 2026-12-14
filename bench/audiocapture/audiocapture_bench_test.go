// Package audiocapture benchmarks MyGo's audiocapture plugin on the workloads
// of Ottr's own audio DSP (internal/capture, internal/asr), under the same
// benchmark names, so that benchstat compares them. It is its own module
// because the plugin ships only with MyGo 1.0, while Ottr is on 0.11.
package audiocapture

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/audiocapture"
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

func leftChannel(x []float32, channels int) []float32 {
	out := make([]float32, len(x)/channels)
	for i := range out {
		out[i] = x[i*channels]
	}
	return out
}

func resampleAll(r *audiocapture.Resampler, packets int, next func(i int) []float32) []float32 {
	var out []float32
	for i := range packets {
		pkt := next(i)
		dst := make([]float32, r.MaxOutputSamples(len(pkt)))
		out = append(out, dst[:r.Process(dst, pkt)]...)
	}
	return out
}

func BenchmarkAudioLevel(b *testing.B) {
	pkt := benchTone(48000, 2, 0, 480, 1000)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	var sink float32
	for b.Loop() {
		sink += audiocapture.ComputeLevel(pkt).RMS
	}
	_ = sink
}

func BenchmarkAudioResample44kTo48k(b *testing.B) {
	src := audiocapture.Format{SampleRate: 44100, Channels: 2}
	pkt := benchTone(44100, 2, 0, 441, 1000)
	r := audiocapture.NewResampler(src, audiocapture.PresetStudio)
	dst := make([]float32, r.MaxOutputSamples(len(pkt))*2)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	for b.Loop() {
		_ = r.Process(dst, pkt)
	}
	b.StopTimer()

	q := audiocapture.NewResampler(src, audiocapture.PresetStudio)
	out := resampleAll(q, 120, func(i int) []float32 { return benchTone(44100, 2, i*441, 441, 15000) })
	out = leftChannel(out, 2)[4800 : 4800+48000]
	b.ReportMetric(toneDB(out, 48000, 18900)-toneDB(out, 48000, 15000), "image-dBc")
}

func BenchmarkAudioResample48kTo16kMono(b *testing.B) {
	pkt := benchTone(48000, 2, 0, 480, 1000)
	r := audiocapture.NewResampler(audiocapture.PresetStudio, audiocapture.PresetSpeech)
	dst := make([]float32, r.MaxOutputSamples(len(pkt))*2)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	for b.Loop() {
		_ = r.Process(dst, pkt)
	}
	b.StopTimer()

	q := audiocapture.NewResampler(audiocapture.PresetStudio, audiocapture.PresetSpeech)
	out := resampleAll(q, 120, func(i int) []float32 { return benchTone(48000, 2, i*480, 480, 1000, 10000) })
	out = out[1600 : 1600+16000]
	b.ReportMetric(toneDB(out, 16000, 6000)-toneDB(out, 16000, 1000), "alias-dBc")
}

func BenchmarkAudioWAVWrite(b *testing.B) {
	f, err := os.Create(filepath.Join(b.TempDir(), "bench.wav"))
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	w, err := audiocapture.NewWAVWriter(f, audiocapture.PresetStudio, audiocapture.WAVPCM16)
	if err != nil {
		b.Fatal(err)
	}
	defer w.Close()
	pkt := benchTone(48000, 2, 0, 480, 1000)
	b.SetBytes(int64(len(pkt) * 4))
	b.ReportAllocs()
	for b.Loop() {
		if err := w.WriteFloat32(pkt); err != nil {
			b.Fatal(err)
		}
	}
}
