package media

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A recording this package wrote is probed from its own boxes: no ffprobe, and
// the length the writer patched in comes back.
func TestProbeReadsOurMP4(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mp4")
	w, err := NewWriter(path, WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 800000,
		Audio: true, AudioBitrate: 128000})
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, 320*240*4)
	for i := range bgra {
		bgra[i] = 90
	}
	for i := 0; i < 30; i++ {
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/30, time.Second/30); err != nil {
			t.Fatal(err)
		}
		if err := w.WritePCM(make([]float32, 1920), time.Duration(i)*20*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	written, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}

	info, err := Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo || !info.HasAudio {
		t.Fatalf("probe says video %v audio %v", info.HasVideo, info.HasAudio)
	}
	if info.Width != 320 || info.Height != 240 {
		t.Fatalf("probe size = %dx%d, want 320x240", info.Width, info.Height)
	}
	if info.DurationMs < written.DurationMs-40 || info.DurationMs > written.DurationMs+40 {
		t.Fatalf("probe duration = %dms, writer said %dms", info.DurationMs, written.DurationMs)
	}
	if info.Size != written.Size {
		t.Fatalf("probe size = %d, file is %d", info.Size, written.Size)
	}
}

// A WAV's length comes from its header, and an MP3's from walking its frames:
// both without a program.
func TestProbeReadsWAVAndMP3(t *testing.T) {
	dir := t.TempDir()
	wav := filepath.Join(dir, "tone.wav")
	writeTestWAV(t, wav, 1)
	info, err := Probe(context.Background(), wav)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasAudio || info.HasVideo {
		t.Fatalf("wav probe = %+v", info)
	}
	if info.DurationMs < 950 || info.DurationMs > 1050 {
		t.Fatalf("wav duration = %dms, want about 1000", info.DurationMs)
	}

	// An MP3 of 100 frames at 128 kbit/s, 44.1 kHz, written by hand: the header
	// bytes of a layer III frame and its payload.
	mp3Path := filepath.Join(dir, "tone.mp3")
	frames := 100
	frame := make([]byte, 417) // 144 * 128000 / 44100
	frame[0], frame[1], frame[2], frame[3] = 0xFF, 0xFB, 0x90, 0x00
	body := make([]byte, 0, frames*len(frame))
	for i := 0; i < frames; i++ {
		body = append(body, frame...)
	}
	if err := os.WriteFile(mp3Path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	mp3Info, err := Probe(context.Background(), mp3Path)
	if err != nil {
		t.Fatal(err)
	}
	// 100 frames at 44.1 kHz, 1152 samples each, is 2.6 s.
	if mp3Info.DurationMs < 2500 || mp3Info.DurationMs > 2700 {
		t.Fatalf("mp3 duration = %dms, want about 2612", mp3Info.DurationMs)
	}
}

// writeTestWAV writes a 16 kHz mono WAV of the given seconds, for the prober.
func writeTestWAV(t *testing.T, path string, seconds int) {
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
	if err := os.WriteFile(path, append(header, pcm...), 0o644); err != nil {
		t.Fatal(err)
	}
}
