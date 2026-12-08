package native

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/providers"
	"ottr/internal/translate"
)

// liveBottomEpsilon is how close to the bottom of the live captions scroll
// container still counts as "at the bottom" for auto-scroll follow.
const liveBottomEpsilon float32 = 8

// liveTranscript is the live text: the spoken language and the translation
// as icon menus on the left of its header, then the lines.
func (a *App) liveTranscript(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.liveScroll.MaxY > 0 {
		atBottom := a.liveScroll.Y >= a.liveScroll.MaxY-liveBottomEpsilon
		if a.liveFollowDetached {
			if atBottom {
				a.liveFollowDetached = false
			}
		} else if !atBottom {
			a.liveFollowDetached = true
		}
	} else {
		a.liveFollowDetached = false
	}
	if !a.liveFollowDetached {
		a.liveScroll.Y = math.MaxFloat32
	}

	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 10).Gap(4).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Children(func() {
			a.liveLanguageMenu(c, t)
			if a.canTranslateLive() {
				a.liveTargetMenu(c, t)
			}
		})
		ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Scroll(c).TrackScroll(&a.liveScroll).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(10, 16, 16, 16).Gap(14).Children(func() {
					shown := 0
					for _, line := range a.late {
						if !a.liveMatches(line.text) {
							continue
						}
						shown++
						a.liveLineRow(c.Key(line.utterance), t, line, a.liveTrans[line.utterance].translated)
					}
					switch {
					case len(a.late) == 0 && a.liveOff:
						ui.Text(c, a.tr("Live captions are off.")).FontSize(13).TextColor(p.Label3)
					case len(a.late) == 0 && a.recording:
						ui.Text(c, a.tr("Listening for audio…")).FontSize(13).TextColor(p.Label3)
					case len(a.late) > 0 && shown == 0:
						ui.Text(c, a.tr("Nothing matches that search.")).FontSize(13).TextColor(p.Label3)
					}
					if a.liveWarn != "" {
						ui.Text(c, a.liveWarn).FontSize(12).TextColor(p.Label3)
					}
					if a.liveTransErr != "" {
						ui.Text(c, a.liveTransErr).FontSize(12).TextColor(p.Label3)
					}
				})
			})
			if a.liveFollowDetached && a.liveScroll.MaxY > 0 {
				btn := ui.ButtonBase(c).Label(a.tr("Jump to latest")).
					Absolute().Bottom(12).Right(14).
					Height(28).Padding(0, 10).Gap(5).Radius(9999).AlignItems(ui.Center).
					Background(p.Cell).Border(1, p.Separator2).Cursor(ui.CursorPointer)
				if btn.Hovered() {
					btn.Background(p.Hover)
				}
				popoverShadow(btn, t)
				btn.Children(func() {
					ui.Icon(c, iconArrowDown).FontSize(13).TextColor(p.Accent)
					ui.Text(c, a.tr("Latest")).FontSize(12).FontWeight(500).TextColor(p.Label).SingleLine()
				})
				if btn.Clicked() {
					a.liveFollowDetached = false
					a.liveScroll.Y = math.MaxFloat32
				}
			}
		})
	})
}

// liveLineRow is one line of the live captions, set like a saved transcript
// line: a meta line with its time, then the text, the provisional one in the
// secondary colour with a blue caret.
func (a *App) liveLineRow(c *ui.Context, t *ui.Theme, line liveLine, translated string) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(20).Children(func() {
			ui.Text(c, fmtDuration(line.at)).FontSize(11).FontFeatures("tnum").TextColor(p.Label3)
		})
		ui.Row(c).FillWidth().AlignItems(ui.End).Wrap().Children(func() {
			text := ui.Text(c, line.text).FontSize(a.subtitleSize() - 0.5).LineHeight(1.55).Selectable().MinWidth(0)
			if line.final {
				text.TextColor(p.Label)
			} else {
				text.TextColor(p.Label2)
				ui.Box(c).Size(2, 15).Background(p.Accent).Margin(0, 0, 2, 3)
			}
		})
		if translated != "" && line.final {
			ui.Text(c, translated).FontSize(max(a.subtitleSize()-1, 10)).TextColor(p.Label2).Selectable()
		}
	})
}

// liveLanguageSelect is Live Subtitles' spoken language: the one setting
// Settings › Speech & translation, the recorder's caption button and the overlay's
// dock also choose, drawn as the quiet select of the rows beside it.
func (a *App) liveLanguageSelect(c *ui.Context, t *ui.Theme) {
	names, codes := a.langChoices()
	lang := a.langLabel(a.defaultLanguage)
	options := make([]kit.SelectOption[string], len(names))
	for i, name := range names {
		options[i] = kit.SelectOption[string]{Value: name, Label: name}
	}
	kit.Select(c, t, &lang, options, kit.SelectStyle{Name: a.tr("Spoken language"), Width: 150, Icon: iconCaptionLang, Bare: true}, func(choice string) {
		for i, name := range names {
			if name == choice && codes[i] != a.defaultLanguage {
				a.setDefaultLanguage(codes[i], nil)
			}
		}
	})
}

// liveMatches filters live text by the transcript search query.
func (a *App) liveMatches(text string) bool {
	q := strings.ToLower(strings.TrimSpace(a.segQuery))
	return q == "" || strings.Contains(strings.ToLower(text), q)
}

// canTranslateLive reports whether a provider is there to translate with.
func (a *App) canTranslateLive() bool {
	return a.liveTranslator != nil || a.Trans != nil
}

// liveTranslationControls picks a target language, or Source language to
// keep only the live transcript. The saved transcript uses the same target.
func (a *App) liveTranslationControls(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Padding(4, 20, 10, 20).Gap(8).AlignItems(ui.Center).Children(func() {
		a.liveTargetSelect(c, t, 130)
	})
}

// liveTargetSelect is the live translation's target: a language, or Off
// to keep only the original.
func (a *App) liveTargetSelect(c *ui.Context, t *ui.Theme, width float32) {
	selected := ""
	if a.liveTranslate {
		selected = a.trLang
	}
	options := make([]kit.SelectOption[string], 0, len(langs)+1)
	options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Off")})
	for _, l := range langs {
		options = append(options, kit.SelectOption[string]{Value: l.code, Label: l.name})
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		kit.Select(c, t, &selected, options, kit.SelectStyle{Name: a.tr("Translate into"), Width: width, Icon: iconLanguages, Bare: true}, a.setLiveTarget)
		if len(a.liveTransBusy) > 0 {
			spinner(c, t, a.tr("Translating"), 12)
		}
	})
}

// setLiveTarget translates the live lines into code from now on, or, for "",
// keeps only the original.
func (a *App) setLiveTarget(code string) {
	if code == "" {
		if a.liveTranslate {
			a.liveTranslate = false
			a.restartLiveTranslation()
		}
		return
	}
	if code == a.trLang && a.liveTranslate {
		return
	}
	a.trLang, a.liveTranslate = code, true
	a.restartLiveTranslation()
}

// toggleLiveTranslation turns the live translation on, into the language last
// chosen (English when none was), or off.
func (a *App) toggleLiveTranslation() {
	if a.liveTranslate {
		a.setLiveTarget("")
		return
	}
	if a.trLang == "" {
		a.trLang = "en"
	}
	a.setLiveTarget(a.trLang)
}

// restartLiveTranslation drops every translated line and, when the switch is
// on, asks again for the lines that are already final.
func (a *App) restartLiveTranslation() {
	a.resetLiveTranslation()
	if !a.liveTranslate {
		return
	}
	a.translateLiveBacklog()
}

// resetLiveTranslation forgets translated lines and drops results still in
// flight: a different switch state or language makes them stale.
func (a *App) resetLiveTranslation() {
	a.liveTransGen++
	a.liveTrans = nil
	a.liveTransBusy = nil
	a.liveTransErr = ""
	a.liveTransPaused = false
}

// pauseLiveTranslation holds new lines for liveLimitedPause, then sends the
// final lines that went untranslated meanwhile; a reset since drops it.
func (a *App) pauseLiveTranslation(gen int64) {
	if a.liveTransPaused {
		return
	}
	a.liveTransPaused = true
	time.AfterFunc(liveLimitedPause, func() {
		a.update(func() {
			if gen != a.liveTransGen || !a.liveTransPaused {
				return
			}
			a.liveTransPaused, a.liveTransErr = false, ""
			a.translateLiveBacklog()
		})
	})
}

// translateLiveBacklog sends the final lines that have no translation yet.
func (a *App) translateLiveBacklog() {
	for _, line := range a.late {
		if line.final {
			a.translateLiveLine(line.utterance, line.text)
		}
	}
}

// liveLineDeadline is how long a live line's translation may take before it
// is given up: a line late by more is past, and a request that hangs would
// leave it translating for good. liveLimitedPause is how long lines wait
// after the translator says too many requests (429). Variables so tests can
// shorten them.
var (
	liveLineDeadline = 10 * time.Second
	liveLimitedPause = 30 * time.Second
)

// translateLiveLine translates one finalized line into trLang. Lines still
// being spoken are not sent, so each utterance costs one request; while the
// translator has asked to slow down, final lines wait, and are sent when the
// pause ends (translateLiveBacklog).
func (a *App) translateLiveLine(utterance int64, text string) {
	send := a.liveTranslator
	if send == nil && a.Trans != nil {
		send = a.Trans.TranslateLive
	}
	if !a.liveTranslate || send == nil || strings.TrimSpace(text) == "" {
		return
	}
	if prev, ok := a.liveTrans[utterance]; ok && prev.translated != "" && prev.text == text {
		return
	}
	if a.liveTransBusy[utterance] || a.liveTransPaused {
		return
	}
	if a.liveTransBusy == nil {
		a.liveTransBusy = map[int64]bool{}
	}
	a.liveTransBusy[utterance] = true

	gen, lang, source := a.liveTransGen, a.trLang, a.lang
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), liveLineDeadline)
		defer cancel()
		out, err := send(ctx, []string{text}, source, lang)
		a.update(func() {
			delete(a.liveTransBusy, utterance)
			if gen != a.liveTransGen {
				return
			}
			switch {
			case errors.Is(err, providers.ErrLimited):
				a.liveTransErr = a.tr("The translator asks to slow down. Lines wait 30 seconds.")
				a.pauseLiveTranslation(gen)
				return
			case errors.Is(err, context.DeadlineExceeded):
				a.liveTransErr = a.tr("The translator didn't answer in time.")
				return
			case errors.Is(err, translate.ErrEmpty):
				a.liveTransErr = a.tr("The translator answered with no text.")
				return
			case err != nil:
				a.liveTransErr = err.Error()
				return
			}
			if len(out) == 0 || strings.TrimSpace(out[0]) == "" {
				return
			}
			a.liveTransErr = ""
			if a.liveTrans == nil {
				a.liveTrans = map[int64]liveTranslation{}
			}
			a.liveTrans[utterance] = liveTranslation{text: text, translated: out[0]}
			if i := a.liveIndex(utterance); i >= 0 && a.late[i].final && a.late[i].text != text {
				a.translateLiveLine(utterance, a.late[i].text)
			}
		})
	}()
}

// liveLanguageMenu is the live captions' transcription dropdown: the speech
// recognition model and the spoken language (with Off before a recording),
// matching playback's transcription menu.
func (a *App) liveLanguageMenu(c *ui.Context, t *ui.Theme) {
	if !a.modelLoaded {
		a.loadModels()
	}
	names, codes := a.langChoices()
	current := a.langLabel(a.defaultLanguage)
	if a.liveOff {
		current = a.tr("Off")
	}
	btn := kit.IconButton(c, t, iconWaveform, a.tr("Spoken language"), nil).
		Tooltip(a.tr("Spoken language") + " · " + current)
	// Before a recording, Off leaves the live captions out of it; choosing a
	// language puts them back.
	offered := !a.recording && a.liveAvailable()
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		a.asrModelSubmenu(mn, t)
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			if offered {
				if kit.MenuChoice(sub, t, a.tr("Off"), a.liveOff).Chosen() {
					a.setLive(false)
				}
				sub.Separator()
			}
			cur := langCode(a.defaultLanguage)
			for i, name := range names {
				if kit.MenuChoice(sub, t, name, codes[i] == cur && !(offered && a.liveOff)).Chosen() {
					if offered && a.liveOff {
						a.setLive(true)
					}
					if codes[i] != cur {
						a.setDefaultLanguage(codes[i], nil)
					}
				}
			}
		})
	})
}

// liveTargetMenu is the live captions' translation dropdown: the translator
// model and the language final lines are translated into (Off keeping only the
// original), matching playback's translation menu.
func (a *App) liveTargetMenu(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	current := a.tr("Off")
	for _, l := range langs {
		if a.liveTranslate && l.code == a.trLang {
			current = l.name
		}
	}
	btn := kit.IconButton(c, t, iconLanguages, a.tr("Translate into"), nil).
		Tooltip(a.tr("Translate into") + " · " + current)
	if a.liveTranslate {
		btn.TextColor(p.Accent)
	}
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		a.translatorModelSubmenu(mn, t, func() {
			if a.liveTranslate {
				a.restartLiveTranslation()
			}
		})
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			if kit.MenuChoice(sub, t, a.tr("Off"), !a.liveTranslate).Chosen() && a.liveTranslate {
				a.liveTranslate = false
				a.restartLiveTranslation()
			}
			sub.Separator()
			for _, l := range langs {
				if kit.MenuChoice(sub, t, l.name, a.liveTranslate && l.code == a.trLang).Chosen() &&
					!(a.liveTranslate && l.code == a.trLang) {
					a.trLang, a.liveTranslate = l.code, true
					a.restartLiveTranslation()
				}
			}
		})
	})
	if len(a.liveTransBusy) > 0 {
		spinner(c, t, a.tr("Translating"), 12)
	}
}
