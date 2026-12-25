package native

import (
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	a.resetLivePopoutFollow()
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
	a.resetLivePopoutFollow()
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

// resetLivePopoutFollow makes the next pop-out open at the newest line,
// rather than carrying over an earlier reading position or pending wheel.
func (a *App) resetLivePopoutFollow() {
	a.livePopoutFollowDetached = false
	live := a.livePopoutScroll()
	delete(a.liveFollowWheel, live)
	live.ScrollTo(0, math.MaxFloat32)
}

// livePopoutView is the standalone pop-out window's root view callback.
func (a *App) livePopoutView() { kit.Root(a, remakeEveryFrame, a.livePopoutBuild) }

func (a *App) livePopoutBuild() {
	t := a.applyTheme()
	a.drain()
	a.mirror()
	a.poll()
	a.livePopoutFrame(t)
}

// livePopoutFrame renders the standalone floating recording subtitle window:
// a draggable top bar with live recording progress & controls (pause/resume,
// stop, dock back), followed by the language/translation controls and live
// scrolling captions.
func (a *App) livePopoutFrame(t *ui.Theme) {
	p := pal(t)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Window), s.BorderWidth(1), s.BorderColor(p.Separator2), s.Overflow(s.Clip)).Children(func() {
		// Top recording progress & control strip (draggable window handle).
		ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Background(kit.Chrome(t)), s.BorderColor(p.Separator), s.BorderWidth(0, 0, 1, 0)).
			DragWindow().Children(func() {
			dotColor := p.Red
			statusText := a.tr("Recording")
			if a.recordingPaused {
				dotColor = p.Amber
				statusText = a.tr("Paused")
			}
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(dotColor), s.NoShrink(true))
			ui.Text(statusText).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Label), s.SingleLine(true))
			ui.Text(fmtClock(a.recordingElapsed().Milliseconds())).Style(s.FontFeatures("tnum"), s.FontSize(12), s.FontWeight(500), s.TextColor(p.Label2), s.SingleLine(true))
			ui.Spacer()

			if a.recording {
				pauseIcon := iconPause
				pauseLabel := a.tr("Pause")
				if a.recordingPaused {
					pauseIcon = iconPlay
					pauseLabel = a.tr("Resume")
				}
				kit.IconButton(t, pauseIcon, pauseLabel, func() {
					if a.Rec != nil && !a.busy {
						a.Rec.SetPaused(!a.recordingPaused)
					}
				}).Tooltip(pauseLabel)

				kit.Button(t, kit.Danger, iconStopSolid, a.tr("Stop"), a.busy).
					Tooltip(a.tr("Stop recording")).OnClick(func() {
					defer kit.Changed()

					a.stopRecording(false)
				})
			}

			kit.IconButton(t, iconExitFull, a.tr("Dock back"), func() {
				a.closeLivePopout(true)
			}).Tooltip(a.tr("Dock back into Ottr"))
		})

		// Sub-header: spoken language & translation target menus.
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(4), s.Align(s.Center), s.BorderColor(p.Separator), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			a.liveLanguageMenu(t)
			if a.canTranslateLive() {
				a.liveTargetMenu(t)
			}
			ui.Spacer()
			ui.Text(a.tr("Hidden from recording")).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true))
		})

		a.liveTranscriptLinesFor(t, a.livePopoutScroll(), &a.livePopoutFollowDetached)
	})
}
