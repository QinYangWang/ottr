package capture

import (
	"sync/atomic"
	"testing"
	"time"
)

// A source that goes quiet (WASAPI loopback in silence, or a late microphone)
// must not hold a healthy source's samples hostage for the mixer's whole
// pending window. Output follows wall clock within the jitter cushion.
func TestMixerMissingSourceKeepsHealthySourceNearRealTime(t *testing.T) {
	var writtenFrames atomic.Int64
	m := newMixer(func(out []float32, _ time.Duration) error {
		writtenFrames.Add(int64(len(out) / 2))
		return nil
	})
	defer m.flush()

	chunk := make([]float32, mixRate/50*2) // 20 ms
	start := time.Now()
	for i := 0; i < 15; i++ {
		m.write("system", chunk, mixRate, 2)
		time.Sleep(20 * time.Millisecond)
	}
	elapsed := time.Since(start)
	got := writtenFrames.Load()
	wantMin := int64((elapsed - 80*time.Millisecond) * mixRate / time.Second)
	if got < wantMin {
		t.Fatalf("healthy source emitted %d frames (%v) after %v with a silent second source; want at least %d frames",
			got, time.Duration(got)*time.Second/mixRate, elapsed, wantMin)
	}
}

// Pause must freeze the audio clock exactly like framePump freezes the video
// clock: samples arriving while paused are dropped, and on resume the output
// PTS continues without a gap or jump.
func TestMixerPauseFreezesTimelineWithVideoClock(t *testing.T) {
	type stamp struct {
		pts   time.Duration
		count int
	}
	var stamps []stamp
	m, clock := newManualMixer(func(pcm []float32, pts time.Duration) error {
		stamps = append(stamps, stamp{pts: pts, count: len(pcm) / 2})
		return nil
	})
	defer m.flush()

	chunk := make([]float32, mixRate/50*2) // 20 ms
	for i := range chunk {
		chunk[i] = 0.5
	}
	m.write("system", chunk, mixRate, 2)
	clock.advance(30 * time.Millisecond)
	m.pump()
	beforePause := m.frames
	if beforePause == 0 {
		t.Fatal("nothing emitted before pause")
	}

	m.setPaused(true)
	for i := 0; i < 25; i++ {
		clock.advance(20 * time.Millisecond) // 500 ms wall time passes while paused
		m.write("system", chunk, mixRate, 2)
		m.pump()
	}
	m.setPaused(false)
	if m.frames != beforePause {
		t.Fatalf("resume moved audio clock from %d to %d frames", beforePause, m.frames)
	}

	clock.advance(60 * time.Millisecond) // active time: 30 + 60 = 90 ms
	m.pump()
	m.flush()

	var cursor int64
	for i, s := range stamps {
		if int64(s.pts)*mixRate/int64(time.Second) != cursor {
			t.Fatalf("block %d pts = %v, want continuous %v", i, s.pts, time.Duration(cursor)*time.Second/mixRate)
		}
		cursor += int64(s.count)
	}
	want := durationFrames(90*time.Millisecond - mixCushion)
	if m.frames != want {
		t.Fatalf("after 90 ms active wall time emitted %d frames, want %d", m.frames, want)
	}
}

func TestMixerBoundsSourceQueueWhenInputOutrunsClock(t *testing.T) {
	m, _ := newManualMixer(func([]float32, time.Duration) error { return nil })
	defer m.flush()
	chunk := make([]float32, mixRate/50*2) // 20 ms
	for i := 0; i < 200; i++ {             // 4 s pushed instantly
		m.write("system", chunk, mixRate, 2)
	}
	src := m.sources["system"]
	if src.availFrames() > mixMaxSourceQueue || cap(src.pending) > 4*mixMaxSourceQueue {
		t.Fatalf("runaway source kept %d frames in cap %d floats, max %d",
			src.availFrames(), cap(src.pending), mixMaxSourceQueue)
	}
}
