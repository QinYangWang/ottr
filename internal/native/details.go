package native

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ottr/internal/jobs"
	"ottr/internal/library"
)

// recorderDetails is where recordings go, how much room is left there, and
// which model transcribes. Each is read off the main thread: the volume and
// the models folder are disk work.
type recorderDetails struct {
	loaded  bool
	free    uint64
	total   uint64
	freeErr string
	model   string
}

// loadDetails reads the details card's facts in the background.
func (a *App) loadDetails() {
	a.details.loaded = true
	rec, mm := a.Rec, a.MM
	go func() {
		var d recorderDetails
		d.loaded = true
		if rec != nil && rec.Dir != "" {
			if free, total, err := rec.Space(); err != nil {
				d.freeErr = err.Error()
			} else {
				d.free, d.total = free, total
			}
		}
		if mm != nil {
			d.model = mm.CurrentName()
		}
		a.queueVisualUpdate(func() { a.details = d })
	}()
}

// displayPath is a path as this system writes it: whole and with
// backslashes on Windows (C:\Users\me\Videos), and with the home folder
// written ~ on macOS and Linux (~/Movies/Ottr).
func displayPath(path string) string {
	home, _ := os.UserHomeDir()
	return displayPathFor(runtime.GOOS, home, path)
}

// displayPathFor is displayPath on goos, for the home folder home.
func displayPathFor(goos, home, path string) string {
	if path == "" {
		return "—"
	}
	if goos == "windows" {
		return strings.ReplaceAll(path, "/", `\`)
	}
	path, home = filepath.ToSlash(path), strings.TrimRight(filepath.ToSlash(home), "/")
	if home != "" && (path == home || strings.HasPrefix(path, home+"/")) {
		return "~" + path[len(home):]
	}
	return path
}

// dayGroup is the heading a recording is listed under: Today, Yesterday, or
// its date.
func (a *App) dayGroup(now, at time.Time) string {
	now, at = now.Local(), at.Local()
	y1, m1, d1 := now.Date()
	y2, m2, d2 := at.Date()
	today := time.Date(y1, m1, d1, 0, 0, 0, 0, now.Location())
	day := time.Date(y2, m2, d2, 0, 0, 0, 0, now.Location())
	switch {
	case day.Equal(today):
		return a.tr("Today")
	case day.Equal(today.AddDate(0, 0, -1)):
		return a.tr("Yesterday")
	}
	return a.date(at)
}

// groupLabel is a list heading as it is shown: capitals in English.
func (a *App) groupLabel(group string) string {
	return group
}

// failedNote is the red part of a failed recording's line: where its
// transcript stopped, when that is known.
func (a *App) failedNote(m library.Media) string {
	if at, ok := stoppedAt(a.lastJobs[m.ID], m); ok {
		return a.trf("transcript stopped at %s", fmtDuration(at))
	}
	return a.tr("transcription failed")
}

// loadLastJobs reads what became of the last attempt on each failed media,
// for the list's red notes.
func (a *App) loadLastJobs() {
	a.lastJobs = nil
	if a.Jobs == nil {
		return
	}
	for _, m := range a.media {
		if m.TranscriptStatus != "error" {
			continue
		}
		if job, ok := a.Jobs.Latest(m.ID); ok {
			if a.lastJobs == nil {
				a.lastJobs = map[int64]jobs.Job{}
			}
			a.lastJobs[m.ID] = job
		}
	}
}
