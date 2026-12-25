package native

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
)

// recordShortcut starts a recording with Ctrl Shift R, and stops one.
func (a *App) recordShortcut() {
	if !kit.Shortcut(ui.Ctrl|ui.Shift, ui.KeyR, "record") {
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
func (a *App) audioRow(t *ui.Theme, selected *capture.AudioDevice, devices []capture.AudioDevice, icon *ui.SVG, label string) {
	options := make([]kit.SelectOption[string], 0, len(devices)+1)
	options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Disabled")})
	for _, device := range devices {
		options = append(options, kit.SelectOption[string]{Value: device.ID, Label: device.Name})
	}
	id := selected.ID
	kit.Select(t, &id, options, kit.SelectStyle{Name: a.tr(label) + a.tr(" device"), Icon: icon}, func(id string) {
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
func (a *App) recorderPage(t *ui.Theme) {
	p := pal(t)
	width, _ := winSize()
	layout := layoutOf(width)
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Window)).Children(func() {
		if layout == "narrow" {
			a.toolbar(t, nil, nil)
		}
		if len(a.sources) == 0 && !a.recording {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
				ui.Text(a.tr("Nothing can be recorded on this system yet.")).Style(s.FontSize(13), s.TextColor(p.Label3))
			})
			return
		}
		a.recorderBar(t, layout)
		if layout == "narrow" {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 12, 12, 12), s.Gap(10)).Children(func() {
				a.stage(t, false)
				a.audioWaveforms(t, true)
				if a.captionsOpen {
					a.captionsPanel(t, true)
				}
			})
			return
		}
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(0, 16, 16, 16), s.Gap(10)).Children(func() {
				a.stage(t, true)
				a.audioWaveforms(t, false)
			})
			if a.captionsOpen {
				a.captionsPanel(t, false)
			}
		})
	})
}

// recorderBar is the recorder's second row: the record mark and the clock on
// the left, 00:00:00 until a recording starts; the screen, the window, the
// sounds, the camera and the captions as icon menus on the right; then the
// recording's one button. The narrow window puts the menus on a row of their
// own.
func (a *App) recorderBar(t *ui.Theme, layout string) {
	if layout == "narrow" {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(2, 12, 10, 12), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				a.recorderClock(t)
				ui.Spacer()
				a.recordAction(t)
			})
			a.recorderMenus(t)
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(60), s.NoShrink(true), s.Padding(0, 18), s.Gap(10), s.Align(s.Center), s.Background(pal(t).Window), s.BorderColor(pal(t).Separator), s.BorderWidth(0, 0, 1, 0)).DragWindow().
		Children(func() {
			a.recorderClock(t)
			ui.Spacer()
			a.recorderMenus(t)
			a.recordAction(t)
		})
}

// recorderClock is the record mark, a ring until it turns into a red dot
// while recording, and the time the recording has taken.
func (a *App) recorderClock(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ink, ms := p.Label3, int64(0)
		if a.recording {
			ink, ms = p.Red, a.recordingElapsed().Milliseconds()
		}
		if a.recording && a.recordingPaused {
			ink = p.Amber
		}
		mark := ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8), s.NoShrink(true), s.Margin(0, 2))
		if a.recording {
			mark.Style(s.Background(ink))
		} else {
			mark.Style(s.BorderWidth(1.5), s.BorderColor(ink))
		}
		clock := ui.Text(fmtClock(ms)).Style(s.FontSize(20), s.FontWeight(600), s.LetterSpacing(-0.4), s.FontFeatures("tnum"), s.SingleLine(true))
		if a.recording {
			clock.Style(s.TextColor(p.Label))
		} else {
			clock.Style(s.TextColor(p.Label2))
		}
		if a.recording && a.recordingPaused {
			ui.Text(a.tr("Paused")).Style(s.FontSize(12), s.TextColor(p.Label3), s.SingleLine(true))
		}
		if a.recording && a.busy {
			spinner(t, a.tr("Finishing"), 14)
		}
	})
}

// recorderMenus are the bar's icons: what to record, the two sounds, the
// camera, and the captions panel. What a running recording cannot change is
// disabled and says so.
func (a *App) recorderMenus(t *ui.Theme) {
	locked := ""
	if a.recording || a.busy {
		locked = a.tr("Can't change while recording")
	}
	divider := func() {
		ui.Box().Style(s.Width(6), s.Height(4), s.NoShrink(true))
	}
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		displays := a.sourcesOfKind("display")
		if len(displays) == 0 {
			displays = a.sourcesOfKind("screen")
		}
		a.sourceButton(t, barScreen, "Screen", "screen", displays, a.tr("No display to record"), locked)
		a.sourceButton(t, barWindow, "Window", "window", a.sourcesOfKind("window"), a.tr("No visible window to record"), locked)
		divider()
		a.deviceButton(t, &a.speaker, a.speakers, barSpeaker, barSpeakerOff, "System audio", locked)
		a.deviceButton(t, &a.microphone, a.microphones, railMic, barMicOff, "Microphone", locked)
		a.barButton(t, barCamera, "Camera", "", false, a.tr("Recording a camera is not built yet"))
		divider()
		a.barButton(t, railSubtitles, "Captions", "", a.captionsOpen, "").OnClick(func() {
			defer kit.Changed()

			a.captionsOpen = !a.captionsOpen
			if a.recording && a.Rec != nil {
				a.Rec.SetLiveEnabled(a.captionsOpen && !a.liveOff)
			}
		})
	})
}

// barButton is one 36px icon of the recorder bar: the outline by default, the
// filled shape in blue while on. A reason disables it and says why in its
// tooltip.
func (a *App) barButton(t *ui.Theme, icon iconPair, label, detail string, on bool, reason string) ui.Element {
	p := pal(t)
	name := a.tr(label)
	tip := name
	if detail != "" {
		tip += " · " + detail
	}
	if reason != "" {
		tip += " · " + reason
	}
	b := kit.ButtonShell(name).Tooltip(tip).Style(s.Width(36), s.Height(36), s.Radius(kit.RadiusControl))
	shape, ink := icon.outline, p.Label2
	if on {
		shape, ink = icon.filled, p.Accent
	}
	hoverInk := ink
	if reason != "" {
		b.Disabled(true).Style(ui.LiveOpacity(0.45)).Style(s.Cursor(s.CursorDefault))
	} else {
		b.Style(s.Cursor(s.CursorPointer))
		b.Group().Style(s.Hover(s.Background(p.Hover)))
		if !on {
			hoverInk = p.Label
		}
	}
	b.Children(func() {
		ui.Icon(shape).Style(s.FontSize(18), s.TextColor(ink), s.GroupHover(s.TextColor(hoverInk)))
	})
	return b
}

// sourceButton is the screen or the window icon: on while its kind is the
// one recorded. Clicking it opens the standalone visual thumbnail picker modal.
func (a *App) sourceButton(t *ui.Theme, icon iconPair, label, mode string, sources []capture.Source, empty, locked string) {
	on := a.sourceMode() == mode
	reason := locked
	if len(sources) == 0 && mode != "window" {
		reason = empty
	}
	detail := ""
	if on {
		detail = a.sourceName()
	}
	btn := a.barButton(t, icon, label, detail, on, reason)
	if reason != "" {
		return
	}
	btn.OnClick(func() {
		defer kit.Changed()

		a.openSourcePicker(mode)
	})
}

// deviceButton is a sound the recording takes, struck through while it takes
// none, with Disabled and the endpoints in its menu.
func (a *App) deviceButton(t *ui.Theme, selected *capture.AudioDevice, devices []capture.AudioDevice, on, off iconPair, label, locked string) {
	icon, detail := on, selected.Name
	if selected.ID == "" {
		icon, detail = off, a.tr("Disabled")
	}
	btn := a.barButton(t, icon, label, detail, false, locked).Label(a.tr(label) + a.tr(" device"))
	if locked != "" {
		return
	}
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		kit.MenuChoice(mn, t, a.tr("Disabled"), selected.ID == "").OnClick(func() {
			defer kit.Changed()

			*selected = capture.AudioDevice{}
		})
		mn.Separator()
		for _, device := range devices {
			kit.MenuChoice(mn, t, device.Name, device.ID == selected.ID).OnClick(func() {
				defer kit.Changed()

				*selected = device
			})
		}
	})
}

// recordAction is the recording's one button: Start Recording, white, while
// idle, and Stop Recording, red, while it records, with Pause before it. Its
// corners are the white section's, the border it sits in; its face says Start
// or Stop beside a solid play or stop.
func (a *App) recordAction(t *ui.Theme) {
	p := pal(t)
	if a.recording {
		a.pauseButton(t)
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
	b := kit.ButtonShell(name).Tooltip("").Style(s.Height(34)).Style(s.Padding(0, 15, 0, 13)).Style(s.Margin(0, 0, 0, 6)).Style(s.Radius(kit.RadiusControl)).
		Disabled(a.busy)
	fill, border, ink, mark := p.Btn, p.Btn, s.Hex("#FFFFFF"), s.Hex("#FFFFFF")
	if a.recording {
		fill, border, ink, mark = p.RedBtn, p.RedBtn, onMedia(), onMedia()
	}
	if !a.busy {
		b.Style(s.Hover(s.Background(fill.Mix(s.RGB(0, 0, 0), 0.06))))
	}
	b.Style(s.Background(fill), s.BorderWidth(1), s.BorderColor(border))
	if a.busy {
		b.Style(ui.LiveOpacity(0.6))
	}
	b.Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(mark), s.NoShrink(true))
			ui.Text(text).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(ink), s.SingleLine(true))
		})
	})
	b.OnClick(func() {
		defer kit.Changed()
		if !a.busy {
			if a.recording {
				a.stopRecording(false)
			} else {
				a.startRecording()
			}
		}
	})
}

// pauseButton is Pause, or Resume while paused, beside Stop: a filled square
// with the record button's corners, so it reads as a control and not a glyph.
func (a *App) pauseButton(t *ui.Theme) {
	p := pal(t)
	icon, label := barPause.filled, a.tr("Pause")
	if a.recordingPaused {
		icon, label = barResume.filled, a.tr("Resume")
	}
	b := kit.ButtonShell(label).Style(s.Width(34), s.Height(34)).Disabled(a.busy)
	fill, ink := p.Label.Mix(p.Window, 0.88), p.Label
	if a.recordingPaused {
		fill, ink = p.AccentSoft, p.Accent
	}
	b.Style(s.Background(fill))
	if !a.busy {
		b.Style(s.Hover(s.Background(fill.Mix(p.Label, 0.08))))
	}
	if a.busy {
		b.Style(ui.LiveOpacity(0.6))
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.FontSize(16), s.TextColor(ink))
	})
	b.OnClick(func() {
		defer kit.Changed()
		if !a.busy {
			a.Rec.SetPaused(!a.recordingPaused)
		}
	})
}

// stage is the picture: the source before recording, what is being recorded
// while it runs, named in a chip. It fills the room the bar leaves; the
// narrow window keeps the picture's own shape.
func (a *App) stage(t *ui.Theme, fill bool) {
	p := pal(t)
	name, label := a.tr("Source preview"), a.sourceName()
	if a.recording {
		name = a.tr("Recording preview")
		if w, h := a.previewDimensions(); w > 0 {
			label += " · " + a.trf("%d × %d", w, h)
		}
		if a.recordingPaused {
			label = a.tr("Paused") + " · " + label
		}
	} else if detail := a.sourceDetail(); detail != "" {
		label += " · " + strings.ReplaceAll(detail, "x", "×")
	}
	box := ui.Column().Label(name).Style(s.Width(s.Fill), s.MinWidth(0), s.Radius(kit.RadiusCard), s.Overflow(s.Clip), s.Background(p.Media), s.BorderWidth(1), s.BorderColor(p.Separator2))
	if fill {
		box.Style(s.Grow(1), s.MinHeight(0))
	} else {
		ratio := float32(16.0 / 9.0)
		if a.previewW > 0 && a.previewH > 0 {
			ratio = float32(a.previewW) / float32(a.previewH)
		}
		box.Style(s.AspectRatio(ratio), s.NoShrink(true))
	}
	box.Children(func() {
		tex := a.previewTexture()
		switch {
		case tex != nil:
			// The capture stream presents frames on the GPU into this texture:
			// MyGo draws it as an image and repaints only it on each new frame,
			// with no CPU copy, scale or view rebuild.
			ui.Image(tex).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
		case a.preview != nil:
			ui.Image(a.preview).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
		case a.recording:
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
				spinner(t, a.tr("Waiting for the picture"), 20).Style(s.TextColor(onMedia()))
				ui.Text(a.tr("Waiting for the first frame…")).Style(s.FontSize(12), s.TextColor(onMedia()), s.Opacity(0.7))
			})
		default:
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(12), s.Gap(8)).Children(func() {
				ui.Icon(iconScreen).Style(s.FontSize(24), s.TextColor(onMedia()), s.Opacity(0.6))
				if a.previewErr == "" {
					ui.Text(a.tr("Waiting for the first frame…")).Style(s.FontSize(12), s.TextColor(onMedia()), s.Opacity(0.65), s.SingleLine(true), s.TextAlign(s.Center))
					return
				}
				// What the capture backend said, whole: it is the only clue
				// there is.
				ui.Text(a.previewErr).Style(s.FontSize(12), s.TextColor(onMedia()), s.Opacity(0.75), s.MaxWidth(300), s.TextAlign(s.Center)).Selectable()
				kit.Button(t, kit.Secondary, nil, a.tr("Try again"), false).OnClick(func() {
					defer kit.Changed()

					a.showPreview()
				})
			})
		}
		tag := ui.Row().Style(s.Height(26), s.Padding(0, 10), s.Radius(8), s.Background(s.RGBA(20, 21, 24, 0.82)), s.Align(s.Center))
		tag.Style(s.Attach(s.AnchorBottomLeft, s.AnchorBottomLeft), s.Bottom(10), s.Left(10))
		tag.Children(func() {
			ui.Text(label).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Hex("#FFFFFF")), s.SingleLine(true))
		})
	})
}

// captionsPanel holds the live captions beside the picture, or under it in
// the narrow window.
func (a *App) captionsPanel(t *ui.Theme, narrow bool) {
	p := pal(t)
	panel := ui.Column().Style(s.MinHeight(0), s.Radius(kit.RadiusPanel), s.BorderWidth(1), s.BorderColor(p.Separator), s.Background(p.Cell), s.Overflow(s.Clip))
	if narrow {
		panel.Style(s.Width(s.Fill), s.Grow(1))
	} else {
		panel.Style(s.Width(captionsWidth), s.NoShrink(true), s.Margin(0, 16, 16, 0))
	}
	panel.Children(func() { a.liveTranscript(t) })
}
