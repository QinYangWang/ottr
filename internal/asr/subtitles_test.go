package asr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A finished transcript is also written as .srt beside its video, with the
// video's name, unless that is turned off; Export opens in that folder.
func TestTranscriptSavedWithTheVideo(t *testing.T) {
	s, _ := setupTestASR(t)
	db, _ := s.store()
	dir := t.TempDir()
	video := filepath.Join(dir, "Recording 2026-11-28 10.00.00.mp4")
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio)
		VALUES ('Weekly sync', 'recording', ?, ?, 1)`, video, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	segments := []Segment{{StartMs: 0, EndMs: 1500, Text: "Hello there"}}
	if err := s.saveTranscript(id, segments); err != nil {
		t.Fatal(err)
	}
	srt := filepath.Join(dir, "Recording 2026-11-28 10.00.00.srt")
	data, err := os.ReadFile(srt)
	if err != nil {
		t.Fatalf("no subtitles beside the video: %v", err)
	}
	if !strings.Contains(string(data), "00:00:00,000 --> 00:00:01,500") || !strings.Contains(string(data), "Hello there") {
		t.Errorf("the file reads %q", data)
	}
	if got := exportPath(video, "Weekly sync.srt"); got != filepath.Join(dir, "Weekly sync.srt") {
		t.Errorf("Export opens at %q", got)
	}
	os.Remove(srt)
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('subtitles_with_video', 'off')`); err != nil {
		t.Fatal(err)
	}
	if err := s.saveTranscript(id, segments); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(srt); !os.IsNotExist(err) {
		t.Error("subtitles were saved with saving turned off")
	}
}
