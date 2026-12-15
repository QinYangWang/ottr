package native

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

const (
	recorderFloatWidth  = 360
	recorderFloatHeight = 52
)

func (a *App) floatRecorder(minimizeMain bool) {
	a.recorderOpen = false
	if a.recorderFloating {
		return
	}
	a.recorderFloating = true
	a.syncPreview()
	a.syncAudioMonitors()
	if a.win == nil {
		return
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             a.tr("Floating window"),
		X:                 area.X + max(0, area.Width-recorderFloatWidth-24),
		Y:                 area.Y + max(0, area.Height-recorderFloatHeight-24),
		Width:             recorderFloatWidth,
		Height:            recorderFloatHeight,
		Hidden:            true,
		Frameless:         true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableFullScreen: true,
		Content:           ui.View(a.recorderFloatView),
	})
	a.recorderFloat = w
	w.SetContentProtection(true)
	w.OnClosed(func() {
		if a.recorderFloat == w {
			a.recorderFloat = nil
			a.dockRecorder()
			kit.ChangedIn(a)
		}
	})
	if minimizeMain {
		a.win.Minimize()
		w.Show()
	} else {
		w.ShowInactive()
	}
}

func (a *App) closeRecorderFloat() {
	a.recorderFloating = false
	if w := a.recorderFloat; w != nil {
		a.recorderFloat = nil
		w.Close()
	}
}

func (a *App) restoreRecorderMain() {
	if a.win != nil {
		a.win.Restore()
		a.win.Show()
		a.win.Focus()
	}
}

func (a *App) dockRecorder() {
	a.showRecorder()
	a.restoreRecorderMain()
}

func (a *App) finishRecorderFloat() {
	if !a.recorderFloating {
		return
	}
	a.closeRecorderFloat()
	if a.win != nil && a.win.IsMinimized() {
		a.restoreRecorderMain()
	}
}

func (a *App) recorderFloatView() {
	kit.Root(a, remakeEveryFrame, func() {
		t := a.applyTheme()
		a.drain()
		a.mirror()
		if a.recording {
			ui.OnCleanup(ui.Current().After(150*time.Millisecond, func() { kit.ChangedIn(a) }))
		}
		a.recorderFloatBar(t)
	})
}

func (a *App) recorderFloatBar(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.Background(p.Window), s.BorderWidth(1), s.BorderColor(p.Separator2)).
		DragWindow().Children(func() {
		a.recorderClock(t)
		ui.Spacer()
		if a.recording || a.sourceID != "" {
			a.recordAction(t)
		}
		kit.IconButton(t, iconExitFull, a.tr("Dock back"), a.dockRecorder)
	})
}
