package native

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

const (
	audioNotesFloatWidth  = 360
	audioNotesFloatHeight = 52
)

func (a *App) floatAudioNotes(minimizeMain bool) {
	a.audioNotesOpen = false
	if a.audioNotesFloating {
		return
	}
	a.audioNotesFloating = true
	a.syncAudioMonitors()
	if a.win == nil {
		return
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:             a.tr("Floating window"),
		X:                 area.X + max(0, area.Width-audioNotesFloatWidth-24),
		Y:                 area.Y + max(0, area.Height-audioNotesFloatHeight-24),
		Width:             audioNotesFloatWidth,
		Height:            audioNotesFloatHeight,
		Hidden:            true,
		Frameless:         true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableFullScreen: true,
		Content:           ui.View(a.audioNotesFloatView),
	})
	a.audioNotesFloat = w
	w.SetContentProtection(true)
	w.OnClosed(func() {
		if a.audioNotesFloat == w {
			a.audioNotesFloat = nil
			a.dockAudioNotes()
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

func (a *App) closeAudioNotesFloat() {
	a.audioNotesFloating = false
	if w := a.audioNotesFloat; w != nil {
		a.audioNotesFloat = nil
		w.Close()
	}
}

func (a *App) restoreAudioNotesMain() {
	if a.win != nil {
		a.win.Restore()
		a.win.Show()
		a.win.Focus()
	}
}

func (a *App) dockAudioNotes() {
	a.showAudioNotes()
	a.restoreAudioNotesMain()
}

func (a *App) finishAudioNotesFloat() {
	if !a.audioNotesFloating {
		return
	}
	a.closeAudioNotesFloat()
	if a.win != nil && a.win.IsMinimized() {
		a.restoreAudioNotesMain()
	}
}

func (a *App) audioNotesFloatView() {
	kit.Root(a, remakeEveryFrame, func() {
		t := a.applyTheme()
		a.drain()
		a.mirror()
		if a.recording {
			ui.OnCleanup(ui.Current().After(150*time.Millisecond, func() { kit.ChangedIn(a) }))
		}
		a.audioNotesFloatBar(t)
	})
}

func (a *App) audioNotesFloatBar(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.Background(p.Window), s.BorderWidth(1), s.BorderColor(p.Separator2)).
		DragWindow().Children(func() {
		a.recorderClock(t)
		ui.Spacer()
		if a.recording && a.audioRecording {
			a.pauseButton(t)
			kit.Button(t, kit.Danger, iconStopSolid, a.tr("Stop"), a.busy).
				Label(a.tr("Stop recording")).OnClick(kit.Then(func() { a.stopRecording(false) }))
		} else {
			kit.Button(t, kit.Primary, iconMic, a.tr("Start"), false).
				Label(a.tr("Start audio recording")).Disabled(!a.canStartAudioNotes()).
				OnClick(kit.Then(a.startAudioOnlyRecording))
		}
		kit.IconButton(t, iconFullscreen, a.tr("Dock back"), a.dockAudioNotes)
	})
}
