package native

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
)

// recordShortcut starts a recording with Ctrl Shift R, and stops one.
func (a *App) recordShortcut(c *ui.Context) {
	if !c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyR) {
		return
	}
	if a.recording {
		a.stopRecording(false)
		return
	}
	a.startRecording()
}

// liveAvailable reports whether this build can recognize speech while it
// records.
func (a *App) liveAvailable() bool {
	return a.Rec != nil && (a.Rec.Live != nil || a.liveStarter != nil)
}

// setLive keeps or drops the recorder's live sink for the next recording.
func (a *App) setLive(on bool) {
	if a.Rec == nil || a.recording {
		return
	}
	if !on && a.Rec.Live != nil {
		a.liveStarter, a.Rec.Live = a.Rec.Live, nil
	}
	if on && a.Rec.Live == nil {
		a.Rec.Live = a.liveStarter
	}
	a.liveOff = !on
}

// shortModel is the first word of a model's name: "SenseVoice".
func shortModel(name string) string {
	if i := strings.IndexAny(name, " ·("); i > 0 {
		return name[:i]
	}
	return name
}

// audioRow is one sound a recording can take: the device to listen to, or
// none.
func (a *App) audioRow(c *ui.Context, t *ui.Theme, selected *capture.AudioDevice, devices []capture.AudioDevice, icon *ui.SVG, label string) {
	options := make([]kit.SelectOption[string], 0, len(devices)+1)
	options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Disabled")})
	for _, device := range devices {
		options = append(options, kit.SelectOption[string]{Value: device.ID, Label: device.Name})
	}
	id := selected.ID
	kit.Select(c, t, &id, options, kit.SelectStyle{Name: a.tr(label) + a.tr(" device"), Icon: icon}, func(id string) {
		*selected = capture.AudioDevice{}
		for _, device := range devices {
			if device.ID == id {
				*selected = device
			}
		}
	})
}

// captionsWidth is the width of the live captions panel beside the picture.
const captionsWidth = 340

// recorderPage is the recorder as Teams lays out a call: the bar with the
// clock, the source and sound menus and Start or Stop Recording; the picture
// under it; and beside it, when the captions button opens it, the live
// captions. It is the same page before and while recording.
func (a *App) recorderPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	width, _ := c.Size()
	layout := layoutOf(width)
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
		if layout == "narrow" {
			a.toolbar(c, t, nil, nil)
		}
		if len(a.sources) == 0 && !a.recording {
			ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
				ui.Text(c, a.tr("Nothing can be recorded on this system yet.")).FontSize(13).TextColor(p.Label3)
			})
			return
		}
		a.recorderBar(c, t, layout)
		if layout == "narrow" {
			ui.Column(c).Grow(1).MinHeight(0).Padding(0, 12, 12, 12).Gap(10).Children(func() {
				a.stage(c, t, false)
				a.audioWaveforms(c, t, true)
				if a.captionsOpen {
					a.captionsPanel(c, t, true)
				}
			})
			return
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Padding(0, 16, 16, 16).Gap(10).Children(func() {
				a.stage(c, t, true)
				a.audioWaveforms(c, t, false)
			})
			if a.captionsOpen {
				a.captionsPanel(c, t, false)
			}
		})
	})
}

// recorderBar is the recorder's second row: the record mark and the clock on
// the left, 00:00:00 until a recording starts; the screen, the window, the
// sounds, the camera and the captions as icon menus on the right; then the
// recording's one button. The narrow window puts the menus on a row of their
// own.
func (a *App) recorderBar(c *ui.Context, t *ui.Theme, layout string) {
	if layout == "narrow" {
		ui.Column(c).FillWidth().Shrink(0).Padding(2, 12, 10, 12).Gap(6).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				a.recorderClock(c, t)
				ui.Spacer(c)
				a.recordAction(c, t)
			})
			a.recorderMenus(c, t)
		})
		return
	}
	ui.Row(c).FillWidth().Height(56).Shrink(0).Padding(0, 16).Gap(8).AlignItems(ui.Center).DragWindow().
		Children(func() {
			a.recorderClock(c, t)
			ui.Spacer(c)
			a.recorderMenus(c, t)
			a.recordAction(c, t)
		})
}

// recorderClock is the record mark, a ring until it turns into a red dot
// while recording, and the time the recording has taken.
func (a *App) recorderClock(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ink, ms := p.Label3, int64(0)
		if a.recording {
			ink, ms = p.Red, a.recordingElapsed().Milliseconds()
		}
		if a.recording && a.recordingPaused {
			ink = p.Amber
		}
		mark := ui.Box(c).Size(16, 16).Radius(8).Shrink(0).Margin(0, 2)
		if a.recording {
			mark.Background(ink)
		} else {
			mark.Border(1.5, ink)
		}
		clock := ui.Text(c, fmtClock(ms)).FontSize(15).FontWeight(600).FontFeatures("tnum").SingleLine()
		if a.recording {
			clock.TextColor(p.Label)
		} else {
			clock.TextColor(p.Label2)
		}
		if a.recording && a.recordingPaused {
			ui.Text(c, a.tr("Paused")).FontSize(12).TextColor(p.Label3).SingleLine()
		}
		if a.recording && a.busy {
			spinner(c, t, a.tr("Finishing"), 14)
		}
	})
}

// recorderMenus are the bar's icons: what to record, the two sounds, the
// camera, and the captions panel. What a running recording cannot change is
// disabled and says so.
func (a *App) recorderMenus(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	locked := ""
	if a.recording || a.busy {
		locked = a.tr("Can't change while recording")
	}
	divider := func() { ui.Box(c).Size(1, 20).Margin(0, 4).Shrink(0).Background(p.Separator2) }
	ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
		displays := a.sourcesOfKind("display")
		if len(displays) == 0 {
			displays = a.sourcesOfKind("screen")
		}
		a.sourceButton(c, t, barScreen, "Screen", "screen", displays, a.tr("No display to record"), locked)
		a.sourceButton(c, t, barWindow, "Window", "window", a.sourcesOfKind("window"), a.tr("No visible window to record"), locked)
		divider()
		a.deviceButton(c, t, &a.speaker, a.speakers, barSpeaker, barSpeakerOff, "System audio", locked)
		a.deviceButton(c, t, &a.microphone, a.microphones, railMic, barMicOff, "Microphone", locked)
		a.barButton(c, t, barCamera, "Camera", "", false, a.tr("Recording a camera is not built yet"))
		divider()
		if a.barButton(c, t, railSubtitles, "Captions", "", a.captionsOpen, "").Clicked() {
			a.captionsOpen = !a.captionsOpen
			if a.recording && a.Rec != nil {
				a.Rec.SetLiveEnabled(a.captionsOpen && !a.liveOff)
			}
		}
	})
}

// barButton is one 36px icon of the recorder bar: the outline by default, the
// filled shape in blue while on. A reason disables it and says why in its
// tooltip.
func (a *App) barButton(c *ui.Context, t *ui.Theme, icon iconPair, label, detail string, on bool, reason string) ui.Element {
	p := pal(t)
	name := a.tr(label)
	tip := name
	if detail != "" {
		tip += " · " + detail
	}
	if reason != "" {
		tip += " · " + reason
	}
	b := kit.ButtonShell(c.Key("bar-"+label), name).Tooltip(tip).Size(36, 36)
	shape, ink, ground := icon.outline, p.Label2, p.Window
	if on {
		shape, ink = icon.filled, p.Accent
	}
	if reason != "" {
		b.Disabled(true).Opacity(0.45).Cursor(ui.CursorDefault)
	} else {
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			ground = p.Hover
			b.Background(ground)
			if !on {
				ink = p.Label
			}
		}
	}
	b.Children(func() { ui.Icon(c, shape).FontSize(20).TextColor(ink) })
	return b
}

// sourceButton is the screen or the window icon: on while its kind is the
// one recorded, with the sources of that kind in its menu.
func (a *App) sourceButton(c *ui.Context, t *ui.Theme, icon iconPair, label, mode string, sources []capture.Source, empty, locked string) {
	on := a.sourceMode() == mode
	reason := locked
	if len(sources) == 0 && mode != "window" {
		reason = empty
	}
	detail := ""
	if on {
		detail = a.sourceName()
	}
	btn := a.barButton(c, t, icon, label, detail, on, reason)
	if reason != "" {
		return
	}
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		a.refreshSources(false)
		if len(sources) == 0 {
			mn.Item(empty).Disabled(true)
		}
		for _, source := range sources {
			if kit.MenuChoice(mn, t, source.Name, source.ID == a.sourceID).Chosen() && source.ID != a.sourceID {
				a.chooseSource(source.ID)
			}
		}
		if mode == "window" {
			mn.Separator()
			if mn.Item(a.tr("Refresh")).Chosen() {
				a.refreshSources(true)
			}
		}
	})
}

// deviceButton is a sound the recording takes, struck through while it takes
// none, with Disabled and the endpoints in its menu.
func (a *App) deviceButton(c *ui.Context, t *ui.Theme, selected *capture.AudioDevice, devices []capture.AudioDevice, on, off iconPair, label, locked string) {
	icon, detail := on, selected.Name
	if selected.ID == "" {
		icon, detail = off, a.tr("Disabled")
	}
	btn := a.barButton(c, t, icon, label, detail, false, locked).Label(a.tr(label) + a.tr(" device"))
	if locked != "" {
		return
	}
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if kit.MenuChoice(mn, t, a.tr("Disabled"), selected.ID == "").Chosen() {
			*selected = capture.AudioDevice{}
		}
		mn.Separator()
		for _, device := range devices {
			if kit.MenuChoice(mn, t, device.Name, device.ID == selected.ID).Chosen() {
				*selected = device
			}
		}
	})
}

// recordAction is the recording's one button: Start Recording, white, while
// idle, and Stop Recording, red, while it records, with Pause before it. Its
// corners are the white section's, the border it sits in; its face says Start
// or Stop beside a solid play or stop.
func (a *App) recordAction(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.recording {
		a.pauseButton(c, t)
	}
	name, text, icon := a.tr("Start Recording"), a.tr("Start"), iconStartSolid
	switch {
	case a.recording && a.busy:
		name, text, icon = a.tr("Stopping…"), a.tr("Stopping…"), iconStopSolid
	case a.recording:
		name, text, icon = a.tr("Stop Recording"), a.tr("Stop"), iconStopSolid
	case a.busy:
		name, text = a.tr("Starting…"), a.tr("Starting…")
	}
	b := kit.ButtonShell(c.Key("record-action"), name).Tooltip("").Height(34).Padding(0, 14, 0, 12).Margin(0, 0, 0, 6).
		Disabled(a.busy)
	fill, border, ink, mark := ui.Hex("#FFFFFF"), p.Separator2, ui.Hex("#1A1A1A"), p.Red
	if a.recording {
		fill, border, ink, mark = p.RedBtn, p.RedBtn, onMedia(), onMedia()
	}
	if b.Hovered() && !a.busy {
		fill = fill.Mix(ui.RGB(0, 0, 0), 0.06)
	}
	b.Background(fill).Border(1, border)
	if a.busy {
		b.Opacity(0.6)
	}
	b.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(16).TextColor(mark).Shrink(0)
			ui.Text(c, text).FontSize(13).FontWeight(600).TextColor(ink).SingleLine()
		})
	})
	if b.Clicked() && !a.busy {
		if a.recording {
			a.stopRecording(false)
		} else {
			a.startRecording()
		}
	}
}

// pauseButton is Pause, or Resume while paused, beside Stop: a filled square
// with the record button's corners, so it reads as a control and not a glyph.
func (a *App) pauseButton(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	icon, label := barPause.filled, a.tr("Pause")
	if a.recordingPaused {
		icon, label = barResume.filled, a.tr("Resume")
	}
	b := kit.ButtonShell(c.Key("record-pause"), label).Size(34, 34).Disabled(a.busy)
	fill, ink := p.Label.Mix(p.Window, 0.88), p.Label
	if a.recordingPaused {
		fill, ink = p.AccentSoft, p.Accent
	}
	if b.Hovered() && !a.busy {
		fill = fill.Mix(p.Label, 0.08)
	}
	b.Background(fill)
	if a.busy {
		b.Opacity(0.6)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(ink) })
	if b.Clicked() && !a.busy {
		a.Rec.SetPaused(!a.recordingPaused)
	}
}

// stage is the picture: the source before recording, what is being recorded
// while it runs, named in a chip. It fills the room the bar leaves; the
// narrow window keeps the picture's own shape.
func (a *App) stage(c *ui.Context, t *ui.Theme, fill bool) {
	p := pal(t)
	name, label := a.tr("Source preview"), a.sourceName()
	if a.recording {
		name = a.tr("Recording preview")
		if a.previewW > 0 {
			label += " · " + a.trf("%d × %d", a.previewW, a.previewH)
		}
		if a.recordingPaused {
			label = a.tr("Paused") + " · " + label
		}
	} else if detail := a.sourceDetail(); detail != "" {
		label += " · " + strings.ReplaceAll(detail, "x", "×")
	}
	box := ui.Column(c).Label(name).FillWidth().MinWidth(0).Radius(kit.RadiusCard).Clip().Background(p.Media)
	if fill {
		box.Grow(1).MinHeight(0)
	} else {
		ratio := float32(16.0 / 9.0)
		if a.previewW > 0 && a.previewH > 0 {
			ratio = float32(a.previewW) / float32(a.previewH)
		}
		box.AspectRatio(ratio).Shrink(0)
	}
	box.Children(func() {
		switch {
		case a.preview != nil:
			ui.Image(c, a.preview).Fit(ui.Contain).Grow(1)
		case a.recording:
			ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
				spinner(c, t, a.tr("Waiting for the picture"), 20).TextColor(onMedia())
				ui.Text(c, a.tr("Waiting for the first frame…")).FontSize(12).TextColor(onMedia()).Opacity(0.7)
			})
		default:
			ui.Column(c).Grow(1).Center().Padding(12).Gap(8).Children(func() {
				ui.Icon(c, iconScreen).FontSize(26).TextColor(onMedia()).Opacity(0.6)
				if a.previewErr == "" {
					ui.Text(c, a.tr("Waiting for the first frame…")).FontSize(12).
						TextColor(onMedia()).Opacity(0.65).SingleLine().TextAlign(ui.Center)
					return
				}
				// What the capture backend said, whole: it is the only clue
				// there is.
				ui.Text(c, a.previewErr).FontSize(12).TextColor(onMedia()).Opacity(0.75).
					MaxWidth(300).TextAlign(ui.Center).Selectable()
				if kit.Button(c, t, kit.Secondary, nil, a.tr("Try again"), false).Clicked() {
					a.showPreview()
				}
			})
		}
		tag := ui.Row(c).Height(20).Padding(0, 7).
			Radius(9999).Background(ui.RGBA(255, 255, 255, 0.92)).AlignItems(ui.Center)
		tag.Attach(ui.AnchorBottomLeft, ui.AnchorBottomLeft).Bottom(8).Left(8)
		tag.Children(func() {
			ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(ui.Hex("#121417")).SingleLine()
		})
	})
}

// captionsPanel holds the live captions beside the picture, or under it in
// the narrow window.
func (a *App) captionsPanel(c *ui.Context, t *ui.Theme, narrow bool) {
	p := pal(t)
	panel := ui.Column(c).MinHeight(0).Radius(kit.RadiusPanel).Border(1, p.Separator).Background(p.Cell).Clip()
	if narrow {
		panel.FillWidth().Grow(1)
	} else {
		panel.Width(captionsWidth).Shrink(0).Margin(0, 16, 16, 0)
	}
	panel.Children(func() { a.liveTranscript(c, t) })
}
