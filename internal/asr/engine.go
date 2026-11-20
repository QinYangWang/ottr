package asr

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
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
	return recognizeOffline(ctx, pool, mdl, samples, rate, nil)
}

// recognizeOffline uses the selected model family's offline recognizer, borrowed
// from the service's pool so that a live transcript and the full pass over the
// same recording share one load. done, when set, hears the share of the audio
// read after each chunk, so a window can say how far recognition has come.
func recognizeOffline(ctx context.Context, pool *recognizers, mdl models.ASRModel, samples []float32, rate int, done func(float64)) ([]Segment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rec, give, err := pool.borrow(mdl)
	if err != nil {
		return nil, fmt.Errorf("sherpa-onnx could not load the offline model in %s: %w", mdl.Dir, err)
	}
	defer give()
	// 30 s keeps the recognizer inside its window while costing a third of the
	// stream setups a 10 s chunk did; fewer boundaries also means fewer words
	// cut in half.
	const chunkSamples = 16000 * 30
	var segments []Segment
	for start := 0; start < len(samples); start += chunkSamples {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := min(start+chunkSamples, len(samples))
		stream := rec.Stream()
		if stream == nil {
			return nil, fmt.Errorf("sherpa-onnx could not open an offline recognition stream")
		}
		stream.Accept(rate, samples[start:end])
		stream.Decode()
		text, tokens, timestamps := stream.Result()
		stream.Destroy()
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
		for i := range timestamps {
			timestamps[i] += offset
		}
		segments = append(segments, GroupTokens(tokens, timestamps)...)
		if done != nil {
			done(float64(end) / float64(len(samples)))
		}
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
	return groupTokens(tokens, timestamps, 2000)
}

func groupTokens(tokens []string, timestamps []float64, shortGapMs int64) []Segment {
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
	var curTokens []string
	curStart := timestamps[0]
	prevTime := timestamps[0]

	flush := func(endTime float64) {
		if len(curTokens) == 0 {
			return
		}
		text := strings.TrimSpace(strings.Join(curTokens, ""))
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
		curTokens = nil
	}

	for i, tok := range tokens {
		t := timestamps[i]
		if len(curTokens) > 0 && (t-prevTime) > 0.75 {
			flush(prevTime + 0.25)
			curStart = t
		}
		curTokens = append(curTokens, tok)
		prevTime = t
		if strings.ContainsAny(tok, "。！？!?") || len(curTokens) >= 25 {
			flush(t + 0.2)
			if i+1 < len(timestamps) {
				curStart = timestamps[i+1]
			}
		}
	}
	flush(prevTime + 0.3)
	return normalizeSegments(mergeShortSegments(segments, shortGapMs))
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
			if gap >= 0 && gap <= maxGapMs && short && !strings.ContainsAny(prev.Text, "。！？!?") {
				prev.Text += seg.Text
				prev.EndMs = seg.EndMs
				continue
			}
		}
		out = append(out, seg)
	}
	return out
}
