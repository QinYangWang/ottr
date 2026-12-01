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

func TestSpeakerRenameIsGlobal(t *testing.T) {
	svc, _ := setupTestASR(t)
	db, _ := svc.store()
	res, err := db.Exec(`INSERT INTO speaker (name, embedding, created_at) VALUES ('Speaker 1', x'00', datetime('now'))`)
	if err != nil {
		t.Fatal(err)
	}
	id64, _ := res.LastInsertId()
	id := int(id64)
	if err := svc.RenameSpeaker(id, "Chen Ligan"); err != nil {
		t.Fatal(err)
	}
	names, err := svc.speakerNames(0)
	if err != nil {
		t.Fatal(err)
	}
	if names[id] != "Chen Ligan" {
		t.Fatalf("speaker name = %q", names[id])
	}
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
func TestSpeakerLibrary(t *testing.T) {
	svc, _ := setupTestASR(t)
	db, _ := svc.store()
	newSpeaker := func(name string) int {
		res, err := db.Exec(`INSERT INTO speaker (name, embedding, created_at) VALUES (?, x'00', datetime('now'))`, name)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return int(id)
	}
	chen, ana := newSpeaker("Chen Ligan"), newSpeaker("Ana Ruiz")

	addMedia := func(name string, minutes int) int64 {
		res, err := db.Exec(`INSERT INTO media (name, source, path, duration_ms, created_at, has_audio)
			VALUES (?, 'recording', '/tmp/x.mp4', ?, ?, 1)`, name, minutes*60000, "2026-11-05T13:55:00Z")
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	addSegment := func(mediaID int64, speaker int) {
		res, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'en', datetime('now'))`, mediaID)
		if err != nil {
			t.Fatal(err)
		}
		trID, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text, speaker)
			VALUES (?, 1, 0, 1000, 'hi', ?)`, trID, speaker); err != nil {
			t.Fatal(err)
		}
	}

	long, short := addMedia("Weekly sync", 42), addMedia("Bug triage", 18)
	addSegment(long, chen)
	addSegment(long, ana)
	addSegment(short, chen)

	speakers, err := svc.Speakers()
	if err != nil {
		t.Fatal(err)
	}
	if len(speakers) != 2 {
		t.Fatalf("library has %d speakers: %+v", len(speakers), speakers)
	}
	top := speakers[0]
	if top.ID != chen || top.Name != "Chen Ligan" || top.Recordings != 2 || top.DurationMs != 60*60000 {
		t.Errorf("most heard speaker: %+v", top)
	}
	if speakers[1].Recordings != 1 || speakers[1].DurationMs != 42*60000 {
		t.Errorf("second speaker: %+v", speakers[1])
	}

	if err := svc.RemoveSpeaker(ana); err != nil {
		t.Fatal(err)
	}
	speakers, err = svc.Speakers()
	if err != nil {
		t.Fatal(err)
	}
	if len(speakers) != 1 || speakers[0].ID != chen {
		t.Fatalf("after remove: %+v", speakers)
	}
}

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

// Without the diarization models every line keeps speaker 0, which is no
// voice in the library. Naming it holds for that recording when the
// transcript is read again, and leaves the other recordings' speaker 0 alone.
func TestRenameSpeakerWithoutALibraryVoice(t *testing.T) {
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
	if list, _ := svc.Speakers(); len(list) != 1 || !list[0].Named || list[0].Recordings != 1 {
		t.Errorf("the name is not listed once, as a name given on a recording: %+v", list)
	}
	if err := svc.RenameSpeakerIn(first, 0, "Ana Ruiz"); err != nil {
		t.Fatal(err)
	}
	if tr, _ := svc.Get(first); tr.SpeakerNames[0] != "Ana Ruiz" {
		t.Errorf("renamed again, speaker 0 is %q", tr.SpeakerNames[0])
	}
}

// A speaker who is a library voice is renamed in the library, for every
// recording they were heard on.
func TestRenameSpeakerInRenamesTheLibraryVoice(t *testing.T) {
	svc, _ := setupTestASR(t)
	db, _ := svc.store()
	res, err := db.Exec(`INSERT INTO speaker (name, embedding, created_at) VALUES ('Speaker 1', x'00', datetime('now'))`)
	if err != nil {
		t.Fatal(err)
	}
	voice64, _ := res.LastInsertId()
	voice := int(voice64)
	first, second := testMedia(t, svc, "first"), testMedia(t, svc, "second")
	for _, id := range []int64{first, second} {
		if err := svc.saveTranscript(id, []Segment{{StartMs: 0, EndMs: 1000, Text: "hi", Speaker: voice}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.RenameSpeakerIn(first, voice, "Chen"); err != nil {
		t.Fatal(err)
	}
	if tr, _ := svc.Get(second); tr.SpeakerNames[voice] != "Chen" {
		t.Errorf("the other recording calls the voice %q", tr.SpeakerNames[voice])
	}
}

// Renaming a library voice that is not there says so instead of saving
// nothing.
func TestRenameSpeakerRefusesAMissingVoice(t *testing.T) {
	svc, _ := setupTestASR(t)
	if err := svc.RenameSpeaker(42, "Nobody"); err == nil {
		t.Error("renaming a voice the library does not have reported success")
	}
}

// A name given on recordings to a speaker who is no voice is listed in the
// library once, with every recording that carries it; renaming it renames it
// on each, and removing it puts their lines back to Speaker N.
func TestSpeakersListsNamesGivenOnRecordings(t *testing.T) {
	svc, _ := setupTestASR(t)
	first, second, third := testMedia(t, svc, "first"), testMedia(t, svc, "second"), testMedia(t, svc, "third")
	for _, id := range []int64{first, second, third} {
		if err := svc.saveTranscript(id, []Segment{{StartMs: 0, EndMs: 1000, Text: "hello"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int64{first, second} {
		if err := svc.RenameSpeakerIn(id, 0, "Ana"); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.RenameSpeakerIn(third, 0, "Ben"); err != nil {
		t.Fatal(err)
	}
	list, err := svc.Speakers()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "Ana" || list[0].Recordings != 2 || !list[0].Named ||
		list[1].Name != "Ben" || list[1].Recordings != 1 {
		t.Fatalf("the library lists %+v", list)
	}

	if err := svc.RenameNamed("Ana", "Ana Ruiz"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{first, second} {
		if tr, _ := svc.Get(id); tr.SpeakerNames[0] != "Ana Ruiz" {
			t.Errorf("recording %d calls the speaker %q", id, tr.SpeakerNames[0])
		}
	}
	if err := svc.RenameNamed("Nobody", "X"); err == nil {
		t.Error("renaming a name no recording carries reported success")
	}

	if err := svc.RemoveNamed("Ana Ruiz"); err != nil {
		t.Fatal(err)
	}
	if tr, _ := svc.Get(first); tr.SpeakerNames[0] != "" {
		t.Errorf("forgotten, the speaker is still %q", tr.SpeakerNames[0])
	}
	if tr, _ := svc.Get(third); tr.SpeakerNames[0] != "Ben" {
		t.Errorf("forgetting Ana Ruiz changed Ben to %q", tr.SpeakerNames[0])
	}
	if list, _ := svc.Speakers(); len(list) != 1 || list[0].Name != "Ben" {
		t.Errorf("after forgetting, the library lists %+v", list)
	}
}
