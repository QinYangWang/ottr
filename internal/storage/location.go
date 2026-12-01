package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DBName is the database's file name, in whichever folder holds it.
const DBName = "ottr.db"

// locationFile, in the default data folder (home), says where the database
// lives when it was moved: the database cannot say so itself.
const locationFile = "location.json"

// Location is what locationFile holds.
type Location struct {
	// DataDir is the folder the database was moved to; empty is home.
	DataDir string `json:"dataDir,omitempty"`
	// DeleteAfterStart is the database a move left behind, deleted once
	// Ottr has started on the new one.
	DeleteAfterStart string `json:"deleteAfterStart,omitempty"`
}

// ReadLocation reads home's location file; none, or one that does not read,
// is the database in home.
func ReadLocation(home string) Location {
	var loc Location
	if data, err := os.ReadFile(filepath.Join(home, locationFile)); err == nil {
		_ = json.Unmarshal(data, &loc)
	}
	return loc
}

// writeLocation replaces home's location file in one step.
func writeLocation(home string, loc Location) error {
	data, err := json.MarshalIndent(loc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(home, locationFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(home, locationFile))
}

// DatabasePath is the database Ottr opens: the moved one while its file is
// there, else the one in home.
func DatabasePath(home string) string {
	if loc := ReadLocation(home); loc.DataDir != "" {
		if path := filepath.Join(loc.DataDir, DBName); fileExists(path) {
			return path
		}
	}
	return filepath.Join(home, DBName)
}

// AfterStart deletes the database a move left behind, now that opened, the
// database Ottr started on, has opened; one that is opened itself is kept.
func AfterStart(home, opened string) error {
	loc := ReadLocation(home)
	old := loc.DeleteAfterStart
	if old == "" {
		return nil
	}
	if filepath.Clean(old) != filepath.Clean(opened) {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if err := os.Remove(old + suffix); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	loc.DeleteAfterStart = ""
	return writeLocation(home, loc)
}

// MoveData copies the open database db, which is the file from, into dir as
// one consistent file (VACUUM INTO), checks the copy, and points home's
// location file at it. Ottr uses it from its next start, which deletes from.
// It returns the new database's path.
func MoveData(db *sql.DB, home, from, dir string) (string, error) {
	dir = filepath.Clean(dir)
	to := filepath.Join(dir, DBName)
	if filepath.Clean(from) == to {
		return to, nil
	}
	if fileExists(to) {
		return "", fmt.Errorf("%s already holds a database", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if _, err := db.Exec(`VACUUM INTO ?`, to); err != nil {
		os.Remove(to)
		return "", fmt.Errorf("copy the database: %w", err)
	}
	if err := check(to); err != nil {
		os.Remove(to)
		return "", err
	}
	loc := ReadLocation(home)
	loc.DataDir = dir
	if filepath.Clean(dir) == filepath.Clean(home) {
		loc.DataDir = ""
	}
	loc.DeleteAfterStart = from
	if err := writeLocation(home, loc); err != nil {
		os.Remove(to)
		return "", err
	}
	return to, nil
}

// check opens a copied database and asks SQLite whether it is whole.
func check(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&result); err != nil {
		return fmt.Errorf("check the copied database: %w", err)
	}
	if !strings.EqualFold(result, "ok") {
		return errors.New("the copied database is damaged: " + result)
	}
	return nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
