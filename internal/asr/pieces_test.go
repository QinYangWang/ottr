package asr

import "testing"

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
