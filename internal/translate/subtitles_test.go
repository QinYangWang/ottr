package translate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A finished translation is also written as <name>.<lang>.srt beside its
// video.
func TestTranslationSavedWithTheVideo(t *testing.T) {
	url, _ := fakeServer(t, chatAnswer)
	old := IndexBaseURL
	IndexBaseURL = url + "/v1"
	defer func() { IndexBaseURL = old }()
	trSvc, _, _ := setupTestTranslate(t)
	db, _ := trSvc.store()
	dir := t.TempDir()
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio, transcript_status)
		VALUES ('standup', 'recording', ?, ?, 1, 'done')`, filepath.Join(dir, "standup.mp4"), now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	tr, _ := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'zh', ?)`, id, now)
	trID, _ := tr.LastInsertId()
	if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text) VALUES (?, 1, 0, 2000, '你好')`, trID); err != nil {
		t.Fatal(err)
	}
	if _, err := trSvc.Translate(context.Background(), id, "en"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "standup.en.srt"))
	if err != nil {
		t.Fatalf("no subtitles beside the video: %v", err)
	}
	if !strings.Contains(string(data), "Hello") {
		t.Errorf("the file reads %q", data)
	}
}
