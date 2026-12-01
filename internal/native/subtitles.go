package native

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/native/kit"
)

// Live Subtitles is the second mode: bilingual subtitles over anything the
// computer plays, from its system audio, with nothing recorded. The lines are
// the live captions' (a.late), so translation and their style are shared.

// navModes is the Modes section heading the sidebar: Record and Live
// Subtitles, and Practice and Virtual Mic, which are not built yet.
func (a *App) navModes(c *ui.Context, t *ui.Theme) {
	_, detail := a.current()
	free := !a.settingsOpen && !detail
	ui.Row(c).Padding(4, 10, 4, 10).Children(func() { kit.SidebarLabel(c, t, a.tr("Modes")) })
	label, count := "Record", ""
	if a.recording {
		label, count = "Recording", fmtDuration(a.recordingElapsed().Milliseconds())
	}
	if a.navMode(c, t, iconCircleDot, ui.Hex("#FF3B30"), label, count, free && a.recorderOpen && !a.subtitlesOpen, false) {
		a.showRecorder()
	}
	if a.navMode(c, t, iconCaptions, ui.Hex("#007AFF"), "Live Subtitles", "", free && a.subtitlesOpen, false) {
		a.showSubtitles()
	}
	a.navMode(c, t, iconMessage, ui.Hex("#34C759"), "Practice", "", false, true)
	a.navMode(c, t, iconMic, ui.Hex("#AF52DE"), "Virtual Mic", "", false, true)
}

// navMode is one mode of the sidebar: a white icon on a coloured tile and its
// name, a SOON chip when it is not built.
func (a *App) navMode(c *ui.Context, t *ui.Theme, icon *ui.SVG, tile ui.Color, label, count string, on, soon bool) bool {
	p := pal(t)
	key := "mode-" + label
	label = a.tr(label)
	row := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().Height(32).Padding(0, 8).Gap(10).
		Radius(kit.RadiusControl).AlignItems(ui.Center).Justify(ui.Start)
	switch {
	case soon:
		row.Disabled(true).Tooltip(a.tr("Coming soon"))
	case on:
		row.Background(p.Selected).Cursor(ui.CursorPointer)
	default:
		row.Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(p.Hover)
		}
	}
	row.Children(func() {
		ui.Column(c).Size(22, 22).Radius(6).Center().Shrink(0).Background(tile).Children(func() {
			ui.Icon(c, icon).FontSize(13).TextColor(onMedia())
		})
		text := ui.Text(c, label).FontSize(13).TextColor(p.Label).SingleLine().Grow(1).MinWidth(0)
		if on {
			text.FontWeight(600)
		}
		if count != "" {
			ui.Text(c, count).FontSize(12).FontWeight(600).FontFeatures("tnum").TextColor(p.RedInk)
		}
		if soon {
			ui.Row(c).Height(16).Padding(0, 6).Radius(kit.RadiusPill).Background(p.Fill).Center().Children(func() {
				ui.Text(c, a.tr("SOON")).FontSize(9.5).FontWeight(600).LetterSpacing(0.3).TextColor(p.Label3)
			})
		}
	})
	return !soon && row.Clicked()
}

// showSubtitles opens Live Subtitles.
func (a *App) showSubtitles() {
	a.closeSettings()
	a.closeDetail()
	a.recorderOpen = false
	a.subtitlesOpen = true
}

// subtitlesPage is Live Subtitles: the overlay as it will look and what this
// session heard, and beside them what to listen to, the languages, the
// overlay's options and Start.
func (a *App) subtitlesPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	width, _ := c.Size()
	layout := layoutOf(width)
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Grouped).Children(func() {
		a.toolbar(c, t, func() {
			if layout != "narrow" {
				toolbarTitle(c, t, a.tr("Live Subtitles"))
			}
		}, func() {
			if a.subtitling {
				kit.Chip(c, t, kit.ChipOK, a.tr("Live"))
			}
		})
		if layout == "narrow" {
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(16).Gap(14).Children(func() {
					a.subtitlePreview(c, t)
					a.subtitleForm(c, t)
					a.subtitleSession(c, t)
				})
			})
			return
		}
		formWidth := float32(captureWidth)
		if layout == "mid" {
			formWidth = 300
		}
		ui.Row(c).Grow(1).MinHeight(0).Padding(22, 24, 24, 24).Gap(24).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(14).Children(func() {
				a.subtitlePreview(c, t)
				a.subtitleSession(c, t)
			})
			ui.Scroll(c).Width(formWidth).Shrink(0).Children(func() { a.subtitleForm(c, t) })
		})
	})
}

// subtitleLine is what the overlay shows: the newest line and its translation.
func (a *App) subtitleLine() (original, translated string) {
	if len(a.late) == 0 {
		return "", ""
	}
	line := a.late[len(a.late)-1]
	return line.text, a.liveTrans[line.utterance].translated
}

// subtitleText is the overlay's two lines, set the same in the preview and in
// the overlay window: the original in white, the translation in Find yellow.
func (a *App) subtitleText(c *ui.Context, original, translated string, size float32) {
	if original == "" && translated == "" {
		ui.Text(c, a.tr("Listening…")).FontSize(size - 4).TextColor(onMedia()).Opacity(0.7)
		return
	}
	if !a.subHideOriginal && original != "" {
		ui.Text(c, original).FontSize(size).FontWeight(600).LineHeight(1.35).TextColor(onMedia()).TextAlign(ui.Center)
	}
	if translated != "" {
		ui.Text(c, translated).FontSize(size - 3).FontWeight(600).LineHeight(1.35).TextColor(ui.Hex("#FFD60A")).
			TextAlign(ui.Center)
	}
}

// subtitlePreview is the overlay as it will look over a picture.
func (a *App) subtitlePreview(c *ui.Context, t *ui.Theme) {
	original, translated := a.subtitleLine()
	if !a.subtitling && original == "" {
		original, translated = "月にはね、うさぎがいるんだって。", a.tr("They say there's a rabbit living on the moon.")
	}
	ui.Column(c).Label(a.tr("Overlay preview")).FillWidth().AspectRatio(16.0/9.0).Radius(kit.RadiusPanel).Clip().
		Background(ui.Hex("#24324A")).Justify(ui.End).AlignItems(ui.Center).Padding(0, 0, 28, 0).Children(func() {
		ui.Row(c).Attach(ui.AnchorTopLeft, ui.AnchorTopLeft).Top(12).Left(12).Height(22).Padding(0, 8).
			Radius(6).Background(ui.RGBA(0, 0, 0, 0.62)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Overlay preview")).FontSize(11).FontWeight(600).TextColor(onMedia())
		})
		ui.Column(c).MaxWidth(560).Padding(10, 16).Gap(3).Radius(kit.RadiusPanel).AlignItems(ui.Center).
			Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() { a.subtitleText(c, original, translated, 17) })
	})
}

// subtitleSession is what this session heard, in the live captions' lines.
func (a *App) subtitleSession(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Grow(1).MinHeight(160).Radius(kit.RadiusPanel).Border(1, p.Separator).
		Background(p.Cell).Clip().Children(func() {
		ui.Row(c).FillWidth().Padding(12, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Children(func() {
			ui.Text(c, a.tr("This Session")).FontSize(13).FontWeight(600).TextColor(p.Label)
		})
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(12, 16, 16, 16).Gap(12).Children(func() {
				if len(a.late) == 0 {
					ui.Text(c, a.tr("Nothing heard yet. Start Subtitles, then play something.")).FontSize(13).TextColor(p.Label3)
				}
				for _, line := range a.late {
					a.liveLineRow(c.Key(line.utterance), t, line, a.liveTrans[line.utterance].translated)
				}
				if a.liveWarn != "" {
					ui.Text(c, a.liveWarn).FontSize(11.5).TextColor(p.Label3)
				}
			})
		})
	})
}

// subtitleForm is what to listen to, the languages, the overlay's options and
// Start or Stop.
func (a *App) subtitleForm(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		kit.Label(c, t, a.tr("Listen To")).Padding(0, 0, 0, 4)
		a.audioRow(c, t, &a.speaker, a.speakers, iconSpeaker, "System audio")
		kit.Label(c, t, a.tr("Languages")).Padding(14, 0, 0, 4)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			a.liveLanguageSelect(c, t)
			if a.canTranslateLive() {
				a.liveTargetSelect(c, t, 150)
			}
		})
		kit.Label(c, t, a.tr("Overlay")).Padding(14, 0, 0, 4)
		kit.Group(c, t, func() {
			show := !a.subHideOriginal
			kit.GroupRow(c, t, true, a.tr("Show original line"), "", func() {
				kit.Switch(c, t, &show, a.tr("Show original line"))
			})
			a.subHideOriginal = !show
			locked := a.subLocked
			kit.GroupRow(c, t, false, a.tr("Lock in place"), a.tr("Clicks pass through to the window under it"), func() {
				kit.Switch(c, t, &locked, a.tr("Lock in place"))
			})
			if locked != a.subLocked {
				a.subLocked = locked
				if a.overlay != nil {
					a.overlay.SetIgnoreMouseEvents(locked)
				}
			}
		})
		ui.Box(c).Height(12)
		switch {
		case a.subtitling:
			if kit.Button(c, t, kit.Danger, iconStop, a.tr("Stop Subtitles"), true).FillWidth().Clicked() {
				a.stopSubtitles()
			}
		default:
			start := kit.Button(c, t, kit.Primary, iconPlay, a.tr("Start Subtitles"), true).FillWidth().
				Disabled(a.recording || a.Listen == nil)
			if start.Clicked() && !a.recording && a.Listen != nil {
				a.startSubtitles()
			}
		}
		note := a.tr("Speech is recognized on this computer. Only the text is sent for translation.")
		if a.recording {
			note = a.tr("Stop the recording to start Live Subtitles.")
		}
		ui.Text(c, note).FontSize(11.5).TextColor(p.Label3).Padding(4, 4, 0, 4)
		if a.subErr != "" {
			ui.Text(c, a.subErr).FontSize(11.5).TextColor(p.RedInk).Padding(0, 4).Selectable()
		}
	})
}

// startSubtitles listens to the chosen system audio and opens the overlay.
func (a *App) startSubtitles() {
	if a.Listen == nil || a.subtitling || a.recording {
		return
	}
	a.late, a.liveWarn = nil, ""
	a.restartLiveTranslation()
	stop, err := a.Listen(a.speaker.ID, func(sub asr.LiveSubtitle) {
		a.update(func() { a.reviseLive(sub) })
	})
	if err != nil {
		a.subErr = strings.TrimSpace(err.Error())
		return
	}
	a.subStop, a.subtitling, a.subErr = stop, true, ""
	a.openOverlay()
}

// stopSubtitles stops listening and closes the overlay; the session's lines
// stay on the page.
func (a *App) stopSubtitles() {
	if a.subStop != nil {
		a.subStop()
	}
	a.subStop, a.subtitling = nil, false
	a.closeOverlay()
}

// openOverlay opens the subtitle overlay: a frameless window above every
// other, kept out of screen recordings, that clicks pass through when locked.
func (a *App) openOverlay() {
	if a.overlay != nil || a.win == nil {
		return // no window under test
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           "Ottr Subtitles",
		Frameless:       true,
		AlwaysOnTop:     true,
		Transparent:     true,
		SkipTaskbar:     true,
		DisableShadow:   true,
		Width:           760,
		Height:          132,
		BackgroundColor: "#00000000",
		Content:         ui.View(a.overlayView),
	})
	w.SetContentProtection(true)
	w.SetIgnoreMouseEvents(a.subLocked)
	a.overlay = w
}

func (a *App) closeOverlay() {
	if a.overlay != nil {
		a.overlay.Close()
		a.overlay = nil
	}
}

// overlayView is the overlay window: the two lines on a dark rounded plate,
// dragged by any part of it.
func (a *App) overlayView(c *ui.Context) {
	a.applyTheme(c)
	original, translated := a.subtitleLine()
	ui.Column(c).Fill().Padding(14, 22, 16, 22).Radius(kit.RadiusDialog).Background(ui.RGBA(18, 18, 20, 0.72)).
		Justify(ui.Center).AlignItems(ui.Center).Gap(4).DragWindow().Children(func() {
		a.subtitleText(c, original, translated, 24)
	})
}
