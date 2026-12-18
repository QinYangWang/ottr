package native

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// rootRemakesSince returns how many root remakes and total runs the whole
// window made since n. MyGo's inspector warns when the root Dynamic is remade
// three frames in a row within 250ms with over 100 nodes; a single click should
// never need more than one run, and its async save must not add another.
func rootRemakesSince(tt *ui.Tester, n int) (entries, runs int) {
	for _, r := range tt.Remakes()[n:] {
		if strings.Contains(r.At, "internal/native/kit/changed.go") {
			entries++
			runs += r.Runs
		}
	}
	return entries, runs
}

// Clicking settings switches remakes the window once, not twice through a
// pending report, so MyGo's remake inspector stays quiet.
func TestSettingsSwitchesDoNotBurstRemakes(t *testing.T) {
	a, _, _ := newTestAppDB(t)
	a.settingsOpen, a.settingsTab = true, tabTranslate
	tt := productionTester(a, WideWidth, 1500)
	tt.Frame()
	waitProductionText(t, a, tt, "Prompt templates")
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	clickSwitch := func(label string) {
		t.Helper()
		sw, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("no switch %q: %q", label, tt.Texts())
		}
		n := len(tt.Remakes())
		tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
		for i := 0; i < 4; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		entries, runs := rootRemakesSince(tt, n)
		if entries > 1 || runs > 1 {
			t.Errorf("clicking %q remade the window %d time(s) in %d run(s); want once", label, entries, runs)
		}
		// Separate actions by more than MyGo's 250ms inspector window.
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	clickSwitch("Correct speech recognition errors")
	waitUntil(t, tt, "correct-source switch did not save on", func() bool {
		return a.Trans.GetSettings().CorrectSource
	})
	clickSwitch("Translate and summarize imports")
	clickSwitch("Correct speech recognition errors")
	// Advancing the Tester's animation clock does not wait for the async
	// SQLite save. Windows CI can need real scheduler time here.
	waitUntil(t, tt, "correct-source switch did not save off", func() bool {
		return !a.Trans.GetSettings().CorrectSource
	})
}
