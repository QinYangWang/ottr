package asr

import (
	"slices"

	"ottr/internal/asr/native"
)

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
	return quietestAt(voiced, 0, lo, hi)
}

func quietestAt(voiced []bool, base, lo, hi int) int {
	best, bestLen, run := -1, 0, 0
	for i := max(lo, base); i < hi && i-base < len(voiced); i++ {
		if voiced[i-base] {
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
	return voicedClockAt(voiced, 0, p)
}

func voicedClockAt(voiced []bool, base int, p span) func(float64) float64 {
	var on []int // the voiced windows of the piece, as offsets in it
	for i := max(p.start/liveWindow, base); i*liveWindow < p.end && i-base < len(voiced); i++ {
		if voiced[i-base] {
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

// audioPiece is one speech stretch ready for offline recognition, carrying only
// its own samples and voice flags so long recordings never hold the full file.
type audioPiece struct {
	start   int
	end     int
	samples []float32
	voiced  []bool
	winBase int
}

// pieceCutter cuts a 16 kHz mono stream into audioPieces using the same pause
// and length rules as voicedWindows + pieces, holding at most one open piece in
// memory (~1 MB) regardless of total recording length.
type pieceCutter struct {
	vad     *native.VAD
	winIdx  int
	total   int
	winBuf  [liveWindow]float32
	winLen  int
	tail    []float32
	from    int
	last    int
	buf     []float32
	voiced  []bool
	winBase int
}

func newPieceCutter(vadPath string) *pieceCutter {
	c := &pieceCutter{from: -1, last: -1}
	if vadPath != "" {
		if v, err := native.NewVAD(vadPath, 0.6, 2*liveWindow/16000.0, liveWindow/16000.0, liveWindow); err == nil {
			c.vad = v
		}
	}
	return c
}

func (c *pieceCutter) close() {
	if c.vad != nil {
		c.vad.Destroy()
		c.vad = nil
	}
}

func (c *pieceCutter) feed(samples []float32, emit func(audioPiece) error) error {
	c.total += len(samples)
	for len(samples) > 0 {
		take := min(liveWindow-c.winLen, len(samples))
		copy(c.winBuf[c.winLen:], samples[:take])
		c.winLen += take
		samples = samples[take:]
		if c.winLen < liveWindow {
			break
		}
		c.winLen = 0
		if err := c.pushWindow(c.winBuf[:], emit); err != nil {
			return err
		}
	}
	return nil
}

func (c *pieceCutter) pushWindow(w []float32, emit func(audioPiece) error) error {
	i := c.winIdx
	c.winIdx++
	at := i * liveWindow

	var v bool
	if c.vad != nil {
		c.vad.Accept(w)
		v = c.vad.Speech()
	} else {
		v = !silent(w)
	}

	if c.from >= 0 && !v && at-(c.last+1)*liveWindow >= pieceGap {
		end := (c.last+1)*liveWindow + piecePad
		if end-c.from > len(c.buf) {
			end = c.from + len(c.buf)
		}
		p := audioPiece{
			start:   c.from,
			end:     end,
			samples: slices.Clone(c.buf[:end-c.from]),
			voiced:  slices.Clone(c.voiced),
			winBase: c.winBase,
		}
		c.keepTail(c.buf)
		c.from = -1
		c.buf = c.buf[:0]
		c.voiced = c.voiced[:0]
		if err := emit(p); err != nil {
			return err
		}
	}

	if !v {
		if c.from >= 0 {
			c.buf = append(c.buf, w...)
			c.voiced = append(c.voiced, false)
		} else {
			c.appendTail(w)
		}
		return nil
	}

	if c.from < 0 {
		c.from = max(0, at-piecePad)
		c.last = i
		need := at - c.from
		if need > len(c.tail) {
			need = len(c.tail)
		}
		c.buf = append(c.buf[:0], c.tail[len(c.tail)-need:]...)
		c.buf = append(c.buf, w...)
		c.winBase = c.from / liveWindow
		c.voiced = c.voiced[:0]
		for k := c.winBase; k < i; k++ {
			c.voiced = append(c.voiced, false)
		}
		c.voiced = append(c.voiced, true)
		return nil
	}

	c.buf = append(c.buf, w...)
	c.voiced = append(c.voiced, true)
	if at+liveWindow-c.from > pieceLongest {
		cut := quietestAt(c.voiced, c.winBase, (c.from+pieceLongest/2)/liveWindow, i)
		if cut < 0 {
			cut = at
		}
		cutLen := cut - c.from
		p := audioPiece{
			start:   c.from,
			end:     cut,
			samples: slices.Clone(c.buf[:cutLen]),
			voiced:  slices.Clone(c.voiced),
			winBase: c.winBase,
		}
		rem := copy(c.buf, c.buf[cutLen:])
		c.buf = c.buf[:rem]
		newBase := cut / liveWindow
		if drop := newBase - c.winBase; drop > 0 {
			if drop < len(c.voiced) {
				c.voiced = append(c.voiced[:0], c.voiced[drop:]...)
			} else {
				c.voiced = c.voiced[:0]
			}
		}
		c.winBase = newBase
		c.from = cut
		if err := emit(p); err != nil {
			return err
		}
	}
	c.last = i
	return nil
}

func (c *pieceCutter) flush(emit func(audioPiece) error) error {
	if c.from < 0 {
		return nil
	}
	if c.winLen > 0 {
		c.buf = append(c.buf, c.winBuf[:c.winLen]...)
		c.winLen = 0
	}
	end := min(c.total, (c.last+1)*liveWindow+piecePad)
	if end-c.from > len(c.buf) {
		end = c.from + len(c.buf)
	}
	p := audioPiece{
		start:   c.from,
		end:     end,
		samples: slices.Clone(c.buf[:end-c.from]),
		voiced:  slices.Clone(c.voiced),
		winBase: c.winBase,
	}
	c.from = -1
	c.buf = c.buf[:0]
	c.voiced = c.voiced[:0]
	return emit(p)
}

func (c *pieceCutter) appendTail(w []float32) {
	c.tail = append(c.tail, w...)
	if len(c.tail) > piecePad {
		drop := len(c.tail) - piecePad
		copy(c.tail, c.tail[drop:])
		c.tail = c.tail[:piecePad]
	}
}

func (c *pieceCutter) keepTail(src []float32) {
	keep := min(len(src), piecePad)
	if cap(c.tail) < keep {
		c.tail = make([]float32, keep)
	}
	c.tail = c.tail[:keep]
	copy(c.tail, src[len(src)-keep:])
}
