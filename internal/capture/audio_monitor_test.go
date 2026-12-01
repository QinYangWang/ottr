package capture

import (
	"testing"
	"time"
)

// A recording reports each stream's level on its own clock, 20 times a second
// at most, and every PCM buffer still reaches the mixer.
func TestLevelTapReportsEachStreamAndPassesPCMOn(t *testing.T) {
	at := time.Unix(0, 0)
	type report struct {
		name  string
		level float32
	}
	var reports []report
	passed := 0
	tap := levelTap(func(name string, level float32) { reports = append(reports, report{name, level}) },
		func() time.Time { return at },
		func(string, []float32, int, int) { passed++ })

	tap("system", []float32{0.5, -0.5}, 48000, 2)
	tap("mic", []float32{1, -1}, 48000, 1)
	at = at.Add(20 * time.Millisecond)
	tap("system", []float32{1, 1}, 48000, 2) // too soon for system
	at = at.Add(30 * time.Millisecond)
	tap("system", []float32{0.25, -0.25}, 48000, 2)

	want := []report{{"system", 0.5}, {"mic", 1}, {"system", 0.25}}
	if len(reports) != len(want) {
		t.Fatalf("reports = %v, want %v", reports, want)
	}
	for i := range want {
		if reports[i] != want[i] {
			t.Fatalf("reports = %v, want %v", reports, want)
		}
	}
	if passed != 4 {
		t.Fatalf("%d of 4 buffers reached the mixer", passed)
	}
}

func TestPCMLevel(t *testing.T) {
	if got := pcmLevel(nil); got != 0 {
		t.Fatalf("silence level = %v", got)
	}
	if got := pcmLevel([]float32{0.5, -0.5, 0.5, -0.5}); got != 0.5 {
		t.Fatalf("RMS level = %v, want 0.5", got)
	}
	if got := pcmLevel([]float32{1, -1}); got != 1 {
		t.Fatalf("full-scale level = %v, want 1", got)
	}
}
