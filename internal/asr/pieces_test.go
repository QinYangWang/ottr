package asr

import (
	"context"
	"math"
	"slices"
	"testing"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

// windows makes a voice map from seconds: true for voice from each pair's
// first value to its second.
func windows(total float64, voice ...[2]float64) []bool {
	out := make([]bool, int(total*16000)/liveWindow)
	for _, v := range voice {
		for i := int(v[0]*16000) / liveWindow; i < int(v[1]*16000)/liveWindow && i < len(out); i++ {
			out[i] = true
		}
	}
	return out
}

// Pauses end pieces, silence is not decoded, and a long run of speech is cut
// at its longest quiet moment, never longer than pieceLongest.
func TestPiecesCutAtPauses(t *testing.T) {
	voiced := windows(60, [2]float64{1, 4}, [2]float64{4.5, 6}, [2]float64{10, 12},
		[2]float64{20, 31}, [2]float64{31.6, 40})
	ps := pieces(voiced, 60*16000)
	if len(ps) != 4 {
		t.Fatalf("want 4 pieces, got %d: %+v", len(ps), ps)
	}
	sec := func(n int) float64 { return float64(n) / 16000 }
	if a, b := sec(ps[0].start), sec(ps[0].end); a > 1 || a < 0.6 || b < 6 || b > 6.5 {
		t.Errorf("the first piece is %.2f–%.2f s, want the voice from 1 s to 6 s with a little either side", a, b)
	}
	if sec(ps[1].start) < 9 || sec(ps[1].end) > 13 {
		t.Errorf("the second piece is %+v", ps[1])
	}
	// 20–40 s is one run with a short pause at 31 s: cut there, nowhere else.
	if cut := sec(ps[2].end); cut < 31 || cut > 31.6 || ps[3].start != ps[2].end {
		t.Errorf("the long run was cut at %.2f s (%+v, %+v), want in the pause at 31 s", cut, ps[2], ps[3])
	}
	for _, p := range ps {
		if p.end-p.start > pieceLongest+2*piecePad {
			t.Errorf("a piece of %.1f s", sec(p.end-p.start))
		}
	}
	if len(pieces(windows(30), 30*16000)) != 0 {
		t.Error("silence made a piece")
	}
}

// Untimed words spread over a piece's voice land in the voice, past a pause.
func TestVoicedClockSkipsPauses(t *testing.T) {
	voiced := windows(10, [2]float64{0, 2}, [2]float64{6, 8})
	clock := voicedClock(voiced, span{0, 10 * 16000})
	if got := clock(1); got < 0.9 || got > 1.1 {
		t.Errorf("1 s of voice is at %.2f s", got)
	}
	if got := clock(3); got < 6.9 || got > 7.1 {
		t.Errorf("3 s of voice is at %.2f s, want past the pause, at 7 s", got)
	}
}

// Streaming pieceCutter fed ragged chunks produces the exact same spans and
// samples as running voicedWindows + pieces over the full recording.
func TestPieceCutterMatchesOfflinePieces(t *testing.T) {
	const total = 60 * 16000
	samples := make([]float32, total)
	addTone := func(fromSec, toSec float64) {
		for i := int(fromSec * 16000); i < int(toSec*16000) && i < total; i++ {
			samples[i] = float32(0.3 * math.Sin(2*math.Pi*440*float64(i)/16000))
		}
	}
	addTone(1, 4)
	addTone(4.5, 6)
	addTone(10, 12)
	addTone(20, 31)
	addTone(31.6, 40)

	want := pieces(voicedWindows(samples, ""), len(samples))

	cutter := newPieceCutter("")
	defer cutter.close()
	var got []audioPiece
	emit := func(p audioPiece) error {
		got = append(got, p)
		return nil
	}
	for i := 0; i < len(samples); i += 777 {
		if err := cutter.feed(samples[i:min(i+777, len(samples))], emit); err != nil {
			t.Fatal(err)
		}
	}
	if err := cutter.flush(emit); err != nil {
		t.Fatal(err)
	}

	if len(got) != len(want) {
		t.Fatalf("got %d streamed pieces, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].start != want[i].start || got[i].end != want[i].end {
			t.Errorf("piece %d: got [%d,%d), want [%d,%d)", i, got[i].start, got[i].end, want[i].start, want[i].end)
		}
		if !slices.Equal(got[i].samples, samples[want[i].start:want[i].end]) {
			t.Errorf("piece %d: samples differ (got len %d, want %d)", i, len(got[i].samples), want[i].end-want[i].start)
		}
	}
}

func TestASRThreadsAndBatchSize(t *testing.T) {
	cases := [][2]int{{1, 2}, {2, 2}, {4, 2}, {8, 4}, {12, 6}, {32, 6}}
	for _, tc := range cases {
		if got := asrThreadsFor(tc[0]); got != tc[1] {
			t.Errorf("asrThreadsFor(%d) = %d, want %d", tc[0], got, tc[1])
		}
	}
	diarCases := [][2]int{{1, 2}, {2, 2}, {4, 2}, {8, 2}, {12, 4}, {32, 4}}
	for _, tc := range diarCases {
		if got := diarizeThreadsFor(tc[0]); got != tc[1] {
			t.Errorf("diarizeThreadsFor(%d) = %d, want %d", tc[0], got, tc[1])
		}
	}
	if offlineBatchSize(models.KindSenseVoice) != 8 {
		t.Errorf("SenseVoice batch = %d, want 8", offlineBatchSize(models.KindSenseVoice))
	}
	if offlineBatchSize(models.KindQwen3ASR) != 1 || offlineBatchSize(models.KindFunASRNano) != 1 {
		t.Errorf("LLM decoders must stay at batch 1")
	}
}

func TestCollectSpeakerAudioCapsAt20sAndPrefersLongest(t *testing.T) {
	// 60 s of audio tagged with position values so we can verify which ranges were chosen.
	samples := make([]float32, 16000*60)
	for i := range samples {
		samples[i] = float32(i)
	}
	ranges := []native.SpeakerSegment{
		{StartMs: 0, EndMs: 5000, Speaker: 1},      // 5 s
		{StartMs: 10000, EndMs: 25000, Speaker: 1}, // 15 s (longest)
		{StartMs: 30000, EndMs: 42000, Speaker: 1}, // 12 s (second longest)
		{StartMs: 45000, EndMs: 55000, Speaker: 2}, // different speaker
	}
	got := collectSpeakerAudio(samples, ranges, 1)
	if len(got) != maxSpeakerEmbedSamples {
		t.Fatalf("got %d samples, want cap %d", len(got), maxSpeakerEmbedSamples)
	}
	// First sample should come from the 15 s segment starting at 10000 ms.
	if got[0] != float32(10000*16) {
		t.Errorf("first sample = %v, want start of longest segment %v", got[0], float32(10000*16))
	}
	// After the 15 s segment, the remaining 5 s should come from the 12 s segment at 30000 ms.
	if got[15*16000] != float32(30000*16) {
		t.Errorf("sample at 15 s = %v, want start of second-longest segment %v", got[15*16000], float32(30000*16))
	}
}

type stubChunkVAD struct {
	calls int
	maxIn int
}

func (v *stubChunkVAD) Accept(windows []float32) ([]bool, error) {
	v.calls++
	if len(windows) > v.maxIn {
		v.maxIn = len(windows)
	}
	n := len(windows) / liveWindow
	out := make([]bool, n)
	for i := range out {
		out[i] = true
	}
	return out, nil
}

func (v *stubChunkVAD) Close() {}

func TestVoicedWindowsWithVADChunksLargeInput(t *testing.T) {
	// 150 s of audio (> 2 chunks of 60 s).
	samples := make([]float32, 16000*150)
	vad := &stubChunkVAD{}
	got := voicedWindowsWithVAD(samples, vad)
	wantN := len(samples) / liveWindow
	if len(got) != wantN {
		t.Fatalf("len(got) = %d, want %d", len(got), wantN)
	}
	if vad.calls != 3 {
		t.Fatalf("VAD calls = %d, want 3 (60s+60s+30s)", vad.calls)
	}
	if vad.maxIn > vadChunkWindows*liveWindow {
		t.Fatalf("max chunk = %d samples, want <= %d", vad.maxIn, vadChunkWindows*liveWindow)
	}
}

type countingRec struct {
	calls int
	langs []string
}

func (r *countingRec) DecodeBatch(_ int, lang string, pieces [][]float32) ([]decodeResult, error) {
	r.calls++
	r.langs = append(r.langs, lang)
	out := make([]decodeResult, len(pieces))
	for i := range pieces {
		// Return sparse text ("hi") for a 10 s piece.
		out[i] = decodeResult{Text: "hi"}
	}
	return out, nil
}

func TestDecodePiecesSparseRetryOnlyWhenEnabled(t *testing.T) {
	piece := audioPiece{start: 0, end: 16000 * 10, samples: make([]float32, 16000*10)}
	noRetry := &countingRec{}
	if _, err := decodePieces(context.Background(), noRetry, 16000, "", []audioPiece{piece}, len(piece.samples), false, nil); err != nil {
		t.Fatal(err)
	}
	if noRetry.calls != 1 {
		t.Fatalf("SenseVoice (retrySparse=false) called DecodeBatch %d times, want 1", noRetry.calls)
	}
	withRetry := &countingRec{}
	if _, err := decodePieces(context.Background(), withRetry, 16000, "Japanese", []audioPiece{piece}, len(piece.samples), true, nil); err != nil {
		t.Fatal(err)
	}
	if withRetry.calls <= 1 {
		t.Fatalf("Qwen3 (retrySparse=true) called DecodeBatch %d times, want recursive retry", withRetry.calls)
	}
	for i, got := range withRetry.langs {
		if got != "Japanese" {
			t.Fatalf("call %d got language %q, want Japanese", i, got)
		}
	}
}
