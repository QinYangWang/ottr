package native

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/native/kit"
)

// These tests drive real interactions — pointer moves, hovers, timer ticks,
// furnace audio level bursts, live caption revisions — through the MyGo UI
// engine and assert the work it did, not the process's CPU time. The engine
// counts frames laid out and nodes made, measured, arranged, shaped and
// painted; that count is the same on a fast Mac and a loaded Windows CI
// runner, where a wall-clock budget would say more about the runner than the
// code. On Windows a frame also copies and uploads the whole software-rastered
// window, so frames and node work there cost more, not less.

// productionTester builds the window the way the app does: the view is
// remade only when something asks for it, as on screen, not on every frame as
// rooted()'s remakeEveryFrame does for the recorded-UI tests.
func productionTester(a *App, width, height float32) *ui.Tester {
	return ui.NewTester(func() { kit.Root(a, false, a.build) }, width, height)
}

// statDelta is the work one interaction did: what changed between two Stats.
func statDelta(before, after ui.Stats) ui.Stats {
	return ui.Stats{
		Frames:   after.Frames - before.Frames,
		Made:     after.Made - before.Made,
		Measured: after.Measured - before.Measured,
		Arranged: after.Arranged - before.Arranged,
		Shaped:   after.Shaped - before.Shaped,
		Painted:  after.Painted - before.Painted,
		Reused:   after.Reused - before.Reused,
		Moved:    after.Moved - before.Moved,
		Bindings: after.Bindings - before.Bindings,
		Hovers:   after.Hovers - before.Hovers,
		Restyled: after.Restyled - before.Restyled,
		Layers:   after.Layers - before.Layers,
	}
}

// The record page asks for no frames of its own while the preview stands still:
// it used to poll for a preview picture by rebuilding the window five times a
// second, which on Windows re-rasterised and re-uploaded the whole window for
// pictures that never arrived.
func TestRecordPageIsIdleWithoutChanges(t *testing.T) {
	a := recorderBarApp(t)
	a.sourceID = "display-1"
	pv := capture.NewPreviewer(stubBackend{})
	t.Cleanup(pv.Stop)
	a.Preview = pv
	a.wirePreview()
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	if !pv.Active() {
		t.Fatal("the preview is not running, so idling proves nothing")
	}
	if tt.FrameRequested() {
		t.Fatal("the record page asked for another frame while nothing changed")
	}
	before := tt.Stats()
	tt.Advance(time.Second)
	got := statDelta(before, tt.Stats())
	if got.Frames != 0 || got.Made != 0 || got.Measured != 0 || got.Shaped != 0 || got.Bindings != 0 {
		t.Fatalf("a second idle on the record page did %+v; want no frames or node work", got)
	}
}

// Moving the pointer across the record page and hovering one of its controls
// restyles elements in place: it must not remake the view, measure or shape
// text, or run bindings, or the mouse lags wherever the page is open.
func TestPointerMovementDoesNotRebuildTheRecordPage(t *testing.T) {
	a := recorderBarApp(t)
	a.sourceID = "display-1"
	pv := capture.NewPreviewer(stubBackend{})
	t.Cleanup(pv.Stop)
	a.Preview = pv
	a.wirePreview()
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()

	before := tt.Stats()
	for _, p := range []ui.Point{
		{X: 37, Y: 60}, {X: 37, Y: 100}, {X: 37, Y: 150}, {X: 37, Y: 200},
		{X: 500, Y: 60}, {X: 700, Y: 300}, {X: 900, Y: 500}, {X: 1100, Y: 300},
	} {
		tt.MoveTo(p)
	}
	got := statDelta(before, tt.Stats())
	if got.Hovers == 0 {
		t.Fatal("the pointer moves never reached the engine")
	}
	if got.Made != 0 || got.Measured != 0 || got.Shaped != 0 || got.Bindings != 0 {
		t.Fatalf("moving the pointer over the record page did %+v; want only restyling and repaint", got)
	}

	before = tt.Stats()
	if err := tt.Hover("Screen"); err != nil {
		t.Fatal(err)
	}
	got = statDelta(before, tt.Stats())
	if got.Restyled == 0 {
		t.Errorf("hovering Screen restyled nothing: %+v", got)
	}
	if got.Made != 0 || got.Measured != 0 || got.Shaped != 0 || got.Bindings != 0 {
		t.Fatalf("hovering a control did %+v; want only restyling and repaint", got)
	}
}

// queuedUpdates is how many frames the window's main loop is queued to run:
// without an OS window update() leaves its closures in a.queue, so each entry
// is one frame a real window would be asked for.
func queuedUpdates(a *App) int {
	a.queueMu.Lock()
	defer a.queueMu.Unlock()
	return len(a.queue)
}

// Forty level samples a second (both endpoints at twenty) must ask the window
// for one frame every audioMeterFrame, not one frame per sample: rebuilding the
// whole window for each sample is what made the recorder page stutter on
// Windows.
func TestMeterSamplesShareOneFrame(t *testing.T) {
	old := audioMeterFrame
	audioMeterFrame = 80 * time.Millisecond
	defer func() { audioMeterFrame = old }()
	a := recorderBarApp(t)
	a.recording = true
	a.startedAt = time.Now()
	tt := ui.NewTester(rooted(func() {
		a.drain()
		a.frame(a.applyTheme())
	}), WideWidth, WideHeight)
	tt.Frame()
	a.drain()
	if n := queuedUpdates(a); n != 0 {
		t.Fatalf("settling left %d queued updates", n)
	}

	levels := a.recordingLevels()
	for i := 0; i < 40; i++ {
		if i%2 == 0 {
			levels("mic", 0.25)
		} else {
			levels("system", 0.5)
		}
	}
	if n := queuedUpdates(a); n != 1 {
		t.Fatalf("40 samples queued %d frames, want 1", n)
	}
	a.drain()
	if n := queuedUpdates(a); n != 0 {
		t.Fatalf("draining left %d queued updates", n)
	}
	if len(a.micWave.levels) == 0 || len(a.speakerWave.levels) == 0 {
		t.Fatalf("the frame did not apply the queued levels: mic %v, system %v", a.micWave.levels, a.speakerWave.levels)
	}
}

// A live caption frame lays out only the newest liveRenderMax lines: a long
// meeting must cost the same per revision in node work as a short one, or
// every partial would remeasure and reshape the whole history.
func TestLiveCaptionFrameWorkIsCapped(t *testing.T) {
	frameWork := func(lines int) ui.Stats {
		a := recorderBarApp(t)
		a.recording = true
		a.startedAt = time.Now()
		a.captionsOpen = true
		for i := 1; i <= lines; i++ {
			a.late = append(a.late, liveLine{at: int64(i * 1000), utterance: int64(i), text: "line of live captions to fill the scroll view", final: true})
		}
		tt := ui.NewTester(rooted(func() { a.liveTranscript(a.applyTheme()) }), 340, 320)
		tt.Frame()
		before := tt.Stats()
		a.reviseLive(asr.LiveSubtitle{Utterance: int64(lines + 1), Text: "new partial line"})
		tt.Frame()
		return statDelta(before, tt.Stats())
	}
	atCap := frameWork(liveRenderMax)
	long := frameWork(1000)
	if long.Frames == 0 {
		t.Fatal("the revision drew no frame")
	}
	if long.Made != atCap.Made || long.Measured != atCap.Measured || long.Shaped != atCap.Shaped {
		t.Fatalf("a 1000-line history costs %+v per frame, %d lines costs %+v: the render cap is gone",
			long, liveRenderMax, atCap)
	}
	if long.Made > 1200 || long.Measured > 2000 || long.Shaped > 500 {
		t.Fatalf("one live caption frame did %+v; want it under the capped budget (<=1200 made, <=2000 measured, <=500 shaped)", long)
	}
}
