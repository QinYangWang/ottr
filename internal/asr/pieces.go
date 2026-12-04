package asr

import "ottr/internal/asr/native"

// A file is recognized a piece at a time, cut where nobody speaks, as live
// audio is: Silero VAD says where voice is (loudness when its model is not
// installed), a pause of pieceGap ends a piece, and one longer than
// pieceLongest is cut at its longest quiet stretch. Audio without voice is not
// decoded at all.
//
// The pieces were 30 s cut every 30 s. Cutting at pauses splits no word in
// two; a decoder given only speech has no silence or music to loop on (Qwen3
// ASR's "decode collapsed into a repetition loop"); onnxruntime keeps the
// scratch memory of the longest piece it decoded, which a 30 s piece of Qwen3
// ASR made 2 GB; and Qwen3 ASR's untimed words are spread over the voice alone.
const (
	pieceLongest = 16000 * 15
	pieceGap     = 16000 * 2
	piecePad     = 16000 * 3 / 10 // kept around a piece: voice is heard late
)

// span is a stretch of samples, start inclusive, end exclusive.
type span struct{ start, end int }

// voicedWindows says, for each liveWindow of 16 kHz samples, whether it holds
// voice: Silero VAD's answer when vadPath is its model, else loudness.
func voicedWindows(samples []float32, vadPath string) []bool {
	out := make([]bool, len(samples)/liveWindow)
	var vad *native.VAD
	if vadPath != "" {
		if v, err := native.NewVAD(vadPath, 0.6, 2*liveWindow/16000.0, liveWindow/16000.0, liveWindow); err == nil {
			vad = v
			defer vad.Destroy()
		}
	}
	for i := range out {
		w := samples[i*liveWindow : (i+1)*liveWindow]
		if vad != nil {
			vad.Accept(w)
			out[i] = vad.Speech()
		} else {
			out[i] = !silent(w)
		}
	}
	return out
}

// pieces cuts total samples, voiced as voiced says, into the stretches to
// recognize.
func pieces(voiced []bool, total int) []span {
	var out []span
	from := -1 // where the open piece begins, in samples; -1 for none
	last := -1 // the last voiced window in it
	for i, v := range voiced {
		at := i * liveWindow
		if from >= 0 && !v && at-(last+1)*liveWindow >= pieceGap {
			out = append(out, span{from, min(total, (last+1)*liveWindow+piecePad)})
			from = -1
		}
		if !v {
			continue
		}
		if from < 0 {
			from, last = max(0, at-piecePad), i
			continue
		}
		if at+liveWindow-from > pieceLongest {
			// Too long: cut in the middle of its longest quiet stretch past
			// its first half, else here, and go on from the cut.
			cut := quietest(voiced, (from+pieceLongest/2)/liveWindow, i)
			if cut < 0 {
				cut = at
			}
			out = append(out, span{from, cut})
			from = cut
		}
		last = i
	}
	if from >= 0 {
		out = append(out, span{from, min(total, (last+1)*liveWindow+piecePad)})
	}
	return out
}

// quietest is the sample in the middle of the longest run of unvoiced windows
// in voiced[lo:hi], or -1 when every window there is voiced.
func quietest(voiced []bool, lo, hi int) int {
	best, bestLen, run := -1, 0, 0
	for i := max(lo, 0); i < hi && i < len(voiced); i++ {
		if voiced[i] {
			run = 0
			continue
		}
		if run++; run > bestLen {
			best, bestLen = i-run+1, run
		}
	}
	if best < 0 {
		return -1
	}
	return (best + bestLen/2) * liveWindow
}

// voicedClock maps a time counted over a piece's voice alone back onto the
// piece, so that untimed words spread over its voice land where it is spoken.
func voicedClock(voiced []bool, p span) func(float64) float64 {
	var on []int // the voiced windows of the piece, as offsets in it
	for i := p.start / liveWindow; i*liveWindow < p.end && i < len(voiced); i++ {
		if voiced[i] {
			on = append(on, i*liveWindow-p.start)
		}
	}
	return func(t float64) float64 {
		if len(on) == 0 {
			return t
		}
		k := min(int(t*16000)/liveWindow, len(on)-1)
		within := t*16000 - float64(k*liveWindow)
		return (float64(max(on[k], 0)) + within) / 16000
	}
}
