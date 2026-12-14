package native

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/library"
)

// hoverPlayer rests the pointer on the player, so that its controls show.
func hoverPlayer(t *testing.T, tt *ui.Tester) ui.Rect {
	t.Helper()
	player, ok := tt.Find("Player")
	if !ok {
		t.Fatalf("no player: %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: player.X + player.W/2, Y: player.Y + player.H/3})
	tt.Frame()
	return player
}

// The volume control sets a level: dragging it plays the video quieter, and
// does not mute it.
func TestVolumeSliderSetsTheVolume(t *testing.T) {
	clip, _ := recordClip(t, 320, 240, 30, 30)
	a, id := newTestApp(t)
	m, _ := a.byID(id)
	m.Path, m.Width, m.Height, m.DurationMs = clip, 320, 240, 1000
	a.media[0] = m
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	drawUntil(t, tt, "the video opening", func() bool { return a.playback.err != "" || a.playback.video != nil })
	defer a.closePlayback()
	if a.playback.err != "" {
		t.Skip("the system cannot play it here:", a.playback.err)
	}
	hoverPlayer(t, tt)
	slider, ok := tt.Find("Volume")
	if !ok {
		t.Fatalf("the player has no volume control: %q", tt.Texts())
	}
	y := slider.Y + slider.H/2
	tt.Press(ui.Point{X: slider.X + slider.W*0.9, Y: y}, 0)
	tt.MoveTo(ui.Point{X: slider.X + slider.W*0.4, Y: y})
	tt.Release(ui.Point{X: slider.X + slider.W*0.4, Y: y})
	tt.Frame()
	if a.volume < 0.3 || a.volume > 0.5 || a.muted {
		t.Fatalf("dragging the volume left volume=%v muted=%v", a.volume, a.muted)
	}
	if v := a.playback.video.Volume(); v < 0.3 || v > 0.5 || a.playback.video.Muted() {
		t.Fatalf("the video plays at volume=%v muted=%v", v, a.playback.video.Muted())
	}
	// The speaker still mutes, and gives the level back.
	if err := tt.Click("Mute"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.playback.video.Muted() {
		t.Fatal("Mute did not mute the video")
	}
	if err := tt.Click("Unmute"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v := a.playback.video.Volume(); a.playback.video.Muted() || v < 0.3 || v > 0.5 {
		t.Fatalf("Unmute left volume=%v muted=%v", v, a.playback.video.Muted())
	}
}

// Full screen is the video alone, filling the window, not the application
// window made full screen; Escape brings the page back.
func TestFullScreenShowsOnlyThePlayer(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	hoverPlayer(t, tt)
	if err := tt.Click("Enter full screen"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	player, ok := tt.Find("Player")
	if !ok || player.X != 0 || player.Y != 0 || player.W != 1100 || player.H != 720 {
		t.Fatalf("the player does not fill the window: %+v", player)
	}
	for _, gone := range []string{"All Media", "Transcript", "Rename"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("full screen still shows %q", gone)
		}
	}
	hoverPlayer(t, tt)
	if _, ok := tt.Find("Exit full screen"); !ok {
		t.Fatalf("full screen offers no way out: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("Transcript"); !ok || a.videoFull {
		t.Fatalf("Escape did not bring the page back: %q", tt.Texts())
	}
}

// Before it plays, the item page shows the poster at its own size, not the
// library's 320px card thumbnail stretched over the player.
func TestItemPagePosterIsSharp(t *testing.T) {
	a, id := newTestApp(t)
	m, _ := a.byID(id)
	m.Path, m.Width, m.Height, m.HasVideo = t.TempDir()+"/standup.mp4", 1280, 720, true
	a.media[0] = m
	poster := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for i := range poster.Pix {
		poster.Pix[i] = byte(i)
	}
	poster.Set(0, 0, color.White)
	f, err := os.Create(library.PosterPath(m.Path))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, poster, nil); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1100, 720)
	drawUntil(t, tt, "the poster loading", func() bool { return a.stagePicture(m) != nil })
	if w, h := a.stagePicture(m).Size(); w != 1280 || h != 720 {
		t.Fatalf("the player shows a %dx%d picture of a 1280x720 poster", w, h)
	}
}

// Portrait videos must not push the player and its bottom controls past the
// window's bottom edge.
func TestPortraitPlayerFitsViewport(t *testing.T) {
	a, id := newTestApp(t)
	m, _ := a.byID(id)
	m.Width, m.Height, m.HasVideo = 456, 972, true
	a.media[0] = m
	a.openDetail(id)
	const winH = 720
	tt := ui.NewTester(a.view, 1200, winH)
	tt.Frame()
	player, ok := tt.Find("Player")
	if !ok {
		t.Fatal("Player not found")
	}
	if player.Y+player.H > winH {
		t.Fatalf("portrait player overflows window: bottom=%.1f > %d (Y=%.1f H=%.1f)", player.Y+player.H, winH, player.Y, player.H)
	}
}

// shortDate converts UTC database timestamps to local time before formatting.
func TestShortDateUsesLocalTime(t *testing.T) {
	a := &App{}
	nowLocal := time.Now().Local()
	got := a.shortDate(nowLocal.UTC())
	want := nowLocal.Format("15:04")
	if got != want {
		t.Fatalf("shortDate(now.UTC()) = %q, want local %q", got, want)
	}
}

// Clicking the video progress slider while playback is already active (e.g.
// after clicking a bottom timeline segment) must clear playback.seeking on
// release so it does not re-seek on every frame.
func TestSeekSliderClearsSeekingAfterActivePlayback(t *testing.T) {
	clip, _ := recordClip(t, 320, 240, 30, 30)
	a, id := newTestApp(t)
	m, _ := a.byID(id)
	m.Path, m.Width, m.Height, m.DurationMs = clip, 320, 240, 2000
	a.media[0] = m
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	drawUntil(t, tt, "the video opening", func() bool { return a.playback.err != "" || a.playback.video != nil })
	defer a.closePlayback()
	if a.playback.err != "" {
		t.Skip("the system cannot play it here:", a.playback.err)
	}
	hoverPlayer(t, tt)
	slider, ok := tt.Find("Playback position")
	if !ok {
		t.Fatalf("missing Playback position slider: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: slider.X + slider.W*0.5, Y: slider.Y + slider.H/2})
	tt.Frame()
	if a.playback.seeking {
		t.Fatal("playback.seeking remained true after clicking the seek slider (would loop Seek every frame)")
	}
}
