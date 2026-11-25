package native

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/library"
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

// audioSection is the sounds a recording takes and what happens while it
// runs.
func (a *App) audioSection(c *ui.Context, t *ui.Theme) {
	if len(a.sources) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		kit.Label(c, t, a.tr("Audio")).Padding(0, 0, 0, 4)
		a.audioRow(c, t, &a.speaker, a.speakers, iconSpeaker, "System audio")
		a.audioRow(c, t, &a.microphone, a.microphones, iconMic, "Microphone")
	})
	ui.Column(c).FillWidth().Gap(8).Padding(14, 0, 0, 0).Children(func() {
		kit.Label(c, t, a.tr("While Recording")).Padding(0, 0, 0, 4)
		a.liveRow(c, t)
		if a.canTranslateLive() {
			a.translateRow(c, t)
		}
	})
}

// liveRow chooses the live transcript of the next recording: the model, or
// none. It is offered whenever the build can recognize speech while recording.
func (a *App) liveRow(c *ui.Context, t *ui.Theme) {
	if a.Rec == nil || a.Rec.Live == nil && a.liveStarter == nil {
		return
	}
	model := ""
	if a.MM != nil {
		model = shortModel(a.MM.CurrentName())
	}
	if model == "" {
		model = a.tr("On")
	}
	on := !a.liveOff
	options := []kit.SelectOption[bool]{{Value: false, Label: a.tr("Disabled")}, {Value: true, Label: model}}
	kit.Select(c, t, &on, options, a.tr("Live transcript"), a.tr("Live transcript"), iconCaptions, a.setLive)
}

// translateRow chooses the language live speech is translated into, or none.
func (a *App) translateRow(c *ui.Context, t *ui.Theme) {
	on := a.liveTranslate
	options := []kit.SelectOption[bool]{{Value: false, Label: a.tr("Disabled")}, {Value: true, Label: langName(a.trLang)}}
	kit.Select(c, t, &on, options, a.tr("Translate"), a.tr("Translate"), iconLanguages, func(on bool) {
		a.liveTranslate = on
		a.restartLiveTranslation()
	})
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
	kit.Select(c, t, &id, options, a.tr(label), a.tr(label)+a.tr(" device"), icon, func(id string) {
		*selected = capture.AudioDevice{}
		for _, device := range devices {
			if device.ID == id {
				*selected = device
			}
		}
	})
}

// sourceCard is one tile of the capture-source row: Full screen and Window
// choose; Area and Camera are not built yet and say so.
type sourceCard struct {
	label   string
	icon    *ui.SVG
	id      string // the source a click chooses
	chosen  bool
	blocked string // why this source cannot be recorded
	soon    bool   // not built yet
}

// sourceCards is the source bar: Full Screen, Window, and Area and Camera,
// which are not built yet, as tiles in one floating capsule.
func (a *App) sourceCards(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	cards := a.sourceCardsOf(a.sources)
	bar := ui.Row(c).Padding(4).Gap(2).Radius(14).Background(p.Cell)
	if t.Dark {
		bar.Background(ui.Hex("#3A3A3C"))
	}
	kit.DialogShadow(bar, t)
	bar.Children(func() {
		for _, card := range cards {
			a.sourceCard(c, t, card)
		}
	})
}

// sourceCardHeight is the height every tile takes, so that the row lines up.
const sourceCardHeight = 52

func (a *App) sourceCard(c *ui.Context, t *ui.Theme, card sourceCard) {
	p := pal(t)
	card.label = a.tr(card.label)
	card.blocked = a.tr(card.blocked)
	btn := ui.ButtonBase(c.Key(card.label)).Label(card.label).Width(96).Height(sourceCardHeight).
		Radius(kit.RadiusCard).Center()
	ink := p.Label2
	switch {
	case card.soon || card.blocked != "":
		btn.Disabled(true).Tooltip(card.blocked)
		ink = p.Label4
	case card.chosen:
		btn.Background(p.AccentSoft).Cursor(ui.CursorPointer)
		ink = p.AccentInk
	default:
		btn.Cursor(ui.CursorPointer)
		if btn.Hovered() {
			btn.Background(p.Hover)
		}
	}
	btn.Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Icon(c, card.icon).FontSize(19).TextColor(ink)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, card.label).FontSize(11.5).FontWeight(500).TextColor(ink).SingleLine()
				if card.soon {
					ui.Row(c).Height(15).Padding(0, 5).Radius(kit.RadiusPill).Background(p.Fill).Center().Children(func() {
						ui.Text(c, a.tr("SOON")).FontSize(8.5).FontWeight(600).LetterSpacing(0.3).TextColor(p.Label3)
					})
				}
			})
		})
	})
	if !card.soon && card.blocked == "" && btn.Clicked() {
		a.chooseSource(card.id)
	}
}

// sourcePreview shows the source before it is recorded — the frames the
// previewer draws — or what keeps them away, with the source named in a chip.
func (a *App) sourcePreview(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	label := a.sourceName()
	if detail := a.sourceDetail(); detail != "" {
		label += " · " + strings.ReplaceAll(detail, "x", "×")
	}
	box := ui.Column(c).Label(a.tr("Source preview")).FillWidth().AspectRatio(16.0 / 9.0).
		Radius(kit.RadiusCard).Clip().Background(p.Media)
	box.Children(func() {
		if a.preview != nil {
			ui.Image(c, a.preview).Fit(ui.Contain).Grow(1)
		} else {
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
		width, _ := c.Size()
		tag := ui.Row(c).Height(20).Padding(0, 7).
			Radius(9999).Background(ui.RGBA(255, 255, 255, 0.92)).AlignItems(ui.Center)
		if layoutOf(width) == "narrow" {
			tag.Attach(ui.AnchorTopLeft, ui.AnchorTopLeft).Top(8).Left(8)
		} else {
			tag.Attach(ui.AnchorBottomLeft, ui.AnchorBottomLeft).Bottom(8).Left(8)
			ui.Row(c).Attach(ui.AnchorTopRight, ui.AnchorTopRight).Top(8).Right(8).
				Children(func() { a.sourceCards(c, t) })
		}
		tag.Children(func() {
			ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(ui.Hex("#121417")).SingleLine()
		})
	})
}

// startFooter is the red Start Recording capsule and the screenshot button,
// always in reach at the bottom of the form, with what live text is worth.
func (a *App) startFooter(c *ui.Context, t *ui.Theme, wide bool) {
	p := pal(t)
	if len(a.sources) == 0 {
		return
	}
	pad := float32(16)
	if wide {
		pad = 0
	}
	ui.Column(c).FillWidth().Shrink(0).Padding(14, pad, 20, pad).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			label := a.tr("Start Recording")
			if a.busy {
				label = a.tr("Starting…")
			}
			start := recordButton(c, t, label, true).Grow(1).Disabled(a.busy)
			if start.Clicked() && !a.busy {
				a.startRecording()
			}
		})
		if a.Rec != nil && (a.Rec.Live != nil || a.liveStarter != nil) && !a.liveOff {
			ui.Text(c, a.tr("Live captions are a draft. After you stop, Ottr transcribes the whole file again on this computer.")).
				FontSize(11.5).TextColor(p.Label3)
		}
	})
}

// recorderPage is New Recording: the picture of the source with the source bar
// floating under it, and beside it (under it when narrow) the form of what the
// recording takes; the live page while recording.
func (a *App) recorderPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	width, _ := c.Size()
	layout := layoutOf(width)
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Grouped).Children(func() {
		if a.recording {
			a.livePage(c, t, layout)
			return
		}
		a.toolbar(c, t, func() {
			if layout != "narrow" {
				toolbarTitle(c, t, a.tr("New Recording"))
			}
		}, func() {
			if layout == "wide" {
				for _, key := range []string{"Ctrl", "Shift", "R"} {
					kit.Kbd(c, t, key)
				}
			}
			if layout == "mid" && kit.Button(c, t, kit.Secondary, iconLibrary, a.tr("Library"), false).Clicked() {
				a.recorderOpen = false
				a.reload()
			}
		})
		if len(a.sources) == 0 {
			ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
				ui.Text(c, a.tr("Nothing can be recorded on this system yet.")).FontSize(13).TextColor(p.Label3)
			})
			return
		}
		if layout == "narrow" {
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(16).Gap(14).Children(func() {
					a.sourceStage(c, t)
					a.captureForm(c, t)
				})
			})
			a.startFooter(c, t, false)
			return
		}
		formWidth := float32(captureWidth)
		if layout == "mid" {
			formWidth = 300
		}
		ui.Row(c).Grow(1).MinHeight(0).Padding(22, 24, 0, 24).Gap(24).AlignItems(ui.Stretch).Children(func() {
			ui.Scroll(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				ui.Column(c).FillWidth().Gap(14).Padding(0, 0, 24, 0).Children(func() {
					a.sourceStage(c, t)
					a.lastRecording(c, t)
				})
			})
			ui.Column(c).Width(formWidth).Shrink(0).FillHeight().Children(func() {
				ui.Scroll(c).Grow(1).MinHeight(0).Children(func() { a.captureForm(c, t) })
				a.startFooter(c, t, true)
			})
		})
	})
}

// lastRecording is the newest recording, a step away from the recorder.
func (a *App) lastRecording(c *ui.Context, t *ui.Theme) {
	var last library.Media
	for _, m := range a.media {
		if m.Source == "recording" {
			last = m
			break
		}
	}
	if last.ID == 0 {
		return
	}
	p := pal(t)
	ui.Column(c).FillWidth().Gap(8).Padding(12, 0, 0, 0).Children(func() {
		kit.Label(c, t, a.tr("Last Recording")).Padding(0, 0, 0, 4)
		row := ui.ButtonBase(c).Label(last.Name).FillWidth().Padding(10, 12).Gap(12).AlignItems(ui.Center).
			Justify(ui.Start).Radius(kit.RadiusPanel).Border(1, p.Separator).Background(p.Cell).Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(p.Hover)
		}
		row.Children(func() {
			ui.Column(c).Width(72).Shrink(0).Children(func() { a.mediaThumb(c, t, last) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, last.Name).FontSize(13).FontWeight(600).SingleLine()
				ui.Text(c, a.dayGroup(time.Now(), last.CreatedAt)+" "+last.CreatedAt.Local().Format("15:04")+
					" · "+durationOrDash(last)).FontSize(11.5).TextColor(p.Label3).SingleLine()
			})
			ui.Icon(c, iconChevronRight).FontSize(16).TextColor(p.Label3)
		})
		if row.Clicked() {
			a.openDetail(last.ID)
		}
	})
}

// sourceStage is what will be recorded. The source bar floats at the
// preview's upper right, except in the narrow layout where it sits below.
func (a *App) sourceStage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	width, _ := c.Size()
	ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
		a.sourcePreview(c, t)
		if layoutOf(width) == "narrow" {
			ui.Row(c).Margin(-26, 0, 0, 0).Children(func() { a.sourceCards(c, t) })
		}
		ui.Text(c, a.tr("The picture above is what will be recorded.")).FontSize(12).TextColor(p.Label3).
			Padding(12, 0, 0, 0).SingleLine()
	})
}

// captureForm is the inset form beside the picture: the display or window,
// the two sounds, and what happens while recording.
func (a *App) captureForm(c *ui.Context, t *ui.Theme) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		kit.Label(c, t, a.tr("Source")).Padding(0, 0, 0, 4)
		a.sourceSelect(c, t)
		ui.Box(c).Height(8)
		a.audioSection(c, t)
	})
}
