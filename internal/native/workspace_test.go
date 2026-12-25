package native

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"

	"ottr/internal/summary"
)

func TestLibraryRestoresViewedItem(t *testing.T) {
	a, ids, _ := previewApp(t)
	a.closeDetail()
	a.libraryGridView = false
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	const title = "Lumen Studio — customer call"
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sel != ids[title] {
		t.Fatalf("opened %d instead of %d", a.sel, ids[title])
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sel != 0 || a.inspectID != ids[title] {
		t.Fatalf("returned to sel=%d inspector=%d, want %d", a.sel, a.inspectID, ids[title])
	}
}

func TestLibraryToolsFitResizedWindow(t *testing.T) {
	for _, w := range []float32{560, 800, 900, 960, 1100, 1280, 1600} {
		a, _ := newTestApp(t)
		tt := ui.NewTester(a.view, w, 720)
		tt.Frame()
		search, ok := tt.Find("Search the library")
		if !ok || search.W < 100 {
			t.Errorf("width %v: search too small: %+v", w, search)
		}
		end := w - 8
		if preview, ok := tt.Find("Open"); ok {
			end = preview.X
		}
		for _, label := range []string{"Library", "All", "Recordings", "Imports", "Summaries", "Search the library", "Grid view", "List view", "Add a media file to the library"} {
			r, ok := tt.Find(label)
			if !ok || r.X < 8+railWidth || r.X+r.W > end || r.W <= 0 {
				t.Errorf("width %v: %q outside library ending at %v: %+v", w, label, end, r)
			}
		}
	}
}

func TestPlaybackTimelineAtChapterBoundary(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	a.sumLoaded = true
	a.sum.Chapters = []summary.Chapter{{StartMs: 0, Title: "Opening remarks"}, {StartMs: 2000, Title: "Discussion"}}
	a.playback = playback{id: id, paused: true, loading: true}
	tt := ui.NewTester(a.view, 1280, 800)
	waitFor(t, tt, "Opening remarks")
	waitFor(t, tt, "second line")
	if err := tt.Click("second line"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.playback.offset != 2*time.Second || !tt.HasText("Discussion") || tt.HasText("Opening remarks") {
		t.Fatalf("chapter did not follow transcript seek: %v %q", a.playback.offset, tt.Texts())
	}
}

func TestPlaybackWorkspaceFits(t *testing.T) {
	for _, w := range []float32{380, 420, 560, 760, 800, 900, 1280, 1600} {
		a, id := newTestApp(t)
		a.openDetail(id)
		tt := ui.NewTester(a.view, w, 560)
		tt.SetTitleBar(ui.TitleBar{Height: TitleBarHeight, Right: 138})
		waitFor(t, tt, "second line")
		tt.Frame()
		first, found := tt.Find("first line")
		footer, _ := tt.Find("Transcribe again")
		if !found || first.Y+first.H > footer.Y {
			t.Errorf("width %v: first transcript line %v hidden behind footer %v", w, first, footer)
		}
		labels := []string{"Rename", "Player", "Transcript", "Summary", "Translation", "Transcription", "Export the transcript", "Search the subtitles"}
		if w >= narrowMaxWidth {
			labels = append(labels, "Scrub waveform")
		}
		for _, label := range labels {
			r, ok := tt.Find(label)
			if !ok || r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > w || r.Y+r.H > 560 {
				t.Errorf("width %v: %s does not fit: %+v", w, label, r)
			}
		}
	}
}

func TestLibraryOpensCardWithoutInspector(t *testing.T) {
	a, id := newTestApp(t)
	a.libraryGridView = true
	tt := productionTester(a, 800, 700)
	tt.Frame()
	if _, ok := tt.Find("Open"); ok {
		t.Fatal("inspector should collapse at 800px")
	}
	if err := tt.Click("standup"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sel != id {
		t.Fatalf("card selected %d, want %d", a.sel, id)
	}
}

func TestLibrarySourceDistinguishesAudioAndVideo(t *testing.T) {
	a, _ := newTestApp(t)
	a.language = "zh"
	for _, tc := range []struct {
		video bool
		label string
		icon  *ui.SVG
	}{{true, "屏幕录制", iconVideo}, {false, "音频录制", iconWaveform}} {
		a.media[0].HasVideo = tc.video
		tt := ui.NewTester(a.view, 1280, 800)
		tt.Frame()
		if mediaSourceIcon(a.media[0]) != tc.icon || !tt.HasText("媒体来源") || !tt.HasText(tc.label) {
			t.Errorf("video=%v: expected matching icon and %s: %q", tc.video, tc.label, tt.Texts())
		}
	}
}

func TestVoiceWorkspacesStayVisibleWithRestoredSelection(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	if err := tt.Click("Voice Note"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Live summary") {
		t.Fatalf("Voice Note did not open: %q", tt.Texts())
	}

	// Simulate closePlayback restoring the viewed item asynchronously after navigation.
	a.sel = id
	kit.ChangedIn(a)
	tt.Frame()
	if !tt.HasText("Live summary") {
		t.Fatalf("restored playback selection hid Voice Note: %q", tt.Texts())
	}

	if err := tt.Click("Live Subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.sel = id
	kit.ChangedIn(a)
	tt.Frame()
	if !tt.HasText("Start Subtitles") {
		t.Fatalf("restored playback selection hid Live Subtitles: %q", tt.Texts())
	}
}
