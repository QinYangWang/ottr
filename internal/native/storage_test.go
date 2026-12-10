package native

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ottr/internal/settings"
)

func writeModel(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sensevoice-small-q4_k.gguf"), []byte("dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// General's Storage group shows the recordings, subtitles and app data;
// moving the recordings moves the files and points the library at them;
// saving subtitles with the video turns off and stays off; moving the app
// data updates the active path and offers a restart to clean up.
func TestGeneralStorage(t *testing.T) {
	a, id, db := newTestAppDB(t)
	a.Prefs = &settings.Service{}
	a.Prefs.Open(db)
	a.DataPath = filepath.Join(t.TempDir(), "ottr.db")
	var movedTo string
	a.MoveData = func(dir string) (string, error) {
		movedTo = filepath.Join(dir, "ottr.db")
		return movedTo, nil
	}
	// The test media's file lives in the recordings folder.
	m, _ := a.Lib.Get(id)
	if err := os.WriteFile(filepath.Join(a.Rec.Dir, filepath.Base(m.Path)), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE media SET path = ? WHERE id = ?`, filepath.Join(a.Rec.Dir, filepath.Base(m.Path)), id); err != nil {
		t.Fatal(err)
	}
	tt := settingsTester(a, tabGeneral, WideWidth, 1100)
	tt.Frame()
	for _, text := range []string{"Storage", "Recordings", "Save subtitles with the video", "App data"} {
		if !tt.HasText(text) {
			t.Fatalf("General does not show %q: %q", text, tt.Texts())
		}
	}

	dst := filepath.Join(t.TempDir(), "Videos")
	a.moveRecordings(dst)
	waitUntil(t, tt, "the recordings did not move", func() bool { return a.storageBusy == "" && a.Rec.Dir == dst })
	if m, _ := a.Lib.Get(id); m.Path != filepath.Join(dst, "standup.mp4") {
		t.Errorf("the library points at %s", m.Path)
	}
	if _, err := os.Stat(filepath.Join(dst, "standup.mp4")); err != nil {
		t.Error("the recording did not move")
	}
	if got := a.Prefs.Get(settings.RecordingsDir); got != dst {
		t.Errorf("the recordings folder saved as %q", got)
	}

	// Subtitles are saved with the video until the switch turns that off.
	if a.subtitlesOff {
		t.Fatal("saving subtitles with the video starts off")
	}
	a.setSubtitlesWithVideo(false) // the switch's change
	waitUntil(t, tt, "the switch did not stop the subtitles", func() bool {
		return a.subtitlesOff && a.Prefs.Get(settings.SubtitlesWithVideo) == "off"
	})

	data := filepath.Join(t.TempDir(), "Data")
	a.moveData(data)
	waitUntil(t, tt, "the app data did not move", func() bool { return tt.HasText("Restart now") })
	if a.DataPath != filepath.Join(data, "ottr.db") {
		t.Errorf("active database is %q after the move", a.DataPath)
	}
	if movedTo != filepath.Join(data, "ottr.db") {
		t.Errorf("moved the database to %q", movedTo)
	}
	a.moveData(filepath.Join(t.TempDir(), "again"))
	tt.Frame()
	if movedTo != filepath.Join(data, "ottr.db") {
		t.Error("a second move ran before the restart")
	}
}

// A downloaded model's Delete asks in its row first, then deletes it; the
// models folder moves with its models.
func TestModelDeleteAndFolder(t *testing.T) {
	a, _ := newTestApp(t)
	model := filepath.Join(a.MM.ModelsDir(), "crispasr-sensevoice-small-q4_k")
	writeModel(t, model)
	tt := settingsTester(a, tabSpeech, WideWidth, 1100)
	waitUntil(t, tt, "the model is not listed", func() bool { return tt.HasText("In use") })
	if err := tt.Click("Delete SenseVoice Small (CrispASR Q4_K)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete this model?") {
		t.Fatalf("Delete did not ask: %q", tt.Texts())
	}
	if _, err := os.Stat(model); err != nil {
		t.Fatal("the model went before the confirm")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Delete this model?") {
		t.Error("Cancel did not close the confirm")
	}

	dst := filepath.Join(t.TempDir(), "Models")
	a.moveModels(dst)
	waitUntil(t, tt, "the models did not move", func() bool { return a.storageBusy == "" && a.MM.ModelsDir() == dst })
	moved := filepath.Join(dst, filepath.Base(model))
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("the model did not move: %v", err)
	}
	waitUntil(t, tt, "the moved model is not listed", func() bool { return tt.HasText("In use") })

	if err := tt.Click("Delete SenseVoice Small (CrispASR Q4_K)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete SenseVoice Small (CrispASR Q4_K)"); err != nil { // the confirm's Delete
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(moved); os.IsNotExist(err) {
			break
		}
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if _, err := os.Stat(moved); !os.IsNotExist(err) {
		t.Errorf("the confirmed Delete left the model: %v", err)
	}
	waitUntil(t, tt, "the deleted model is still offered as installed", func() bool { _, ok := tt.Find("Delete SenseVoice Small (CrispASR Q4_K)"); return !ok })
}
