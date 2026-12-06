package library

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// renameFile moves a file within a volume; a variable so that a test can make
// it fail as a move across volumes does.
var renameFile = os.Rename

// copyFileTo copies a file where a rename cannot move it; a variable so that
// a test can make a copy fail.
var copyFileTo = copyOne

// MoveFolder moves the recordings folder from to to: every file in it (the
// recordings, their posters, and files no record holds), each by a rename
// where it can and a copy otherwise, and the records of those it holds point
// at their new paths. If a file cannot be moved, those already moved go back
// and nothing changes.
func (s *Service) MoveFolder(from, to string, progress func(float64)) error {
	from, to = filepath.Clean(from), filepath.Clean(to)
	if from == to {
		return nil
	}
	if rel, err := filepath.Rel(from, to); err == nil && !strings.HasPrefix(rel, "..") {
		return errors.New("the new folder cannot be inside the current one")
	}
	db, err := s.store()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var files []string
	var total int64
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if _, err := os.Stat(filepath.Join(to, e.Name())); err == nil {
			return fmt.Errorf("%s already holds %s", to, e.Name())
		}
		if info, err := e.Info(); err == nil {
			total += info.Size()
		}
		files = append(files, e.Name())
	}

	type done struct {
		name   string
		copied bool
	}
	var moved []done
	var bytes int64
	undo := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			if d := moved[i]; d.copied {
				os.Remove(filepath.Join(to, d.name))
			} else {
				renameFile(filepath.Join(to, d.name), filepath.Join(from, d.name))
			}
		}
	}
	for _, name := range files {
		src, dst := filepath.Join(from, name), filepath.Join(to, name)
		info, err := os.Stat(src)
		if err != nil {
			undo()
			return err
		}
		copied := false
		if err := renameFile(src, dst); err != nil {
			if err := copyFileTo(src, dst, info.Mode().Perm()); err != nil {
				os.Remove(dst)
				undo()
				return fmt.Errorf("move %s: %w", name, err)
			}
			copied = true
		}
		moved = append(moved, done{name: name, copied: copied})
		bytes += info.Size()
		if progress != nil && total > 0 {
			progress(float64(bytes) / float64(total))
		}
	}

	tx, err := db.Begin()
	if err != nil {
		undo()
		return err
	}
	defer tx.Rollback()
	for _, d := range moved {
		if _, err := tx.Exec(`UPDATE media SET path = ? WHERE path = ?`,
			filepath.Join(to, d.name), filepath.Join(from, d.name)); err != nil {
			undo()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		undo()
		return err
	}
	for _, d := range moved {
		if d.copied {
			os.Remove(filepath.Join(from, d.name))
		}
	}
	if progress != nil {
		progress(1)
	}
	Changed.Broadcast(struct{}{})
	return nil
}

// copyOne copies one file.
func copyOne(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// SubtitlePath is where a subtitle file of the media file at mediaPath is
// saved: beside it, with its name, and suffix (".srt", ".en.srt"), so that a
// player opening the video finds them.
func SubtitlePath(mediaPath, suffix string) string {
	return strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath)) + suffix
}

// subtitlesOf are the subtitle files saved beside the media file at
// mediaPath: <name>.srt and <name>.<lang>.srt.
func subtitlesOf(mediaPath string) []string {
	base := strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath))
	files := []string{base + ".srt"}
	if more, err := filepath.Glob(globEscape(base) + ".*.srt"); err == nil {
		files = append(files, more...)
	}
	return files
}

// globEscape escapes what filepath.Glob would read as a pattern.
func globEscape(s string) string {
	return strings.NewReplacer("[", "[[]", "*", "[*]", "?", "[?]").Replace(s)
}
