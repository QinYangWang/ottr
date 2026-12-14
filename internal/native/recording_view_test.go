package native

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
	tt := ui.NewTester(rooted(func() {
		t := a.applyTheme()
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.navSidebar(t)
			ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(func() { a.recorderPage(t) })
		})
	}), WideWidth, WideHeight)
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
