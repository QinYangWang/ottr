package capture

import (
	"math"
	"sync"
	"time"
)

// MonitorAudio reports the selected endpoint's RMS level without recording or
// retaining its PCM. The callback receives at most 20 levels a second.
func MonitorAudio(loopback bool, deviceID string, emit func(float32)) (stop func(), err error) {
	var last time.Time
	as, err := startAudioStream(loopback, deviceID, nil, func(_ string, pcm []float32, _, _ int) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < 50*time.Millisecond {
			return
		}
		last = now
		emit(pcmLevel(pcm))
	})
	if err != nil {
		return nil, err
	}
	return as.stop, nil
}

// levelTap reports each stream's level at most every 50 ms, by the stream's
// name, then hands its PCM on unchanged. The streams call it from their own
// goroutines.
func levelTap(report func(name string, level float32), now func() time.Time,
	next func(name string, pcm []float32, rate, channels int)) func(string, []float32, int, int) {
	var mu sync.Mutex
	last := map[string]time.Time{}
	return func(name string, pcm []float32, rate, channels int) {
		at := now()
		mu.Lock()
		prev, seen := last[name]
		due := !seen || at.Sub(prev) >= 50*time.Millisecond
		if due {
			last[name] = at
		}
		mu.Unlock()
		if due {
			report(name, pcmLevel(pcm))
		}
		next(name, pcm, rate, channels)
	}
}

// pcmLevel is the root mean square of interleaved PCM samples.
func pcmLevel(pcm []float32) float32 {
	if len(pcm) == 0 {
		return 0
	}
	var sum float64
	for _, sample := range pcm {
		sum += float64(sample) * float64(sample)
	}
	return float32(math.Sqrt(sum / float64(len(pcm))))
}
