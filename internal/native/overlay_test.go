package native

import (
	"context"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/settings"
)

// The pointer must rest on the lines before they take it, they keep it a
// moment after it leaves, and passing over them does nothing.
func TestPointerTrackerDwellsAndLingers(t *testing.T) {
	var tr pointerTracker
	at := time.Unix(1000, 0)
	tick := func(d time.Duration, over bool) {
		at = at.Add(d)
		tr.step(at, over, false, false)
	}
	tick(0, true)
	tick(overlayDwell/2, true)
	if tr.hover {
		t.Fatal("the lines took the pointer before it rested on them")
	}
	tick(overlayDwell/2, false) // passed over
	tick(overlayDwell, true)
	if tr.hover {
		t.Fatal("passing over the lines counted as resting on them")
	}
	tick(overlayDwell, true)
	if !tr.hover {
		t.Fatal("resting on the lines did not show the plate")
	}
	tick(overlayLinger/2, false)
	if !tr.hover {
		t.Error("the plate went the moment the pointer left")
	}
	tick(overlayLinger, false)
	if tr.hover {
		t.Error("the plate stayed after the pointer had gone")
	}
	// An open dock menu holds the chrome up wherever the pointer is, and its
	// closing leaves the usual linger.
	tr.step(at.Add(1), false, false, true)
	tr.step(at.Add(1+overlayDwell), false, false, true)
	at = at.Add(1 + overlayDwell)
	if !tr.hover {
		t.Error("an open dock menu did not hold the plate")
	}
	tr.step(at.Add(1), false, false, false)
	tr.step(at.Add(1+overlayLinger), false, false, false)
	if tr.hover {
		t.Error("the plate stayed after the menu closed")
	}
}

// Locked, resting on the lines shows Unlock, never the plate; and not before
// the pointer has left them once since the lock, so Unlock does not come back
// under the click that locked them.
func TestPointerTrackerPeeksWhenLocked(t *testing.T) {
	var tr pointerTracker
	at := time.Unix(1000, 0)
	tick := func(d time.Duration, over, locked bool) {
		at = at.Add(d)
		tr.step(at, over, locked, false)
	}
	tick(0, true, false)
	tick(overlayDwell, true, false)
	if !tr.hover {
		t.Fatal("no plate before locking")
	}
	tick(10*time.Millisecond, true, true) // Lock clicked
	tick(2*overlayDwell, true, true)
	if tr.hover || tr.peek {
		t.Fatalf("locked under the pointer: hover %v, peek %v", tr.hover, tr.peek)
	}
	tick(overlayDwell, false, true)
	tick(overlayLinger, false, true)
	tick(overlayDwell/2, true, true)
	tick(overlayDwell, true, true)
	if tr.hover || !tr.peek {
		t.Errorf("resting on the locked lines: hover %v, peek %v", tr.hover, tr.peek)
	}
}

// Only the lines (with the dock) take the mouse while hovered, only Unlock
// while peeking, the whole window while a dock menu shows, and nothing at
// rest.
func TestOverlayRegion(t *testing.T) {
	win := mygo.Rectangle{X: 100, Y: 200, Width: 1280, Height: 720}
	hit, unlock := ui.Rect{X: 10.5, Y: 20.2, W: 100, H: 40}, ui.Rect{X: 50, Y: 0, W: 40, H: 40}
	if r := overlayRegion(true, false, false, win, hit, unlock); len(r) != 1 || r[0] != (mygo.Rectangle{X: 10, Y: 20, Width: 101, Height: 41}) {
		t.Errorf("hovered: %v", r)
	}
	if r := overlayRegion(false, true, false, win, hit, unlock); len(r) != 1 || r[0] != (mygo.Rectangle{X: 50, Y: 0, Width: 40, Height: 40}) {
		t.Errorf("peeking: %v", r)
	}
	if r := overlayRegion(false, false, false, win, hit, unlock); r != nil {
		t.Errorf("at rest the overlay takes %v", r)
	}
	if r := overlayRegion(true, false, true, win, hit, unlock); len(r) != 1 || r[0] != (mygo.Rectangle{Width: 1280, Height: 720}) {
		t.Errorf("a dock menu does not take the whole window: %v", r)
	}
	if !within(mygo.Point{X: 115, Y: 230}, mygo.Rectangle{X: 100, Y: 200}, hit) || within(mygo.Point{X: 5, Y: 5}, mygo.Rectangle{}, hit) {
		t.Error("within misplaces the pointer")
	}
}

// A move follows the pointer; an edge sizes the lines on both sides; they
// stay on the screen and between their widths.
func TestOverlayDragged(t *testing.T) {
	from := defaultOverlayPlace
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }
	if p := dragged(dragMove, from, 128, -50, 1280, 720); !near(p.x, 0.6) || p.bottom != 114 || p.width != from.width {
		t.Errorf("move: %+v", p)
	}
	if p := dragged(dragLeft, from, -64, 0, 1280, 720); !near(p.width, 0.7) || p.x != from.x {
		t.Errorf("left edge: %+v", p)
	}
	if p := dragged(dragRight, from, 6400, 0, 1280, 720); p.width != overlayMaxWidth {
		t.Errorf("right edge past the screen: %+v", p)
	}
	if p := dragged(dragMove, from, -5000, 5000, 1280, 720); p.x != p.width/2 || p.bottom != 0 {
		t.Errorf("moved off the screen: %+v", p)
	}
	if p := dragged(dragMove, from, 0, -5000, 1280, 720); p.bottom != 720-overlayTopRoom {
		t.Errorf("moved over the top: %+v", p)
	}
}

func overlayTester(a *App) *ui.Tester {
	tt := ui.NewTester(a.overlayView, 1280, 720)
	tt.SetDark(false)
	return tt
}

func settle(tt *ui.Tester) {
	for i := 0; i < 4; i++ {
		tt.Advance(80 * time.Millisecond)
		tt.Frame()
	}
}

// overlayPixels are the overlay's colour left of its line, inside the plate's
// padding, and in the middle of the dock's left end.
func overlayPixels(tt *ui.Tester, line, dock ui.Rect) (plate, bar color.RGBA) {
	img := tt.Image()
	return img.RGBAAt(int(line.X)-8, int(line.Y+line.H/2)), img.RGBAAt(int(dock.X-2), int(dock.Y+dock.H/2))
}

func dark(c color.RGBA) bool { return c.A > 0 && c.R < 120 && c.G < 120 && c.B < 120 }

// At rest the overlay draws only its text; resting the pointer on it puts the
// lines on a dark plate under the dock; locked, it stays at rest.
func TestOverlayPlateAndDockOnlyWhileHovered(t *testing.T) {
	a, _ := newTestApp(t)
	a.late = []liveLine{{utterance: 1, text: "月がきれい", final: true}}
	tt := overlayTester(a)
	settle(tt)
	line, ok := tt.Find("月がきれい")
	lock, lockOK := tt.Find("Lock in place")
	if !ok || !lockOK {
		t.Fatalf("the overlay lacks its line or its dock: %q", tt.Texts())
	}
	if line.Y+line.H > 720-defaultOverlayPlace.bottom || line.Y < 720/2 {
		t.Errorf("the line is not near the bottom: %+v", line)
	}
	if restPlate, restDock := overlayPixels(tt, line, lock); dark(restPlate) || dark(restDock) {
		t.Errorf("at rest the overlay draws a plate %v or the dock %v", restPlate, restDock)
	}
	a.ov.hover = true
	settle(tt)
	if hoverPlate, hoverDock := overlayPixels(tt, line, lock); !dark(hoverPlate) || !dark(hoverDock) {
		t.Errorf("hovered, the overlay has no dark plate %v or dock %v", hoverPlate, hoverDock)
	}
	// The dock's corners continue the buttons': 1px inside the Lock button's
	// own corner, which the button leaves clear, the dock still paints — a
	// pill bar would leave it clear too.
	if c := tt.Image().RGBAAt(int(lock.X)+1, int(lock.Y)+1); !dark(c) {
		t.Errorf("the dock's corners do not continue its buttons': %v", c)
	}
	a.setSubtitlesLocked(true)
	a.ov.hover = true // the watcher has not caught up
	settle(tt)
	if lockedPlate, _ := overlayPixels(tt, line, lock); dark(lockedPlate) {
		t.Errorf("locked, the overlay still shows its plate %v", lockedPlate)
	}
	a.ov.mu.Lock()
	hit, unlock := a.ov.hit, a.ov.unlock
	a.ov.mu.Unlock()
	if hit.W == 0 || unlock.W == 0 || unlock.Y >= hit.Y {
		t.Errorf("the watcher is given lines %+v and Unlock %+v", hit, unlock)
	}
}

// The dock locks the overlay, sets the spoken language and the target, and
// turns translation on and off.
func TestOverlayDock(t *testing.T) {
	a, _ := newTestApp(t)
	a.liveTranslator = func(_ context.Context, texts []string, _, target string) ([]string, error) {
		return []string{target + ":" + texts[0]}, nil
	}
	a.late = []liveLine{{utterance: 1, text: "月がきれい", final: true}}
	a.ov.hover = true
	tt := overlayTester(a)
	tt.Frame()

	if err := tt.Click("Turn translation on"); err != nil {
		t.Fatalf("%v %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.liveTranslate || a.trLang != "en" {
		t.Errorf("translation on: %v into %q", a.liveTranslate, a.trLang)
	}
	if err := tt.Click("Translate into"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Deutsch"); err != nil {
		t.Fatalf("%v: %q", err, shownMenu(tt))
	}
	tt.Frame()
	if a.trLang != "de" || !a.liveTranslate {
		t.Errorf("Deutsch chose %q (%v)", a.trLang, a.liveTranslate)
	}
	if err := tt.Click("Turn translation off"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.liveTranslate || a.trLang != "de" {
		t.Errorf("translation off: %v, keeping %q", a.liveTranslate, a.trLang)
	}
	spoken, ok := tt.Find("Spoken language")
	if !ok {
		t.Fatalf("no Spoken language button: %q", tt.Texts())
	}
	dim := tt.Image().RGBAAt(int(spoken.X)+1, int(spoken.Y)+16)
	if err := tt.Click("Spoken language"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.ov.spokenMenu || !a.ov.menuOpen.Load() {
		t.Error("the watcher is not told a dock menu is showing")
	}
	if lit := tt.Image().RGBAAt(int(spoken.X)+1, int(spoken.Y)+16); int(lit.R)-int(dim.R) < 20 {
		t.Errorf("the button does not stay lit while its menu shows: %v then %v", dim, lit)
	}
	if err := chooseMenu(tt, "日本語"); err != nil {
		t.Fatalf("%v: %q", err, shownMenu(tt))
	}
	tt.Frame()
	if a.defaultLanguage != "ja" {
		t.Errorf("the spoken language is %q", a.defaultLanguage)
	}
	if a.ov.spokenMenu || a.ov.menuOpen.Load() {
		t.Error("the menu's choice left the menu reported open")
	}
	if err := tt.Click("Lock in place"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.subLocked || !a.ov.locked.Load() || a.ov.hover {
		t.Errorf("Lock in place: locked %v (watcher %v), hover %v", a.subLocked, a.ov.locked.Load(), a.ov.hover)
	}
}

// Locking says so for a moment; resting on the locked lines shows Unlock,
// which unlocks them from the overlay.
func TestOverlayUnlocksFromItself(t *testing.T) {
	a, _ := newTestApp(t)
	a.late = []liveLine{{utterance: 1, text: "月がきれい", final: true}}
	a.setSubtitlesLocked(true)
	tt := overlayTester(a)
	tt.Frame()
	const toast = "Locked. Rest the pointer on the subtitles to unlock them."
	if !tt.HasText(toast) {
		t.Errorf("locking does not say so: %q", tt.Texts())
	}
	if _, ok := tt.Find("Lock in place"); ok {
		t.Error("the locked overlay still offers its dock")
	}
	a.ov.toastUntil = time.Now().Add(-time.Second)
	a.ov.peek = true
	settle(tt)
	if tt.HasText(toast) {
		t.Error("the lock's note stays")
	}
	if err := tt.Click("Unlock"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if a.subLocked || a.ov.locked.Load() {
		t.Error("Unlock did not unlock the overlay")
	}
}

// Dragging the lines moves them, dragging an edge resizes them, and where
// they are left is saved and read back.
func TestOverlayDragMovesAndSaves(t *testing.T) {
	a, _, db := newTestAppDB(t)
	a.Prefs = &settings.Service{}
	a.Prefs.Open(db)
	a.late = []liveLine{{utterance: 1, text: "月がきれい", final: true}}
	a.ov.hover = true
	tt := overlayTester(a)
	settle(tt)
	drag := func(label string, dx, dy float32) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %q: %q", label, tt.Texts())
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.Frame()
		for i := float32(1); i <= 4; i++ {
			tt.MoveTo(ui.Point{X: x + dx*i/4, Y: y + dy*i/4})
			tt.Frame()
		}
		tt.Release(ui.Point{X: x + dx, Y: y + dy})
		tt.Frame()
	}
	drag("Drag to move the subtitles", 128, -50)
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 0.01 }
	if p := a.ov.place; !near(p.x, 0.6) || !near(p.bottom, 114) {
		t.Fatalf("the move left the lines at %+v", p)
	}
	drag("Drag to resize the subtitles", -64, 0) // the left edge
	if p := a.ov.place; !near(p.width, 0.7) || !near(p.x, 0.6) {
		t.Errorf("the left edge left the lines at %+v", p)
	}
	want := a.ov.place
	deadline := time.Now().Add(3 * time.Second)
	for a.Prefs.Get(settings.LiveSubtitleWidth) != "0.7000" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	fresh := &App{Prefs: a.Prefs}
	fresh.loadOverlayPlace()
	if !near(fresh.ov.place.x, want.x) || !near(fresh.ov.place.width, want.width) || !near(fresh.ov.place.bottom, want.bottom) {
		t.Errorf("read back %+v, left %+v", fresh.ov.place, want)
	}
	a.resetOverlayPlace()
	if a.ov.place != defaultOverlayPlace {
		t.Errorf("reset left %+v", a.ov.place)
	}
}

// The overlay covers the screen, so all of it but the lines is clear: no
// theme background, in the light look or the dark.
func TestOverlayIsClearAroundTheLines(t *testing.T) {
	a, _ := newTestApp(t)
	a.late = []liveLine{{utterance: 1, text: "月がきれい", final: true}}
	for _, darkLook := range []bool{false, true} {
		tt := ui.NewTester(a.overlayView, 1280, 720)
		tt.SetDark(darkLook)
		settle(tt)
		img := tt.Image()
		for _, pt := range [][2]int{{10, 10}, {640, 200}, {1270, 710}} {
			if c := img.RGBAAt(pt[0], pt[1]); c.A != 0 {
				t.Errorf("dark %v: the overlay paints %v at %v, not clear", darkLook, c, pt)
			}
		}
	}
}

// Close, on the dock and beside Unlock while locked, ends the subtitles and
// their overlay.
func TestOverlayCloses(t *testing.T) {
	for _, locked := range []bool{false, true} {
		a, _ := newTestApp(t)
		stopped := false
		a.subStop, a.subtitling = func() { stopped = true }, true
		a.late = []liveLine{{utterance: 1, text: "月がきれい", final: true}}
		if locked {
			a.setSubtitlesLocked(true)
			a.ov.peek = true
		} else {
			a.ov.hover = true
		}
		tt := overlayTester(a)
		tt.Frame()
		if err := tt.Click("Close subtitles"); err != nil {
			t.Fatalf("locked %v: %v %q", locked, err, tt.Texts())
		}
		tt.Frame()
		a.drain() // the stop waits for the main window's frame
		if !stopped || a.subtitling {
			t.Errorf("locked %v: Close left the subtitles running (stopped %v)", locked, stopped)
		}
	}
}
