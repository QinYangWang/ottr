package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/models"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

func TestTranscribeSteps(t *testing.T) {
	states := func(p float64) []stepState {
		var out []stepState
		for _, s := range transcribeSteps(p) {
			out = append(out, s.state)
		}
		return out
	}
	tests := []struct {
		p    float64
		want []stepState
	}{
		{0, []stepState{stepDone, stepActive, stepQueued, stepQueued}},
		{asr.PhaseRecognizing, []stepState{stepDone, stepDone, stepActive, stepQueued}},
		{0.5, []stepState{stepDone, stepDone, stepActive, stepQueued}},
		{asr.PhaseSaving, []stepState{stepDone, stepDone, stepDone, stepActive}},
		{1, []stepState{stepDone, stepDone, stepDone, stepDone}},
	}
	for _, tc := range tests {
		got := states(tc.p)
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("p=%v: steps %v, want %v", tc.p, got, tc.want)
				break
			}
		}
	}
}

func TestDayGroupAndShortDir(t *testing.T) {
	a := &App{}
	now := time.Date(2026, 11, 5, 13, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-time.Hour), "Today"},
		{time.Date(2026, 11, 4, 23, 59, 0, 0, time.Local), "Yesterday"},
		{time.Date(2026, 11, 3, 9, 0, 0, 0, time.Local), "Nov 3"},
	} {
		if got := a.dayGroup(now, tc.at); got != tc.want {
			t.Errorf("dayGroup(%v) = %q, want %q", tc.at, got, tc.want)
		}
	}
	if got := a.groupLabel("Today"); got != "Today" {
		t.Errorf("groupLabel = %q", got)
	}
}

// A path is written as its system writes it: whole, with backslashes, on
// Windows; with the home folder as ~ on macOS and Linux.
func TestDisplayPath(t *testing.T) {
	for _, tc := range []struct{ goos, home, path, want string }{
		{"windows", `C:\Users\me`, `C:\Users\me\Videos\Ottr`, `C:\Users\me\Videos\Ottr`},
		{"windows", `C:\Users\me`, `D:/Media/Ottr`, `D:\Media\Ottr`},
		{"darwin", "/Users/me", "/Users/me/Movies/Ottr", "~/Movies/Ottr"},
		{"darwin", "/Users/me/", "/Users/me", "~"},
		{"linux", "/home/me", "/home/meg/Videos", "/home/meg/Videos"},
		{"linux", "/home/me", "/mnt/data/ottr.db", "/mnt/data/ottr.db"},
		{"linux", "", "/home/me/x", "/home/me/x"},
		{"windows", `C:\Users\me`, "", "—"},
	} {
		if got := displayPathFor(tc.goos, tc.home, tc.path); got != tc.want {
			t.Errorf("displayPathFor(%s, %q, %q) = %q, want %q", tc.goos, tc.home, tc.path, got, tc.want)
		}
	}
}

// waitFor draws frames until the window says text, or fails.
func waitFor(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for i := 0; i < 200 && !tt.HasText(text); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText(text) {
		t.Fatalf("the window never said %q: %q", text, tt.Texts())
	}
}

// A transcription in progress shows how much of the recording it has read and
// the step it is on, and Cancel stops it.
func TestTranscribingPanel(t *testing.T) {
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`UPDATE media SET transcript_status = 'pending' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	half := asr.PhaseRecognizing + 0.5*(asr.PhaseSpeakers-asr.PhaseRecognizing)
	if _, err := a.Jobs.Run(id, jobs.KindTranscribe, func(ctx context.Context, progress func(float64)) error {
		progress(half)
		<-ctx.Done()
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1280, 800)
	waitFor(t, tt, "Transcription progress")
	// The step it is in, the share done in all on the right, and the bar.
	percent := fmt.Sprintf("%d%%", int(half*100))
	for _, want := range []string{"Transcribing", percent} {
		if !tt.HasText(want) {
			t.Errorf("the panel lacks %q: %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"Processing on this computer", "Saved to disk", "queued", "Summarize"} {
		if tt.HasText(gone) {
			t.Errorf("the panel still shows %q", gone)
		}
	}
	// Stop is an x to the right of the whole indicator, not under it.
	progress, _ := tt.Find("Transcription progress")
	stop, ok := tt.Find("Stop this job")
	if !ok || stop.X < progress.X+progress.W || stop.Y > progress.Y+progress.H || stop.Y+stop.H < progress.Y {
		t.Errorf("Stop is not right of the progress: %+v %+v", stop, progress)
	}
	if err := tt.Click("Stop this job"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if job, ok := a.Jobs.Latest(id); ok && !job.Running() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the job did not stop")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A transcription that fails on the media shown opens the failure dialog,
// which says where it stopped and is dismissed by Later; the list marks it.
func TestFailedTranscriptionDialog(t *testing.T) {
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`UPDATE media SET transcript_status = 'pending' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	quarter := asr.PhaseRecognizing + 0.25*(asr.PhaseSpeakers-asr.PhaseRecognizing)
	if _, err := a.Jobs.Run(id, jobs.KindTranscribe, func(ctx context.Context, progress func(float64)) error {
		progress(quarter)
		<-release
		db.Exec(`UPDATE media SET transcript_status = 'error' WHERE id = ?`, id)
		return errors.New("the model ran out of memory")
	}); err != nil {
		t.Fatal(err)
	}
	a.reload()
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1280, 800)
	waitFor(t, tt, "Transcription progress")
	close(release)
	waitFor(t, tt, "Transcription failed")
	if !tt.HasText("the model ran out of memory") {
		t.Errorf("the dialog does not say why: %q", tt.Texts())
	}
	waitFor(t, tt, "“standup” stopped at 0:15 of 1:01. The video is safe — only the text is incomplete.")
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.failedOpen || tt.HasText("Open settings") {
		t.Fatalf("Dismiss left the dialog open: %q", tt.Texts())
	}
	a.closeDetail()
	a.reload()
	waitFor(t, tt, "Failed")
	waitFor(t, tt, "· transcript stopped at 0:15")
}

// Deleting a recording can keep its transcript as text beside where it was.
func TestDeleteKeepsTranscript(t *testing.T) {
	a, id, db := newTestAppDB(t)
	dir := t.TempDir()
	video := filepath.Join(dir, "standup.mp4")
	if err := os.WriteFile(video, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE media SET path = ? WHERE id = ?`, video, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	tt := ui.NewTester(a.view, 1280, 800)
	a.askDelete(id)
	waitFor(t, tt, "Delete this recording?")
	if err := tt.Click("Keep the transcript as a .txt file"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.keepText {
		t.Fatal("the checkbox did not keep its state")
	}
	if err := tt.Click("Delete recording"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && len(a.media) > 0; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if len(a.media) != 0 {
		t.Fatal("the recording is still listed")
	}
	data, err := os.ReadFile(filepath.Join(dir, "standup.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "[0:00] first line\n[0:02] second line\n" {
		t.Errorf("the kept transcript says %q", data)
	}
	if _, err := os.Stat(video); !os.IsNotExist(err) {
		t.Errorf("the video is still on disk: %v", err)
	}
}

func TestKeepingTranscriptPreservesExistingTextFiles(t *testing.T) {
	for _, tc := range []struct {
		source, title, confirm string
		keepMedia              bool
	}{
		{"recording", "Delete this recording?", "Delete recording", false},
		{"import", "Remove this file from the library?", "Remove", true},
	} {
		t.Run(tc.source, func(t *testing.T) {
			a, id, db := newTestAppDB(t)
			wav := writeWAV(t, 8000, 500*time.Millisecond)
			dir := filepath.Dir(wav)
			if _, err := db.Exec(`UPDATE media SET path = ?, source = ?, has_video = 0 WHERE id = ?`, wav, tc.source, id); err != nil {
				t.Fatal(err)
			}
			existing := map[string]string{"voice.txt": "original notes", "voice (1).txt": "more notes"}
			for name, contents := range existing {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			a.reload()
			tt := ui.NewTester(a.view, 1280, 800)
			a.askDelete(id)
			waitFor(t, tt, tc.title)
			if err := tt.Click("Keep the transcript as a .txt file"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click(tc.confirm); err != nil {
				t.Fatal(err)
			}
			drawUntil(t, tt, "the library entry to be removed", func() bool {
				_, ok := a.byID(id)
				return !ok
			})

			existing["voice (2).txt"] = "[0:00] first line\n[0:02] second line\n"
			for name, want := range existing {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != want {
					t.Errorf("%s = %q, error: %v; want %q", name, got, err, want)
				}
			}
			_, err := os.Stat(wav)
			if (tc.keepMedia && err != nil) || (!tc.keepMedia && !os.IsNotExist(err)) {
				t.Errorf("WAV should remain = %t; stat error: %v", tc.keepMedia, err)
			}
		})
	}
}

// The export dialog picks a format and options, and hands them to the
// transcript service as it takes them.
func TestExportDialog(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1280, 800)
	waitFor(t, tt, "first line")
	if err := tt.Click("Export the transcript"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "SRT subtitles")
	waitFor(t, tt, "standup · 2 segments")
	if !tt.HasText("Export .srt") {
		t.Fatalf("SRT is not the default: %q", tt.Texts())
	}
	if err := tt.Click("Plain text"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Export .txt")
	m, _ := a.current()
	a.trans.Segments = []translate.TranslationSegment{{SegmentID: a.segs[0].ID, TranslatedText: "第一行"}}
	a.exportTranslation = true
	opts := a.exportOptions(m)
	if opts.Speakers || !opts.Timestamps || opts.Translation[a.segs[0].ID] != "第一行" || opts.Preamble != "" {
		t.Errorf("options = %+v", opts)
	}
	a.exportFormat = "md"
	a.sum.ContentMarkdown = "# standup\n"
	if got := a.exportOptions(m).Preamble; got != "# standup\n" {
		t.Errorf("the Markdown file does not start with the summary: %q", got)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.exportOpen {
		t.Error("Cancel left the dialog open")
	}
}

// The summary tab shows what the service stored, chapters and highlights with
// their times.
func TestSummaryTab(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	a.tab = 1
	a.sumLoaded = true
	a.sum = summary.Summary{
		Overview: "The team planned the release.", Model: "deepseek-chat",
		ContentMarkdown: "# standup\n", ActionItems: []string{"Fix the dialog"},
		Chapters:   []summary.Chapter{{StartMs: 8000, Title: "Export dialog blocker"}},
		Highlights: []summary.Highlight{{StartMs: 8000, Note: "The one thing blocking us."}},
	}
	tt := ui.NewTester(a.view, 1280, 800)
	waitFor(t, tt, "The team planned the release.")
	// Section labels are set as written (kit.Label).
	for _, want := range []string{"Chapters", "0:08", "Export dialog blocker",
		"Action items", "Fix the dialog", "The one thing blocking us."} {
		if !tt.HasText(want) {
			t.Errorf("the summary lacks %q: %q", want, tt.Texts())
		}
	}
	if _, ok := tt.Find("Generate again"); !ok {
		t.Error("no way to generate the summary again")
	}
	if _, ok := tt.Find("Copy the summary"); !ok {
		t.Error("no way to copy the summary")
	}
}

func TestRepeatWAVImportSelectsExistingEntryWithoutTranscribingAgain(t *testing.T) {
	a, otherID := newTestApp(t)
	path := writeWAV(t, 8000, 500*time.Millisecond)
	first, err := a.Lib.AddFiles([]string{path})
	if err != nil || len(first) != 1 || !first[0].Added || !first[0].HasAudio {
		t.Fatalf("first import: %v, error: %v", first, err)
	}
	a.finishImport(first, false, "", "en")
	id := first[0].ID
	job, ok := a.Jobs.Latest(id)
	if !ok || job.Kind != jobs.KindImport {
		t.Fatalf("first import didn't start a transcription job: %+v", job)
	}

	sep := string(filepath.Separator)
	alias := filepath.Dir(path) + sep + "." + sep + filepath.Base(path)
	for _, input := range []string{path, alias} {
		a.selectMedia(otherID)
		again, err := a.Lib.AddFiles([]string{input})
		if err != nil || len(again) != 1 || again[0].Added || again[0].ID != id || again[0].Path != path {
			t.Fatalf("repeat import did not reuse media %d: %v, error: %v", id, again, err)
		}
		a.finishImport(again, false, "", "en")
		if a.sel != id {
			t.Errorf("repeat import selected media %d, want %d", a.sel, id)
		}
	}

	count := 0
	for _, m := range a.media {
		if m.Path == path {
			count++
		}
	}
	if count != 1 {
		t.Errorf("reloaded library has %d entries for the WAV, want 1", count)
	}
	drawUntil(t, ui.NewTester(a.view, 1280, 800), "the import job to finish", func() bool {
		latest, ok := a.Jobs.Latest(id)
		return ok && !latest.Running()
	})
	if latest, ok := a.Jobs.Latest(id); !ok || latest.ID != job.ID {
		t.Errorf("repeat import ran another job: original ID %d, latest %+v", job.ID, latest)
	}
}

func TestRemovingImportKeepsOriginalFile(t *testing.T) {
	a, _, db := newTestAppDB(t)
	path := writeWAV(t, 8000, 500*time.Millisecond)
	added, err := a.Lib.AddFiles([]string{path})
	if err != nil || len(added) != 1 {
		t.Fatalf("imported files: %v, error: %v", added, err)
	}
	id := added[0].ID

	a.reload()
	tt := ui.NewTester(a.view, 1280, 800)
	a.askDelete(id)
	waitFor(t, tt, "Remove this file from the library?")
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if _, ok := a.byID(id); !ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if _, ok := a.byID(id); ok {
		t.Fatal("the import is still listed")
	}
	var rows int
	if err := db.QueryRow("SELECT count(*) FROM media WHERE id = ?", id).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("media rows after removing the import: %d, error: %v", rows, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the original file should still exist: %v", err)
	}
}

// An empty library offers both ways to fill it.
func TestEmptyLibraryOffersRecordAndImport(t *testing.T) {
	a, id := newTestApp(t)
	a.removeMedia(id, false)
	tt := ui.NewTester(a.view, 1280, 800)
	for i := 0; i < 200 && len(a.media) > 0; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	waitFor(t, tt, "Record your first screen")
	if !tt.HasText("Import media") {
		t.Errorf("no import in the empty library: %q", tt.Texts())
	}
}

// The stage label follows the transcription through its steps.
func TestTranscribeStageFollowsTheSteps(t *testing.T) {
	a := &App{}
	a.details.loaded = true // no models folder to read in this test
	for _, tc := range []struct {
		p    float64
		want string
	}{
		{0, "Extracting audio"},
		{asr.PhaseRecognizing, "Transcribing"},
		{asr.PhaseSaving, "Saving the transcript"},
		{1, "Saving the transcript"},
	} {
		if got := a.transcribeStage(jobs.Job{Progress: tc.p}); got != tc.want {
			t.Errorf("p=%v: stage %q, want %q", tc.p, got, tc.want)
		}
	}
	a.details.model = "SenseVoice Small"
	if got := a.transcribeStage(jobs.Job{Progress: asr.PhaseRecognizing}); got != "Transcribing with SenseVoice" {
		t.Errorf("the recognizing stage says %q", got)
	}
}

// "Transcribing with" names the model chosen now: switching models used to
// leave it naming the one read first.
func TestTranscribingNamesTheModelChosen(t *testing.T) {
	a, _ := newTestApp(t)
	base := a.MM.ModelsDir()
	files := map[string][]string{
		"crispasr-sensevoice-small-q4_k": {"sensevoice-small-q4_k.gguf"},
		"crispasr-qwen3-asr-0.6b-q4_k":   {"qwen3-asr-0.6b-q4_k.gguf"},
	}
	for dir, names := range files {
		for _, name := range names {
			p := filepath.Join(base, dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("dummy"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	stage := func(want string) {
		t.Helper()
		got := ""
		for i := 0; i < 200; i++ {
			a.drain()
			if got = a.transcribeStage(jobs.Job{Progress: asr.PhaseRecognizing}); got == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("the stage says %q, want %q", got, want)
	}
	if err := a.MM.Select(filepath.Join(base, "crispasr-qwen3-asr-0.6b-q4_k")); err != nil {
		t.Fatal(err)
	}
	stage("Transcribing with Qwen3")
	a.useModel(models.Offer{Path: filepath.Join(base, "crispasr-sensevoice-small-q4_k")})
	stage("Transcribing with SenseVoice")
}

// A media item's page is the library's: playing a recording opened from the
// recorder lit Record, in the rail and in the sidebar.
func TestMediaPageLightsTheLibrary(t *testing.T) {
	a, id := newTestApp(t)
	a.reload()
	a.showRecorder()
	if !a.recordLit() || a.libraryLit(filterAll) {
		t.Fatal("the recorder does not light Record alone")
	}
	a.openDetail(id)
	if a.recordLit() || !a.libraryLit(filterAll) {
		t.Fatalf("a media page lights Record=%v, All Media=%v", a.recordLit(), a.libraryLit(filterAll))
	}
}
