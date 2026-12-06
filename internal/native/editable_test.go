package native

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
)

// Text edited in place: a click makes it a field, Enter or leaving the field
// saves, Escape puts it back, and an unchanged or blank text saves nothing.
func TestEditableSavesInPlace(t *testing.T) {
	a := &App{}
	value, saved := "Speaker 1", []string{}
	tt := ui.NewTester(func(c *ui.Context) {
		th := ui.LightTheme()
		ui.Column(c).Fill().Padding(20).Gap(40).Children(func() {
			a.editable(c, th, "name", "Rename speaker", value, 13, 500, pal(th).Label, func(text string) {
				saved = append(saved, text)
				value = text
			})
			ui.ButtonBase(c).Label("Elsewhere").Size(100, 30).Focusable()
		})
	}, 400, 300)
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

// The library's head is its search: no title, and no Record button beside
// Import, which the rail's Record already is.
func TestLibraryHeadIsTheSearch(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	search, ok := tt.Find("Search the library")
	if !ok || search.Y > TitleBarHeight+48 || search.X < railWidth {
		t.Fatalf("the library's head is not its search: %+v %q", search, tt.Texts())
	}
	records := 0
	for _, text := range tt.Texts() {
		if text == "Record" {
			records++
		}
	}
	if records != 1 {
		t.Errorf("Record shows %d times, not only in the rail: %q", records, tt.Texts())
	}
	// The list/grid switch and Import sit right of the search, the count at
	// the far right.
	list, _ := tt.Find("List view")
	import_, ok := tt.Find("Add a media file to the library")
	count, countOK := tt.Find("1 item")
	if !ok || !countOK {
		t.Fatalf("the toolbar has no Import or count: %q", tt.Texts())
	}
	if !(search.X+search.W <= list.X && list.X < import_.X && import_.X+import_.W < count.X) {
		t.Errorf("the toolbar is not search, switch, Import, then the count: %+v %+v %+v %+v", search, list, import_, count)
	}
	if right := float32(WideWidth) - (count.X + count.W); right > 40 {
		t.Errorf("the count is not at the far right: %v from the edge", right)
	}
}

// An item page: the media list has no New Recording button, the header closes
// on the right, and under the player each speaker has a timeline whose name
// edits in place.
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
	track, ok := tt.Find("Speaker 1 speaking")
	play, _ := tt.Find("Play")
	if !ok || track.Y < play.Y || track.W < 200 {
		t.Fatalf("no speaker timeline under the player: %+v %q", track, tt.Texts())
	}
	if got := talkersOf([]asr.Segment{
		{StartMs: 0, EndMs: 1000, Speaker: 0},
		{StartMs: 1000, EndMs: 5000, Speaker: 1},
		{StartMs: 5000, EndMs: 6000, Speaker: 0},
		{StartMs: 6000, EndMs: 7000, Speaker: -1},
	}); len(got) != 2 || got[0].id != 1 || got[1].total != 2000 || len(got[1].turns) != 2 {
		t.Fatalf("talkers = %+v", got)
	}
}

// The item page lines its player up with what is around it: its left edge
// with the title's, also when Show Sidebar comes before the title, and its
// top with the document card's. The file's facts are gone from under it.
func TestItemPageAlignsThePlayer(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	for _, size := range [][2]int{{WideWidth, WideHeight}, {900, 620}} {
		tt := ui.NewTester(a.view, size[0], size[1])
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
		// The speakers sit in their own bordered card under the player, down
		// to the document card's bottom; search and export always show.
		speakers, ok := tt.Find("Speaking time")
		if !ok || speakers.Y < player.Y+player.H || speakers.Y+speakers.H != card.Y+card.H {
			t.Errorf("%dx%d: the speakers' card %+v is not under the player down to the document card %+v", size[0], size[1], speakers, card)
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

// A speaker renamed from the transcript keeps the name when the recording is
// opened again. The fixture was transcribed without the diarization models,
// so its one speaker is no library voice: the name is the recording's own.
func TestRenamedSpeakerSurvivesReopening(t *testing.T) {
	a, id := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	a.openDetail(id)
	waitUntil(t, tt, "the transcript did not open", func() bool { return tt.HasText("first line") })
	waitUntil(t, tt, "the speaker is not shown", func() bool { _, ok := tt.Find("Rename speaker"); return ok })
	if err := tt.Click("Rename speaker"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	a.editText = "Ana Ruiz"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, tt, "the rename was not applied", func() bool { return a.transcript.SpeakerNames[0] == "Ana Ruiz" })

	a.closeDetail()
	tt.Frame()
	a.openDetail(id)
	waitUntil(t, tt, "the transcript did not open again", func() bool { return a.trLoaded && tt.HasText("first line") })
	if got := a.transcript.SpeakerNames[0]; got != "Ana Ruiz" {
		t.Fatalf("opened again, the speaker is %q: %q", got, tt.Texts())
	}
	if !tt.HasText("Ana Ruiz") {
		t.Errorf("the transcript does not show the name: %q", tt.Texts())
	}
}

// A library voice renamed from a transcript is renamed in the library too,
// and the Speakers list, read before the rename, shows the new name.
func TestTranscriptRenameReachesTheSpeakerLibrary(t *testing.T) {
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`INSERT INTO speaker (id, name, embedding, created_at) VALUES (7, 'Speaker 7', x'00', datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE segment SET speaker = 7`); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1100, 720)
	a.loadSpeakers() // as the Speakers page did before the rename
	waitUntil(t, tt, "the library was not read", func() bool { return len(a.speakerLib) == 1 })
	a.openDetail(id)
	waitUntil(t, tt, "the speaker is not shown", func() bool { _, ok := tt.Find("Rename speaker"); return ok })
	if err := tt.Click("Rename speaker"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	a.editText = "Chen Ligan"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, tt, "the rename was not applied", func() bool { return a.transcript.SpeakerNames[7] == "Chen Ligan" })
	a.closeDetail()
	a.settingsOpen, a.settingsTab = true, tabSpeakers
	waitUntil(t, tt, "the Speakers page kept the old name", func() bool {
		return len(a.speakerLib) == 1 && a.speakerLib[0].Name == "Chen Ligan" && !tt.HasText("Speaker 7")
	})
}

// A speaker named on a transcript recorded without the speaker models is
// listed on the Speakers page, marked as having no voiceprint; renaming it
// there renames it on the transcript, and forgetting it takes it off.
func TestSpeakersPageListsNamesGivenOnTranscripts(t *testing.T) {
	a, id := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	a.openDetail(id)
	waitUntil(t, tt, "the speaker is not shown", func() bool { _, ok := tt.Find("Rename speaker"); return ok })
	if err := tt.Click("Rename speaker"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	a.editText = "Ana Ruiz"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, tt, "the rename was not applied", func() bool { return a.transcript.SpeakerNames[0] == "Ana Ruiz" })

	a.settingsOpen, a.settingsTab = true, tabSpeakers
	waitUntil(t, tt, "the Speakers page does not list the name", func() bool {
		return tt.HasText("Ana Ruiz") && tt.HasText("No voiceprint") && tt.HasText("1 recording · 1m · last heard "+a.date(time.Now()))
	})

	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.speakerEditText = "Ana R."
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the page kept the old name", func() bool { return tt.HasText("Ana R.") && !tt.HasText("Ana Ruiz") })
	a.closeSettings()
	waitUntil(t, tt, "the transcript kept the old name", func() bool { return a.trLoaded && a.transcript.SpeakerNames[0] == "Ana R." })

	a.settingsOpen, a.settingsTab = true, tabSpeakers
	waitUntil(t, tt, "the page did not open", func() bool { _, ok := tt.Find("Remove"); return ok && tt.HasText("No voiceprint") })
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the name was not forgotten", func() bool { return a.loadedSpeakers && len(a.speakerLib) == 0 })
	a.closeSettings()
	waitUntil(t, tt, "the transcript kept the forgotten name", func() bool {
		return a.trLoaded && a.transcript.SpeakerNames[0] == "" && tt.HasText("Speaker 1")
	})
}
