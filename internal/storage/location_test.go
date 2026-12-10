package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMoveDataPreservesEditsBeforeRestart(t *testing.T) {
	home, dst := t.TempDir(), t.TempDir()
	from := DatabasePath(home)
	db, err := OpenDatabase(from)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO media (name, source, path, created_at) VALUES ('before', 'recording', 'recording.mp4', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	to, err := db.MoveData(home, dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE media SET name = 'after' WHERE path = 'recording.mp4'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	restartedPath := DatabasePath(home)
	if restartedPath != to {
		t.Fatalf("restarted on %s, want %s", restartedPath, to)
	}
	restarted, err := Open(restartedPath)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if err := AfterStart(home, restartedPath); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := restarted.QueryRow(`SELECT name FROM media WHERE path = 'recording.mp4'`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	_, oldErr := os.Stat(from)
	if name != "after" || !os.IsNotExist(oldErr) {
		t.Fatalf("after restart: recording name = %q (want after), old database stat error = %v (want not exist)", name, oldErr)
	}
}

func TestMoveDataKeepsSourceOnLocationWriteFailure(t *testing.T) {
	home, dst := t.TempDir(), t.TempDir()
	from := DatabasePath(home)
	db, err := OpenDatabase(from)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := os.Mkdir(filepath.Join(home, locationFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := db.MoveData(home, dst); err == nil {
		t.Fatal("move succeeded without writing the location")
	}
	if _, err := os.Stat(filepath.Join(dst, DBName)); !os.IsNotExist(err) {
		t.Fatalf("destination stat error = %v, want not exist", err)
	}
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('ui_language', 'zh')`); err != nil {
		t.Fatal(err)
	}
	source, err := Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	var lang string
	if err := source.QueryRow(`SELECT value FROM settings WHERE key = 'ui_language'`).Scan(&lang); err != nil || lang != "zh" {
		t.Fatalf("source setting = %q, %v; want zh", lang, err)
	}
}

// Moving the database copies it whole into the new folder, which the next
// start opens; that start deletes the old file, and a folder holding a
// database already is refused.
func TestMoveData(t *testing.T) {
	home, dst := t.TempDir(), filepath.Join(t.TempDir(), "data")
	from := DatabasePath(home)
	if from != filepath.Join(home, DBName) {
		t.Fatalf("the first start opens %s", from)
	}
	db, err := OpenDatabase(from)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('ui_language', 'zh')`); err != nil {
		t.Fatal(err)
	}
	to, err := db.MoveData(home, dst)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	if to != filepath.Join(dst, DBName) || DatabasePath(home) != to {
		t.Fatalf("moved to %s; the next start opens %s", to, DatabasePath(home))
	}
	moved, err := OpenDatabase(to)
	if err != nil {
		t.Fatal(err)
	}
	defer moved.Close()
	var lang string
	if err := moved.QueryRow(`SELECT value FROM settings WHERE key = 'ui_language'`).Scan(&lang); err != nil || lang != "zh" {
		t.Errorf("the moved database lost its settings: %q, %v", lang, err)
	}
	if _, err := os.Stat(from); err != nil {
		t.Error("the old database went before the new one opened")
	}
	if err := AfterStart(home, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Errorf("the old database is still there after the start: %v", err)
	}
	if loc := ReadLocation(home); loc.DataDir != dst || loc.DeleteAfterStart != "" {
		t.Errorf("the location reads %+v", loc)
	}
	if _, err := moved.MoveData(home, dst); err != nil {
		t.Errorf("moving to the folder it is in: %v", err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, DBName), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := moved.MoveData(home, other); err == nil {
		t.Error("moved onto another database")
	}
}

// A moved database whose file is gone falls back to home's, and a start on
// the database a move left behind keeps it.
func TestDatabasePathFallsBack(t *testing.T) {
	home := t.TempDir()
	if err := writeLocation(home, Location{DataDir: filepath.Join(t.TempDir(), "gone"), DeleteAfterStart: filepath.Join(home, DBName)}); err != nil {
		t.Fatal(err)
	}
	path := DatabasePath(home)
	if path != filepath.Join(home, DBName) {
		t.Fatalf("opens %s", path)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AfterStart(home, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("the database Ottr started on was deleted")
	}
}
