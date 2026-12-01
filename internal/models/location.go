package models

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// modelsDirKey is the settings row holding a models folder the user chose;
// without it the folder is the one main passes in (SetDirs).
const modelsDirKey = "models_dir"

// rename moves a folder within a volume; a variable so that a test can make
// it fail as a move across volumes does.
var rename = os.Rename

// copyFile copies one file; a variable so that a test can make a copy fail.
var copyFile = defaultCopyFile

func defaultCopyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// modelFolder says whether dir is a model folder directly inside base.
func modelFolder(base, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(dir))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
		!strings.ContainsRune(rel, filepath.Separator) && !strings.ContainsRune(rel, '/')
}

// Delete removes a downloaded model: a supported model's folder directly in
// the models folder, nothing else. The chosen model is chosen no more, so the
// first one left is used.
func (m *Manager) Delete(dir string) error {
	base := m.ModelsDir()
	if !modelFolder(base, dir) {
		return fmt.Errorf("%s is not a model in %s", dir, base)
	}
	if _, err := inspectASRDir(dir); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if filepath.Clean(m.SelectedDir()) == filepath.Clean(dir) {
		return m.unselect()
	}
	return nil
}

// unselect forgets the chosen model.
func (m *Manager) unselect() error {
	m.mu.Lock()
	db := m.db
	m.selected = ""
	m.mu.Unlock()
	if db == nil {
		return nil
	}
	_, err := db.Exec(`DELETE FROM settings WHERE key = 'asr_model_dir'`)
	return err
}

// moved is one model folder a MoveTo has put in the new folder: by a rename,
// or by a copy whose original is still to delete.
type moved struct {
	from, to string
	copied   bool
}

// MoveTo makes dir the models folder and moves every model there with it,
// reporting the share of bytes moved. A folder is renamed where it can be (on
// the same volume) and copied otherwise; if any model cannot be moved, those
// already moved go back and nothing changes. Once all are there, dir is
// remembered, the chosen model is the moved copy, and the copied originals
// are deleted.
func (m *Manager) MoveTo(dir string, progress func(float64)) error {
	old := filepath.Clean(m.ModelsDir())
	dir = filepath.Clean(dir)
	if dir == old {
		return nil
	}
	if rel, err := filepath.Rel(old, dir); err == nil && !strings.HasPrefix(rel, "..") {
		return errors.New("the new models folder cannot be inside the current one")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	list, err := m.ListModels()
	if err != nil {
		return err
	}
	var folders []string
	var total int64
	for _, info := range list {
		if !info.Installed {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, info.ID)); err == nil {
			return fmt.Errorf("%s already holds %s", dir, info.ID)
		}
		folders = append(folders, info.Path)
		total += folderSize(info.Path)
	}

	var done []moved
	var copiedBytes int64
	report := func(n int64) {
		copiedBytes += n
		if progress != nil && total > 0 {
			progress(min(float64(copiedBytes)/float64(total), 1))
		}
	}
	undo := func() {
		for i := len(done) - 1; i >= 0; i-- {
			if d := done[i]; d.copied {
				os.RemoveAll(d.to)
			} else {
				rename(d.to, d.from)
			}
		}
	}
	for _, from := range folders {
		to := filepath.Join(dir, filepath.Base(from))
		size := folderSize(from)
		if err := rename(from, to); err == nil {
			done = append(done, moved{from: from, to: to})
			report(size)
			continue
		}
		if err := copyTree(from, to, report); err != nil {
			os.RemoveAll(to)
			undo()
			return fmt.Errorf("move %s: %w", filepath.Base(from), err)
		}
		done = append(done, moved{from: from, to: to, copied: true})
	}

	m.mu.Lock()
	db := m.db
	selected := m.selected
	m.mu.Unlock()
	if db != nil {
		if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, modelsDirKey, dir); err != nil {
			undo()
			return err
		}
	}
	m.mu.Lock()
	m.modelsDir = dir
	m.mu.Unlock()
	if modelFolder(old, selected) {
		if err := m.Select(filepath.Join(dir, filepath.Base(selected))); err != nil && !errors.Is(err, errNotReady) {
			return err
		}
	}
	for _, d := range done {
		if d.copied {
			os.RemoveAll(d.from)
		}
	}
	if progress != nil {
		progress(1)
	}
	return nil
}

// folderSize is the bytes of the files under dir.
func folderSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// copyTree copies the folder from to the new folder to, reporting the bytes
// of each file copied.
func copyTree(from, to string, report func(int64)) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := copyFile(path, target, info.Mode().Perm()); err != nil {
			return err
		}
		report(info.Size())
		return nil
	})
}
