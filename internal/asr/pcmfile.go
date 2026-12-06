package asr

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"sort"

	"ottr/internal/asr/native"
)

const pcmFileChunkSamples = 16384 // 64 KB per streaming read/write chunk

// writePCMFloat32File decodes mediaPath to 16 kHz mono float32 samples and
// streams them to a temporary raw little-endian float32 file, keeping
// main-process memory O(1) regardless of recording duration.
func writePCMFloat32File(ctx context.Context, mediaPath string) (string, int64, error) {
	f, err := os.CreateTemp("", "ottr-pcm-*.f32")
	if err != nil {
		return "", 0, fmt.Errorf("create temp pcm file: %w", err)
	}
	path := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(path)
	}

	bw := bufio.NewWriterSize(f, pcmFileChunkSamples*4)
	raw := make([]byte, pcmFileChunkSamples*4)
	var total int64

	err = decodePCM(ctx, mediaPath, func(chunk []float32) error {
		for off := 0; off < len(chunk); {
			n := min(len(chunk)-off, pcmFileChunkSamples)
			for i := 0; i < n; i++ {
				binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(chunk[off+i]))
			}
			if _, werr := bw.Write(raw[:n*4]); werr != nil {
				return werr
			}
			off += n
			total += int64(n)
		}
		return nil
	})
	if err != nil {
		cleanup()
		return "", 0, err
	}
	if err := bw.Flush(); err != nil {
		cleanup()
		return "", 0, fmt.Errorf("flush temp pcm file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", 0, fmt.Errorf("close temp pcm file: %w", err)
	}
	return path, total, nil
}

// streamPCMFloat32File reads a raw little-endian float32 file in bounded chunks
// and passes each chunk to onChunk.
func streamPCMFloat32File(ctx context.Context, path string, onChunk func([]float32) error) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open temp pcm file: %w", err)
	}
	defer f.Close()

	raw := make([]byte, pcmFileChunkSamples*4)
	floats := make([]float32, pcmFileChunkSamples)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(f, raw)
		if err == io.EOF {
			return nil
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return fmt.Errorf("read temp pcm file: %w", err)
		}
		count := n / 4
		if count > 0 {
			for i := 0; i < count; i++ {
				floats[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
			}
			if cbErr := onChunk(floats[:count]); cbErr != nil {
				return cbErr
			}
		}
		if err == io.ErrUnexpectedEOF {
			return nil
		}
	}
}

// readPCMFloat32File loads an entire raw little-endian float32 file into memory.
// Used inside the ephemeral diarization worker process so the main UI process
// never allocates or pipes full-recording PCM.
func readPCMFloat32File(path string) ([]float32, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open pcm file: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat pcm file: %w", err)
	}
	size := info.Size()
	if size == 0 {
		return nil, nil
	}
	if size%4 != 0 {
		return nil, fmt.Errorf("invalid pcm file size %d", size)
	}
	total := int(size / 4)
	out := make([]float32, total)
	raw := make([]byte, min(total, pcmFileChunkSamples)*4)
	for off := 0; off < total; {
		n := min(total-off, len(raw)/4)
		if _, err := io.ReadFull(f, raw[:n*4]); err != nil {
			return nil, fmt.Errorf("read pcm file: %w", err)
		}
		for i := 0; i < n; i++ {
			out[off+i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
		}
		off += n
	}
	return out, nil
}

// collectSpeakerAudioFromFile reads only the longest turns for speaker up to
// maxSpeakerEmbedSamples (20 s = 1.28 MB) using random-access ReadAt instead of
// holding the entire recording's PCM in memory.
func collectSpeakerAudioFromFile(f *os.File, totalSamples int64, ranges []native.SpeakerSegment, speaker int) ([]float32, error) {
	type segSlice struct{ start, end int64 }
	var segs []segSlice
	for _, r := range ranges {
		if r.Speaker != speaker {
			continue
		}
		start := max(int64(0), r.StartMs*16)
		end := min(totalSamples, r.EndMs*16)
		if start < end {
			segs = append(segs, segSlice{start: start, end: end})
		}
	}
	if len(segs) == 0 {
		return nil, nil
	}
	sort.SliceStable(segs, func(i, j int) bool {
		return (segs[i].end - segs[i].start) > (segs[j].end - segs[j].start)
	})

	capSamples := int(min(totalSamples, int64(maxSpeakerEmbedSamples)))
	audio := make([]float32, 0, capSamples)
	raw := make([]byte, pcmFileChunkSamples*4)
	for _, seg := range segs {
		rem := maxSpeakerEmbedSamples - len(audio)
		if rem <= 0 {
			break
		}
		take := min(int64(rem), seg.end-seg.start)
		pos := seg.start
		for take > 0 {
			n := int(min(take, int64(pcmFileChunkSamples)))
			if _, err := f.ReadAt(raw[:n*4], pos*4); err != nil {
				return nil, fmt.Errorf("read speaker audio at sample %d: %w", pos, err)
			}
			for i := 0; i < n; i++ {
				audio = append(audio, math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:])))
			}
			pos += int64(n)
			take -= int64(n)
		}
	}
	return audio, nil
}
