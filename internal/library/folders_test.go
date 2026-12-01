package library

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ottr/internal/storage"
)

func folderService(t *testing.T) *Service {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Service{}
	s.Open(db)
	return s
}

// recording puts a recording and its poster in dir, with its record.
func recording(t *testing.T, s *Service, dir, name string) int64 {
	t.Helper()
	path := filepath.Join(dir, name+".mp4")
	for _, f := range []string{path, PosterPath(path)} {
		if err := os.WriteFile(f, []byte("data-"+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, _ := s.store()
	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at) VALUES (?, 'recording', ?, ?)`,
		name, path, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// Moving the recordings folder moves the recordings and their posters, and
// their records follow; copied across volumes, no original is left.
func TestMoveFolder(t *testing.T) {
	for _, across := range []bool{false, true} {
		s := folderService(t)
		from, to := t.TempDir(), filepath.Join(t.TempDir(), "Recordings")
		id := recording(t, s, from, "standup")
		if err := os.WriteFile(filepath.Join(from, "stray.mp4"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if across {
			renameFile = func(string, string) error { return errors.New("not the same volume") }
		}
		var last float64
		err := s.MoveFolder(from, to, func(p float64) { last = p })
		renameFile = os.Rename
		if err != nil {
			t.Fatalf("across %v: %v", across, err)
		}
		m, err := s.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if m.Path != filepath.Join(to, "standup.mp4") || last != 1 {
			t.Errorf("across %v: the record points at %s (progress %v)", across, m.Path, last)
		}
		for _, f := range []string{"standup.mp4", "standup.jpg", "stray.mp4"} {
			if _, err := os.Stat(filepath.Join(to, f)); err != nil {
				t.Errorf("across %v: %s did not move", across, f)
			}
			if _, err := os.Stat(filepath.Join(from, f)); !os.IsNotExist(err) {
				t.Errorf("across %v: %s is still in the old folder", across, f)
			}
		}
	}
}

// A file that cannot be moved puts back those already moved, and the
// records keep their paths.
func TestMoveFolderAllOrNothing(t *testing.T) {
	s := folderService(t)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "Recordings")
	first := recording(t, s, from, "a")
	recording(t, s, from, "b")
	renameFile = func(src, dst string) error {
		if filepath.Base(src) == "b.mp4" {
			return errors.New("in use")
		}
		return os.Rename(src, dst)
	}
	copyFileTo = func(string, string, os.FileMode) error { return errors.New("disk full") }
	err := s.MoveFolder(from, to, nil)
	renameFile, copyFileTo = os.Rename, copyOne
	if err == nil {
		t.Fatal("a move that could not copy succeeded")
	}
	m, _ := s.Get(first)
	if m.Path != filepath.Join(from, "a.mp4") {
		t.Errorf("the record moved with a failed move: %s", m.Path)
	}
	for _, f := range []string{"a.mp4", "a.jpg", "b.mp4", "b.jpg"} {
		if _, err := os.Stat(filepath.Join(from, f)); err != nil {
			t.Errorf("%s was not put back", f)
		}
	}
}

// Subtitles are saved beside their video with its name, move with the
// recordings folder, and go when the video is deleted with its file.
func TestSubtitlesStayWithTheVideo(t *testing.T) {
	if got := SubtitlePath(filepath.Join("D:/videos", "standup.mp4"), ".en.srt"); got != filepath.Join("D:/videos", "standup.en.srt") {
		t.Errorf("SubtitlePath = %q", got)
	}
	s := folderService(t)
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "Recordings")
	id := recording(t, s, from, "standup")
	other := recording(t, s, from, "standup[2]")
	for _, f := range []string{"standup.srt", "standup.en.srt", "standup[2].srt", "standup[2].ja.srt"} {
		if err := os.WriteFile(filepath.Join(from, f), []byte("1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MoveFolder(from, to, nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"standup.srt", "standup.en.srt"} {
		if _, err := os.Stat(filepath.Join(to, f)); err != nil {
			t.Errorf("%s did not move with its video", f)
		}
	}
	if err := s.Remove(id, true); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"standup.mp4", "standup.srt", "standup.en.srt"} {
		if _, err := os.Stat(filepath.Join(to, f)); !os.IsNotExist(err) {
			t.Errorf("%s is left after deleting the video", f)
		}
	}
	if _, err := os.Stat(filepath.Join(to, "standup[2].srt")); err != nil {
		t.Error("deleting one video took another one's subtitles")
	}
	if err := s.Remove(other, true); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"standup[2].srt", "standup[2].ja.srt"} {
		if _, err := os.Stat(filepath.Join(to, f)); !os.IsNotExist(err) {
			t.Errorf("%s is left after deleting its video", f)
		}
	}
}
