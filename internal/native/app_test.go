package native

import (
	"context"
	"database/sql"
	"errors"
	"image"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/providers"
	"ottr/internal/storage"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

// newTestApp builds an app over a real database, with one transcribed media
// file in it.
func newTestApp(t testing.TB) (*App, int64) {
	t.Helper()
	a, id, _ := newTestAppDB(t)
	return a, id
}

// newTestAppDB is newTestApp with the database, for tests that set up a state
// no service call reaches.
func newTestAppDB(t testing.TB) (*App, int64, *sql.DB) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lib := &library.Service{}
	lib.Open(db)
	js := &jobs.Service{}
	js.Open(db)
	mm := models.NewManager(t.TempDir(), t.TempDir())
	mm.Open(db)
	asrSvc := asr.NewService(lib, mm, js)
	trSvc, sumSvc := translate.NewService(lib, asrSvc, js), summary.NewService(lib, asrSvc, js)
	sumSvc.SetLocalEndpoint(trSvc.LocalSummaryEndpoint)
	asrSvc.Open(db)
	trSvc.Open(db)
	sumSvc.Open(db)
	a := &App{
		Lib: lib,
		Rec: &capture.Recorder{Lib: lib, Dir: t.TempDir()},
		ASR: asrSvc, Trans: trSvc, Sum: sumSvc, Jobs: js, MM: mm,
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO media (name, source, path, duration_ms, has_audio, has_video, created_at, transcript_status)
		VALUES ('standup', 'recording', '/tmp/standup.mp4', 61000, 1, 1, ?, 'done')`, now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	tr, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'zh', ?)`, id, now)
	if err != nil {
		t.Fatal(err)
	}
	trID, _ := tr.LastInsertId()
	if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text)
		VALUES (?, 1, 0, 2000, 'first line'), (?, 2, 2000, 4000, 'second line')`, trID, trID); err != nil {
		t.Fatal(err)
	}
	a.reload()
	return a, id, db
}

// The library lists what it recorded as cards, and opening one shows its
// transcript, which its tabs switch away from and back to.
func TestWindowShowsTranscript(t *testing.T) {
	a, id := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	// The list shows the file; its row opens the media's page.
	if !tt.HasText("standup") {
		t.Fatalf("the library does not list the recording: %q", tt.Texts())
	}
	tt.Frame()
	a.openDetail(id)
	tt.Frame()
	waitFor(t, tt, "first line")
	if !tt.HasText("first line") || !tt.HasText("second line") {
		t.Fatalf("the transcript did not show: %q", tt.Texts())
	}
	// The tab bar holds search, export and the two dropdowns; no row of
	// language selects sits under it any more.
	for _, label := range []string{"Search the subtitles", "Export the transcript", "Transcription", "Translation"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("the tab bar has no %q: %q", label, tt.Texts())
		}
	}
	for _, gone := range []string{"Spoken language", "Translate into", "Subtitle settings"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("the document panel still shows %q", gone)
		}
	}
	if tt.HasText("Transcribed on this computer") {
		t.Error("the footer still says where it was transcribed")
	}
	// Search floats a panel: the field and its three buttons.
	if err := tt.Click("Search the subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	fields := 0
	for _, text := range tt.Texts() {
		if text == "Search the subtitles" {
			fields++ // the button, then the field in the panel
		}
	}
	if fields < 2 {
		t.Errorf("the search panel has no field: %q", tt.Texts())
	}
	for _, label := range []string{"Previous match", "Next match", "Close search"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("the search panel has no %q: %q", label, tt.Texts())
		}
	}
	a.trans.Segments = []translate.TranslationSegment{{SegmentID: a.segs[0].ID, TranslatedText: "translated first line"}}
	a.trLang, a.transLang = "en", "en"
	if err := tt.Click("Close search"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The Translation dropdown's Language submenu picks the target.
	if err := tt.Click("Translation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if menu := strings.Join(shownMenu(tt), "|"); !strings.Contains(menu, "Model") || !strings.Contains(menu, "Language") {
		t.Fatalf("the Translation dropdown offers %q", shownMenu(tt))
	}
	if err := chooseMenu(tt, "Language", "English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("translated first line") {
		t.Fatalf("choosing a target did not merge translated rows: %q", tt.Texts())
	}
	if err := tt.Click("Translation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Language", "Source language"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.showTranslation || tt.HasText("translated first line") {
		t.Fatal("Source language did not hide the translation")
	}
	// The Transcription dropdown's Language submenu sets the spoken language.
	if err := tt.Click("Transcription"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Language", "English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.lang != "en" {
		t.Fatalf("the Transcription dropdown left the language %q", a.lang)
	}
	// The other tabs ask for what they need rather than showing nothing.
	if err := tt.Click("Summary"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "No summary yet")
	if !tt.HasText("No summary yet") {
		t.Errorf("the Summary tab says %q", tt.Texts())
	}
	// Search and export stay in the tab bar on the Summary tab too.
	if _, ok := tt.Find("Search the subtitles"); !ok {
		t.Error("search left the tab bar on the Summary tab")
	}
	if _, ok := tt.Find("Export the summary"); !ok {
		t.Error("export left the tab bar on the Summary tab")
	}
	if err := tt.Click("Transcript"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("second line") {
		t.Errorf("back on Transcript, the window says %q", tt.Texts())
	}
}

func TestPlaybackSliderSeeksOnRelease(t *testing.T) {
	a, id := newTestApp(t)
	m, _ := a.byID(id)
	m.Width, m.Height, m.DurationMs = 640, 360, 10000
	a.media[0] = m
	a.openDetail(id)
	t.Cleanup(a.closePlayback)
	a.posterID = id
	// Render without draining background updates so only the seek request is tested.
	tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), 1100, 720)
	tt.Frame()
	// The seek bar lies over the picture, and only while the pointer is there.
	if _, ok := tt.Find("Playback position"); ok {
		t.Fatal("the seek bar shows with the pointer away from the picture")
	}
	play, _ := tt.Find("Play")
	tt.MoveTo(ui.Point{X: play.X + play.W/2, Y: play.Y + play.H/2})
	tt.Frame()
	slider, ok := tt.Find("Playback position")
	if !ok || slider.Y < play.Y || slider.Y > play.Y+play.H+400 {
		t.Fatalf("no playback slider over the picture: %+v %q", slider, tt.Texts())
	}
	y := slider.Y + slider.H/2
	tt.Press(ui.Point{X: slider.X + slider.W*0.2, Y: y}, 0)
	// Simulate ensurePoster completing while the pointer is held down.
	a.poster = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 16)))
	tt.MoveTo(ui.Point{X: slider.X + slider.W*0.7, Y: y})
	if !a.playback.seeking || a.playback.offset != 0 {
		t.Fatalf("drag should not seek before release: seeking=%v offset=%v", a.playback.seeking, a.playback.offset)
	}
	tt.Release(ui.Point{X: slider.X + slider.W*0.7, Y: y})
	if a.playback.seekSeconds < 6.8 || a.playback.seekSeconds > 7.2 {
		t.Fatalf("slider value after drag = %v", a.playback.seekSeconds)
	}
	if delta := a.playback.offset - 7*time.Second; delta < -100*time.Millisecond || delta > 100*time.Millisecond {
		t.Fatalf("release did not seek: %v", a.playback.offset)
	}
}

func TestRenameMedia(t *testing.T) {
	a, id := newTestApp(t)
	a.openDetail(id)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	// The title edits where it stands: a click makes it a field, Enter saves.
	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Save"); ok {
		t.Fatal("renaming still asks for a Save button")
	}
	a.editText = "renamed recording"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	for i := 0; i < 40 && a.media[0].Name != "renamed recording"; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if a.media[0].Name != "renamed recording" {
		t.Fatalf("media was not renamed: %+v", a.media[0])
	}
	if a.media[0].Path != "/tmp/standup.mp4" {
		t.Fatalf("rename moved the media file: %q", a.media[0].Path)
	}
}

// Searching the library keeps the file listed while it matches, and says so
// when nothing does.
func TestSearchFilters(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	a.query = "nothing-like-this"
	a.reload()
	tt.Frame()
	if !tt.HasText("No results for") {
		t.Errorf("search: %q", tt.Texts())
	}
	a.query = "stand"
	a.reload()
	tt.Frame()
	if !tt.HasText("standup") {
		t.Errorf("search kept: %q", tt.Texts())
	}
}

// Deleting a record leaves the library empty, and the window says so.
func TestDeleteMedia(t *testing.T) {
	a, id := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	a.removeMedia(id, false)
	for i := 0; i < 20 && len(a.media) > 0; i++ {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if len(a.media) != 0 {
		t.Fatalf("still %d records", len(a.media))
	}
	waitFor(t, tt, "Record your first screen")
	if !tt.HasText("Record your first screen") {
		t.Errorf("the empty library says %q", tt.Texts())
	}
}

// A summary being generated is a job the window can watch and stop, and
// stopping it leaves the summary as it was rather than as an error.
func TestCancelStopsTheSummaryJob(t *testing.T) {
	a, id := newTestApp(t)
	started := make(chan struct{}, 1)
	gone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read the body so that the server notices the client hanging up.
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done(): // answer only once the caller gives up
		case <-gone:
		}
	}))
	defer server.Close()
	defer close(gone)
	p, err := a.Sum.AI().Save(providers.AI{Name: "Mock", BaseURL: server.URL, APIKey: "test-key", Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Sum.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	a.openDetail(id)
	tt.Frame()
	if err := tt.Click("Summary"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40 && !tt.HasText("Generate"); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if err := tt.Click("Generate"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("the summary request never went out: %q", tt.Texts())
	}

	for i := 0; i < 40 && !tt.HasText("Cancel"); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Cancel") {
		t.Fatalf("the window offers no way to stop the job: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		job, ok := a.Jobs.Latest(id)
		if ok && !job.Running() {
			if job.State != jobs.StateCancelled {
				t.Errorf("the job ended as %q: %+v", job.State, job)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the job did not stop: %+v", job)
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}

	for i := 0; i < 20 && tt.HasText("Cancel"); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if tt.HasText("Cancel") {
		t.Errorf("the window still offers to cancel: %q", tt.Texts())
	}
}

// Importing a file runs the offline transcription as a job of its own, so that
// the window shows it, can stop it, and hears why it failed.
func TestImportChainRecordsWhatItDid(t *testing.T) {
	a, id := newTestApp(t)
	a.startImport(id, false, "en")

	deadline := time.Now().Add(5 * time.Second)
	for {
		job, ok := a.Jobs.Latest(id)
		if ok && !job.Running() {
			if job.Kind != jobs.KindImport {
				t.Errorf("the import job is of kind %q", job.Kind)
			}
			// The test app has no native ASR runtime, so this is the honest
			// end of the chain rather than a fabricated one. A build without cgo
			// has no runtime to fail on; one with it names the library.
			failed := strings.Contains(job.Error, "crispasr")
			if job.State != jobs.StateFailed || !failed {
				t.Errorf("the import job ended as %q: %+v", job.State, job)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the import job did not end: %+v", job)
		}
		time.Sleep(5 * time.Millisecond)
	}

	m, err := a.Lib.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if m.TranscriptStatus == "pending" {
		t.Errorf("the media is left pending after a failed import: %+v", m)
	}
}

// Recordings the library does not hold are reported rather than silently left
// on disk, and deleting them asks first.
func TestOrphanNoticeAndDelete(t *testing.T) {
	a, _ := newTestApp(t)
	orphan := filepath.Join(a.Rec.Dir, "left-behind.mp4")
	if err := os.WriteFile(orphan, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.reload()

	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if !tt.HasText("1 recording file is not in the library.") {
		t.Fatalf("the window says %q", tt.Texts())
	}

	if err := tt.Click("Delete files…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete 1 recording files?") {
		t.Fatalf("the window does not ask first: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		if _, err := os.Stat(orphan); os.IsNotExist(err) {
			break
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("the orphan file is still there: %v", err)
	}
	for i := 0; i < 20 && tt.HasText("1 recording file is not in the library."); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if tt.HasText("1 recording file is not in the library.") {
		t.Errorf("the notice outlived the files: %q", tt.Texts())
	}
}

// Settings lists what is installed, shows what cannot be used, and choosing a
// model is what transcription uses from then on.
func TestSettingsChooseAModel(t *testing.T) {
	a, _ := newTestApp(t)
	base := a.MM.ModelsDir()
	for _, name := range []string{"aaa-model", "zzz-model"} {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sensevoice-small-q4_k.gguf"), []byte("dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(base, "not-a-model"), 0o755); err != nil {
		t.Fatal(err)
	}

	tt := settingsTester(a, tabGeneral, WideWidth, WideHeight)
	tt.Frame()
	if err := tt.Click("Speech"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40 && !tt.HasText("SenseVoice"); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("SenseVoice") {
		t.Fatalf("the installed models are not listed: %q", tt.Texts())
	}
	// A folder that is not a supported model is not offered at all; the three
	// families are, whether or not they are on disk.
	if tt.HasText("not-a-model") {
		t.Errorf("an unsupported folder is listed: %q", tt.Texts())
	}
	if !tt.HasText("SenseVoice Small (CrispASR Q8_0)") || !tt.HasText("Download") {
		t.Errorf("the models that could be downloaded are missing: %q", tt.Texts())
	}
	// Without a choice the first valid model is the one in use; the other is
	// offered.
	if a.modelInUse != filepath.Join(base, "aaa-model") {
		t.Fatalf("in use: %q", a.modelInUse)
	}
	if err := tt.Click("Use"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.MM.SelectedDir() != filepath.Join(base, "zzz-model") {
		if time.Now().After(deadline) {
			t.Fatalf("the choice was not recorded: %q", a.MM.SelectedDir())
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	for i := 0; i < 40 && a.modelInUse != filepath.Join(base, "zzz-model"); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if a.modelInUse != filepath.Join(base, "zzz-model") {
		t.Errorf("transcription still uses %q", a.modelInUse)
	}
}

func TestAudioWaveformsMonitorSelectedDevices(t *testing.T) {
	a, _ := newTestApp(t)
	a.sources = []capture.Source{{ID: "screen", Kind: "screen", Name: "Full screen"}}
	a.pickSource()
	a.recorderOpen = true
	a.speaker = capture.AudioDevice{ID: "speaker-1", Name: "Speakers 1"}
	a.microphone = capture.AudioDevice{ID: "mic-1", Name: "Microphone 1"}
	var starts, stops []string
	emits := map[string]func(float32){}
	a.Monitor = func(loopback bool, id string, emit func(float32)) (func(), error) {
		kind := "mic"
		if loopback {
			kind = "system"
		}
		starts = append(starts, kind+":"+id)
		emits[kind] = emit
		return func() { stops = append(stops, kind+":"+id) }, nil
	}
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	tt.Frame() // an unchanged selection must not reopen the endpoints
	if got := strings.Join(starts, ","); got != "mic:mic-1,system:speaker-1" {
		t.Fatalf("monitor starts = %s", got)
	}
	emits["mic"](0.5)
	emits["system"](0.25)
	tt.Frame()
	if got := a.micWave.levels[len(a.micWave.levels)-1]; got != 0.5 {
		t.Fatalf("microphone level = %v", got)
	}
	if got := a.speakerWave.levels[len(a.speakerWave.levels)-1]; got != 0.25 {
		t.Fatalf("speaker level = %v", got)
	}

	oldMic := emits["mic"]
	a.microphone = capture.AudioDevice{ID: "mic-2", Name: "Microphone 2"}
	tt.Frame()
	oldMic(0.75) // a packet already in flight from the previous device
	tt.Frame()
	if len(a.micWave.levels) != 0 {
		t.Fatal("the previous microphone updated the new device's waveform")
	}
	a.recorderOpen = false
	tt.Frame()
	if got := strings.Join(stops, ","); got != "mic:mic-1,mic:mic-2,system:speaker-1" {
		t.Fatalf("monitor stops = %s", got)
	}
}

// A recording takes the whole window over: the picture, the clock and the two
// controls, and the live captions once the captions button opens them.
func TestRecordingTakesTheWindow(t *testing.T) {
	a, _ := newTestApp(t)
	a.recording = true
	a.recName = "Recording 2026-11-11 13.27.04.mp4"
	a.startedAt = time.Now().Add(-23 * time.Second)
	tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight)
	tt.Frame()
	if _, ok := tt.Find("Recording preview"); !ok {
		t.Fatalf("the recording page has no live picture: %q", tt.Texts())
	}
	if tt.HasText("All media") {
		t.Error("the library is still drawn beside the recording")
	}
	for _, want := range []string{"00:00:23", "Pause", "Stop Recording", "System audio device"} {
		if !tt.HasText(want) {
			t.Errorf("the recording page has no %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Captions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Spoken language"); !ok {
		t.Errorf("the captions button did not open the live captions: %q", tt.Texts())
	}
}

func TestCompactRecordingShowsTimerOnce(t *testing.T) {
	a, _ := newTestApp(t)
	a.recording = true
	a.startedAt = time.Now().Add(-23 * time.Second)
	tt := ui.NewTester(rooted(func() {
		t := a.applyTheme()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.recorderPage(t)
		})
	}), CompactWidth, CompactHeight)
	tt.Frame()
	// The clock is shown once: the page's large clock in the side card. The
	// toolbar and the sidebar do not repeat it.
	count := 0
	for _, text := range tt.Texts() {
		if strings.HasSuffix(text, "0:23") {
			count++
			if text != "00:00:23" {
				t.Errorf("the clock reads %q, not 00:00:23", text)
			}
		}
	}
	if count != 1 {
		t.Fatalf("recording timer appears %d times: %q", count, tt.Texts())
	}
	preview, ok := tt.Find("Recording preview")
	if !ok || preview.H < 150 || preview.H > 260 {
		t.Fatalf("compact preview did not keep a useful aspect-sized height: %+v", preview)
	}
}

// The window draws its own title bar, in the strip the window controls sit in,
// and keeps its name clear of the room they take at the right.
func TestTitleBarKeepsClearOfTheWindowControls(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.SetTitleBar(ui.TitleBar{Height: TitleBarHeight, Right: 138})
	tt.Frame()

	name, ok := tt.Find("Ottr")
	if !ok {
		t.Fatalf("the title bar has no name: %q", tt.Texts())
	}
	if name.Y+name.H > TitleBarHeight {
		t.Errorf("the name is at y=%.0f, below the title bar", name.Y)
	}
	if right := name.X + name.W; right > 1100-138 {
		t.Errorf("the name ends at x=%.0f, under the window controls", right)
	}
	rail, ok := tt.Find("Live Subtitles")
	if !ok || rail.Y < TitleBarHeight {
		t.Errorf("the icon rail does not start below the global top bar: %+v", rail)
	}
}

func TestSettingsKeepsGlobalTopBar(t *testing.T) {
	a, _ := newTestApp(t)
	a.settingsOpen = true
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.SetTitleBar(ui.TitleBar{Height: TitleBarHeight, Right: 138})
	tt.Frame()
	brand, ok := tt.Find("Ottr")
	if !ok || brand.Y+brand.H > TitleBarHeight || brand.X+brand.W > WideWidth-138 {
		t.Errorf("Settings lost or covered its global brand: %+v", brand)
	}
	// Close belongs to Settings' own toolbar, under the global top bar.
	back, ok := tt.Find("Close")
	if !ok || back.Y < TitleBarHeight {
		t.Errorf("Settings has no Close below the top bar: %+v", back)
	}
}

// The wide window shows the sidebar, the library and the capture panel
// together; narrower windows show one page, and the library button switches
// between the recorder and the library. A row opens its page in the same
// window, and back returns to the library.
func TestMainWindowLayouts(t *testing.T) {
	a, _ := newTestApp(t)
	a.sources = []capture.Source{{ID: "screen", Kind: "screen", Name: "Full screen"}}
	a.pickSource()

	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	for _, want := range []string{"All Media", "standup", "Record", "Settings"} {
		if !tt.HasText(want) {
			t.Fatalf("the wide window lacks %q: %q", want, tt.Texts())
		}
	}

	a.recorderOpen = true
	tt.Resize(CompactWidth, CompactHeight)
	tt.Frame()
	if !tt.HasText("Start Recording") || tt.HasText("standup") {
		t.Fatalf("the narrow window should show the recorder alone: %q", tt.Texts())
	}
	if err := tt.Click("Library"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("standup") || tt.HasText("Start Recording") {
		t.Fatalf("the library button did not show the library: %q", tt.Texts())
	}

	tt.Resize(900, 620)
	a.recorderOpen = true
	tt.Frame()
	if !tt.HasText("Screen") || tt.HasText("standup") {
		t.Fatalf("the 900px window should show only the recorder: %q", tt.Texts())
	}
	if err := tt.Click("All Media"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("standup") || !tt.HasText("All Media") {
		t.Fatalf("the rail's library button did not show the library: %q", tt.Texts())
	}

	tt.Resize(WideWidth, WideHeight)
	id := a.media[0].ID
	a.openDetail(id)
	// The library row already quotes the first line, so wait for the page's
	// own way back rather than for the text.
	for i := 0; i < 200; i++ {
		if _, ok := tt.Find("Close"); ok && tt.HasText("first line") {
			break
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Transcript") || !tt.HasText("first line") {
		t.Fatalf("opening a row did not show its page: %q", tt.Texts())
	}
	if _, ok := tt.Find("Back to library"); ok {
		t.Error("the item page still has a back button left of its title")
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, onPage := tt.Find("Close"); onPage || !tt.HasText("All Media") || !tt.HasText("standup") {
		t.Errorf("close did not return to the library: %q", tt.Texts())
	}
}

func TestRecordingSettingsTab(t *testing.T) {
	a, _ := newTestApp(t)
	a.trLang = "en"
	a.recording = true
	a.startedAt = time.Now()
	a.captionsOpen = true
	tt := ui.NewTester(rooted(func() {
		a.recorderPage(a.applyTheme())
	}), CompactWidth, CompactHeight)
	tt.Frame()
	// The live captions' settings are icon buttons in their header: the
	// spoken language and the translation, each opening its list.
	if !tt.HasText("Spoken language") || !tt.HasText("Translate into") {
		t.Fatalf("the recording page has no live transcript settings: %q", tt.Texts())
	}
	if err := tt.Click("Spoken language"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if menu := strings.Join(shownMenu(tt), "|"); !strings.Contains(menu, "Model") || !strings.Contains(menu, "Language") {
		t.Fatalf("the spoken language menu offers %q", shownMenu(tt))
	}
	if err := chooseMenu(tt, "Language", "English"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if a.defaultLanguage != "en" {
		t.Errorf("choosing English left the spoken language %q", a.defaultLanguage)
	}
	if err := tt.Click("Translate into"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if menu := strings.Join(shownMenu(tt), "|"); !strings.Contains(menu, "Model") || !strings.Contains(menu, "Language") {
		t.Fatalf("the translation menu offers %q", shownMenu(tt))
	}
	if err := chooseMenu(tt, "Language", "Español"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.liveTranslate || a.trLang != "es" {
		t.Fatalf("choosing a live target left enabled=%v target=%q", a.liveTranslate, a.trLang)
	}
	if err := tt.Click("Translate into"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Language", "Off"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.liveTranslate {
		t.Fatal("Off did not turn live translation off")
	}
}

// With no chosen family the window is set in the system's own display font,
// with the sans CJK families after it for the characters it lacks.
func TestDefaultFont(t *testing.T) {
	a := &App{}
	tt := ui.NewTester(rooted(func() {
		ui.Text(a.applyTheme().Font)
	}), 400, 60)
	tt.Frame()
	texts := tt.Texts()
	if len(texts) != 1 {
		t.Fatalf("the theme drew %q", texts)
	}
	if !strings.HasPrefix(texts[0], "system-ui") {
		t.Fatalf("default font = %q, want the system family first", texts[0])
	}
	if !strings.Contains(texts[0], "Microsoft YaHei UI") {
		t.Fatalf("the default has no CJK fallback: %q", texts[0])
	}
	if strings.Contains(texts[0], "Geist") {
		t.Fatalf("the default still names Geist: %q", texts[0])
	}
}

func TestInterfaceLanguageAndFont(t *testing.T) {
	a, _ := newTestApp(t)
	a.setInterfaceLanguage("zh")
	tt := settingsTester(a, tabGeneral, WideWidth, WideHeight)
	tt.Frame()
	// The display font row is gone: the window is always set in the system's
	// own font, so there is nothing to pick and nothing to mismatch.
	for _, text := range []string{"界面语言", "跟随系统", "浅色", "深色"} {
		if !tt.HasText(text) {
			t.Fatalf("Chinese appearance settings do not show %q: %q", text, tt.Texts())
		}
	}
	if tt.HasText("显示字体") {
		t.Fatalf("the appearance settings still offer a font: %q", tt.Texts())
	}
	if got := a.tr("Library"); got != "媒体库" {
		t.Fatalf("Library translation = %q", got)
	}
	if got := a.tr("Language"); got != "语言" {
		t.Fatalf("Language menu translation = %q, want 语言", got)
	}
	a.setInterfaceLanguage("en")
	if got := a.tr("Library"); got != "Library" {
		t.Fatalf("English translation = %q", got)
	}
}

// The look can be fixed to light or dark, or left to the desktop.
func TestAppearanceChangesTheLook(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabGeneral, WideWidth, WideHeight)
	tt.Frame()
	for _, look := range []string{"System", "Light", "Dark"} {
		if !tt.HasText(look) {
			t.Fatalf("the looks to pick are not there: %q", tt.Texts())
		}
	}

	if err := tt.Click("Light"); err != nil {
		t.Fatal(err)
	}
	if a.theme != "light" {
		t.Errorf("the app kept the look %q", a.theme)
	}
}

// The two switches the recording page shows read in the interface's own words:
// the spoken language falls back to "自动" in Chinese, and a translation that is
// off names the switch, not a language nobody is seeing.
func TestRecordingSwitchLabelsInChinese(t *testing.T) {
	a := &App{language: "zh"}
	if got := a.tr("Auto"); got != "自动" {
		t.Errorf("the spoken language fallback reads %q, want 自动", got)
	}
	if got := a.trf("%s off", a.tr("Translate")); got != "翻译已关闭" {
		t.Errorf("a translation turned off reads %q, want 翻译已关闭", got)
	}
	if got := a.trf("%s on", langName("zh")); got != "中文已开启" {
		t.Errorf("a translation turned on reads %q, want 中文已开启", got)
	}
}

// A launch without a model opens the full-area 4-step onboarding guide:
// 1. System permissions, 2. Storage locations (app data, recordings, models),
// 3. Transcription model & language, 4. Translation (default Index-Translate,
// online AI provider or offline), 5. All set.
func TestOnboardingAsksForAModelOnce(t *testing.T) {
	a, _ := newTestApp(t)
	a.DataPath = filepath.Join(t.TempDir(), "ottr.db")
	a.onboarding, a.modelLoaded, a.loadedTrans, a.localTransLoaded = true, true, true, true
	a.modelList = []models.Offer{{
		ID: "sensevoice", Name: "SenseVoice", Detail: "Fast, four languages", DownloadSize: 240 << 20,
	}}
	tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight)
	tt.Frame()
	for _, want := range []string{"System permissions", "Screen recording", "System audio", "Microphone", "Camera", "Continue", "Later"} {
		if !tt.HasText(want) {
			t.Fatalf("the onboarding permissions step has no %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("All media") || tt.HasText("Library") {
		t.Error("the library or sidebar is drawn behind the full-area onboarding guide")
	}

	// Step 2: Storage locations (app data, recordings, models).
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Storage locations", "App data", "Recordings", "Models", "Move", "Change"} {
		if !tt.HasText(want) {
			t.Fatalf("the storage step has no %q: %q", want, tt.Texts())
		}
	}

	// Step 3: Transcription model & language.
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Speech recognition", "Transcription language", "SenseVoice", "Download"} {
		if !tt.HasText(want) {
			t.Fatalf("the ASR step has no %q: %q", want, tt.Texts())
		}
	}

	// Step 4: Translation (online default Index-Translate + AI provider option + offline toggle).
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"Translation", "Target language", "Online", "Offline", "Index-Translate", "Custom provider"} {
		if !tt.HasText(want) {
			t.Fatalf("expected translation step to contain %q, got %q", want, tt.Texts())
		}
	}

	// Clicking Custom provider opens the inline AI provider configuration dialog.
	if err := tt.Click("Custom provider"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.providerFormOpen {
		t.Fatal("clicking Custom provider during onboarding did not open providerForm")
	}
	a.providerFormOpen = false
	tt.Frame()

	// Step 5: Setup complete.
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("You're all set") || !tt.HasText("Get started") {
		t.Fatalf("expected completion step, got %q", tt.Texts())
	}

	// Dismissing with Get started closes onboarding for the session.
	if err := tt.Click("Get started"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.onboarding || !a.onboardLater {
		t.Errorf("Get started left onboarding=%v later=%v", a.onboarding, a.onboardLater)
	}
	if tt.HasText("You're all set") {
		t.Errorf("the onboarding guide is still drawn: %q", tt.Texts())
	}

	// Reset to step 0 and verify Later also dismisses immediately.
	a.onboarding, a.onboardLater, a.onboardStep = true, false, 0
	tt.Frame()
	if err := tt.Click("Later"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.onboarding || !a.onboardLater {
		t.Errorf("Later left onboarding=%v later=%v", a.onboarding, a.onboardLater)
	}
}

func TestWindowsOnboardingChecksMicrophoneAccess(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows microphone settings")
	}
	a := &App{onboarding: true}
	type probe struct {
		loopback bool
		id       string
	}
	probes := make(chan probe, 2)
	results := make(chan error, 2)
	stopped := make(chan struct{}, 1)
	a.Monitor = func(loopback bool, id string, _ func(float32)) (func(), error) {
		probes <- probe{loopback, id}
		if err := <-results; err != nil {
			return nil, err
		}
		return func() { stopped <- struct{}{} }, nil
	}
	tt := ui.NewTester(rooted(func() {
		a.drain()
		a.frame(a.applyTheme())
	}), WideWidth, WideHeight)
	tt.Frame()
	before := strings.Join(tt.Texts(), "\n")
	if a.onboardMic != onboardMicUnchecked || len(probes) != 0 {
		t.Fatal("onboarding checked the microphone without a click")
	}
	if !tt.HasText("Windows may not list every desktop app in microphone settings.") {
		t.Fatal("missing desktop-app guidance")
	}
	results <- errors.New("capture endpoint unavailable")
	if err := tt.Click("Check microphone"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Microphone unavailable")
	results <- nil
	if err := tt.Click("Check microphone"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200 && a.onboardMic != onboardMicReady; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	after := strings.Join(tt.Texts(), "\n")
	if a.onboardMic != onboardMicReady || strings.Count(after, "Ready") != strings.Count(before, "Ready")+1 {
		t.Fatalf("the microphone did not become ready: %q", tt.Texts())
	}
	if len(probes) != 2 || len(stopped) != 1 {
		t.Fatalf("got %d probes and %d stops, want 2 probes and 1 stop", len(probes), len(stopped))
	}
	for range 2 {
		if got := <-probes; got.loopback || got.id != "" {
			t.Errorf("checked %+v, want the default capture endpoint", got)
		}
	}
}

// A recording that stops keeps the lines the live pass already heard, and the
// full pass is asked for rather than started: the transcript tab shows the live
// text with one button, not an empty page under a running job.
func TestTranscriptTabShowsTheLiveLines(t *testing.T) {
	a, id := newTestApp(t)
	a.provisional = []liveLine{
		{at: 1000, utterance: 1, text: "the export dialog", final: true},
		{at: 4000, utterance: 2, text: "is the last blocker", final: true},
	}
	a.provisionalID = id
	m, _ := a.byID(id)
	m.TranscriptStatus = "none"
	a.trLoaded = true
	tt := ui.NewTester(rooted(func() {
		a.transcriptTab(a.applyTheme(), m)
	}), WideWidth, WideHeight)
	tt.Frame()
	for _, want := range []string{"the export dialog", "is the last blocker", "Transcribe again", "0:01", "0:04"} {
		if !tt.HasText(want) {
			t.Fatalf("the transcript tab has no %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Unknown speaker") || tt.HasText("No speakers yet.") {
		t.Errorf("transcript tab should not display speaker labels: %q", tt.Texts())
	}
	if tt.HasText("No transcript yet") {
		t.Errorf("the tab shows the empty state under the live lines: %q", tt.Texts())
	}
}

// Playback opens cleanly across the full pane without a left media list column
// or sidebar toggle button.
func TestSidebarHidesAndComesBack(t *testing.T) {
	a, _ := newTestApp(t)
	a.openDetail(a.media[0].ID)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if _, ok := tt.Find("Search the library"); ok {
		t.Fatalf("playback page should not show the left media list: %q", tt.Texts())
	}
	if _, ok := tt.Find("Hide Sidebar"); ok {
		t.Fatalf("playback page should not show Hide Sidebar button: %q", tt.Texts())
	}
	if _, ok := tt.Find("Show Sidebar"); ok {
		t.Fatalf("playback page should not show Show Sidebar button: %q", tt.Texts())
	}
}

// Settings lists its sections beside the page, not as tabs in the toolbar,
// with breathing room between rows so active and hovered pills do not touch.
func TestSettingsSectionList(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabGeneral, WideWidth, WideHeight)
	tt.Frame()
	gen, ok1 := tt.Find("General")
	speech, ok2 := tt.Find("Speech")
	trans, ok3 := tt.Find("Translation & summary")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing settings rows: %q", tt.Texts())
	}
	if gap := speech.Y - (gen.Y + gen.H); gap < 4 {
		t.Errorf("settings rows gap = %v, want >= 4 so active and hover backgrounds do not touch", gap)
	}
	if err := tt.Click("Translation & summary"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	waitUntil(t, tt, "Translation & summary did not load", func() bool { return tt.HasText("AI providers") })
	if a.settingsTab != tabTranslate {
		t.Fatalf("the section list did not open Translation & summary: %q", tt.Texts())
	}
	_ = trans
}

// In the library list, an item's More actions sits on the line of its status
// chips, level with them, at the row's top right.
func TestRowMenuIsLevelWithItsChips(t *testing.T) {
	a, _, _ := previewApp(t)
	a.closeDetail()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	waitUntil(t, tt, "the library did not load", func() bool { return tt.HasText("Weekly product sync") })
	tt.Frame()
	chip, ok := tt.Find("Transcribed") // the newest row's
	more, ok2 := tt.Find("More actions")
	if !ok || !ok2 {
		t.Fatalf("no chip or menu button: %q", tt.Texts())
	}
	if d := (more.Y + more.H/2) - (chip.Y + chip.H/2); d < -1 || d > 1 || more.X < chip.X+chip.W {
		t.Errorf("More actions %v is not level with Transcribed %v, beside it", more, chip)
	}
	// It is 32px to hit, past the chips' line: a press near its top opens it.
	tt.ClickAt(ui.Point{X: more.X + more.W/2, Y: more.Y + 3})
	tt.Frame()
	if len(shownMenu(tt)) == 0 {
		t.Error("a press near the top of More actions opened no menu")
	}
}

// Changing the transcription language on a library video without a transcript
// must not error, must survive closing and reopening the video, and must stay
// on the chosen language instead of reverting.
func TestTranscriptionLanguagePersistsBeforeTranscribe(t *testing.T) {
	a, id := newTestApp(t)
	// Clear the seeded transcript so the media has no transcript yet.
	a.media[0].TranscriptStatus = "none"
	a.openDetail(id)

	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if err := tt.Click("Transcription"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Language", "日本語"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.err != "" {
		t.Fatalf("changing language before transcription errored: %q", a.err)
	}
	if a.lang != "ja" {
		t.Fatalf("a.lang = %q, want ja", a.lang)
	}

	// Closing and reopening the media keeps the chosen language.
	a.closeDetail()
	a.openDetail(id)
	if a.lang != "ja" {
		t.Fatalf("reopening media reverted a.lang to %q, want ja", a.lang)
	}
}

// Changing the transcription language while a transcription job is running
// cancels the old job and restarts transcription with the newly chosen
// language instead of letting the old run revert it.
func TestTranscriptionLanguageChangeRestartsRunningJob(t *testing.T) {
	a, id := newTestApp(t)
	a.media[0].TranscriptStatus = "pending"
	a.openDetail(id)

	started := make(chan struct{})
	cancelled := make(chan struct{})
	jobID, err := a.Jobs.Run(id, jobs.KindTranscribe, func(ctx context.Context, _ func(float64)) error {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started

	a.setLanguage(id, "ja")
	if a.lang != "ja" {
		t.Fatalf("a.lang = %q, want ja", a.lang)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("changing transcription language did not cancel the running job")
	}

	// Drain UI updates until the replacement transcription attempt runs.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.drain()
		if a.retranscribing[id] == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.retranscribing[id] != 0 {
		t.Fatal("retranscribing state did not clear after restart")
	}
	if a.lang != "ja" || a.mediaLang[id] != "ja" {
		t.Fatalf("language reverted after restart: a.lang=%q mediaLang=%q", a.lang, a.mediaLang[id])
	}
	if job, ok := a.Jobs.Latest(id); !ok || job.ID != jobID || job.State != jobs.StateCancelled {
		// In the test app without a native runtime, TranscribeIn fails at
		// prepare (which sets a.err) after cancelling jobID cleanly.
		t.Fatalf("previous job state = %+v (ok=%v), want cancelled job %d", job, ok, jobID)
	}
	if a.err == "" {
		t.Fatal("expected replacement TranscribeIn attempt to run against the test ASR service")
	}
}

// On the Summary tab, Model and Language are two separate dropdown buttons,
// synced with Settings, and clicking Search keeps the Summary tab active
// with the search bar docked cleanly inside the document card.
func TestSummaryTabModelAndLanguageMenu(t *testing.T) {
	a, id := newTestApp(t)
	p, err := a.Sum.AI().Save(providers.AI{Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", APIKey: "k", Model: "deepseek-chat"})
	if err != nil {
		t.Fatal(err)
	}
	a.openDetail(id)
	a.tab = tabSummary
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	waitUntil(t, tt, "Summary tab did not load", func() bool { return tt.HasText("No summary yet") })

	if _, ok := tt.Find("Transcription"); ok {
		t.Error("Transcription button is still shown on the Summary tab")
	}
	if _, ok := tt.Find("Translation"); ok {
		t.Error("Translation button is still shown on the Summary tab")
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatalf("Summary tab has no Model dropdown: %v", err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "DeepSeek", "Use DeepSeek"); err != nil {
		t.Fatalf("Summary Model dropdown failed to pick DeepSeek: %v (%q)", err, shownMenu(tt))
	}
	tt.Frame()
	if a.sumCfg.Provider != p.ID {
		t.Fatalf("choosing summary provider left %q, want %q", a.sumCfg.Provider, p.ID)
	}
	// The provider's submenu carries the same model and thinking submenus as
	// translation's.
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "DeepSeek", "Thinking", "Low"); err != nil {
		t.Fatalf("Summary provider submenu has no thinking levels: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "summary provider thinking was not saved", func() bool {
		saved, _ := a.Sum.AI().Find(p.ID)
		return saved.Thinking == "low"
	})
	if err := tt.Click("Language"); err != nil {
		t.Fatalf("Summary tab has no separate Language dropdown: %v", err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "中文"); err != nil {
		t.Fatalf("Summary Language dropdown failed to pick 中文: %v (%q)", err, shownMenu(tt))
	}
	tt.Frame()
	if a.sumCfg.Language != "zh" {
		t.Fatalf("choosing summary language left %q, want zh", a.sumCfg.Language)
	}

	// Clicking Search on Summary stays on Summary (does not jump to Transcript)
	// and docks the search input strictly inside the document panel bounds.
	a.sum.Overview = "Weekly sync overview"
	a.sum.ContentMarkdown = "# Overview\nWeekly sync overview"
	tt.Frame()
	if err := tt.Click("Search the subtitles"); err != nil {
		t.Fatalf("clicking search on Summary failed: %v", err)
	}
	tt.Frame()
	if a.tab != tabSummary {
		t.Fatalf("clicking search on Summary jumped to tab %d, want tabSummary", a.tab)
	}
	card, okCard := tt.Find("Transcript and summary")
	closeBtn, okClose := tt.Find("Close search")
	if !okCard || !okClose || closeBtn.X < card.X || closeBtn.X+closeBtn.W > card.X+card.W {
		t.Errorf("docked search bar escaped document card: card=%+v close=%+v", card, closeBtn)
	}

	// Settings › Translation & summary shows the same Summary language setting.
	st := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, st, "Settings › Translation did not load", func() bool { _, ok := st.Find("Summary language"); return ok })
	if !st.HasText("中文") {
		t.Errorf("Settings › Translation does not show 中文 for Summary language: %q", st.Texts())
	}
}

// Every embedded Hugeicons Free SVG must parse cleanly with zero unsupported
// features in MyGo's native SVG renderer.
func TestHugeiconsFullySupported(t *testing.T) {
	count := 0
	err := fs.WalkDir(iconFiles, "icons/hugeicons", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".svg") {
			return err
		}
		data, err := iconFiles.ReadFile(p)
		if err != nil {
			return err
		}
		svg, err := ui.ParseSVG(data)
		if err != nil {
			t.Errorf("%s: ParseSVG failed: %v", p, err)
			return nil
		}
		if unsup := svg.Unsupported(); len(unsup) > 0 {
			t.Errorf("%s: unsupported SVG features: %v", p, unsup)
		}
		count++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("no Hugeicons SVGs embedded")
	}
}

// Enabling Performance monitor in Settings › Performance & logs persists the
// setting and shows CPU and RAM usage vertically aligned beside the Ottr
// wordmark in the top bar.
func TestPerformanceMonitorInTopBar(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabLogs, WideWidth, WideHeight)
	tt.Frame()
	if tt.HasText("· RAM ") {
		t.Fatalf("perf monitor shown while disabled: %q", tt.Texts())
	}
	if err := tt.Click("Show performance monitor"); err != nil {
		t.Fatalf("no Show performance monitor switch in Settings › Performance & logs: %v", err)
	}
	tt.Frame()
	if !a.perfMonitor {
		t.Fatal("clicking Performance monitor did not enable it")
	}
	logo, okLogo := tt.Find("Ottr")
	if !okLogo {
		t.Fatalf("missing Ottr wordmark in top bar: %q", tt.Texts())
	}
	want := formatPerf(a.perfCPU, a.perfMem)
	badge, okBadge := tt.Find(want)
	if !okBadge {
		t.Fatalf("top bar does not show %q: %q", want, tt.Texts())
	}
	if badge.X <= logo.X {
		t.Errorf("perf badge %+v is not to the right of Ottr %+v", badge, logo)
	}
	img := tt.Image()
	inkBoundsY := func(r ui.Rect) (int, int) {
		bg := img.RGBAAt(int(r.X), int(r.Y))
		minY, maxY := int(r.Y+r.H)+1, int(r.Y)-1
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				c := img.RGBAAt(x, y)
				dr := int(c.R) - int(bg.R)
				dg := int(c.G) - int(bg.G)
				db := int(c.B) - int(bg.B)
				if dr*dr+dg*dg+db*db > 400 {
					if y < minY {
						minY = y
					}
					if y > maxY {
						maxY = y
					}
				}
			}
		}
		return minY, maxY
	}
	ottrText, okOttr := tt.Find("ottr")
	if !okOttr {
		t.Fatalf("missing ottr text in top bar")
	}
	oMin, oMax := inkBoundsY(ottrText)
	bMin, bMax := inkBoundsY(badge)
	logoMid := float64(oMin+oMax) / 2.0
	badgeMid := float64(bMin+bMax) / 2.0
	if d := logoMid - badgeMid; d < -1.0 || d > 1.0 {
		t.Errorf("perf text vertical center %.1f not aligned with ottr center %.1f (diff=%.1f)",
			badgeMid, logoMid, d)
	}
	if got := formatPerf(3.46, 128<<20); got != "CPU 3.5% · RAM 128 MB" {
		t.Errorf("formatPerf MB = %q", got)
	}
	if got := formatPerf(12.5, 1610612736); got != "CPU 12.5% · RAM 1.50 GB" {
		t.Errorf("formatPerf GB = %q", got)
	}
	// Clicks while Performance monitor is active are recorded and viewable/clearable in Settings › Performance & logs.
	if err := tt.Click("General"); err != nil {
		t.Fatalf("no General section in Settings: %v", err)
	}
	tt.Frame()
	if tt.HasText("Show performance monitor") {
		t.Error("Performance monitor switch should be merged into Performance & logs, not General")
	}
	if err := tt.Click("Performance & logs"); err != nil {
		t.Fatalf("no Performance & logs section in Settings: %v", err)
	}
	tt.Frame()
	if a.settingsTab != tabLogs {
		t.Fatalf("clicking Performance & logs left settingsTab=%d, want %d", a.settingsTab, tabLogs)
	}
	entries := a.logs().Entries()
	hasClick, hasPerf := false, false
	for _, e := range entries {
		if e.Category == "click" {
			hasClick = true
		}
		if e.Category == "perf" {
			hasPerf = true
		}
	}
	if !hasClick || !hasPerf {
		t.Fatalf("expected click and perf entries in log store, got %+v", entries)
	}
	if formatted := a.logs().Format(); !strings.Contains(formatted, "[click]") || !strings.Contains(formatted, "[perf]") {
		t.Errorf("formatted logs missing click/perf tags: %q", formatted)
	}
	if !tt.HasText("[click]") {
		t.Errorf("Logs page does not show recorded click entry: %q", tt.Texts())
	}
	if err := tt.Click("Clear logs"); err != nil {
		t.Fatalf("no Clear logs button on Logs page: %v", err)
	}
	tt.Frame()
	if len(a.logs().Entries()) != 0 {
		t.Errorf("Clear logs left %d entries", len(a.logs().Entries()))
	}
	// LogStore Writer splits lines and enforces capacity.
	ls := NewLogStore(2)
	_, _ = ls.Writer("app").Write([]byte("line 1\nline 2\nline 3\n"))
	got := ls.Entries()
	if len(got) != 2 || got[0].Message != "line 2" || got[1].Message != "line 3" {
		t.Fatalf("LogStore ring buffer mismatch: %+v", got)
	}
}

func TestLogStoreDailyRotationErrorsAndGitHubIssue(t *testing.T) {
	dir := t.TempDir()
	// Pre-populate an expired log file older than 14 days to verify pruning.
	oldFile := filepath.Join(dir, "ottr-2026-11-01.log")
	if err := os.WriteFile(oldFile, []byte("2026-11-01 10:00:00.000 [app] old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 8, 23, 59, 0, 0, time.Local)
	ls := NewLogStore(100)
	ls.nowFn = func() time.Time { return now }
	ls.Add("app", "before SetDir")
	if err := ls.SetDir(dir); err != nil {
		t.Fatal(err)
	}
	defer ls.Close()

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("expected expired log file %s to be pruned", oldFile)
	}

	ls.Add("error", "boom with Bearer secret-token-123 and sk-abcdefgh123456")
	now = now.Add(2 * time.Minute) // crosses midnight into 2026-12-09
	ls.Add("app", "after midnight")

	day1, err := os.ReadFile(filepath.Join(dir, "ottr-2026-12-08.log"))
	if err != nil {
		t.Fatalf("day 1 log missing: %v", err)
	}
	if !strings.Contains(string(day1), "before SetDir") || !strings.Contains(string(day1), "[error] boom") {
		t.Errorf("day 1 log unexpected content: %q", string(day1))
	}
	day2, err := os.ReadFile(filepath.Join(dir, "ottr-2026-12-09.log"))
	if err != nil {
		t.Fatalf("day 2 rotated log missing: %v", err)
	}
	if !strings.Contains(string(day2), "after midnight") {
		t.Errorf("day 2 log unexpected content: %q", string(day2))
	}

	// Reloading today's log into a fresh store restores day 2's entries.
	reloaded := NewLogStore(100)
	reloaded.nowFn = func() time.Time { return now }
	if err := reloaded.SetDir(dir); err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	if entries := reloaded.Entries(); len(entries) != 1 || entries[0].Message != "after midnight" {
		t.Errorf("reloaded entries = %+v", entries)
	}

	// setError records error entries and one-click GitHub Issue reporting opens
	// a sanitized, length-bounded pre-filled issue URL.
	a, _ := newTestApp(t)
	a.Logs = ls
	a.setError(errors.New("encoder failed"))
	entries := a.logs().Entries()
	if len(entries) == 0 || entries[len(entries)-1].Category != "error" || entries[len(entries)-1].Message != "encoder failed" {
		t.Fatalf("setError did not log error entry: %+v", entries)
	}

	var opened string
	oldOpen := openExternalURL
	openExternalURL = func(u string) error {
		opened = u
		return nil
	}
	defer func() { openExternalURL = oldOpen }()

	tt := settingsTester(a, tabLogs, WideWidth, WideHeight)
	tt.Frame()
	if err := tt.Click("Report issue"); err != nil {
		t.Fatalf("no Report issue button: %v", err)
	}
	if !strings.HasPrefix(opened, githubIssuesURL+"?") {
		t.Fatalf("Report issue opened unexpected URL: %q", opened)
	}
	if len(opened) > maxIssueURLLength {
		t.Errorf("issue URL length %d exceeds max %d", len(opened), maxIssueURLLength)
	}
	if strings.Contains(opened, "secret-token-123") || strings.Contains(opened, "sk-abcdefgh123456") {
		t.Errorf("issue URL leaked secret token: %q", opened)
	}
	if !strings.Contains(opened, "encoder+failed") {
		t.Errorf("issue URL missing latest error: %q", opened)
	}
}

// The performance badge stops asking for frames once the window has been idle
// for a few seconds (unless recording or sidecars are active), so the renderer
// can trim its drawables and idle memory stays low.
func TestPerformanceMonitorPausesWhenIdle(t *testing.T) {
	a, _ := newTestApp(t)
	a.perfMonitor = true
	if a.perfActive() {
		t.Fatal("fresh idle app should not keep perf ticks alive")
	}
	a.lastInput = time.Now()
	if !a.perfActive() {
		t.Fatal("recent input should keep perf ticks alive")
	}
	a.lastInput = time.Now().Add(-perfIdleAfter - time.Second)
	if a.perfActive() {
		t.Fatal("old input should let perf ticks stop")
	}
	a.recording = true
	if !a.perfActive() {
		t.Fatal("recording should keep perf ticks alive")
	}
	a.recording = false
	a.busy = true
	if !a.perfActive() {
		t.Fatal("busy should keep perf ticks alive")
	}
}

func TestPerformanceMonitorIncludesCrispASR(t *testing.T) {
	a, _ := newTestApp(t)
	a.setPerfMonitor(true)
	if a.perfASRProcs != 0 || a.perfASRMem != 0 {
		t.Fatalf("expected idle CrispASR stats before tracking, got procs=%d mem=%d", a.perfASRProcs, a.perfASRMem)
	}
	// Track a real live PID (current process) to verify CrispASR RSS/CPU
	// aggregation, top-bar badge formatting, tooltip and [perf] log output.
	untrack := a.ASR.TrackWorkerPID(os.Getpid())
	defer untrack()

	a.samplePerfNow()
	if a.perfASRProcs != 1 || a.perfASRMem == 0 {
		t.Fatalf("samplePerfNow did not record CrispASR metrics: procs=%d mem=%d", a.perfASRProcs, a.perfASRMem)
	}
	if a.perfMem <= a.perfASRMem {
		t.Errorf("total RAM (%d) should include both Ottr and CrispASR (%d)", a.perfMem, a.perfASRMem)
	}
	summary := a.perfSummary()
	if !strings.Contains(summary, "· ASR ") {
		t.Errorf("perfSummary missing ASR breakdown: %q", summary)
	}
	if tip := a.perfTooltip(); !strings.Contains(tip, "CrispASR: CPU ") || strings.Contains(tip, "CrispASR: Idle") {
		t.Errorf("perfTooltip while active = %q", tip)
	}
	if formatted := a.logs().Format(); !strings.Contains(formatted, "· ASR ") {
		t.Errorf("perf log did not record CrispASR metrics: %q", formatted)
	}
	tt := settingsTester(a, tabLogs, WideWidth, WideHeight)
	tt.Frame()
	if !tt.HasText(summary) {
		t.Errorf("top bar did not show CrispASR perf summary %q: %q", summary, tt.Texts())
	}

	untrack()
	a.samplePerfNow()
	if a.perfASRProcs != 0 || a.perfASRMem != 0 {
		t.Errorf("after CrispASR exit, expected 0 procs / 0 mem, got procs=%d mem=%d", a.perfASRProcs, a.perfASRMem)
	}
	if strings.Contains(a.perfSummary(), "· ASR ") {
		t.Errorf("idle perfSummary should omit ASR segment: %q", a.perfSummary())
	}

	// Track a llama-server worker PID and verify MT CPU/RAM aggregation,
	// top-bar display, tooltip, and [perf] log line.
	untrackLlama := a.Trans.TrackWorkerPID(os.Getpid())
	defer untrackLlama()
	a.samplePerfNow()
	if a.perfLlamaProcs != 1 || a.perfLlamaMem == 0 {
		t.Fatalf("samplePerfNow did not record llama-server metrics: procs=%d mem=%d", a.perfLlamaProcs, a.perfLlamaMem)
	}
	if !strings.Contains(a.perfSummary(), "· MT ") {
		t.Errorf("perfSummary missing MT segment: %q", a.perfSummary())
	}
	if tip := a.perfTooltip(); !strings.Contains(tip, "llama-server: CPU ") {
		t.Errorf("perfTooltip missing llama-server stats: %q", tip)
	}
	if !strings.Contains(a.logs().Format(), "· MT ") {
		t.Errorf("perf logs missing llama-server MT stats: %q", a.logs().Format())
	}
}
