package asr

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"ottr/internal/models"
)

// recognizeWav runs a WAV file through the selected offline model family.
func recognizeWav(ctx context.Context, mdl models.ASRModel, wavPath string) ([]Segment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	samples, rate, err := readWav(wavPath)
	if err != nil {
		return nil, err
	}
	if rate <= 0 {
		return nil, fmt.Errorf("read %s: no sample rate", wavPath)
	}
	pool := &recognizers{}
	defer pool.release()
	return recognizeOffline(ctx, pool, mdl, samples, rate, "", nil)
}

// recognizeOffline uses the selected model family's offline recognizer, borrowed
// from the service's pool so that a live transcript and the full pass over the
// same recording share one load. done, when set, hears the share of the audio
// read after each chunk, so a window can say how far recognition has come.
func recognizeOffline(ctx context.Context, pool *recognizers, mdl models.ASRModel, samples []float32, rate int, vad string, done func(float64)) ([]Segment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rec, give, err := pool.borrow(mdl)
	if err != nil {
		return nil, fmt.Errorf("sherpa-onnx could not load the offline model in %s: %w", mdl.Dir, err)
	}
	defer give()
	// Pieces cut at pauses (pieces.go); a file not at 16 kHz, which the
	// voice detector does not take, in 30 s ones as before.
	var spans []span
	var voiced []bool
	if rate == 16000 {
		voiced = voicedWindows(samples, vad)
		spans = pieces(voiced, len(samples))
	} else {
		for start := 0; start < len(samples); start += rate * 30 {
			spans = append(spans, span{start, min(start+rate*30, len(samples))})
		}
	}
	var segments []Segment
	for len(spans) > 0 {
		p := spans[0]
		spans = spans[1:]
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start, end := p.start, p.end
		stream := rec.Stream()
		if stream == nil {
			return nil, fmt.Errorf("sherpa-onnx could not open an offline recognition stream")
		}
		stream.Accept(rate, samples[start:end])
		stream.Decode()
		text, tokens, timestamps := stream.Result()
		stream.Destroy()
		// Qwen3 ASR now and then answers a whole piece of speech with a
		// word or two of something else ("提纲"): a long piece with less
		// than a letter a second is split at its quietest moment and its
		// halves decoded again, which read it in full.
		if seconds := float64(end-start) / float64(rate); seconds >= 6 && float64(letters(text)) < seconds {
			third := (end - start) / 3
			mid := -1
			if voiced != nil {
				mid = quietest(voiced, (start+third)/liveWindow, (end-third)/liveWindow)
			}
			if mid <= start || mid >= end {
				mid = (start + end) / 2
			}
			spans = append([]span{{start, mid}, {mid, end}}, spans...)
			continue
		}
		offset := float64(start) / float64(rate)
		if len(tokens) == 0 {
			text = strings.TrimSpace(text)
			if text != "" {
				segments = append(segments, Segment{
					StartMs: int64(offset * 1000), EndMs: int64(float64(end) / float64(rate) * 1000), Text: text,
				})
			}
			if done != nil {
				done(float64(end) / float64(len(samples)))
			}
			continue
		}
		timed := timedTokens(tokens, timestamps)
		if !timed {
			// Spread over the piece's voice, not its pauses.
			seconds, clock := float64(end-start)/float64(rate), func(t float64) float64 { return t }
			if voiced != nil {
				clock = voicedClock(voiced, p)
				seconds = 0
				for i := start / liveWindow; i*liveWindow < end && i < len(voiced); i++ {
					if voiced[i] {
						seconds += float64(liveWindow) / 16000
					}
				}
			}
			timestamps = spreadTokens(tokens, seconds)
			for i := range timestamps {
				timestamps[i] = clock(timestamps[i])
			}
		}
		for i := range timestamps {
			timestamps[i] += offset
		}
		segments = append(segments, groupTokens(tokens, timestamps, 2000, timed)...)
		if done != nil {
			done(float64(end) / float64(len(samples)))
		}
	}
	if done != nil {
		done(1)
	}
	segments = mergeShortSegments(segments, 12000) // only artifacts at chunk edges
	for i := range segments {
		segments[i].Idx = i + 1
	}
	return segments, nil
}

// readWav reads a 16 kHz mono 16-bit WAV file into float samples, and says what
// rate they are at in case the file is not 16 kHz.
//
// The file's bytes are not held: an hour of 16 kHz mono is 115 MB as a WAV and
// 230 MB as float samples, and a transcription of a long recording used to keep
// both. The header is read first, then the sound is decoded block by block
// straight into the samples the recognizer takes.
func readWav(path string) ([]float32, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	r := bufio.NewReaderSize(file, 64<<10)

	head := make([]byte, 12)
	if _, err := io.ReadFull(r, head); err != nil || string(head[0:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return nil, 0, fmt.Errorf("%s is not a WAV file", path)
	}
	var rate, channels, bits int
	var dataLen int64 = -1
	header := make([]byte, 8)
	for {
		if _, err := io.ReadFull(r, header); err != nil {
			break // no data chunk: the file holds no sound
		}
		id := string(header[0:4])
		size := int64(binary.LittleEndian.Uint32(header[4:]))
		switch id {
		case "fmt ":
			format := make([]byte, min(size, 40))
			if _, err := io.ReadFull(r, format); err != nil {
				return nil, 0, fmt.Errorf("%s has a truncated header", path)
			}
			if len(format) < 16 {
				return nil, 0, fmt.Errorf("%s has a truncated header", path)
			}
			channels = int(binary.LittleEndian.Uint16(format[2:]))
			rate = int(binary.LittleEndian.Uint32(format[4:]))
			bits = int(binary.LittleEndian.Uint16(format[14:]))
			if skip := size - int64(len(format)); skip > 0 {
				if _, err := io.CopyN(io.Discard, r, skip); err != nil {
					return nil, 0, err
				}
			}
		case "data":
			dataLen = size
			goto decode
		default:
			if _, err := io.CopyN(io.Discard, r, size); err != nil {
				return nil, 0, err
			}
		}
		if size%2 == 1 { // chunks are word aligned
			if _, err := io.CopyN(io.Discard, r, 1); err != nil {
				return nil, 0, err
			}
		}
	}
	return nil, 0, fmt.Errorf("%s has no sound", path)

decode:
	if rate == 0 || channels == 0 {
		return nil, 0, fmt.Errorf("%s has no audio format chunk", path)
	}
	if bits != 16 {
		return nil, 0, fmt.Errorf("%s is %d-bit; only 16-bit PCM is read", path, bits)
	}
	if dataLen < 0 {
		return nil, 0, fmt.Errorf("%s has no data chunk", path)
	}
	frames := int(dataLen) / 2 / channels
	out := make([]float32, frames)
	block := make([]byte, 64<<10)
	blockFrames := len(block) / 2 / channels
	for i := 0; i < frames; {
		count := min(blockFrames, frames-i)
		need := count * channels * 2
		if _, err := io.ReadFull(r, block[:need]); err != nil {
			if err == io.ErrUnexpectedEOF || err == io.EOF {
				break // a file cut short yields the sound it has
			}
			return nil, 0, err
		}
		for f := 0; f < count; f++ {
			var sum int32
			for ch := 0; ch < channels; ch++ {
				at := (f*channels + ch) * 2
				sum += int32(int16(binary.LittleEndian.Uint16(block[at:])))
			}
			out[i+f] = float32(sum) / float32(channels) / 32768
		}
		i += count
	}
	return out, rate, nil
}

// GroupTokens splits token sequences with timestamps into clean subtitle segments.
func GroupTokens(tokens []string, timestamps []float64) []Segment {
	return groupTokens(tokens, timestamps, 2000, true)
}

// groupTokens cuts a line at a sentence's end, at a pause between tokens when
// they are timed, and where it grows wider than a subtitle row, as a live line
// is cut (clauseCut): after a comma, between words, or at the widest gap. It
// was 25 tokens, which for a model whose tokens are words (Qwen3 ASR) let a
// line run to 64 Japanese characters.
func groupTokens(tokens []string, timestamps []float64, shortGapMs int64, timed bool) []Segment {
	if len(tokens) == 0 {
		return nil
	}
	if len(timestamps) != len(tokens) {
		// Fallback if timestamps are missing: synthesize estimated spacing
		timestamps = make([]float64, len(tokens))
		for i := range timestamps {
			timestamps[i] = float64(i) * 0.2
		}
	}

	var segments []Segment
	var cur []piece
	curStart := timestamps[0]
	prevTime := timestamps[0]

	flush := func(endTime float64) {
		if len(cur) == 0 {
			return
		}
		text := tidy(joinPieces(cur))
		if text != "" {
			if endTime <= curStart {
				endTime = curStart + 0.3
			}
			segments = append(segments, Segment{
				Idx:     len(segments) + 1,
				StartMs: int64(curStart * 1000),
				EndMs:   int64(endTime * 1000),
				Text:    text,
			})
		}
		cur = nil
	}

	for i, tok := range tokens {
		t := timestamps[i]
		if timed && len(cur) > 0 && (t-prevTime) > 0.75 {
			flush(prevTime + 0.25)
			curStart = t
		}
		cur = append(cur, piece{text: tok, at: t})
		prevTime = t
		if strings.ContainsAny(tok, "。！？!?") {
			flush(t + 0.2)
			if i+1 < len(timestamps) {
				curStart = timestamps[i+1]
			}
			continue
		}
		if n := clauseCut(cur); n > 0 {
			rest := slices.Clone(cur[n:])
			cur = cur[:n]
			flush(rest[0].at)
			cur, curStart = rest, rest[0].at
		}
	}
	flush(prevTime + 0.3)
	return normalizeSegments(mergeShortSegments(segments, shortGapMs))
}

// timedTokens reports whether a recognizer gave its tokens times: Qwen3 ASR
// gives every one 0.
func timedTokens(tokens []string, timestamps []float64) bool {
	if len(timestamps) != len(tokens) {
		return false
	}
	for _, at := range timestamps {
		if at != timestamps[0] {
			return true
		}
	}
	return len(tokens) < 2
}

// spreadTokens gives untimed tokens times across a piece of audio seconds
// long, in proportion to the letters before each.
//
// shortcut: the times know nothing of where the speech is in the piece, so a
// line's times are only near; use the voice detector's stretches when an
// untimed model's transcript has to follow the picture closely.
func spreadTokens(tokens []string, seconds float64) []float64 {
	total := 0
	for _, t := range tokens {
		total += letters(t)
	}
	out := make([]float64, len(tokens))
	before := 0
	for i, t := range tokens {
		if total > 0 {
			out[i] = seconds * float64(before) / float64(total)
		} else {
			out[i] = seconds * float64(i) / float64(len(tokens))
		}
		before += letters(t)
	}
	return out
}

func normalizeSegments(segments []Segment) []Segment {
	for i := range segments {
		if i > 0 && segments[i].StartMs < segments[i-1].EndMs {
			segments[i].StartMs = segments[i-1].EndMs
		}
		if segments[i].EndMs <= segments[i].StartMs {
			segments[i].EndMs = segments[i].StartMs + 200
		}
	}
	return segments
}

// mergeShortSegments keeps isolated characters and other tiny fragments out
// of their own rows. Sentence punctuation and genuinely long pauses stay hard
// boundaries; the larger offline gap joins artifacts at chunk edges.
func mergeShortSegments(segments []Segment, maxGapMs int64) []Segment {
	if len(segments) < 2 {
		return segments
	}
	out := make([]Segment, 0, len(segments))
	for _, seg := range segments {
		if len(out) > 0 {
			prev := &out[len(out)-1]
			gap := seg.StartMs - prev.EndMs
			short := utf8.RuneCountInString(prev.Text) < 4 || utf8.RuneCountInString(seg.Text) < 4
			fits := cells(prev.Text+seg.Text) <= liveMaxWidth
			if gap >= 0 && gap <= maxGapMs && short && fits && !strings.ContainsAny(prev.Text, "。！？!?") {
				prev.Text += seg.Text
				prev.EndMs = seg.EndMs
				continue
			}
		}
		out = append(out, seg)
	}
	return out
}
