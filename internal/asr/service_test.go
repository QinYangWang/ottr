package asr

import (
	"path/filepath"
	"testing"
	"time"

	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/storage"
)

func setupTestASR(t *testing.T) (*Service, *library.Service) {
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
	svc := NewService(lib, mm, js)
	svc.Open(db)
	return svc, lib
}

func TestTranscriptSaveAndGet(t *testing.T) {
	svc, lib := setupTestASR(t)
	db, _ := svc.store()

	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio)
		VALUES ('test', 'import', '/tmp/test.mp4', ?, 1)`, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	mediaID, _ := res.LastInsertId()

	segs := []Segment{
		{StartMs: 0, EndMs: 2000, Text: "First sentence."},
		{StartMs: 2500, EndMs: 5000, Text: "Second sentence."},
	}
	if err := svc.saveTranscript(mediaID, segs); err != nil {
		t.Fatal(err)
	}

	tr, err := svc.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Segments) != 2 {
		t.Fatalf("want 2 segments, got %d", len(tr.Segments))
	}
	if tr.Segments[0].Text != "First sentence." {
		t.Errorf("seg 0: %q", tr.Segments[0].Text)
	}

	// Verify media status updated to done
	m, err := lib.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if m.TranscriptStatus != "done" {
		t.Errorf("status: %s", m.TranscriptStatus)
	}

	// Search
	results, err := svc.Search(mediaID, "Second")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Text != "Second sentence." {
		t.Fatalf("search result: %+v", results)
	}
}

// The library counts each speaker once per recording they were heard on, with
// the recording's length and date, and drops a speaker when asked.
// testMedia adds a media row and returns its id.
func testMedia(t *testing.T, svc *Service, name string) int64 {
	t.Helper()
	db, _ := svc.store()
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio)
		VALUES (?, 'import', ?, ?, 1)`, name, "/tmp/"+name+".mp4", time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// Per-recording speaker labels hold for that recording only and leave other
// recordings untouched.
func TestRenameSpeakerPerRecording(t *testing.T) {
	svc, _ := setupTestASR(t)
	first, second := testMedia(t, svc, "first"), testMedia(t, svc, "second")
	for _, id := range []int64{first, second} {
		if err := svc.saveTranscript(id, []Segment{{StartMs: 0, EndMs: 1000, Text: "hello"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.RenameSpeakerIn(first, 0, " Ana "); err != nil {
		t.Fatal(err)
	}
	tr, err := svc.Get(first)
	if err != nil {
		t.Fatal(err)
	}
	if tr.SpeakerNames[0] != "Ana" {
		t.Errorf("read again, speaker 0 is %q", tr.SpeakerNames[0])
	}
	other, _ := svc.Get(second)
	if other.SpeakerNames[0] != "" {
		t.Errorf("another recording's speaker 0 became %q", other.SpeakerNames[0])
	}
	if err := svc.RenameSpeakerIn(first, 0, "Ana Ruiz"); err != nil {
		t.Fatal(err)
	}
	if tr, _ := svc.Get(first); tr.SpeakerNames[0] != "Ana Ruiz" {
		t.Errorf("renamed again, speaker 0 is %q", tr.SpeakerNames[0])
	}
}
