package capture

import (
	"testing"
	"time"
)

// Active WASAPI loopback delivers packets every 10 ms; polling packet==0
// between those packets must never splice fake silence (which doubled audio
// length and made recordings play at half speed).
func TestLoopbackPacerActiveAudioEmitsZeroSilence(t *testing.T) {
	t0 := time.Unix(1000, 0)
	p := newLoopbackPacer(48000, t0)

	var realFrames, silenceFrames int64
	// Simulate 2 seconds of active 10 ms WASAPI packets with 5 ms empty polls between them.
	for ms := 0; ms < 2000; ms += 10 {
		now := t0.Add(time.Duration(ms) * time.Millisecond)
		// Real 10 ms packet arrives (480 frames).
		p.noteReal(now, 480)
		realFrames += 480
		// Immediate empty poll (packet == 0) right after draining the packet,
		// and again 5 ms later before the next packet arrives.
		silenceFrames += int64(p.silenceNeeded(now))
		silenceFrames += int64(p.silenceNeeded(now.Add(5 * time.Millisecond)))
	}
	if silenceFrames != 0 {
		t.Fatalf("active loopback injected %d silence frames (real=%d), want 0", silenceFrames, realFrames)
	}
	if realFrames != 96000 {
		t.Fatalf("realFrames = %d, want 96000", realFrames)
	}
}

// When the audio engine is genuinely idle (no packets), silence is emitted at
// 1x real time; when audio starts and stops, total frames stay locked to wall clock.
func TestLoopbackPacerIdleAndTransitionsStayRealTime(t *testing.T) {
	t0 := time.Unix(1000, 0)
	p := newLoopbackPacer(48000, t0)

	var total int64
	// 1 s completely idle, polled every 5 ms.
	for ms := 5; ms <= 1000; ms += 5 {
		total += int64(p.silenceNeeded(t0.Add(time.Duration(ms) * time.Millisecond)))
	}
	// Should be ~48000 minus the 20 ms cushion (~47040 frames).
	if total < 46000 || total > 48500 {
		t.Fatalf("1s idle emitted %d frames, want ~47040", total)
	}

	// 1 s active audio (10 ms packets).
	var activeSilence int64
	for ms := 1010; ms <= 2000; ms += 10 {
		now := t0.Add(time.Duration(ms) * time.Millisecond)
		p.noteReal(now, 480)
		total += 480
		activeSilence += int64(p.silenceNeeded(now))
		activeSilence += int64(p.silenceNeeded(now.Add(5 * time.Millisecond)))
	}
	if activeSilence != 0 {
		t.Fatalf("active phase after idle emitted %d silence frames, want 0", activeSilence)
	}
	if total < 94000 || total > 97000 {
		t.Fatalf("after 2s (1s idle + 1s active), total = %d frames, want ~96000", total)
	}
}

func TestLoopbackPacerPauseDoesNotBurstSilence(t *testing.T) {
	t0 := time.Unix(1000, 0)
	p := newLoopbackPacer(48000, t0)

	p.noteReal(t0.Add(10*time.Millisecond), 480)
	p.setPaused(t0.Add(20*time.Millisecond), true)
	if got := p.silenceNeeded(t0.Add(5 * time.Second)); got != 0 {
		t.Fatalf("silence emitted while paused: %d", got)
	}
	p.setPaused(t0.Add(10*time.Second), false)
	if got := p.silenceNeeded(t0.Add(10*time.Second + 5*time.Millisecond)); got != 0 {
		t.Fatalf("silence burst right after resume: %d", got)
	}
}
