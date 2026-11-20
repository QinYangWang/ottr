package asr

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/egoist/mygo/audio"

	// The formats a recording or an import can carry. AAC is go-aac, LGPL 2.1
	// or later, unlike the rest of MyGo; docs/README.md records that.
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"

	"ottr/internal/tools"
)

// ExtractWav converts a media file's audio stream to 16 kHz mono 16-bit WAV PCM
// at wavPath, which is what the recognizer takes.
//
// It decodes in Go: an mp4/m4a/mp3/wav/flac/ogg file needs no program at all.
// The formats Go cannot open — mkv and webm imports — still fall back to
// FFmpeg, and to a clear error when it is not installed.
func ExtractWav(ctx context.Context, mediaPath, wavPath string) error {
	if err := decodeWav(ctx, mediaPath, wavPath); err == nil {
		return nil
	} else if !errors.Is(err, errUnsupportedFormat) {
		return err
	}
	return extractWithFFmpeg(ctx, mediaPath, wavPath)
}

// errUnsupportedFormat says the containers Go decodes do not include this one.
var errUnsupportedFormat = errors.New("asr: this container needs another decoder")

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
	out, err := os.Create(wavPath)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := writeWavHeader(out); err != nil {
		return err
	}

	convert := NewConverter(decoder.SampleRate(), decoder.Channels())
	raw := make([]float32, 16384)
	var written int64
	write := func(samples []float32) error {
		if len(samples) == 0 {
			return nil
		}
		pcm := make([]byte, len(samples)*2)
		for i, v := range samples {
			s := int16(max(-1, min(1, v)) * 32767)
			binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
		}
		n, err := out.Write(pcm)
		written += int64(n)
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := decoder.Read(raw)
		if n > 0 {
			if werr := write(convert.Feed(raw[:n])); werr != nil {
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
	if err := write(convert.Flush()); err != nil {
		return err
	}
	return finishWavHeader(out, written)
}

// writeWavHeader leaves room for the sizes, which only the end knows.
func writeWavHeader(w io.WriteSeeker) error {
	header := make([]byte, 44)
	copy(header[0:], "RIFF")
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)      // fmt chunk size
	binary.LittleEndian.PutUint16(header[20:], 1)       // PCM
	binary.LittleEndian.PutUint16(header[22:], 1)       // mono
	binary.LittleEndian.PutUint32(header[24:], 16000)   // samples a second
	binary.LittleEndian.PutUint32(header[28:], 32000)   // bytes a second
	binary.LittleEndian.PutUint16(header[32:], 2)       // bytes a frame
	binary.LittleEndian.PutUint16(header[34:], 16)      // bits a sample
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

// extractWithFFmpeg is the fallback for a container Go does not decode.
//
// shortcut: FFmpeg never reports its position, so the job's progress stays
// coarse; the system decoder replaces this when it lands.
func extractWithFFmpeg(ctx context.Context, mediaPath, wavPath string) error {
	ffmpeg, err := tools.FFmpeg()
	if err != nil {
		return fmt.Errorf("asr: %w", err)
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-y", "-i", mediaPath,
		"-vn", "-acodec", "pcm_s16le", "-ar", "16000", "-ac", "1", wavPath)
	hideWindowProc(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("audio extraction failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
