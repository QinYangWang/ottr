package asr

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/audio"

	"ottr/internal/media"

	// The formats a recording or an import can carry. AAC is go-aac, LGPL 2.1
	// or later, unlike the rest of MyGo; docs/README.md records that.
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// ExtractWav converts a media file's audio stream to 16 kHz mono 16-bit WAV PCM
// at wavPath, which is what the recognizer takes.
//
// It decodes in Go and runs nothing: mp4, m4a, mp3, wav, flac and ogg. What the
// Go decoders refuse goes to the system's own (media.DecodeAudio, Media
// Foundation on Windows): HE-AAC above all, the AAC of much downloaded video,
// which go-aac does not decode and the player played all along.
//
// shortcut: off Windows there is no system decoder here, so MKV, WebM and
// HE-AAC are refused with what to do about it rather than decoded by another
// program. Add the platform's decoder (AVFoundation, GStreamer) when an import
// like that turns up there.
func ExtractWav(ctx context.Context, mediaPath, wavPath string) error {
	goErr := decodeWav(ctx, mediaPath, wavPath)
	if !errors.Is(goErr, errUnsupportedFormat) {
		return goErr
	}
	sysErr := decodeSystemWav(ctx, mediaPath, wavPath)
	if sysErr == nil || ctx.Err() != nil {
		return sysErr
	}
	name := filepath.Base(mediaPath)
	switch ext := strings.ToLower(filepath.Ext(mediaPath)); {
	case !errors.Is(sysErr, media.ErrUnsupported):
		return fmt.Errorf("asr: the sound of %s cannot be decoded (%v; Windows: %v); converting its audio to AAC-LC or MP3 would work", name, goErr, sysErr)
	case ext == ".mp4" || ext == ".m4a" || ext == ".mov":
		return fmt.Errorf("asr: the sound of %s cannot be decoded here (%v); converting its audio to AAC-LC or MP3 would work", name, goErr)
	default:
		return fmt.Errorf("asr: %s needs converting to MP4 or M4A before it can be transcribed", ext)
	}
}

// errUnsupportedFormat says the Go decoders do not read this file's sound: its
// container, or its codec (HE-AAC).
var errUnsupportedFormat = errors.New("this sound has no Go decoder")

// ExtractWaveform decodes mediaPath in-process and computes a normalized
// amplitude envelope with exactly buckets entries in [0, 1] for timeline
// rendering.
func ExtractWaveform(ctx context.Context, mediaPath string, buckets int) ([]float32, error) {
	if buckets <= 0 {
		buckets = 160
	}
	// Accumulate RMS energy in 20 ms frames (320 samples at 16 kHz) so even a
	// multi-hour recording uses negligible memory before downsampling.
	const frameSize = 320
	var frames []float32
	var sumSq float64
	count := 0
	err := decodePCM(ctx, mediaPath, func(samples []float32) error {
		for _, s := range samples {
			v := float64(s)
			sumSq += v * v
			count++
			if count >= frameSize {
				frames = append(frames, float32(math.Sqrt(sumSq/float64(count))))
				sumSq, count = 0, 0
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if count > 0 {
		frames = append(frames, float32(math.Sqrt(sumSq/float64(count))))
	}
	if len(frames) == 0 {
		return nil, errors.New("asr: no audio samples decoded")
	}
	return resampleWaveform(frames, buckets), nil
}

func resampleWaveform(frames []float32, buckets int) []float32 {
	out := make([]float32, buckets)
	n := len(frames)
	var peak float32
	for i := 0; i < buckets; i++ {
		start := i * n / buckets
		end := (i + 1) * n / buckets
		if end <= start {
			end = min(start+1, n)
		}
		var mx float32
		for j := start; j < end; j++ {
			if frames[j] > mx {
				mx = frames[j]
			}
		}
		out[i] = mx
		if mx > peak {
			peak = mx
		}
	}
	if peak <= 0 {
		return out
	}
	for i, v := range out {
		// Gentle sqrt compression makes quiet speech clearly visible alongside loud peaks.
		norm := float32(math.Sqrt(float64(v / peak)))
		out[i] = min(1, max(0.06, norm))
	}
	return out
}

// decodePCM streams a media file's audio as 16 kHz mono float32 chunks straight
// into emit, with no temporary WAV file and no full-file buffer.
func decodePCM(ctx context.Context, mediaPath string, emit func([]float32) error) error {
	goErr := decodeGoPCM(ctx, mediaPath, emit)
	if !errors.Is(goErr, errUnsupportedFormat) {
		return goErr
	}
	sysErr := decodeSystemPCM(ctx, mediaPath, emit)
	if sysErr == nil || ctx.Err() != nil {
		return sysErr
	}
	name := filepath.Base(mediaPath)
	switch ext := strings.ToLower(filepath.Ext(mediaPath)); {
	case !errors.Is(sysErr, media.ErrUnsupported):
		return fmt.Errorf("asr: the sound of %s cannot be decoded (%v; Windows: %v); converting its audio to AAC-LC or MP3 would work", name, goErr, sysErr)
	case ext == ".mp4" || ext == ".m4a" || ext == ".mov":
		return fmt.Errorf("asr: the sound of %s cannot be decoded here (%v); converting its audio to AAC-LC or MP3 would work", name, goErr)
	default:
		return fmt.Errorf("asr: %s needs converting to MP4 or M4A before it can be transcribed", ext)
	}
}

// decodeGoPCM streams the file's sound through the Go decoders and the 16 kHz
// mono converter.
func decodeGoPCM(ctx context.Context, mediaPath string, emit func([]float32) error) error {
	file, err := os.Open(mediaPath)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder, _, err := audio.NewDecoder(file)
	if err != nil {
		return fmt.Errorf("%w: %v", errUnsupportedFormat, err)
	}
	convert := NewConverter(decoder.SampleRate(), decoder.Channels())
	raw := make([]float32, 16384)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := decoder.Read(raw)
		if n > 0 {
			if out := convert.Feed(raw[:n]); len(out) > 0 {
				if werr := emit(out); werr != nil {
					return werr
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("asr: reading %s: %w", mediaPath, err)
		}
	}
	if tail := convert.Flush(); len(tail) > 0 {
		return emit(tail)
	}
	return nil
}

// decodeSystemPCM is decodeGoPCM through the system's decoders.
func decodeSystemPCM(ctx context.Context, mediaPath string, emit func([]float32) error) error {
	var convert *Converter
	err := media.DecodeAudio(ctx, mediaPath, func(samples []float32, rate, channels int) error {
		if convert == nil {
			convert = NewConverter(rate, channels)
		}
		if out := convert.Feed(samples); len(out) > 0 {
			return emit(out)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if convert == nil {
		return fmt.Errorf("asr: %s has no sound", filepath.Base(mediaPath))
	}
	if tail := convert.Flush(); len(tail) > 0 {
		return emit(tail)
	}
	return nil
}

// decodeWav streams the file's sound through the Go decoders and the 16 kHz
// mono converter, writing the WAV as it goes.
func decodeWav(ctx context.Context, mediaPath, wavPath string) error {
	return writePCMToWav(wavPath, func(emit func([]float32) error) error {
		return decodeGoPCM(ctx, mediaPath, emit)
	})
}

// decodeSystemWav is decodeWav through the system's decoders.
func decodeSystemWav(ctx context.Context, mediaPath, wavPath string) error {
	return writePCMToWav(wavPath, func(emit func([]float32) error) error {
		return decodeSystemPCM(ctx, mediaPath, emit)
	})
}

func writePCMToWav(wavPath string, stream func(func([]float32) error) error) error {
	var out *wavFile
	err := stream(func(samples []float32) error {
		if out == nil {
			var cerr error
			out, cerr = createWav(wavPath)
			if cerr != nil {
				return cerr
			}
		}
		return out.write(samples)
	})
	if out == nil {
		if err != nil {
			return err
		}
		out, err = createWav(wavPath)
		if err != nil {
			return err
		}
	}
	defer out.f.Close()
	if err != nil {
		return err
	}
	return out.finish()
}

// wavFile is a 16 kHz mono 16-bit WAV being written, its sizes filled in at
// the end.
type wavFile struct {
	f       *os.File
	written int64
	pcm     []byte
}

func createWav(path string) (*wavFile, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if err := writeWavHeader(f); err != nil {
		f.Close()
		return nil, err
	}
	return &wavFile{f: f}, nil
}

func (w *wavFile) write(samples []float32) error {
	if len(samples) == 0 {
		return nil
	}
	need := len(samples) * 2
	if cap(w.pcm) < need {
		w.pcm = make([]byte, need)
	}
	pcm := w.pcm[:need]
	for i, v := range samples {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(max(-1, min(1, v))*32767)))
	}
	n, err := w.f.Write(pcm)
	w.written += int64(n)
	return err
}

func (w *wavFile) finish() error { return finishWavHeader(w.f, w.written) }

// writeWavHeader leaves room for the sizes, which only the end knows.
func writeWavHeader(w io.WriteSeeker) error {
	header := make([]byte, 44)
	copy(header[0:], "RIFF")
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)    // fmt chunk size
	binary.LittleEndian.PutUint16(header[20:], 1)     // PCM
	binary.LittleEndian.PutUint16(header[22:], 1)     // mono
	binary.LittleEndian.PutUint32(header[24:], 16000) // samples a second
	binary.LittleEndian.PutUint32(header[28:], 32000) // bytes a second
	binary.LittleEndian.PutUint16(header[32:], 2)     // bytes a frame
	binary.LittleEndian.PutUint16(header[34:], 16)    // bits a sample
	copy(header[36:], "data")
	_, err := w.Write(header)
	return err
}

func finishWavHeader(w io.WriteSeeker, dataLen int64) error {
	size := make([]byte, 4)
	binary.LittleEndian.PutUint32(size, uint32(36+dataLen))
	if _, err := w.Seek(4, io.SeekStart); err != nil {
		return err
	}
	if _, err := w.Write(size); err != nil {
		return err
	}
	binary.LittleEndian.PutUint32(size, uint32(dataLen))
	if _, err := w.Seek(40, io.SeekStart); err != nil {
		return err
	}
	_, err := w.Write(size)
	return err
}
