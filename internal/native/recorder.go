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
// as icon menus on the left of its header, a pop-out button on the right
// while recording, then the lines.
func (a *App) liveTranscript(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 10).Gap(4).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Children(func() {
			a.liveLanguageMenu(c, t)
			if a.canTranslateLive() {
				a.liveTargetMenu(c, t)
			}
			ui.Spacer(c)
			if a.recording && !a.livePoppedOut {
				kit.IconButton(c.Key("popout-subtitles"), t, iconFullscreen, a.tr("Pop out"), a.openLivePopout).
					Tooltip(a.tr("Pop out subtitles into a floating window excluded from recording"))
			}
		})
		a.liveTranscriptLines(c, t)
	})
}

// liveTranscriptLines renders the scrolling live captions and its Jump to
// latest pill, shared by the embedded recording pane and the popped-out window.
func (a *App) liveTranscriptLines(c *ui.Context, t *ui.Theme) {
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
	kit.Select(c, t, &lang, options, kit.SelectStyle{Name: a.tr("Spoken language"), Width: 120, Icon: iconCaptionLang, Bare: true}, func(choice string) {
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
	a.pumpLiveTranslation()
}

// resetLiveTranslation forgets translated lines, cancels requests still in
// flight, and bumps the generation so stale results are dropped.
func (a *App) resetLiveTranslation() {
	if a.liveTransCancel != nil {
		a.liveTransCancel()
		a.liveTransCancel = nil
	}
	a.liveTransCtx = nil
	a.liveTransGen++
	a.liveTrans = nil
	a.liveTransBusy = nil
	a.liveTransFailed = nil
	a.liveTransInFlight = 0
	a.liveTransErr = ""
	a.liveTransPaused = false
}

// pauseLiveTranslation holds new lines for liveLimitedPause, then resumes
// scheduling pending final lines; a reset since drops it.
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
			a.pumpLiveTranslation()
		})
	})
}

// liveLineDeadline is how long a live translation batch may take before it
// is given up: a line late by more is past, and a request that hangs would
// leave it translating for good. liveLimitedPause is how long lines wait
// after the translator says too many requests (429). Variables so tests can
// shorten them.
var (
	liveLineDeadline = 10 * time.Second
	liveLimitedPause = 15 * time.Second
)

const (
	liveTransMaxConcurrent = 2
	liveTransMaxBatch      = 6
)

type liveTransItem struct {
	utterance int64
	text      string
}

func (a *App) liveSendFunc() func(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	if a.liveTranslator != nil {
		return a.liveTranslator
	}
	if a.Trans != nil {
		return a.Trans.TranslateLive
	}
	return nil
}

func (a *App) needsLiveTranslation(line liveLine) bool {
	if !line.final || strings.TrimSpace(line.text) == "" {
		return false
	}
	if prev, ok := a.liveTrans[line.utterance]; ok && prev.translated != "" && prev.text == line.text {
		return false
	}
	if a.liveTransBusy[line.utterance] {
		return false
	}
	if failed, ok := a.liveTransFailed[line.utterance]; ok && failed == line.text {
		return false
	}
	return true
}

// nextLiveTransBatch selects the highest-priority untranslated final lines,
// scanning newest-first so lines currently visible on screen are translated
// immediately when translation is enabled mid-session. In overlay-only Live
// Subtitles mode, only the visible lines (subtitleShown) are considered so
// historical off-screen lines never stall live subtitles.
func (a *App) nextLiveTransBatch() []liveTransItem {
	overlayOnly := a.subtitling && !a.recording
	var batch []liveTransItem
	seenVisible := 0
	for i := len(a.late) - 1; i >= 0 && len(batch) < liveTransMaxBatch; i-- {
		line := a.late[i]
		if stripPunctAndSpace(line.text) == "" {
			continue
		}
		if overlayOnly {
			// Skip filler interjections so a single "嗯"/"うん" neither steals
			// a visible slot nor prevents a real sentence from being translated.
			if isFillerUtterance(line.text) {
				continue
			}
			seenVisible++
			if seenVisible > subtitleShown {
				break
			}
		}
		if a.needsLiveTranslation(line) {
			batch = append(batch, liveTransItem{utterance: line.utterance, text: line.text})
		}
	}
	// Reverse into chronological order so the translator sees natural flow.
	for i, j := 0, len(batch)-1; i < j; i, j = i+1, j-1 {
		batch[i], batch[j] = batch[j], batch[i]
	}
	return batch
}

// pumpLiveTranslation fills up to liveTransMaxConcurrent in-flight requests
// with newest-first batches of untranslated final lines.
func (a *App) pumpLiveTranslation() {
	send := a.liveSendFunc()
	if !a.liveTranslate || send == nil || a.liveTransPaused {
		return
	}
	if a.liveTransCtx == nil {
		a.liveTransCtx, a.liveTransCancel = context.WithCancel(context.Background())
	}
	for a.liveTransInFlight < liveTransMaxConcurrent {
		batch := a.nextLiveTransBatch()
		if len(batch) == 0 {
			return
		}
		a.dispatchLiveBatch(send, batch)
	}
}

func (a *App) dispatchLiveBatch(
	send func(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error),
	batch []liveTransItem,
) {
	if a.liveTransBusy == nil {
		a.liveTransBusy = map[int64]bool{}
	}
	texts := make([]string, len(batch))
	for i, item := range batch {
		a.liveTransBusy[item.utterance] = true
		texts[i] = item.text
	}
	a.liveTransInFlight++
	gen, lang, source, parentCtx := a.liveTransGen, a.trLang, a.lang, a.liveTransCtx
	go func() {
		ctx, cancel := context.WithTimeout(parentCtx, liveLineDeadline)
		defer cancel()
		out, err := send(ctx, texts, source, lang)
		a.update(func() {
			for _, item := range batch {
				delete(a.liveTransBusy, item.utterance)
			}
			if gen != a.liveTransGen {
				return
			}
			if a.liveTransInFlight > 0 {
				a.liveTransInFlight--
			}
			markFailed := func() {
				if a.liveTransFailed == nil {
					a.liveTransFailed = map[int64]string{}
				}
				for _, item := range batch {
					a.liveTransFailed[item.utterance] = item.text
				}
			}
			switch {
			case errors.Is(err, context.Canceled):
				return
			case errors.Is(err, providers.ErrLimited):
				a.liveTransErr = a.tr("The translator asks to slow down. Lines wait 15 seconds.")
				a.logEvent("error", "translate: rate limited (429)")
				a.pauseLiveTranslation(gen)
				return
			case errors.Is(err, context.DeadlineExceeded):
				a.liveTransErr = a.tr("The translator didn't answer in time.")
				a.logEvent("error", "translate: timeout")
				markFailed()
				a.pumpLiveTranslation()
				return
			case errors.Is(err, translate.ErrEmpty):
				a.liveTransErr = a.tr("The translator answered with no text.")
				a.logEvent("error", "translate: empty response")
				markFailed()
				a.pumpLiveTranslation()
				return
			case err != nil:
				a.liveTransErr = err.Error()
				a.logEvent("error", "translate: "+err.Error())
				markFailed()
				a.pumpLiveTranslation()
				return
			}
			if a.liveTrans == nil {
				a.liveTrans = map[int64]liveTranslation{}
			}
			saved := 0
			for i, item := range batch {
				if i < len(out) && strings.TrimSpace(out[i]) != "" {
					a.liveTrans[item.utterance] = liveTranslation{text: item.text, translated: out[i]}
					delete(a.liveTransFailed, item.utterance)
					saved++
				}
			}
			if saved > 0 {
				a.liveTransErr = ""
			} else {
				markFailed()
			}
			a.pumpLiveTranslation()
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
