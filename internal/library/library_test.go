package library

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ottr/internal/storage"
)

func openTest(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Service{}
	s.Open(db)
	return s, db
}

func insert(t *testing.T, db *sql.DB, name string) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO media (name, source, path, duration_ms, created_at)
		VALUES (?, 'import', '/tmp/' || ?, 61000, ?)`, name, name, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestListAndSearch(t *testing.T) {
	s, db := openTest(t)
	insert(t, db, "standup")
	insert(t, db, "demo")

	all, err := s.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("want 2, got %d", len(all))
	}
	if all[0].Name != "demo" {
		t.Errorf("want newest first, got %q", all[0].Name)
	}
	if all[0].DurationMs != 61000 {
		t.Errorf("duration lost: %d", all[0].DurationMs)
	}

	got, err := s.List("stand")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "standup" {
		t.Fatalf("search: %+v", got)
	}
}

func TestListSearchRecordingContent(t *testing.T) {
	s, db := openTest(t)
	id := insert(t, db, "Weekly sync")
	otherID := insert(t, db, "Planning")
	for _, mediaID := range []int64{id, otherID} {
		res, err := db.Exec(`INSERT INTO transcript (media_id, created_at) VALUES (?, '2026-01-01T00:00:00Z')`, mediaID)
		if err != nil {
			t.Fatal(err)
		}
		transcriptID, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text, speaker)
			VALUES (?, 1, 0, 1000, 'Underwater field notes', 0)`, transcriptID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text, speaker)
		SELECT id, 2, 1000, 2000, 'We spotted a bluewhale', 0 FROM transcript WHERE media_id = ?
		UNION ALL
		SELECT id, 3, 2000, 3000, 'The bluewhale swam away', 0 FROM transcript WHERE media_id = ?`, id, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO summary (media_id, content_markdown, overview, model, created_at)
		VALUES (?, '## Action Items: log sightings', 'Wildlife observations', 'test', '2026-01-01T00:00:00Z')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO speaker_label (media_id, speaker, name) VALUES (?, 0, 'Ana Ruiz')`, id); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, query string
		match       bool
	}{
		{"title", "Weekly sync", true},
		{"transcript", "  BLUEWHALE  ", true},
		{"summary markdown", "log sightings", true},
		{"summary overview", "Wildlife observations", true},
		{"speaker name", "Ruiz", true},
		{"no match", "narwhal", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.List(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if tc.match {
				if len(got) != 1 || got[0].ID != id {
					t.Fatalf("List(%q) = %+v, want only recording %d", tc.query, got, id)
				}
			} else if len(got) != 0 {
				t.Fatalf("List(%q) = %+v, want no recordings", tc.query, got)
			}
		})
	}
}

func TestGetNotFound(t *testing.T) {
	s, _ := openTest(t)
	if _, err := s.Get(42); err == nil {
		t.Fatal("want error")
	}
}

// Files in the recordings folder that no record holds are reported, and can be
// deleted without touching the library's rows.
func TestOrphansAndDeleteFiles(t *testing.T) {
	s, db := openTest(t)
	dir := t.TempDir()
	also := filepath.Join(dir, "nested")
	if err := os.MkdirAll(also, 0o755); err != nil {
		t.Fatal(err)
	}

	kept := filepath.Join(dir, "kept.mp4")
	orphan := filepath.Join(dir, "orphan.mp4")
	other := filepath.Join(dir, "notes.txt")
	for _, p := range []string{kept, orphan, other} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO media (name, source, path, created_at)
		VALUES ('kept', 'recording', ?, ?)`, kept, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}

	orphans, err := s.Orphans(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 1 || orphans[0] != orphan {
		t.Fatalf("orphans: %v (want just %s)", orphans, orphan)
	}

	if err := s.DeleteFiles(orphans); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Errorf("the orphan file is still there: %v", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("a file the library holds was deleted: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a file Ottr did not write was deleted: %v", err)
	}
	if orphans, err = s.Orphans(dir); err != nil || len(orphans) != 0 {
		t.Errorf("orphans after deleting them: %v, %v", orphans, err)
	}

	// A missing folder is no error: nothing was recorded yet.
	if orphans, err := s.Orphans(filepath.Join(dir, "absent")); err != nil || len(orphans) != 0 {
		t.Errorf("missing folder: %v, %v", orphans, err)
	}
	if orphans, err := s.Orphans(""); err != nil || len(orphans) != 0 {
		t.Errorf("no folder: %v, %v", orphans, err)
	}
}

// Removing a recording with its file takes the poster written beside it too.
func TestRemoveDeletesThePoster(t *testing.T) {
	s, db := openTest(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "clip.mp4")
	poster := PosterPath(path)
	if poster != filepath.Join(dir, "clip.jpg") {
		t.Fatalf("PosterPath = %q", poster)
	}
	for _, p := range []string{path, poster} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at)
		VALUES ('clip', 'recording', ?, ?)`, path, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if err := s.Remove(id, true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, poster} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s survived the removal: %v", filepath.Base(p), err)
		}
	}
}

// An MKV or WebM is refused with what to do about it, and the picker's list no
// longer claims to take them.
func TestImportRefusesMKVAndWebM(t *testing.T) {
	s, _ := openTest(t)
	dir := t.TempDir()
	for _, name := range []string{"talk.mkv", "clip.webm"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("not really matroska"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddFiles([]string{path}); !errors.Is(err, ErrNeedsConvert) {
			t.Fatalf("%s: got %v, want ErrNeedsConvert", name, err)
		}
	}
	for _, ext := range Extensions {
		if ext == "mkv" || ext == "webm" {
			t.Fatalf("Extensions still offers %s", ext)
		}
	}
	// A container Ottr never claimed to read still says so plainly.
	zip := filepath.Join(dir, "archive.zip")
	if err := os.WriteFile(zip, []byte("PK"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFiles([]string{zip}); err == nil || errors.Is(err, ErrNeedsConvert) {
		t.Fatalf("a zip: got %v", err)
	}
}
