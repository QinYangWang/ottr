package capture

import "time"

// loopbackPacer tracks real wall-clock elapsed time against audio frames
// emitted by a WASAPI loopback stream. WASAPI loopback stops producing packets
// whenever no application is playing sound, and it normally delivers packets
// every ~10 ms while active. Injecting silence immediately whenever
// GetNextPacketSize reports 0 splices fake silence between consecutive active
// packets and stretches audio to 2x slow motion. Instead, silence is only
// emitted when the stream has genuinely fallen behind wall clock past
// idleThreshold, keeping the audio clock locked to 1x real time.
type loopbackPacer struct {
	rate          int
	clockStart    time.Time
	lastRealAt    time.Time
	emitted       int64
	paused        bool
	pausedAt      time.Time
	idleThreshold time.Duration // real-time silence gap before filling (40 ms)
	idleFrames    int64         // idleThreshold in frames
	cushion       int64         // frames kept behind wall clock so arriving packets don't overshoot (20 ms)
}

func newLoopbackPacer(rate int, now time.Time) *loopbackPacer {
	if rate <= 0 {
		rate = mixRate
	}
	return &loopbackPacer{
		rate:          rate,
		clockStart:    now,
		idleThreshold: 40 * time.Millisecond,
		idleFrames:    int64(rate) * 40 / 1000,
		cushion:       int64(rate) * 20 / 1000,
	}
}

func (p *loopbackPacer) expected(now time.Time) int64 {
	if p.paused {
		now = p.pausedAt
	}
	elapsed := now.Sub(p.clockStart)
	if elapsed <= 0 {
		return 0
	}
	sec := int64(elapsed / time.Second)
	rem := int64(elapsed % time.Second)
	return sec*int64(p.rate) + rem*int64(p.rate)/int64(time.Second)
}

// setPaused freezes or resumes the pacer's wall-clock reference.
func (p *loopbackPacer) setPaused(now time.Time, paused bool) {
	if paused == p.paused {
		return
	}
	if paused {
		p.paused = true
		p.pausedAt = now
		return
	}
	gap := now.Sub(p.pausedAt)
	p.clockStart = p.clockStart.Add(gap)
	if !p.lastRealAt.IsZero() {
		p.lastRealAt = p.lastRealAt.Add(gap)
	}
	p.paused = false
}

// noteReal records real audio frames captured from WASAPI.
func (p *loopbackPacer) noteReal(now time.Time, frames int) {
	if frames <= 0 {
		return
	}
	p.lastRealAt = now
	p.emitted += int64(frames)
	// Keep clockStart aligned if the audio device's hardware clock runs
	// slightly ahead of wall clock so a later idle gap is detected promptly.
	if exp := p.expected(now); p.emitted > exp {
		ahead := time.Duration((p.emitted - exp) * int64(time.Second) / int64(p.rate))
		p.clockStart = p.clockStart.Add(-ahead)
	}
}

// silenceNeeded returns how many frames of silence should be emitted right now
// to keep an idle loopback stream in sync with wall clock, or 0 while active.
func (p *loopbackPacer) silenceNeeded(now time.Time) int {
	if p.paused {
		return 0
	}
	if !p.lastRealAt.IsZero() && now.Sub(p.lastRealAt) < p.idleThreshold {
		return 0
	}
	deficit := p.expected(now) - p.emitted
	if deficit < p.idleFrames {
		return 0
	}
	emit := deficit - p.cushion
	if emit <= 0 {
		return 0
	}
	p.emitted += emit
	return int(emit)
}
