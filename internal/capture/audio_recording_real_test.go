package capture

import (
	"context"
	"math"
	"os"
	"testing"
	"time"

	"ottr/internal/media"
)

// Opt-in L4 hardware check: OTTR_REAL_AUDIO=1 go test ./internal/capture -run TestRealSystemAudioRecordingWallClock
// Records a real display with silent (or ambient) system loopback and verifies
// that the muxed MP4 carries an audio track whose duration follows wall time.
func TestRealSystemAudioRecordingWallClock(t *testing.T) {
	if os.Getenv("OTTR_REAL_AUDIO") == "" {
		t.Skip("set OTTR_REAL_AUDIO=1 to record 2.5s of real screen + system audio")
	}
	ctx := context.Background()
	b := NewBackend()
	defer b.Close()
	sources, err := b.Sources(ctx)
	if err != nil || len(sources) == 0 {
		t.Fatalf("sources: %v (n=%d)", err, len(sources))
	}
	src := sources[0]
	for _, s := range sources {
		if s.Kind != "window" {
			src = s
			break
		}
	}

	r := testRecorderDir(t, b)
	if err := r.Start(Config{SourceID: src.ID, SystemAudio: true, SkipLive: true}); err != nil {
		t.Fatalf("start: %v", err)
	}
	start := time.Now()
	time.Sleep(2500 * time.Millisecond)
	item, err := r.Stop()
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	elapsed := time.Since(start)

	info, err := media.Probe(ctx, item.Path)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Logf("recorded %+v, probe=%+v, wall=%v", item, info, elapsed)
	if !info.HasAudio || !info.HasVideo {
		t.Fatalf("tracks video=%v audio=%v, want both", info.HasVideo, info.HasAudio)
	}
	if math.Abs(float64(info.DurationMs-elapsed.Milliseconds())) > 600 {
		t.Fatalf("container duration %dms diverged from active wall time %dms by >600ms",
			info.DurationMs, elapsed.Milliseconds())
	}
}
