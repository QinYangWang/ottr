package native

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

const (
	livePopoutWidth     = 420
	livePopoutHeight    = 520
	livePopoutMinWidth  = 340
	livePopoutMinHeight = 280
)

// openLivePopout pops the live recording subtitles out into a standalone
// always-on-top window excluded from screen capture, then minimizes the main
// Ottr window so it stays out of the way while recording.
func (a *App) openLivePopout() {
	if !a.recording {
		return
	}
	a.livePoppedOut = true
	if a.win == nil {
		return // headless unit tests have no OS window
	}
	if a.livePopout != nil {
		a.livePopout.Show()
		a.livePopout.Focus()
		a.win.Minimize()
		return
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	x := area.X + max(area.Width-livePopoutWidth-24, 0)
	y := area.Y + max(area.Height-livePopoutHeight-24, 0)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:       a.tr("Live subtitles"),
		X:           x,
		Y:           y,
		Width:       livePopoutWidth,
		Height:      livePopoutHeight,
		Frameless:   true,
		AlwaysOnTop: true,
		Content:     ui.View(a.livePopoutView),
	})
	w.SetMinimumSize(livePopoutMinWidth, livePopoutMinHeight)
	w.SetContentProtection(true)
	w.OnClosed(func() {
		a.update(func() {
			if a.livePopout == w {
				a.livePopout = nil
				a.livePoppedOut = false
			}
		})
	})
	a.livePopout = w
	w.Show()
	a.win.Minimize()
}

// closeLivePopout closes the popped-out subtitle window and optionally
// restores the minimized main Ottr window.
func (a *App) closeLivePopout(restoreMain bool) {
	wasOpen := a.livePoppedOut || a.livePopout != nil
	a.livePoppedOut = false
	if a.livePopout != nil {
		w := a.livePopout
		a.livePopout = nil
		w.Close()
	}
	if restoreMain && wasOpen && a.win != nil {
		a.win.Restore()
		a.win.Show()
		a.win.Focus()
	}
}

// livePopoutView is the standalone pop-out window's root view callback.
func (a *App) livePopoutView(c *ui.Context) {
	t := a.applyTheme(c)
	a.drain()
	a.mirror(c)
	a.poll(c)
	a.livePopoutFrame(c, t)
}

// livePopoutFrame renders the standalone floating recording subtitle window:
// a draggable top bar with live recording progress & controls (pause/resume,
// stop, dock back), followed by the language/translation controls and live
// scrolling captions.
func (a *App) livePopoutFrame(c *ui.Context, t *ui.Theme) {
	p := pal(t)

	ui.Column(c).Fill().Background(p.Window).Border(1, p.Separator2).Clip().Children(func() {
		// Top recording progress & control strip (draggable window handle).
		ui.Row(c).FillWidth().Height(44).Padding(0, 12).Gap(8).AlignItems(ui.Center).
			Background(kit.Chrome(t)).BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).
			DragWindow().Children(func() {
			dotColor := p.Red
			statusText := a.tr("Recording")
			if a.recordingPaused {
				dotColor = p.Amber
				statusText = a.tr("Paused")
			}
			ui.Box(c).Size(8, 8).Radius(4).Background(dotColor).Shrink(0)
			ui.Text(c, statusText).FontSize(12).FontWeight(600).TextColor(p.Label).SingleLine()
			mono(ui.Text(c, fmtClock(a.recordingElapsed().Milliseconds()))).FontSize(12).FontWeight(500).
				TextColor(p.Label2).SingleLine()
			ui.Spacer(c)

			if a.recording {
				pauseIcon := iconPause
				pauseLabel := a.tr("Pause")
				if a.recordingPaused {
					pauseIcon = iconPlay
					pauseLabel = a.tr("Resume")
				}
				kit.IconButton(c.Key("popout-pause"), t, pauseIcon, pauseLabel, func() {
					if a.Rec != nil && !a.busy {
						a.Rec.SetPaused(!a.recordingPaused)
					}
				}).Tooltip(pauseLabel)

				if kit.Button(c.Key("popout-stop"), t, kit.Danger, iconStopSolid, a.tr("Stop"), a.busy).
					Tooltip(a.tr("Stop recording")).Clicked() {
					a.stopRecording(false)
				}
			}

			kit.IconButton(c.Key("popout-dock"), t, iconExitFull, a.tr("Dock back"), func() {
				a.closeLivePopout(true)
			}).Tooltip(a.tr("Dock back into Ottr"))
		})

		// Sub-header: spoken language & translation target menus.
		ui.Row(c).FillWidth().Padding(6, 10).Gap(4).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Children(func() {
			a.liveLanguageMenu(c, t)
			if a.canTranslateLive() {
				a.liveTargetMenu(c, t)
			}
			ui.Spacer(c)
			ui.Text(c, a.tr("Hidden from recording")).FontSize(11).TextColor(p.Label3).SingleLine()
		})

		a.liveTranscriptLines(c, t)
	})
}
