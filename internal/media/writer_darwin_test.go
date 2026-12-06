//go:build darwin && cgo

package media

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestWriterDarwinVideoToolboxAndAudioToolbox(t *testing.T) {
	out := filepath.Join(t.TempDir(), "vt-test.mp4")
	w, err := NewWriter(out, WriterConfig{
		Width:        640,
		Height:       360,
		FPS:          30,
		Bitrate:      2_000_000,
		Audio:        true,
		AudioBitrate: 128_000,
	})
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if w.GPUDevice() == 0 {
		t.Fatal("expected non-zero GPUDevice() on macOS VideoToolbox")
	}

	bgra := make([]byte, 640*360*4)
	for i := 0; i < 30; i++ {
		for p := 0; p < len(bgra); p += 4 {
			bgra[p] = byte((i * 8) & 0xff)
			bgra[p+1] = 64
			bgra[p+2] = 180
			bgra[p+3] = 255
		}
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/30, time.Second/30); err != nil {
			t.Fatalf("WriteVideo frame %d: %v", i, err)
		}
	}

	// Write 1 second of 440 Hz stereo sine wave at 48 kHz.
	pcm := make([]float32, 48000*2)
	for i := 0; i < 48000; i++ {
		s := float32(0.25 * math.Sin(2*math.Pi*440*float64(i)/48000))
		pcm[i*2] = s
		pcm[i*2+1] = s
	}
	if err := w.WritePCM(pcm, 0); err != nil {
		t.Fatalf("WritePCM: %v", err)
	}

	info, err := w.Close()
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !info.HasVideo || !info.HasAudio || info.Size == 0 || info.Width != 640 || info.Height != 360 {
		t.Fatalf("unexpected MediaInfo: %+v", info)
	}
	t.Logf("macOS VideoToolbox + AudioToolbox MP4: %dx%d size=%d bytes dur=%dms",
		info.Width, info.Height, info.Size, info.DurationMs)
}
