package native

import (
	"database/sql"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPlaybackOpensSavedTranslation(t *testing.T) {
	a, id, db := newTestAppDB(t)
	a.trLang = "en"
	savePlaybackTranslation(t, db, id, "fr", "French translation")
	savePlaybackTranslation(t, db, id, "de", "German translation")

	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.SetDark(true)
	a.openDetail(id)
	waitFor(t, tt, "second line")
	savePlaybackPreview(t, tt, "playback-on-open")
	waitFor(t, tt, "German translation")
	savePlaybackPreview(t, tt, "playback-saved-translation")
	if a.transLang != "de" || a.trLang != "en" || a.job.Running() {
		t.Fatalf("translation language = %q, preference = %q, job = %+v", a.transLang, a.trLang, a.job)
	}

	a.closeDetail()
	savePlaybackTranslation(t, db, id, "en", "English translation")
	savePlaybackTranslation(t, db, id, "es", "Spanish translation")
	a.openDetail(id)
	waitFor(t, tt, "English translation")
}

func TestPlaybackSeeksWhenTranscriptTextIsClicked(t *testing.T) {
	a, id, db := newTestAppDB(t)
	savePlaybackTranslation(t, db, id, "en", "translated second line")
	a.openDetail(id)
	a.playback = playback{id: id, loading: true, paused: true}
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.SetDark(true)
	waitFor(t, tt, "second line")
	if err := tt.Click("second line"); err != nil {
		t.Fatal(err)
	}
	if a.playback.offset != 2*time.Second {
		t.Fatalf("clicking original transcript sought to %v, want 2s", a.playback.offset)
	}
	waitFor(t, tt, "translated second line")
	a.playback.offset = 0
	tt.Frame()
	if err := tt.Click("translated second line"); err != nil {
		t.Fatal(err)
	}
	if a.playback.offset != 2*time.Second {
		t.Fatalf("clicking translated transcript sought to %v, want 2s", a.playback.offset)
	}

	a.playback.offset = 0
	tt.Frame()
	r, ok := tt.Find("second line")
	if !ok {
		t.Fatal("no original transcript to select")
	}
	y := r.Y + r.H/2
	tt.Press(ui.Point{X: r.X + 1, Y: y}, 0)
	tt.MoveTo(ui.Point{X: r.X + r.W - 1, Y: y})
	tt.Release(ui.Point{X: r.X + r.W - 1, Y: y})
	if a.playback.offset != 0 {
		t.Fatal("selecting transcript text should not seek")
	}
}

func savePlaybackTranslation(t *testing.T, db *sql.DB, mediaID int64, lang, text string) {
	t.Helper()
	res, err := db.Exec(`INSERT INTO translation (media_id, target_lang, created_at) VALUES (?, ?, '2026-01-01')`, mediaID, lang)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO translation_segment (translation_id, segment_id, idx, start_ms, end_ms, original_text, translated_text)
		SELECT ?, s.id, s.idx, s.start_ms, s.end_ms, s.text, ?
		FROM segment AS s JOIN transcript AS t ON t.id = s.transcript_id WHERE t.media_id = ? AND s.idx = 2`, id, text, mediaID); err != nil {
		t.Fatal(err)
	}
}

func savePlaybackPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("OTTR_PREVIEW")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
