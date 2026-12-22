package native

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/native/kit"
	"ottr/internal/settings"
	"ottr/internal/sysres"

	"ottr/internal/translate"
)

// Live Subtitles is the second mode: bilingual subtitles over anything the
// computer plays, from its system audio, with nothing recorded. The lines are
// the live captions' (a.late), so translation and their style are shared.

// navModes is the Modes section heading the sidebar: Record and Live
// Subtitles, and Practice and Virtual Mic, which are not built yet.
func (a *App) navModes(t *ui.Theme) {
	_, detail := a.current()
	free := !a.settingsOpen && !detail
	ui.Row().Style(style.Padding(4, 10, 4, 10)).Children(func() { kit.SidebarLabel(t, a.tr("Modes")) })
	// The recording page itself shows that a recording runs, and for how
	// long; the sidebar only says where it is.
	label, count := "Record", ""
	if a.navMode(t, iconCircleDot, label, count, a.recordLit(), false) {
		a.showRecorder()
	}
	if a.navMode(t, iconCaptions, "Live Subtitles", "", free && a.subtitlesOpen, false) {
		a.showSubtitles()
	}
	if a.navMode(t, iconMessage, "Practice", "", free && a.voiceMode == modePractice, false) {
		a.showVoiceMode(modePractice)
	}
	if a.navMode(t, iconMic, "Virtual Mic", "", free && a.voiceMode == modeVirtualMic, false) {
		a.showVoiceMode(modeVirtualMic)
	}
}

// navMode is one mode of the sidebar: its line icon and name, and an outlined
// SOON pill when it is not built. The icon is monochrome like the rail's:
// quiet at rest, accent while the mode is current.
func (a *App) navMode(t *ui.Theme, icon *ui.SVG, label, count string, on, soon bool) bool {
	p := pal(t)
	tint := p.Label2
	if on {
		tint = p.Accent
	}
	key := "mode-" + label
	label = a.tr(label)
	row := ui.ButtonBase().Key(key).Label(label).Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 8), style.Gap(9), style.Radius(7), style.Align(style.Center), style.Justify(style.Start))
	switch {
	case soon:
		row.Disabled(true).Tooltip(a.tr("Coming soon"))
	case on:
		row.Style(style.Background(p.Selected), style.Cursor(style.CursorPointer))
	default:
		row.Style(style.Cursor(style.CursorPointer))
		row.Style(style.Hover(style.Background(p.Hover)))
	}
	row.Children(func() {
		ui.Icon(icon).Style(style.FontSize(16), style.TextColor(tint), style.NoShrink(true))
		text := ui.Text(label).Style(style.FontSize(13), style.TextColor(p.Label), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if on {
			text.Style(style.FontWeight(500))
		}
		if count != "" {
			ui.Text(count).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.RedInk))
		}
		if soon {
			ui.Row().Style(style.Height(16), style.Padding(0, 6), style.Radius(kit.RadiusPill), style.BorderWidth(1), style.BorderColor(p.Separator2), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(a.tr("SOON")).Style(style.FontSize(10), style.FontWeight(600), style.LetterSpacing(0.3), style.TextColor(p.Label3))
			})
		}
	})
	return kit.Clicked(row, "subtitles-nav-"+label) && !soon
}

// showSubtitles opens Live Subtitles.
func (a *App) showSubtitles() {
	a.leaveVoiceMode()
	a.closeSettings()
	a.closeDetail()
	a.recorderOpen = false
	a.audioNotesOpen = false
	a.subtitlesOpen = true
}

// subtitlePair is one line of the overlay and its translation.
type subtitlePair struct{ original, translated string }

// subtitleShown is how many lines the overlay shows: the one being spoken and
// the one before it, so a line that ends as it is read is still there.
const subtitleShown = 2

// fillerWords are brief conversational interjections that should not evict a
// substantive sentence from the floating overlay before it is translated/read.
var fillerWords = map[string]bool{
	"うん": true, "うーん": true, "ええ": true, "えー": true, "えっと": true, "あの": true,
	"あのー": true, "はい": true, "まあ": true, "ああ": true, "おお": true, "ふーん": true,
	"ん": true, "あ": true, "え": true, "お": true, "は": true,
	"嗯": true, "啊": true, "哦": true, "呃": true, "哎": true, "唉": true, "哈": true, "唔": true,
	"uh": true, "um": true, "ah": true, "oh": true, "hm": true, "hmm": true,
	"mm": true, "mhm": true, "yeah": true, "yep": true, "ok": true, "okay": true,
}

func stripPunctAndSpace(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// isFillerUtterance reports whether text is empty, punctuation-only, or a
// brief filler/interjection that should not displace a real subtitle line.
func isFillerUtterance(text string) bool {
	core := stripPunctAndSpace(text)
	if core == "" {
		return true
	}
	if fillerWords[core] {
		return true
	}
	// Single Han characters such as 对 and 不 can be complete answers.
	return len([]rune(core)) == 1 && !unicode.Is(unicode.Han, []rune(core)[0])
}

// subtitleLines is what the overlay shows: the newest lines, oldest first,
// each with its translation. Brief filler interjections are skipped once
// substantive lines exist so a single "嗯"/"うん" does not knock an active
// sentence off screen before its translation arrives and can be read.
func (a *App) subtitleLines() []subtitlePair {
	hasSubstantive := false
	for i := len(a.late) - 1; i >= 0; i-- {
		if !isFillerUtterance(a.late[i].text) {
			hasSubstantive = true
			break
		}
	}
	var out []subtitlePair
	for i := len(a.late) - 1; i >= 0 && len(out) < subtitleShown; i-- {
		line := a.late[i]
		if stripPunctAndSpace(line.text) == "" {
			continue
		}
		if hasSubstantive && isFillerUtterance(line.text) {
			continue
		}
		out = append([]subtitlePair{{a.liveShownText(line), a.liveShownTranslated(line)}}, out...)
	}
	return out
}

// subtitleBlock is the overlay's lines, the older above the newer and
// fainter, or Listening while there are none.
func (a *App) subtitleBlock(lines []subtitlePair, shadow bool) {
	if len(lines) == 0 {
		a.subtitleText("", "", shadow)
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
		for i, line := range lines {
			block := ui.Column().Key(i-len(lines)).Style(style.Width(style.Fill), style.Align(style.Start))
			if i < len(lines)-1 {
				block.Style(style.Opacity(0.6))
			}
			block.Children(func() { a.subtitleText(line.original, line.translated, shadow) })
		}
	})
}

// The overlay's text size range and its defaults: the original in white, the
// translation in Find yellow.
const (
	subSizeMin, subSizeMax = 16, 40
	subSizeDefault         = 24
	subOriginalDefault     = "#FFFFFF"
	subTranslationDefault  = "#FFD60A"
)

// subStrokeColor outlines the overlay's glyphs; subStroke is how wide, for
// text of size: half of it shows around each glyph.
var subStrokeColor = style.RGBA(0, 0, 0, 0.85)

func subStroke(size float32) float32 { return max(3, size/6) }

// subSwatches are the colours a line takes with one click; the hex field
// beside them takes any other.
var subSwatches = []struct{ hex, name string }{
	{"#FFFFFF", "White"},
	{"#FFD60A", "Yellow"},
	{"#64D2FF", "Cyan"},
	{"#30D158", "Green"},
	{"#FF9F0A", "Orange"},
	{"#FF6482", "Pink"},
}

// loadSubtitleStyle reads the overlay's text size and colours, keeping the
// defaults for what was never saved or does not hold.
func (a *App) loadSubtitleStyle() {
	a.subSize, a.subOriginalColor, a.subTranslationColor = subSizeDefault, subOriginalDefault, subTranslationDefault
	if a.Prefs != nil {
		if size, err := strconv.ParseFloat(a.Prefs.Get(settings.LiveSubtitleSize), 32); err == nil &&
			size >= subSizeMin && size <= subSizeMax {
			a.subSize = float32(size)
		}
		if hex, ok := hexColor(a.Prefs.Get(settings.LiveSubtitleOriginalColor)); ok {
			a.subOriginalColor = hex
		}
		if hex, ok := hexColor(a.Prefs.Get(settings.LiveSubtitleTranslationColor)); ok {
			a.subTranslationColor = hex
		}
	}
	a.subOriginalHex, a.subTranslationHex = a.subOriginalColor, a.subTranslationColor
	a.loadOverlayPlace()
	a.subStyleReady = true
}

// subtitleStyle is the overlay's text size and its two lines' colours.
func (a *App) subtitleStyle() (size float32, original, translated style.Color) {
	if !a.subStyleReady {
		a.loadSubtitleStyle()
	}
	return a.subSize, style.Hex(a.subOriginalColor), style.Hex(a.subTranslationColor)
}

// hexColor reads #RGB or #RRGGBB, with or without the #, as #RRGGBB.
func hexColor(s string) (string, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return "", false
	}
	if _, err := strconv.ParseUint(s, 16, 32); err != nil {
		return "", false
	}
	return "#" + strings.ToUpper(s), true
}

// setSubtitleSize sets the overlay's text size, in whole DIPs within its
// range, and saves it.
func (a *App) setSubtitleSize(size float32) {
	a.subtitleStyle()
	size = min(max(float32(math.Round(float64(size))), subSizeMin), subSizeMax)
	if size == a.subSize {
		return
	}
	a.subSize = size
	a.saveSubtitlePref(settings.LiveSubtitleSize, strconv.Itoa(int(size)))
}

// setSubtitleColor sets the colour of the original line, or of the
// translation, and saves it. hex is #RRGGBB.
func (a *App) setSubtitleColor(translation bool, hex string) {
	a.subtitleStyle()
	color, key := &a.subOriginalColor, settings.LiveSubtitleOriginalColor
	if translation {
		color, key = &a.subTranslationColor, settings.LiveSubtitleTranslationColor
	}
	if *color == hex {
		return
	}
	*color = hex
	a.saveSubtitlePref(key, hex)
}

// saveSubtitlePref stores one of the overlay's settings off the UI thread. A
// slider sets many values in a row: each write takes the newest value of each
// key, one write at a time, so an older value never lands last.
func (a *App) saveSubtitlePref(key, value string) {
	prefs := a.Prefs
	if prefs == nil {
		return
	}
	a.subPrefMu.Lock()
	if a.subPrefPending == nil {
		a.subPrefPending = map[string]string{}
	}
	a.subPrefPending[key] = value
	a.subPrefMu.Unlock()
	go func() {
		a.subPrefWrite.Lock()
		defer a.subPrefWrite.Unlock()
		a.subPrefMu.Lock()
		pending := a.subPrefPending
		a.subPrefPending = nil
		a.subPrefMu.Unlock()
		for key, value := range pending {
			if err := prefs.Set(key, value); err != nil {
				a.update(func() { a.setError(err) })
			}
		}
	}()
}

// subtitleText is the overlay's two lines, set the same in the preview and in
// the overlay window, in the size and colours chosen. Each glyph is outlined in
// dark, to read over any picture; without the plate under them (shadow) the
// lines cast a light shadow too.
func (a *App) subtitleText(original, translated string, shadow bool) {
	size, originalInk, translatedInk := a.subtitleStyle()
	lines := ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Start), ui.TextStroke(subStroke(size), subStrokeColor))
	if shadow {
		lines.Style(ui.TextShadow(0, 1, 4, style.RGBA(0, 0, 0, 0.6)))
	}
	lines.Children(func() {
		if original == "" && translated == "" {
			ui.Text(a.tr("Listening…")).Style(style.Width(style.Fill), style.FontSize(size-4), style.TextColor(onMedia()), style.Opacity(0.7), style.TextAlign(style.Start))
			return
		}
		if !a.subHideOriginal && original != "" {
			ui.Text(original).Style(style.Width(style.Fill), style.FontSize(size), style.FontWeight(600), style.LineHeight(1.35), style.TextColor(originalInk), style.TextAlign(style.Start))
		}
		if translated != "" {
			ui.Text(translated).Style(style.Width(style.Fill), style.FontSize(size-3), style.FontWeight(600), style.LineHeight(1.35), style.TextColor(translatedInk), style.TextAlign(style.Start))
		}
	})
}

// startSubtitles listens to the chosen system audio and opens the overlay.
func (a *App) startSubtitles() {
	if a.Listen == nil || a.subtitling || a.recording {
		return
	}
	a.late, a.liveWarn = nil, ""
	a.clearLiveReveals()
	a.restartLiveTranslation()
	a.subGen++
	gen := a.subGen
	stop, err := a.Listen(a.speaker.ID, func(sub asr.LiveSubtitle) {
		a.update(func() {
			if gen == a.subGen && a.subtitling {
				a.reviseLive(sub)
			}
		})
	})
	if err != nil {
		a.subErr = strings.TrimSpace(err.Error())
		a.logEvent("error", "subtitles: "+a.subErr)
		return
	}
	a.subStop, a.subtitling, a.subErr = stop, true, ""
	a.openOverlay()
}

// restartSubtitles reopens the live audio listener without closing the overlay,
// so switching the speech recognition model takes effect immediately.
func (a *App) restartSubtitles() {
	if !a.subtitling || a.Listen == nil || a.recording {
		return
	}
	a.subGen++
	gen := a.subGen
	if a.subStop != nil {
		a.subStop()
		a.subStop = nil
	}
	stop, err := a.Listen(a.speaker.ID, func(sub asr.LiveSubtitle) {
		a.update(func() {
			if gen == a.subGen && a.subtitling {
				a.reviseLive(sub)
			}
		})
	})
	if err != nil {
		a.subtitling = false
		a.subErr = strings.TrimSpace(err.Error())
		a.logEvent("error", "subtitles: "+a.subErr)
		a.closeOverlay()
		return
	}
	a.subStop, a.subErr = stop, ""
}

// stopSubtitles stops listening and closes the overlay. What it heard goes
// with it: the lines are the recording's live captions' too, and a recording
// started next showed them, translations included, as its own.
func (a *App) stopSubtitles() {
	if !a.subtitling && a.subStop == nil {
		return
	}
	a.subGen++
	if a.subStop != nil {
		a.subStop()
	}
	a.subStop, a.subtitling = nil, false
	a.late, a.liveWarn = nil, ""
	a.clearLiveReveals()
	a.resetLiveTranslation()
	a.closeOverlay()
	if a.Trans != nil && !a.recording {
		go a.Trans.StopLocalWorker()
	}
	sysres.ScheduleReclaim(400 * time.Millisecond)
}

// subtitlesPage is Live Subtitles: the overlay as it will look across the
// whole row, then what to listen to and the languages beside the overlay's
// options, then how its text looks. Start or Stop is in the toolbar.
func (a *App) subtitlesPage(t *ui.Theme) {
	p := pal(t)
	width, _ := winSize()
	layout := layoutOf(width)
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Background(p.Window)).Children(func() {
		a.toolbar(t, func() {
			if layout != "narrow" {
				toolbarTitle(t, a.tr("Live Subtitles"))
			}
		}, func() {
			if a.subtitling {
				kit.Chip(t, kit.ChipOK, a.tr("Live"))
			}
			a.subtitleStart(t)
		})
		kit.ScrollView("subtitles/1").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(docPanelTop, 16, 24, a.titleInset()), style.Gap(22)).Children(func() {
				a.subtitlePreview(t)
				if a.subErr != "" {
					ui.Text(a.subErr).Style(style.FontSize(12), style.TextColor(p.RedInk)).Selectable()
				}
				sections := ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Start))
				if layout == "narrow" {
					sections = ui.Column().Style(style.Width(style.Fill), style.Gap(22))
				}
				sections.Children(func() {
					a.subtitleSection(t, layout, "Listen To", func() { a.subtitleSound(t) })
					a.subtitleSection(t, layout, "Overlay", func() { a.overlayGroup(t) })
				})
				a.subtitleSection(t, "narrow", "Text", func() { a.subtitleTextGroup(t, layout == "narrow") })
			})
		})
	})
}

// subtitleSection is one titled group of the page; side by side in a row
// they share it evenly.
func (a *App) subtitleSection(t *ui.Theme, layout, title string, group func()) {
	section := ui.Column().Style(style.Gap(8), style.MinWidth(0))
	if layout == "narrow" {
		section.Style(style.Width(style.Fill))
	} else {
		section.Style(style.Grow(1), style.Basis(0))
	}
	section.Children(func() {
		ui.Text(a.tr(title)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(pal(t).Label), style.Padding(0, 2))
		group()
	})
}

// subtitleStart is Start Subtitles, or Stop while they run. A recording takes
// the sound, so Start waits for it to stop and says so.
func (a *App) subtitleStart(t *ui.Theme) {
	if a.subtitling {
		kit.Button(t, kit.Danger, iconStop, a.tr("Stop Subtitles"), false).OnClick(func() {
			defer kit.Changed()

			a.stopSubtitles()
		})
		return
	}
	start := kit.Button(t, kit.Primary, iconPlay, a.tr("Start Subtitles"), false).Disabled(a.recording || a.Listen == nil)
	switch {
	case a.recording:
		start.Tooltip(a.tr("Stop the recording to start Live Subtitles."))
	case a.Listen == nil:
		start.Tooltip(a.tr("This build cannot recognize speech live."))
	}
	if kit.Clicked(start, "subtitles-start-470") && !a.recording && a.Listen != nil {
		a.startSubtitles()
	}
}

// subtitlePreview is the overlay as it will look over a picture, across the
// whole row: the lines as wide a share of it as of the screen, in its size and colours, at
// rest with their shadow, and on the plate while the pointer is over it.
func (a *App) subtitlePreview(t *ui.Theme) {
	a.subtitleStyle()
	lines := a.subtitleLines()
	if !a.subtitling && len(lines) == 0 {
		lines = []subtitlePair{{"月にはね、うさぎがいるんだって。", a.tr("They say there's a rabbit living on the moon.")}}
	}
	preview := ui.Column().Label(a.tr("Overlay preview")).Style(style.Width(style.Fill), style.MinHeight(200), style.NoShrink(true), style.Radius(kit.RadiusPanel), style.Overflow(style.Clip), style.Justify(style.End), style.Align(style.Center), style.Padding(46, 16, 24, 16)).Draw(func(p *ui.Painter, r ui.Rect) {
		a.subtitleASCII.drawOttrASCII(p, r, kit.RadiusPanel, asciiModeSubtitles, t.Dark)
	})

	hovered := kit.Hovered(preview, "subtitle-preview")
	preview.Children(func() {
		ui.Row().Style(style.Attach(style.AnchorTopLeft, style.AnchorTopLeft), style.Top(12), style.Left(12), style.Height(22), style.Padding(0, 8), style.Radius(6), style.Background(style.RGBA(0, 0, 0, 0.45)), style.Align(style.Center)).Children(func() {
			ui.Text(a.tr("Overlay preview")).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(onMedia()))
		})
		plate := ui.Column().Style(style.Width(style.Fill), style.MaxWidth(style.Percent(a.ov.place.width*100)), style.MinWidth(240), style.Padding(12, 22, 14, 22), style.Radius(kit.RadiusDialog), style.Align(style.Start))
		if hovered {
			plate.Style(style.Background(overlayPlate))
		}
		plate.Children(func() { a.subtitleBlock(lines, !hovered) })
	})
}

// subtitleSound is what to listen to and the languages, as rows of a group:
// the system audio endpoint, the spoken language (with its recognition model),
// and the language the lines are translated into (with its translation model).
func (a *App) subtitleSound(t *ui.Theme) {
	if a.MM != nil && !a.modelLoaded {
		a.loadModels()
	}
	if a.Trans != nil && !a.loadedTrans {
		a.loadTransSettings()
	}
	kit.Group(t, func() {
		kit.GroupPathRow(t, true, a.tr("System audio"), "", func() {
			options := make([]kit.SelectOption[string], 0, len(a.speakers))
			for _, device := range a.speakers {
				options = append(options, kit.SelectOption[string]{Value: device.ID, Label: device.Name})
			}
			id := a.speaker.ID
			kit.Select(t, &id, options, kit.SelectStyle{Name: a.tr("System audio") + a.tr(" device"), Width: 360, Icon: iconSpeaker, Bare: true, Shrink: true}, func(id string) {
				for _, device := range a.speakers {
					if device.ID == id {
						a.speaker = device
					}
				}
			})
		}, nil)
		kit.GroupPathRow(t, false, a.tr("Spoken language"), "", func() {
			a.liveASRModelSelect(t)
		}, func() {
			a.liveLanguageSelect(t)
		})
		if a.canTranslateLive() {
			kit.GroupPathRow(t, false, a.tr("Translate into"),
				a.tr("Speech is recognized on this computer. Only the text is sent for translation."),
				func() { a.liveTranslatorSelect(t) },
				func() { a.liveTargetSelect(t, 140) })
		}
	})
}

func (a *App) liveASRModelSelect(t *ui.Theme) {
	var options []kit.SelectOption[string]
	for _, offer := range a.modelList {
		if !offer.Installed {
			continue
		}
		options = append(options, kit.SelectOption[string]{Value: offer.Path, Label: offer.Name})
	}
	if len(options) == 0 {
		return
	}
	selected := ""
	if a.MM != nil {
		dir := a.MM.LiveDir()
		for _, option := range options {
			if dir == option.Value {
				selected = dir
			}
		}
	}
	options = append([]kit.SelectOption[string]{{Value: "", Label: a.tr("Follow transcription model")}}, options...)
	kit.Select(t, &selected, options, kit.SelectStyle{Name: a.tr("Speech recognition model"), Width: 360, Icon: iconWaveform, Bare: true, Shrink: true}, func(path string) {
		if a.MM == nil || path == a.MM.LiveDir() {
			return
		}
		go func() {
			err := a.MM.SelectLive(path)
			a.update(func() {
				if err != nil {
					a.setError(err)
					return
				}
				if a.subtitling {
					a.restartSubtitles()
				}
			})
		}()
	})
}

func (a *App) liveTranslatorSelect(t *ui.Theme) {
	if a.Trans == nil {
		return
	}
	if !a.localTransLoaded {
		a.loadLocalTransModels()
	}
	options := make([]kit.SelectOption[string], 0, len(a.localTransModels)+len(a.aiList)+1)
	if active, ok := a.activeLocalTransModel(); ok && a.translatorInUse() == translate.ProviderLocal {
		options = append(options, kit.SelectOption[string]{Value: "local:" + active.ID, Label: active.Name})
	}
	for _, offer := range a.localTransModels {
		if offer.Installed {
			options = append(options, kit.SelectOption[string]{Value: "local:" + offer.ID, Label: offer.Name})
		}
	}
	options = append(options, kit.SelectOption[string]{Value: translate.ProviderIndex, Label: "Index-Translate"})
	for _, p := range a.aiList {
		options = append(options, kit.SelectOption[string]{Value: p.ID, Label: p.Name})
	}
	selected := a.translatorInUse()
	if selected == translate.ProviderLocal {
		if active, ok := a.activeLocalTransModel(); ok {
			selected = "local:" + active.ID
		}
	}
	kit.Select(t, &selected, options, kit.SelectStyle{Name: a.tr("Translation model"), Width: 360, Bare: true, Shrink: true}, func(id string) {
		if id == selected {
			return
		}
		if offerID, ok := strings.CutPrefix(id, "local:"); ok {
			if active, found := a.activeLocalTransModel(); found && active.ID == offerID {
				return
			}
			for _, offer := range a.localTransModels {
				if offer.ID == offerID && offer.Installed {
					a.useLocalTransModel(offer)
					if a.liveTranslate {
						a.restartLiveTranslation()
					}
					return
				}
			}
			return
		}
		if id == a.translatorInUse() {
			return
		}
		a.useTranslator(id)
		if a.liveTranslate {
			a.restartLiveTranslation()
		}
	})
}

// subtitleTextGroup is how the overlay's text looks: its size, and the
// original's and the translation's colours, under their titles when narrow.
// Each is saved as it changes.
func (a *App) subtitleTextGroup(t *ui.Theme, narrow bool) {
	p := pal(t)
	size, _, _ := a.subtitleStyle()
	kit.Group(t, func() {
		kit.GroupRow(t, true, a.tr("Text size"), "", func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				value := float64(size)
				sig, changed := kit.Value(&value, "subtitle-size")
				slider := ui.SliderBase(sig, subSizeMin, subSizeMax, ui.SliderOptions{Step: 1}).Label(a.tr("Text size")).
					Style(style.Width(180), style.Height(22), style.Padding(0, 8), style.NoShrink(true), style.Cursor(style.CursorPointer))
				slider.Draw(func(pt *ui.Painter, r ui.Rect) {
					share := (float32(sig.Peek()) - subSizeMin) / (subSizeMax - subSizeMin)
					x, w, y := r.X+8, r.W-16, r.Y+r.H/2-2
					pt.Fill(ui.Rect{X: x, Y: y, W: w, H: 4}, p.Separator2, 2)
					pt.Fill(ui.Rect{X: x, Y: y, W: w * share, H: 4}, p.Accent, 2)
					knob := ui.Rect{X: x + w*share - 8, Y: r.Y + r.H/2 - 8, W: 16, H: 16}
					pt.Shadow(knob, 8, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.25))
					pt.Fill(knob, style.RGB(255, 255, 255), 8)
				})
				kit.RepaintOn(slider, sig)
				if changed {
					a.setSubtitleSize(float32(value))
				}
				mono(ui.Text(a.trf("%d px", int(a.subSize)))).Style(style.FontSize(12), style.TextColor(p.Label2), style.MinWidth(56), style.NoShrink(true), style.SingleLine(true), style.TextAlign(style.End))
			})
		})
		for _, translation := range []bool{false, true} {
			title := a.tr("Original color")
			if translation {
				title = a.tr("Translation color")
			}
			if !narrow {
				kit.GroupRow(t, false, title, "", func() { a.subtitleColorPicker(t, translation) })
				continue
			}
			// Too narrow for the title beside the swatches: they go under it.
			kit.GroupDivider(t, 14)
			ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Padding(12, 14)).Children(func() {
				ui.Text(title).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Label), style.SingleLine(true))
				a.subtitleColorPicker(t, translation)
			})
		}
	})
}

// subtitleColorPicker is one line's colour: the swatches, the one chosen
// ringed in the accent, and a hex field that takes any #RRGGBB as it is typed.
func (a *App) subtitleColorPicker(t *ui.Theme, translation bool) {
	p := pal(t)
	name, current, field := a.tr("Original color"), a.subOriginalColor, &a.subOriginalHex
	if translation {
		name, current, field = a.tr("Translation color"), a.subTranslationColor, &a.subTranslationHex
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		for _, swatch := range subSwatches {
			chosen := swatch.hex == current
			label := a.tr(swatch.name)
			dot := ui.ButtonBase().Key(swatch.hex).Label(name+" · "+label).Tooltip(label).Role(ui.RoleRadio).
				Checked(chosen).Style(style.Width(22), style.Height(22), style.Radius(11), style.NoShrink(true), style.Cursor(style.CursorPointer), style.Background(style.Hex(swatch.hex)), style.BorderWidth(1), style.BorderColor(p.Separator2))
			if chosen {
				dot.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: p.Accent}))
			}
			dot.OnClick(func() {
				defer kit.Changed()

				*field = swatch.hex
				a.setSubtitleColor(translation, swatch.hex)
			})
		}
		ui.Row().Style(style.Width(100), style.NoShrink(true), style.Margin(0, 0, 0, 4)).Children(func() {
			mono(kit.Field(t, field, a.trf("%s, hex", name), nil).Placeholder("#FFFFFF").Element).Style(style.FontSize(12))
		})
		// Six digits apply as they are typed; #RGB waits, as it may be the
		// start of six.
		typed := strings.TrimPrefix(strings.TrimSpace(*field), "#")
		if hex, ok := hexColor(typed); ok && len(typed) == 6 && hex != current {
			a.setSubtitleColor(translation, hex)
		}
	})
}

// b2f is 1 for true and 0 for false, an animation's target.
func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}
