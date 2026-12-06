package native

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// While recording, the whole window shows the clock once, in the recording
// page's side card: no toolbar island, no clock in the sidebar.
func TestRecordingShowsOneClock(t *testing.T) {
	a, _ := newTestApp(t)
	a.recording = true
	a.startedAt = time.Now().Add(-23 * time.Second)
	// a.view would mirror the test recorder, which is idle; draw the frame's
	// parts directly instead.
	tt := ui.NewTester(func(c *ui.Context) {
		t := a.applyTheme(c)
		ui.Row(c).Fill().Children(func() {
			a.navSidebar(c, t)
			ui.Column(c).Grow(1).FillHeight().Children(func() { a.recorderPage(c, t) })
		})
	}, WideWidth, WideHeight)
	tt.Frame()
	count := 0
	for _, text := range tt.Texts() {
		if strings.HasSuffix(text, "0:23") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("the window shows the recording clock %d times: %q", count, tt.Texts())
	}
}
