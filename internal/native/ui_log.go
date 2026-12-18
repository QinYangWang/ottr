package native

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const uiActionHistory = 12

// SetLogContext installs what a MyGo inspector log line appends: the current
// view, the last clicked control and the recent UI/update actions that may
// have caused a remake burst.
var (
	logContextMu sync.RWMutex
	logContextFn func() string
)

func SetLogContext(fn func() string) {
	logContextMu.Lock()
	logContextFn = fn
	logContextMu.Unlock()
}

func LogContext() string {
	logContextMu.RLock()
	fn := logContextFn
	logContextMu.RUnlock()
	if fn == nil {
		return ""
	}
	return fn()
}

func (a *App) setUIView(view string) {
	a.uiMu.Lock()
	a.uiView = view
	a.uiMu.Unlock()
}

// noteUI records a UI action for the warning context without logging every
// interaction to the daily log file.
func (a *App) noteUI(kind, detail string) {
	if a == nil {
		return
	}
	now := time.Now().Format("15:04:05.000")
	a.uiMu.Lock()
	if kind == "control" {
		a.uiLastControl = detail
	}
	entry := fmt.Sprintf("%s %s", now, kind)
	if detail != "" {
		entry += " " + detail
	}
	if a.uiView != "" {
		entry += " view=" + a.uiView
	}
	if len(a.uiActions) >= uiActionHistory {
		a.uiActions = append(a.uiActions[:0], a.uiActions[1:]...)
	}
	a.uiActions = append(a.uiActions, entry)
	a.uiMu.Unlock()
}

// LogContext returns the current view, last clicked control and recent
// app-initiated updates, for annotating a MyGo inspector warning.
func (a *App) LogContext() string {
	if a == nil {
		return ""
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	view := a.uiView
	if view == "" {
		view = "unknown"
	}
	control := a.uiLastControl
	if control == "" {
		control = "none"
	}
	return fmt.Sprintf("view=%s last_control=%q recent=[%s]", view, control, strings.Join(a.uiActions, "; "))
}

func callerSite() string {
	_, file, line, ok := runtime.Caller(2)
	if !ok {
		return ""
	}
	return filepath.Base(file) + ":" + strconv.Itoa(line)
}
