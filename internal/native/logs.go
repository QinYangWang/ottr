package native

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// LogEntry is one recorded application, performance or click log line.
type LogEntry struct {
	At       time.Time
	Category string
	Message  string
}

// LogStore keeps a bounded ring of recent log entries in memory, safe for
// concurrent writers (standard log package, UI click observer, perf sampler).
type LogStore struct {
	mu      sync.Mutex
	max     int
	entries []LogEntry
}

// DefaultLogs is the process-wide log store wired to cmd/studio.
var DefaultLogs = NewLogStore(2000)

// NewLogStore creates a LogStore holding at most maxEntries lines.
func NewLogStore(maxEntries int) *LogStore {
	if maxEntries <= 0 {
		maxEntries = 1000
	}
	return &LogStore{max: maxEntries}
}

// Add appends one log entry, dropping the oldest entry when full.
func (s *LogStore) Add(category, message string) {
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) >= s.max {
		copy(s.entries, s.entries[1:])
		s.entries[len(s.entries)-1] = LogEntry{At: time.Now(), Category: category, Message: message}
		return
	}
	s.entries = append(s.entries, LogEntry{At: time.Now(), Category: category, Message: message})
}

// Entries returns a copy of all recorded entries in chronological order.
func (s *LogStore) Entries() []LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LogEntry, len(s.entries))
	copy(out, s.entries)
	return out
}

// Clear removes every entry from the store.
func (s *LogStore) Clear() {
	s.mu.Lock()
	s.entries = nil
	s.mu.Unlock()
}

// Format renders all entries as a plain-text log document for export.
func (s *LogStore) Format() string {
	entries := s.Entries()
	var sb strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&sb, "%s [%s] %s\n", e.At.Format("2006-01-02 15:04:05.000"), e.Category, e.Message)
	}
	return sb.String()
}

// Writer returns an io.Writer that splits lines written by Go's log package
// into individual LogStore entries under category.
func (s *LogStore) Writer(category string) io.Writer {
	return &logWriter{store: s, category: category}
}

type logWriter struct {
	store    *LogStore
	category string
	mu       sync.Mutex
	buf      string
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf += string(p)
	for {
		i := strings.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(w.buf[:i])
		w.buf = w.buf[i+1:]
		if line != "" {
			w.store.Add(w.category, line)
		}
	}
	w.mu.Unlock()
	return len(p), nil
}

func (a *App) logs() *LogStore {
	if a.Logs == nil {
		a.Logs = NewLogStore(2000)
	}
	return a.Logs
}

func (a *App) logEvent(category, message string) {
	a.logs().Add(category, message)
}

func (a *App) currentViewName() string {
	switch {
	case a.onboarding:
		return "onboarding"
	case a.settingsOpen:
		switch a.settingsTab {
		case tabGeneral:
			return "settings/general"
		case tabSpeech:
			return "settings/speech"
		case tabSpeakers:
			return "settings/speakers"
		case tabLogs:
			return "settings/logs"
		case tabAbout:
			return "settings/about"
		}
		return "settings"
	case a.subtitlesOpen:
		return "live-subtitles"
	case a.sel != 0:
		if a.tab == tabSummary {
			return fmt.Sprintf("media/%d/summary", a.sel)
		}
		return fmt.Sprintf("media/%d/transcript", a.sel)
	case a.recorderOpen:
		if a.recording {
			return "recorder/recording"
		}
		return "recorder"
	default:
		return "library"
	}
}

// observeInput records pointer click events with the current view and resource
// snapshot while performance monitoring is active.
func (a *App) observeInput(ev ui.InputEvent) {
	if !a.perfMonitor || ev.Kind != ui.InputPointerDown {
		return
	}
	btn := "left"
	switch ev.Button {
	case 2:
		btn = "right"
	case 3:
		btn = "middle"
	}
	a.logEvent("click", fmt.Sprintf("%s (%.0f,%.0f) view=%s %s",
		btn, ev.X, ev.Y, a.currentViewName(), formatPerf(a.perfCPU, a.perfMem)))
}

// exportLogs prompts the user for a destination path and writes the log text.
func (a *App) exportLogs() {
	content := a.logs().Format()
	if content == "" {
		return
	}
	defaultName := fmt.Sprintf("ottr-%s.log", time.Now().Format("20060102-150405"))
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       a.tr("Export logs"),
			DefaultPath: defaultName,
			Filters: []mygo.FileFilter{
				{Name: "Log Files", Extensions: []string{"log", "txt"}},
			},
		})
		if err != nil || path == "" {
			if err != nil {
				a.update(func() { a.setError(err) })
			}
			return
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			a.update(func() { a.setError(err) })
		}
	}()
}

// logsSettings is the Settings › Logs page: count, Export and Clear actions,
// and the scrollable monospace list of recorded entries.
func (a *App) logsSettings(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	entries := a.logs().Entries()
	kit.Group(c, t, func() {
		countText := a.trf("%d entries", len(entries))
		if len(entries) == 1 {
			countText = a.tr("1 entry")
		}
		hint := a.tr("Turn on Performance monitor in General to record click events and resource usage.")
		if a.perfMonitor {
			hint = a.tr("Performance monitor is recording click events and resource usage.")
		}
		kit.GroupRow(c, t, true, countText, hint, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				exp := kit.Button(c, t, kit.Secondary, iconDownload, a.tr("Export"), false).
					Label(a.tr("Export logs")).Disabled(len(entries) == 0)
				if exp.Clicked() && len(entries) > 0 {
					a.exportLogs()
				}
				clr := kit.Button(c, t, kit.Secondary, iconTrash, a.tr("Clear"), false).
					Label(a.tr("Clear logs")).Disabled(len(entries) == 0)
				if clr.Clicked() && len(entries) > 0 {
					a.logs().Clear()
				}
			})
		})
	})

	kit.Group(c, t, func() {
		if len(entries) == 0 {
			ui.Column(c).FillWidth().Padding(28, 16).Center().Gap(4).Children(func() {
				ui.Text(c, a.tr("No logs yet")).FontSize(kit.TextBase).FontWeight(500).TextColor(p.Label2)
				ui.Text(c, a.tr("Events and runtime logs will appear here.")).FontSize(kit.TextSM).TextColor(p.Label3)
			})
			return
		}
		ui.Column(c).FillWidth().Padding(10, 14).Gap(4).Children(func() {
			// Newest first so recent clicks and samples are immediately visible.
			for i := len(entries) - 1; i >= 0; i-- {
				e := entries[i]
				ui.Row(c.Key(i)).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
					mono(ui.Text(c, e.At.Format("15:04:05.000"))).FontSize(11).TextColor(p.Label3).Shrink(0)
					tagColor := p.Label2
					switch e.Category {
					case "click":
						tagColor = p.AccentInk
					case "perf":
						tagColor = p.GreenInk
					}
					mono(ui.Text(c, "["+e.Category+"]")).FontSize(11).TextColor(tagColor).Shrink(0)
					mono(ui.Text(c, e.Message)).FontSize(11).TextColor(p.Label).Grow(1).MinWidth(0).Selectable()
				})
			}
		})
	})
}
