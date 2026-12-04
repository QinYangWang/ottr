package asr

import (
	"math"
	"slices"
	"testing"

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
	cases := [][2]int{{1, 2}, {2, 2}, {4, 3}, {8, 6}, {12, 8}, {32, 8}}
	for _, tc := range cases {
		if got := asrThreadsFor(tc[0]); got != tc[1] {
			t.Errorf("asrThreadsFor(%d) = %d, want %d", tc[0], got, tc[1])
		}
	}
	if offlineBatchSize(models.KindSenseVoice) != 4 {
		t.Errorf("SenseVoice batch = %d, want 4", offlineBatchSize(models.KindSenseVoice))
	}
	if offlineBatchSize(models.KindQwen3ASR) != 1 || offlineBatchSize(models.KindFunASRNano) != 1 {
		t.Errorf("LLM decoders must stay at batch 1")
	}
}
