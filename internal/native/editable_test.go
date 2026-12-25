package native

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Text edited in place: a click makes it a field, Enter or leaving the field
// saves, Escape puts it back, and an unchanged or blank text saves nothing.
func TestEditableSavesInPlace(t *testing.T) {
	a := &App{}
	value, saved := "Speaker 1", []string{}
	tt := ui.NewTester(rooted(func() {
		th := ui.LightTheme()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(40)).Children(func() {
			a.editable(th, "name", "Rename speaker", value, 13, 500, pal(th).Label, func(text string) {
				saved = append(saved, text)
				value = text
			})
			ui.ButtonBase().Label("Elsewhere").Style(s.Width(100), s.Height(30)).Focusable()
		})
	}), 400, 300)
	tt.Frame()
	edit := func() {
		t.Helper()
		if err := tt.Click("Rename speaker"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}

	edit()
	a.editText = "Ana Ruiz"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if strings.Join(saved, ",") != "Ana Ruiz" || a.editKey != "" {
		t.Fatalf("Enter saved %q, still editing %q", saved, a.editKey)
	}

	edit()
	a.editText = "Chen Ligan"
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(saved) != 1 || value != "Ana Ruiz" || a.editKey != "" {
		t.Fatalf("Escape saved %q, still editing %q", saved, a.editKey)
	}

	edit()
	a.editText = "Jonas Keller"
	tt.Frame()
	if err := tt.Click("Elsewhere"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if strings.Join(saved, ",") != "Ana Ruiz,Jonas Keller" || a.editKey != "" {
		t.Fatalf("leaving the field saved %q, still editing %q", saved, a.editKey)
	}

	edit()
	a.editText = "   "
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(saved) != 2 {
		t.Fatalf("a blank name was saved: %q", saved)
	}
}

// The library header shows title, count and filter pills on the left, search,
// layout switch and Import on the right, and a right-hand inspector panel on
// desktop.
func TestLibraryHeadIsTheSearch(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	title, okTitle := tt.Find("Library")
	count, countOK := tt.Find("1 item")
	search, okSearch := tt.Find("Search the library")
	list, okList := tt.Find("List view")
	import_, okImport := tt.Find("Add a media file to the library")
	if !okTitle || !countOK || !okSearch || !okList || !okImport {
		t.Fatalf("library toolbar missing elements: %q", tt.Texts())
	}
	if !(title.X < count.X && count.X < search.X && search.X+search.W <= list.X && list.X < import_.X) {
		t.Errorf("toolbar order mismatch: title=%+v count=%+v search=%+v list=%+v import=%+v",
			title, count, search, list, import_)
	}
	// Right-hand inspector displays metadata and Processing actions for the
	// selected item, and Open enters playback.
	for _, want := range []string{"Info", "Processing", "Format"} {
		if !tt.HasText(want) {
			t.Errorf("library inspector missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("inspector Open action failed: %v", err)
	}
	tt.Frame()
	if a.sel == 0 {
		t.Error("clicking Open in library inspector did not open playback")
	}
}

// An item page: the media list has no New Recording button, the header closes
// on the right, and transcripts show timestamps only without speaker timelines.
func TestItemPageSpeakersAndClose(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	for i := 0; i < 40 && !tt.HasText("first line"); i++ {
		tt.Frame()
	}
	if _, ok := tt.Find("New Recording"); ok {
		t.Error("the media list still offers New Recording")
	}
	title, _ := tt.Find("Rename")
	closeButton, ok := tt.Find("Close")
	if !ok || closeButton.X < title.X+title.W {
		t.Fatalf("the close button is not right of the title: %+v %+v", closeButton, title)
	}
	if _, ok := tt.Find("Speaker 1 speaking"); ok {
		t.Errorf("speaker timeline should not be shown under the player: %q", tt.Texts())
	}
	if tt.HasText("Speaker 1") {
		t.Errorf("transcript lines should show timestamps only, not Speaker 1: %q", tt.Texts())
	}
	if !tt.HasText("0:00") || !tt.HasText("0:02") {
		t.Errorf("transcript lines missing timestamps: %q", tt.Texts())
	}
}

// The item page lines its player up with what is around it: its left edge
// with the title's, also when Show Sidebar comes before the title, and its
// top with the document card's. The file's facts are gone from under it.
func TestItemPageAlignsThePlayer(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	for _, size := range [][2]int{{WideWidth, WideHeight}, {900, 620}} {
		tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
		tt.Frame()
		title, _ := tt.Find("Rename")
		player, ok := tt.Find("Player")
		card, cardOK := tt.Find("Transcript and summary")
		if !ok || !cardOK {
			t.Fatalf("%dx%d: no player or document card: %q", size[0], size[1], tt.Texts())
		}
		if player.X != title.X {
			t.Errorf("%dx%d: the player starts at x=%v, the title at x=%v", size[0], size[1], player.X, title.X)
		}
		if player.Y != card.Y {
			t.Errorf("%dx%d: the player's top is at y=%v, the card's at y=%v", size[0], size[1], player.Y, card.Y)
		}
		if _, ok := tt.Find("Speaking time"); ok {
			t.Errorf("%dx%d: Speaking time card should be removed", size[0], size[1])
		}
		if tl, ok := tt.Find("Scrub waveform"); !ok || tl.Y < player.Y+player.H {
			t.Errorf("%dx%d: waveform timeline %+v is not under the player %+v", size[0], size[1], tl, player)
		}
		// Clicking a timeline segment clip switches to Transcript, seeks
		// playback, and scrolls the transcript row into view immediately.
		if size[0] == WideWidth && len(a.segs) >= 2 {
			a.tab = tabSummary
			tt.Frame()
			wantLabel := a.tr("Seek to ") + fmtDuration(a.segs[1].StartMs)
			scrubBox, _ := tt.Find("Scrub waveform")
			clicked := false
			for _, n := range tt.AccessAll() {
				if n.Name == wantLabel && n.Role == ui.RoleButton && n.Bounds.Y > scrubBox.Y+scrubBox.H {
					tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
					clicked = true
					break
				}
			}
			if !clicked {
				t.Fatalf("failed to find timeline segment clip %q", wantLabel)
			}
			if a.tab != tabTranscript || a.scrollToSegID != 0 {
				t.Errorf("clicking segment 2 left tab=%d scrollToSegID=%d, want tabTranscript & 0 (consumed)", a.tab, a.scrollToSegID)
			}
			if got := a.playback.seekSeconds; got != float64(a.segs[1].StartMs)/1000 {
				t.Errorf("clicking segment 2 sought to %v s, want %v s", got, float64(a.segs[1].StartMs)/1000)
			}
		}
		for _, label := range []string{"Search the subtitles", "Export the transcript"} {
			if _, ok := tt.Find(label); !ok {
				t.Errorf("%dx%d: the tab bar lost %q", size[0], size[1], label)
			}
		}
		for _, text := range tt.Texts() {
			switch text {
			case "Source", "File", "Saved to", "Language":
				t.Errorf("%dx%d: the page still shows %q", size[0], size[1], text)
			}
		}
	}
}

// A finished transcript offers Transcribe again at the bottom, left of the
// line count.
func TestTranscribeAgainBesideTheLineCount(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	for i := 0; i < 40 && !tt.HasText("first line"); i++ {
		tt.Frame()
	}
	again, ok := tt.Find("Transcribe again")
	lines, linesOK := tt.Find("2 lines")
	if !ok || !linesOK || again.X+again.W > lines.X || again.Y+again.H < lines.Y || again.Y > lines.Y+lines.H {
		t.Fatalf("Transcribe again is not left of the line count: %+v %+v %q", again, lines, tt.Texts())
	}
}
