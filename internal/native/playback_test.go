package native

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// drawUntil draws frames until cond holds, or fails the test.
func drawUntil(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s never happened", what)
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
}

// A picture plays through the system's media framework: opening the media
// hands back a ready player with the sound inside it, and playing moves the
// position on. No FFmpeg runs for it.
func TestPlaybackOpensInTheSystemEngine(t *testing.T) {
	path := testVideo(t)
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`UPDATE media SET path = ?, duration_ms = 500, width = 640, height = 360 WHERE id = ?`,
		path, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	m, ok := a.byID(id)
	if !ok {
		t.Fatal("the media is gone from the list")
	}
	a.muted = true
	tt := ui.NewTester(a.view, 1100, 720)
	defer a.closePlayback()

	a.openDetail(id)
	tt.Frame()
	a.openPlayback(m)
	drawUntil(t, tt, "a ready player", func() bool {
		return a.playback.err != "" || a.playback.video != nil && a.playback.video.Ready()
	})
	if a.playback.err != "" {
		t.Skip("the system cannot play it here:", a.playback.err)
	}
	if a.playback.audio != nil {
		t.Fatal("video opened a second, FFmpeg audio player: the engine plays its sound")
	}
	if !a.playbackPlaying() {
		t.Fatal("the player did not start playing")
	}
	drawUntil(t, tt, "the position to move", func() bool { return a.playbackPosition(m) > 0 })
}
