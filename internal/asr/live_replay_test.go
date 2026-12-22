package asr

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"ottr/internal/models"
)

var replayTag = regexp.MustCompile(`<[^>]*>`)

// Use an original-language SRT only. Block numbering, line wrapping, markup
// and caption boundaries should not affect an ASR score.
func replayReference(s string) string {
	var out strings.Builder
	inCue := false
	for _, line := range strings.Split(strings.TrimPrefix(s, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			inCue = false
		case strings.Contains(line, "-->"):
			inCue = true
		case inCue:
			out.WriteString(replayTag.ReplaceAllString(line, ""))
		}
	}
	return out.String()
}

func replayChars(s string) []rune {
	var out []rune
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			out = append(out, r)
		}
	}
	return out
}

// Levenshtein distance on Unicode characters with one row of scratch space.
func replayErrors(ref, got []rune) int {
	row := make([]int, len(got)+1)
	for j := range row {
		row[j] = j
	}
	for i, a := range ref {
		prev := row[0]
		row[0] = i + 1
		for j, b := range got {
			cost := 0
			if a != b {
				cost = 1
			}
			old := row[j+1]
			row[j+1] = min(prev+cost, row[j]+1, old+1)
			prev = old
		}
	}
	return row[len(got)]
}

// Report script loss as a diagnostic only. Han characters are shared between
// Japanese and Chinese, so this cannot classify a language switch by itself.
func replayScripts(chars []rune) (kana, latin int) {
	for _, r := range chars {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	return
}

func TestReplayScoring(t *testing.T) {
	srt := "\ufeff1\r\n00:00:00,000 --> 00:00:01,000\r\n<i>好</i>、はい\r\n\r\n2\r\n00:00:01,000 --> 00:00:02,000\r\nGo!"
	ref := replayChars(replayReference(srt))
	if string(ref) != "好はいgo" {
		t.Fatalf("reference %q", string(ref))
	}
	if kana, latin := replayScripts(ref); kana != 2 || latin != 2 {
		t.Fatalf("kana=%d latin=%d", kana, latin)
	}
	for got, want := range map[string]int{"好はいGO": 0, "好いgo": 1, "好はいgo了": 1, "对はいgo": 1, "": 5} {
		if n := replayErrors(ref, replayChars(got)); n != want {
			t.Errorf("%q: errors=%d, want %d", got, n, want)
		}
	}
}

// Add repeatable white noise at the requested full-clip RMS ratio.
// Real location noise should also be tested without synthetic augmentation.
func replayNoise(audio []float32, snr float64) {
	var power float64
	for _, sample := range audio {
		power += float64(sample) * float64(sample)
	}
	scale := math.Sqrt(power/float64(len(audio))) * math.Pow(10, -snr/20)
	rng := rand.New(rand.NewPCG(17, 29))
	for i, sample := range audio {
		audio[i] = float32(min(1, max(-1, float64(sample)+scale*rng.NormFloat64())))
	}
}

func TestReplayNoise(t *testing.T) {
	a := make([]float32, 16000)
	for i := range a {
		a[i] = 0.1
	}
	b := slices.Clone(a)
	replayNoise(a, 10)
	replayNoise(b, 10)
	if !slices.Equal(a, b) {
		t.Fatal("inconsistent noise")
	}
	var power float64
	for _, sample := range a {
		power += math.Pow(float64(sample)-0.1, 2)
	}
	if snr := 10 * math.Log10(0.01*float64(len(a))/power); math.Abs(snr-10) > 0.3 {
		t.Fatalf("SNR %.2f dB", snr)
	}
}

// TestLiveReplay is opt-in. Each fixture runs in its own real CrispASR
// process. Repetitions of the same fixture share that process to expose drift.
func TestLiveReplay(t *testing.T) {
	dir := os.Getenv("OTTR_REPLAY_DIR")
	if dir == "" {
		t.Skip("set OTTR_REPLAY_DIR to a folder of paired media and SRT files")
	}
	bin, model, vad := os.Getenv("OTTR_REPLAY_BIN"), os.Getenv("OTTR_REPLAY_NANO"), os.Getenv("OTTR_REPLAY_VAD")
	for _, path := range []string{bin, model, vad} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("missing replay asset %q", path)
		}
	}
	repeat := 1
	if raw := os.Getenv("OTTR_REPLAY_REPEAT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			t.Fatal("OTTR_REPLAY_REPEAT must be 1..100")
		}
		repeat = n
	}
	limit := math.Inf(1)
	if raw := os.Getenv("OTTR_REPLAY_MAX_CER"); raw != "" {
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			t.Fatal("OTTR_REPLAY_MAX_CER must be a nonnegative percentage")
		}
		limit = n
	}
	mdl := models.ASRModel{Kind: models.KindCohereTranscribe2Nano, Backend: "cohere_v2", GGUF: model}
	tuning := DefaultTuning()
	for _, p := range BuiltinTuningPresets() {
		if p.ID == "mixed_speech" {
			tuning = p.Tuning
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || !slices.Contains([]string{".mp4", ".wav", ".mp3", ".m4a", ".flac"}, strings.ToLower(ext)) {
			continue
		}
		count++
		t.Run(e.Name(), func(t *testing.T) {
			path := filepath.Join(dir, e.Name())
			raw, err := os.ReadFile(strings.TrimSuffix(path, ext) + ".srt")
			if err != nil {
				t.Fatal(err)
			}
			ref := replayChars(replayReference(string(raw)))
			if len(ref) == 0 {
				t.Fatal("empty SRT reference")
			}
			var audio []float32
			if err := decodePCM(t.Context(), path, func(chunk []float32) error {
				audio = append(audio, chunk...)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if len(audio) == 0 {
				t.Fatal("empty audio")
			}
			if raw := os.Getenv("OTTR_REPLAY_SNR_DB"); raw != "" {
				snr, err := strconv.ParseFloat(raw, 64)
				if err != nil || math.IsNaN(snr) || snr < -10 || snr > 60 {
					t.Fatal("OTTR_REPLAY_SNR_DB must be -10..60")
				}
				replayNoise(audio, snr)
			}
			// A gap lets the VAD finalize before the next iteration.
			audio = append(audio, make([]float32, 3*16000)...)
			lines := make([]strings.Builder, repeat)
			lags := make([][]int64, repeat)
			var mu sync.Mutex
			start := time.Now()
			handle, err := startCrispASRStream(bin, vad, mdl, "auto", 16000, 1, tuning, func(sub LiveSubtitle) {
				mu.Lock()
				defer mu.Unlock()
				if sub.Warn != "" || sub.Error != "" {
					t.Logf("stream %s %s", sub.Warn, sub.Error)
				}
				if sub.Final {
					i := min(repeat-1, max(0, int(sub.StartMs*16/int64(len(audio)))))
					lines[i].WriteString(sub.Text)
					lags[i] = append(lags[i], time.Since(start).Milliseconds()-sub.EndMs)
				}
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer handle.Close()
			sink := handle.(*crispasrLiveSink)
			packet := make([]byte, 320*4)
			sent := 0
			for range repeat {
				for offset := 0; offset < len(audio); offset += 320 {
					chunk := audio[offset:min(len(audio), offset+320)]
					for i, v := range chunk {
						binary.LittleEndian.PutUint32(packet[i*4:], math.Float32bits(v))
					}
					sent += len(chunk)
					time.Sleep(time.Until(start.Add(time.Duration(sent) * time.Second / 16000)))
					select {
					case <-sink.done:
						t.Fatalf("recognizer stopped during playback: %s", sink.stderr.String())
					default:
					}
					if _, err := handle.Write(packet[:4*len(chunk)]); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := handle.Close(); err != nil {
				t.Fatal(err)
			}
			if !sink.cmd.ProcessState.Success() {
				t.Fatalf("recognizer exit: %v %s", sink.cmd.ProcessState, sink.stderr.String())
			}
			sink.mu.Lock()
			drops, peak := sink.dropped, sink.peak
			sink.mu.Unlock()
			t.Logf("dropped_ms=%.2f peak_queue_ms=%.2f", float64(drops)/32, float64(peak)/32)
			if drops > 0 {
				t.Error("lost audio during replay")
			}
			rk, rl := replayScripts(ref)
			for i := range lines {
				got := replayChars(lines[i].String())
				if len(got) == 0 {
					t.Errorf("round=%d no final text", i+1)
					continue
				}
				cer := 100 * float64(replayErrors(ref, got)) / float64(len(ref))
				gk, gl := replayScripts(got)
				slices.Sort(lags[i])
				p95 := lags[i][(len(lags[i])*95-1)/100]
				t.Logf("round=%d CER=%.2f%% final_p95_ms=%d kana=%d/%d latin=%d/%d", i+1, cer, p95, gk, rk, gl, rl)
				if cer > limit {
					t.Errorf("round=%d CER exceeds %.2f%%", i+1, limit)
				}
			}
		})
	}
	if count == 0 {
		t.Fatal("no replay fixtures")
	}
}
