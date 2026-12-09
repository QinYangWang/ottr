package capture

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWavWriterWritesValidRIFFHeaderAndSamples(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voice-note.wav")
	w, err := newWavWriter(path)
	if err != nil {
		t.Fatalf("newWavWriter: %v", err)
	}
	// Write 0.1s of 48kHz stereo float32 PCM (9600 samples = 19200 bytes of int16).
	pcm := make([]float32, wavSampleRate/10*wavChannels)
	for i := range pcm {
		pcm[i] = 0.5
	}
	if err := w.WritePCM(pcm, 0); err != nil {
		t.Fatalf("WritePCM: %v", err)
	}
	info, err := w.Close()
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	if info.DurationMs < 95 || info.DurationMs > 105 {
		t.Fatalf("DurationMs = %d, want ~100", info.DurationMs)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	wantDataBytes := uint32(len(pcm) * 2)
	if uint32(len(raw)) != 44+wantDataBytes {
		t.Fatalf("file size = %d, want %d", len(raw), 44+wantDataBytes)
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" || string(raw[36:40]) != "data" {
		t.Fatalf("invalid WAV header markers: %q %q %q", raw[0:4], raw[8:12], raw[36:40])
	}
	if got := binary.LittleEndian.Uint32(raw[40:44]); got != wantDataBytes {
		t.Fatalf("data chunk size = %d, want %d", got, wantDataBytes)
	}
}

func TestWavWriterAbortRemovesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aborted.wav")
	w, err := newWavWriter(path)
	if err != nil {
		t.Fatalf("newWavWriter: %v", err)
	}
	_ = w.WritePCM([]float32{0.1, -0.1}, time.Millisecond)
	if err := w.Abort(); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected aborted file to be removed, stat err = %v", err)
	}
}
