package asr

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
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

// decodeWav streams the file's sound through the Go decoders and the 16 kHz
// mono converter, writing the WAV as it goes.
func decodeWav(ctx context.Context, mediaPath, wavPath string) error {
	file, err := os.Open(mediaPath)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder, _, err := audio.NewDecoder(file)
	if err != nil {
		return fmt.Errorf("%w: %v", errUnsupportedFormat, err)
	}
	out, err := createWav(wavPath)
	if err != nil {
		return err
	}
	defer out.f.Close()

	convert := NewConverter(decoder.SampleRate(), decoder.Channels())
	raw := make([]float32, 16384)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := decoder.Read(raw)
		if n > 0 {
			if werr := out.write(convert.Feed(raw[:n])); werr != nil {
				return werr
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("asr: reading %s: %w", mediaPath, err)
		}
	}
	if err := out.write(convert.Flush()); err != nil {
		return err
	}
	return out.finish()
}

// decodeSystemWav is decodeWav through the system's decoders.
func decodeSystemWav(ctx context.Context, mediaPath, wavPath string) error {
	out, err := createWav(wavPath)
	if err != nil {
		return err
	}
	defer out.f.Close()
	var convert *Converter
	err = media.DecodeAudio(ctx, mediaPath, func(samples []float32, rate, channels int) error {
		if convert == nil {
			convert = NewConverter(rate, channels)
		}
		return out.write(convert.Feed(samples))
	})
	if err != nil {
		return err
	}
	if convert == nil {
		return fmt.Errorf("asr: %s has no sound", filepath.Base(mediaPath))
	}
	if err := out.write(convert.Flush()); err != nil {
		return err
	}
	return out.finish()
}

// wavFile is a 16 kHz mono 16-bit WAV being written, its sizes filled in at
// the end.
type wavFile struct {
	f       *os.File
	written int64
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
	pcm := make([]byte, len(samples)*2)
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
