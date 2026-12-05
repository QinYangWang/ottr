//go:build darwin && cgo

package capture

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestDarwinAudioDevicesAndSystemLoopback(t *testing.T) {
	speakers, _, err := audioDevices()
	if err != nil {
		t.Fatalf("audioDevices: %v", err)
	}
	if len(speakers) == 0 || speakers[0].ID != "system" {
		t.Fatalf("expected System Audio speaker entry, got %+v", speakers)
	}

	var gotFrames atomic.Int64
	st, err := startAudioStream(true, "system", nil, func(name string, pcm []float32, rate, channels int) {
		if name == "system" && rate > 0 && channels > 0 && len(pcm) > 0 {
			gotFrames.Add(int64(len(pcm) / channels))
		}
	})
	if err != nil {
		t.Skipf("ScreenCaptureKit system audio unavailable on this host: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	st.stop()
	t.Logf("ScreenCaptureKit system audio started and stopped cleanly (captured %d frames in 250ms)", gotFrames.Load())
}
