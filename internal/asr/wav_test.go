package asr

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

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
			break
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
		if size%2 == 1 {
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
				break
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

// writeTestWav writes seconds of 16 kHz mono 16-bit silence.
func writeTestWav(t *testing.T, seconds int) string {
	t.Helper()
	pcm := make([]byte, 16000*2*seconds)
	header := make([]byte, 44)
	copy(header[0:], "RIFF")
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], 16000)
	binary.LittleEndian.PutUint32(header[28:], 32000)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], uint32(len(pcm)))
	path := filepath.Join(t.TempDir(), "sound.wav")
	if err := os.WriteFile(path, append(header, pcm...), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadWavAllocatesOnlyTheSamples(t *testing.T) {
	const seconds = 60
	path := writeTestWav(t, seconds)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	samples, rate, err := readWav(path)
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	if rate != 16000 || len(samples) != seconds*16000 {
		t.Fatalf("read %d samples at %d Hz", len(samples), rate)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	perSecond := allocated / seconds
	if perSecond > 70_000 {
		t.Fatalf("%d bytes a second of audio, want about 64 kB: the WAV is being held too", perSecond)
	}
}
