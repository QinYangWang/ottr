package asr

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ottr/internal/media"
)

// recordM4A writes one second of an H.264/AAC recording with Ottr's own encoder
// and muxer: a sound track to extract, with no FFmpeg anywhere in the test.
func recordM4A(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "speech.mp4")
	w, err := media.NewWriter(path, media.WriterConfig{
		Width: 320, Height: 240, FPS: 30, Bitrate: 800000,
		Audio: true, AudioBitrate: 128000,
	})
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, 320*240*4)
	for i := range bgra {
		bgra[i] = 128
	}
	pcm := make([]float32, 960*2) // 20 ms of 48 kHz stereo
	for i := 0; i < 50; i++ {
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/30, time.Second/30); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < len(pcm)/2; j++ {
			v := float32(0.3 * math.Sin(2*math.Pi*440*float64(i*len(pcm)/2+j)/48000))
			pcm[2*j], pcm[2*j+1] = v, v
		}
		if err := w.WritePCM(pcm, time.Duration(i)*20*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// A recording's sound is extracted in Go: 16 kHz mono 16-bit WAV of the length
// the recording has, with no FFmpeg installed at all.
func TestExtractWavDecodesInGo(t *testing.T) {
	mediaPath := recordM4A(t)
	wavPath := filepath.Join(t.TempDir(), "sound.wav")
	if err := ExtractWav(context.Background(), mediaPath, wavPath); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 44 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		t.Fatalf("not a WAV: % x", raw[:min(len(raw), 16)])
	}
	rate := binary.LittleEndian.Uint32(raw[24:])
	channels := binary.LittleEndian.Uint16(raw[22:])
	bits := binary.LittleEndian.Uint16(raw[34:])
	if rate != 16000 || channels != 1 || bits != 16 {
		t.Fatalf("WAV is %d Hz, %d channels, %d bits", rate, channels, bits)
	}
	dataLen := int64(binary.LittleEndian.Uint32(raw[40:]))
	if dataLen != int64(len(raw))-44 {
		t.Fatalf("data chunk says %d bytes, file holds %d", dataLen, len(raw)-44)
	}
	seconds := float64(dataLen/2) / 16000
	if seconds < 0.7 || seconds > 1.3 {
		t.Fatalf("extracted %.2f s of a 1 s recording", seconds)
	}
	// It is the sine, not silence: some sample has to be well away from zero.
	loud := false
	for i := int64(0); i+2 <= dataLen; i += 2 {
		if v := int16(binary.LittleEndian.Uint16(raw[44+i:])); v > 2000 || v < -2000 {
			loud = true
			break
		}
	}
	if !loud {
		t.Fatal("the extracted sound is silent")
	}
}

// wavSeconds checks the WAV at path is 16 kHz mono 16-bit and not silent, and
// returns how long it is.
func wavSeconds(t *testing.T, path string) float64 {
	t.Helper()
	samples, rate, err := readWav(path)
	if err != nil || rate != 16000 {
		t.Fatalf("not a 16 kHz WAV: %d Hz, %v", rate, err)
	}
	loud := false
	for _, s := range samples {
		if s > 0.01 || s < -0.01 {
			loud = true
			break
		}
	}
	if !loud {
		t.Fatal("the extracted sound is silent")
	}
	return float64(len(samples)) / 16000
}

// The system's decoders (Media Foundation) give the same WAV the Go decoders
// do, so a file only they can read transcribes the same way.
func TestSystemDecoderExtractsARecording(t *testing.T) {
	mediaPath := recordM4A(t)
	wavPath := filepath.Join(t.TempDir(), "sound.wav")
	err := decodeSystemWav(context.Background(), mediaPath, wavPath)
	if errors.Is(err, media.ErrUnsupported) {
		t.Skip("no system audio decoder in this build")
	}
	if err != nil {
		t.Fatal(err)
	}
	if s := wavSeconds(t, wavPath); s < 0.7 || s > 1.3 {
		t.Fatalf("extracted %.2f s of a 1 s recording", s)
	}
}

// HE-AAC, which go-aac refuses, is transcribed through the system's decoders.
// No encoder here writes HE-AAC, so the file is the tester's own:
// OTTR_TEST_HEAAC=<an .mp4 or .m4a with HE-AAC sound>.
func TestExtractWavDecodesHEAAC(t *testing.T) {
	path := os.Getenv("OTTR_TEST_HEAAC")
	if path == "" {
		t.Skip("set OTTR_TEST_HEAAC to a file with HE-AAC sound")
	}
	wavPath := filepath.Join(t.TempDir(), "sound.wav")
	if err := decodeWav(context.Background(), path, wavPath); !errors.Is(err, errUnsupportedFormat) {
		t.Fatalf("the Go decoders did not refuse it (%v): it is not the case this test is for", err)
	}
	if err := ExtractWav(context.Background(), path, wavPath); err != nil {
		t.Fatal(err)
	}
	info, err := media.Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	got, want := wavSeconds(t, wavPath), float64(info.DurationMs)/1000
	if math.Abs(got-want) > 1 {
		t.Fatalf("extracted %.1f s of a %.1f s file", got, want)
	}
	t.Logf("%.1f s extracted", got)
}
