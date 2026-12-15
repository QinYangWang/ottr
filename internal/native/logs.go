package native

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

const (
	defaultLogRetainDays = 14
	githubIssuesURL      = "https://github.com/QinYangWang/ottr/issues/new"
	maxIssueURLLength    = 3600
	logFilePrefix        = "ottr-"
	logFileSuffix        = ".log"
	logTimestampLayout   = "2006-01-02 15:04:05.000"
)

// openExternalURL launches a URL in the user's browser; tests swap it.
var openExternalURL = mygo.Shell.OpenExternal

// LogEntry is one recorded application, performance, error or click log line.
type LogEntry struct {
	At       time.Time
	Category string
	Message  string
}

// LogStore keeps a bounded ring of recent log entries in memory and optionally
// persists them to daily-rotated files on disk, safe for concurrent writers.
type LogStore struct {
	mu         sync.Mutex
	max        int
	disabled   bool
	entries    []LogEntry
	dir        string
	curDay     string
	file       *os.File
	retainDays int
	nowFn      func() time.Time
}

// DefaultLogs is the process-wide log store wired to cmd/studio.
var DefaultLogs = func() *LogStore {
	store := NewLogStore(2000)
	store.disabled = true
	return store
}()

// NewLogStore creates a LogStore holding at most maxEntries lines in memory.
func NewLogStore(maxEntries int) *LogStore {
	if maxEntries <= 0 {
		maxEntries = 1000
	}
	return &LogStore{
		max:        maxEntries,
		retainDays: defaultLogRetainDays,
		nowFn:      time.Now,
	}
}

func (s *LogStore) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

// SetDir enables daily-rotated file persistence in dir (ottr-YYYY-MM-DD.log).
// Any entries already buffered before SetDir are flushed into today's file,
// and today's existing log lines are loaded into memory.
func (s *LogStore) SetDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
		s.curDay = ""
	}
	s.dir = dir
	now := s.now()
	day := now.Format("2006-01-02")
	pending := s.entries
	loaded := loadDayLogEntries(filepath.Join(dir, logFileName(day)), s.max)
	if len(loaded) > 0 {
		merged := append(loaded, pending...)
		if len(merged) > s.max {
			merged = merged[len(merged)-s.max:]
		}
		s.entries = merged
	}
	for _, e := range pending {
		s.appendFileLocked(e.At, e.Category, e.Message)
	}
	s.pruneLocked(now)
	return nil
}

// Dir returns the directory where daily log files are stored, or "".
func (s *LogStore) Dir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dir
}

// Close closes the active log file handle if one is open.
func (s *LogStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeFileLocked()
}

func (s *LogStore) setEnabled(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disabled = !on
	if !on {
		_ = s.closeFileLocked()
	}
}

func (s *LogStore) closeFileLocked() error {
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	s.curDay = ""
	return err
}

func logFileName(day string) string {
	return logFilePrefix + day + logFileSuffix
}

func formatLogLine(at time.Time, category, message string) string {
	return fmt.Sprintf("%s [%s] %s\n", at.Format(logTimestampLayout), category, message)
}

func parseLogLine(line string) (LogEntry, bool) {
	if len(line) < len(logTimestampLayout)+4 {
		return LogEntry{}, false
	}
	tsStr := line[:len(logTimestampLayout)]
	at, err := time.ParseInLocation(logTimestampLayout, tsStr, time.Local)
	if err != nil {
		return LogEntry{}, false
	}
	rest := line[len(logTimestampLayout):]
	if !strings.HasPrefix(rest, " [") {
		return LogEntry{}, false
	}
	closeIdx := strings.IndexByte(rest, ']')
	if closeIdx <= 2 {
		return LogEntry{}, false
	}
	cat := rest[2:closeIdx]
	msg := strings.TrimSpace(rest[closeIdx+1:])
	if msg == "" {
		return LogEntry{}, false
	}
	return LogEntry{At: at, Category: cat, Message: msg}, true
}

func loadDayLogEntries(path string, maxEntries int) []LogEntry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var entries []LogEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		if e, ok := parseLogLine(sc.Text()); ok {
			entries = append(entries, e)
		}
	}
	if len(entries) > maxEntries {
		entries = entries[len(entries)-maxEntries:]
	}
	return entries
}

func (s *LogStore) appendFileLocked(at time.Time, category, message string) {
	if s.dir == "" {
		return
	}
	day := at.Format("2006-01-02")
	if s.file == nil || s.curDay != day {
		if s.file != nil {
			_ = s.file.Close()
			s.file = nil
		}
		f, err := os.OpenFile(filepath.Join(s.dir, logFileName(day)), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return
		}
		s.file = f
		s.curDay = day
		s.pruneLocked(at)
	}
	_, _ = io.WriteString(s.file, formatLogLine(at, category, message))
}

func (s *LogStore) pruneLocked(now time.Time) {
	if s.dir == "" || s.retainDays <= 0 {
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	cutoff := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).
		AddDate(0, 0, -(s.retainDays - 1))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, logFilePrefix) || !strings.HasSuffix(name, logFileSuffix) {
			continue
		}
		dateStr := strings.TrimSuffix(strings.TrimPrefix(name, logFilePrefix), logFileSuffix)
		fileDay, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			continue
		}
		if fileDay.Before(cutoff) {
			_ = os.Remove(filepath.Join(s.dir, name))
		}
	}
}

// Add appends one log entry, dropping the oldest entry when full, and writes
// it to today's rotated log file when disk persistence is enabled.
func (s *LogStore) Add(category, message string) {
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disabled {
		return
	}
	now := s.now()
	entry := LogEntry{At: now, Category: category, Message: message}
	if len(s.entries) >= s.max {
		copy(s.entries, s.entries[1:])
		s.entries[len(s.entries)-1] = entry
	} else {
		s.entries = append(s.entries, entry)
	}
	s.appendFileLocked(now, category, message)
}

// Entries returns a copy of all recorded entries in chronological order.
func (s *LogStore) Entries() []LogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LogEntry, len(s.entries))
	copy(out, s.entries)
	return out
}

// Clear removes every entry from the in-memory store and truncates today's
// log file when disk persistence is active.
func (s *LogStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
	if s.dir != "" {
		day := s.curDay
		if day == "" {
			day = s.now().Format("2006-01-02")
		}
		if s.file != nil {
			_ = s.file.Close()
			s.file = nil
			s.curDay = ""
		}
		_ = os.Truncate(filepath.Join(s.dir, logFileName(day)), 0)
	}
}

// Format renders all entries as a plain-text log document for export.
func (s *LogStore) Format() string {
	entries := s.Entries()
	var sb strings.Builder
	for _, e := range entries {
		sb.WriteString(formatLogLine(e.At, e.Category, e.Message))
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
		case tabTranslate:
			return "settings/translation"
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
		btn, ev.X, ev.Y, a.currentViewName(), a.perfSummary()))
}

var secretTokenRe = regexp.MustCompile(`(?i)(bearer\s+)[a-z0-9._\-]+|\bsk-[a-z0-9_\-]{8,}`)

func sanitizeLogForIssue(s string) string {
	return secretTokenRe.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(strings.ToLower(m), "bearer ") {
			return "Bearer [REDACTED]"
		}
		return "[REDACTED]"
	})
}

func buildGitHubIssueURL(entries []LogEntry, version, osArch, goVer string) string {
	if version == "" {
		version = "dev"
	}
	title := "Bug report"
	var errLines []string
	for _, e := range entries {
		if e.Category == "error" {
			errLines = append(errLines, strings.TrimSpace(formatLogLine(e.At, e.Category, sanitizeLogForIssue(e.Message))))
		}
	}
	if len(errLines) > 0 {
		lastErr := ""
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].Category == "error" {
				lastErr = sanitizeLogForIssue(entries[i].Message)
				break
			}
		}
		if r := []rune(lastErr); len(r) > 64 {
			lastErr = string(r[:64]) + "…"
		}
		if lastErr != "" {
			title = "Bug: " + lastErr
		}
	}
	if len(errLines) > 10 {
		errLines = errLines[len(errLines)-10:]
	}

	var recentLines []string
	start := max(0, len(entries)-30)
	for _, e := range entries[start:] {
		recentLines = append(recentLines, strings.TrimSpace(formatLogLine(e.At, e.Category, sanitizeLogForIssue(e.Message))))
	}

	makeURL := func(errs, logs []string) string {
		var sb strings.Builder
		sb.WriteString("## Describe the issue\n<!-- What happened and how to reproduce it? -->\n\n")
		sb.WriteString("## Environment\n")
		fmt.Fprintf(&sb, "- Ottr: %s\n- OS/Arch: %s\n- Go: %s\n", version, osArch, goVer)
		if len(errs) > 0 {
			sb.WriteString("\n## Recent errors\n```text\n")
			sb.WriteString(strings.Join(errs, "\n"))
			sb.WriteString("\n```\n")
		}
		if len(logs) > 0 {
			sb.WriteString("\n## Recent logs\n```text\n")
			sb.WriteString(strings.Join(logs, "\n"))
			sb.WriteString("\n```\n")
		}
		q := url.Values{}
		q.Set("title", title)
		q.Set("body", sb.String())
		return githubIssuesURL + "?" + q.Encode()
	}

	u := makeURL(errLines, recentLines)
	for len(u) > maxIssueURLLength && len(recentLines) > 0 {
		recentLines = recentLines[1:]
		u = makeURL(errLines, recentLines)
	}
	for len(u) > maxIssueURLLength && len(errLines) > 1 {
		errLines = errLines[1:]
		u = makeURL(errLines, recentLines)
	}
	return u
}

func (a *App) reportGitHubIssue() {
	issueURL := buildGitHubIssueURL(a.logs().Entries(), appVersion(), runtime.GOOS+"/"+runtime.GOARCH, runtime.Version())
	if err := openExternalURL(issueURL); err != nil {
		a.setError(err)
	}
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

// logsSettings is the Settings › Performance & logs page: the top-bar
// performance monitor switch, log count and actions (Report issue, Export,
// Clear, Open folder), and the scrollable monospace list of recorded entries.
func (a *App) logsSettings(t *ui.Theme) {
	p := pal(t)
	entries := a.logs().Entries()
	kit.Group(t, func() {
		on := a.perfMonitor
		kit.GroupRow(t, true, a.tr("Performance monitoring and logging"),
			a.tr("Show CPU and memory usage in the top bar and record errors, events, runtime messages and resource usage."), func() {
				kit.Switch(t, &on, a.tr("Show performance monitor"))
			})
		if on != a.perfMonitor {
			a.setPerfMonitor(on)
		}
		countText := a.trf("%d entries", len(entries))
		if len(entries) == 1 {
			countText = a.tr("1 entry")
		}
		hint := a.tr("Logs rotate daily and record errors, events and runtime messages.")
		kit.GroupRow(t, false, countText, hint, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				kit.Button(t, kit.Secondary, iconShare, a.tr("Report issue"), false).
					Tooltip(a.tr("Open a pre-filled GitHub issue with recent logs")).OnClick(func() {
					defer kit.Changed()

					a.reportGitHubIssue()
				})
				exp := kit.Button(t, kit.Secondary, iconDownload, a.tr("Export"), false).
					Label(a.tr("Export logs")).Disabled(len(entries) == 0)
				exp.OnClick(func() {
					defer kit.Changed()
					if len(entries) > 0 {
						a.exportLogs()
					}
				})
				clr := kit.Button(t, kit.Secondary, iconTrash, a.tr("Clear"), false).
					Label(a.tr("Clear logs")).Disabled(len(entries) == 0)
				clr.OnClick(func() {
					defer kit.Changed()
					if len(entries) > 0 {
						a.logs().Clear()
					}
				})
			})
		})
		if dir := a.logs().Dir(); dir != "" {
			ui.Row().Style(style.Width(style.Fill), style.Padding(10, 16), style.Gap(10), style.Align(style.Center), style.Background(p.Grouped), style.BorderColor(p.Separator), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Icon(iconFolderOpen).Style(style.FontSize(16), style.TextColor(p.Label2))
				mono(ui.Text(displayPath(dir))).Style(style.FontSize(12), style.TextColor(p.Label2), style.SingleLine(true), style.Grow(1), style.MinWidth(0)).
					Tooltip(dir)
				kit.Button(t, kit.Ghost, nil, a.tr("Open folder"), false).
					Tooltip(a.tr("Open the folder logs are stored in")).OnClick(func() {
					defer kit.Changed()

					mygo.Shell.OpenPath(dir)
				})
			})
		}
	})

	kit.Group(t, func() {
		if len(entries) == 0 {
			ui.Column().Style(style.Width(style.Fill), style.Padding(28, 16), style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
				ui.Text(a.tr("No logs yet")).Style(style.FontSize(kit.TextBase), style.FontWeight(500), style.TextColor(p.Label2))
				hint := a.tr("Events and runtime logs will appear here.")
				if !a.perfMonitor {
					hint = a.tr("Turn on performance monitoring and logging to record new entries.")
				}
				ui.Text(hint).Style(style.FontSize(kit.TextSM), style.TextColor(p.Label3))
			})
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(4)).Children(func() {
			// Newest first so recent errors, clicks and samples are immediately visible.
			for i := len(entries) - 1; i >= 0; i-- {
				e := entries[i]
				ui.Row().Key(i).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start)).Children(func() {
					mono(ui.Text(e.At.Format("15:04:05.000"))).Style(style.FontSize(11), style.TextColor(p.Label3), style.NoShrink(true))
					tagColor := p.Label2
					switch e.Category {
					case "error":
						tagColor = p.RedInk
					case "click":
						tagColor = p.AccentInk
					case "perf":
						tagColor = p.GreenInk
					}
					mono(ui.Text("["+e.Category+"]")).Style(style.FontSize(11), style.TextColor(tagColor), style.NoShrink(true))
					mono(ui.Text(e.Message)).Style(style.FontSize(11), style.TextColor(p.Label), style.Grow(1), style.MinWidth(0)).Selectable()
				})
			}
		})
	})
}
