package models

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"ottr/internal/storage"
)

func locationDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// senseVoice puts a SenseVoice model in base/name.
func senseVoice(t *testing.T, base, name string) string {
	t.Helper()
	dir := filepath.Join(base, name)
	writeFiles(t, dir, "tokens.txt", "model.int8.onnx", "test_wavs/0.wav")
	return dir
}

// A downloaded model is deleted, the chosen one chosen no more; a folder that
// is not a model in the models folder is refused.
func TestDeleteModel(t *testing.T) {
	db := locationDB(t)
	base := t.TempDir()
	first, second := senseVoice(t, base, "first"), senseVoice(t, base, "second")
	m := NewManager(base, base)
	m.Open(db)
	if err := m.Select(second); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Errorf("the model is still there: %v", err)
	}
	if m.SelectedDir() != "" {
		t.Errorf("the deleted model is still chosen: %q", m.SelectedDir())
	}
	other := NewManager(base, base)
	other.Open(db)
	if other.SelectedDir() != "" {
		t.Error("the deleted model is still remembered as chosen")
	}
	if mdl, err := m.FindASRModel(); err != nil || mdl.Dir != first {
		t.Errorf("after the delete transcription uses %+v, %v", mdl, err)
	}
	outside := senseVoice(t, t.TempDir(), "elsewhere")
	notModel := filepath.Join(base, "notes")
	writeFiles(t, notModel, "readme.txt")
	for _, dir := range []string{outside, notModel, base, filepath.Join(base, "first", "test_wavs")} {
		if err := m.Delete(dir); err == nil {
			t.Errorf("deleted %s", dir)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("a model outside the models folder was deleted")
	}
}

// Moving the models folder moves every model, keeps the chosen one chosen,
// and is remembered; a model copied across volumes leaves no original.
func TestMoveModels(t *testing.T) {
	for _, across := range []bool{false, true} {
		db := locationDB(t)
		old, dst := t.TempDir(), filepath.Join(t.TempDir(), "new models")
		first, second := senseVoice(t, old, "first"), senseVoice(t, old, "second")
		m := NewManager(old, old)
		m.Open(db)
		if err := m.Select(second); err != nil {
			t.Fatal(err)
		}
		if across {
			rename = func(string, string) error { return errors.New("not the same volume") }
		}
		var last float64
		err := m.MoveTo(dst, func(p float64) { last = p })
		rename = os.Rename
		if err != nil {
			t.Fatalf("across %v: %v", across, err)
		}
		for _, gone := range []string{first, second} {
			if _, err := os.Stat(gone); !os.IsNotExist(err) {
				t.Errorf("across %v: %s is still in the old folder", across, gone)
			}
		}
		if _, err := inspectASRDir(filepath.Join(dst, "second")); err != nil {
			t.Errorf("across %v: the moved model does not work: %v", across, err)
		}
		if _, err := os.Stat(filepath.Join(dst, "second", "test_wavs", "0.wav")); err != nil {
			t.Errorf("across %v: the moved model lost a file", across)
		}
		if last != 1 || m.ModelsDir() != dst || m.SelectedDir() != filepath.Join(dst, "second") {
			t.Errorf("across %v: progress %v, folder %q, chosen %q", across, last, m.ModelsDir(), m.SelectedDir())
		}
		reopened := NewManager(old, old)
		reopened.Open(db)
		if reopened.ModelsDir() != dst {
			t.Errorf("across %v: the new folder is not remembered: %q", across, reopened.ModelsDir())
		}
	}
}

// A model that cannot be moved puts back those already moved, and nothing
// changes; a folder already holding a model of the same name is refused.
func TestMoveModelsAllOrNothing(t *testing.T) {
	db := locationDB(t)
	old, dst := t.TempDir(), filepath.Join(t.TempDir(), "new")
	first, second := senseVoice(t, old, "first"), senseVoice(t, old, "second")
	m := NewManager(old, old)
	m.Open(db)
	calls := 0
	rename = func(from, to string) error {
		calls++
		if filepath.Base(from) == "second" {
			return errors.New("not the same volume")
		}
		return os.Rename(from, to)
	}
	copyFile = func(string, string, fs.FileMode) error { return errors.New("disk full") }
	defer func() {
		rename = os.Rename
		copyFile = defaultCopyFile
	}()
	if err := m.MoveTo(dst, nil); err == nil {
		t.Fatal("a move that could not copy succeeded")
	}
	rename, copyFile = os.Rename, defaultCopyFile
	for _, dir := range []string{first, second} {
		if _, err := inspectASRDir(dir); err != nil {
			t.Errorf("%s was not put back: %v", dir, err)
		}
	}
	if m.ModelsDir() != old {
		t.Errorf("the failed move changed the folder to %q", m.ModelsDir())
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Errorf("the failed move left %d entries in the new folder", len(entries))
	}
	senseVoice(t, dst, "first")
	if err := m.MoveTo(dst, nil); err == nil {
		t.Error("moved onto a model of the same name")
	}
	if err := m.MoveTo(filepath.Join(old, "inner"), nil); err == nil {
		t.Error("moved into the current folder")
	}
}
