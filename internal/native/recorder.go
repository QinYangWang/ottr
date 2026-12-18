package native

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/providers"
	"ottr/internal/translate"
)

// liveBottomEpsilon is how close to the bottom of the live captions scroll
// container still counts as "at the bottom" for auto-scroll follow.
const liveBottomEpsilon float32 = 8

// liveRenderMax is how many of the newest live lines a scrolling live pane
// lays out. Every line is kept for the transcript, but rebuilding a whole
// meeting's history on every revision is what made the popped-out window
// stutter; the newest few minutes stay reachable by scrolling up.
const liveRenderMax = 200

// liveReveal paces the tail of a live line that just arrived, so the text
// grows continuously instead of jumping a clause at a time with each partial
// revision. from and to are rune counts into target; the stretch between them
// plays out over win starting at start (the frame clock the view runs on).
type liveReveal struct {
	target string
	from   int
	to     int
	start  time.Time
	win    time.Duration
}

func (r *liveReveal) shownAt(now time.Time) int {
	if r.to <= r.from || r.win <= 0 {
		return r.to
	}
	el := now.Sub(r.start)
	if el <= 0 {
		return r.from
	}
	if el >= r.win {
		return r.to
	}
	return r.from + int(math.Round(float64(el)/float64(r.win)*float64(r.to-r.from)))
}

// The reveal pace: about 25 ms per newly arrived rune, so a word or short
// clause types out over a fraction of a second and a longer revision still
// completes inside the gap before the next partial.
const (
	liveRevealTick    = 60 * time.Millisecond
	liveRevealPerRune = 25 * time.Millisecond
	liveRevealMin     = 120 * time.Millisecond
	liveRevealMax     = 600 * time.Millisecond
)

func liveRevealWindow(newRunes int) time.Duration {
	if newRunes <= 0 {
		return 0
	}
	return min(max(time.Duration(newRunes)*liveRevealPerRune, liveRevealMin), liveRevealMax)
}

func commonPrefixRunes(a, b string) int {
	ar, br := []rune(a), []rune(b)
	n := min(len(ar), len(br))
	i := 0
	for i < n && ar[i] == br[i] {
		i++
	}
	return i
}

func firstRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	rs := []rune(s)
	if n >= len(rs) {
		return s
	}
	return string(rs[:n])
}

// currentWindow returns the view context being made, or nil outside a window
// (tests call the caption helpers directly).
func currentWindow() (c *ui.Context, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return ui.Current(), true
}

// revealText returns the part of target visible now, revealing newly arrived
// runes across liveRevealWindow and booking the next animation frame while
// anything is still arriving. It runs while the view is made, so it uses the
// frame clock; outside a window it shows the text whole.
func (a *App) revealText(m map[int64]*liveReveal, utterance int64, target string) string {
	if target == "" {
		return ""
	}
	c, ok := currentWindow()
	if !ok {
		return target
	}
	now := c.Now()
	r := m[utterance]
	if r == nil || r.target != target {
		from := 0
		if r != nil {
			from = min(r.shownAt(now), utf8.RuneCountInString(target))
		}
		total := utf8.RuneCountInString(target)
		if from > total {
			from = total
		}
		r = &liveReveal{target: target, from: from, to: total, start: now, win: liveRevealWindow(total - from)}
		m[utterance] = r
	}
	shown := r.shownAt(now)
	if shown < r.to {
		a.after(liveRevealTick)
	}
	return firstRunes(target, shown)
}

// liveShownText is the text of a live line as the view shows it now: final
// lines whole, the open line as far as it has revealed.
func (a *App) liveShownText(line liveLine) string {
	// The AI proofreader's corrected source replaces the ASR line once the
	// translation arrives, as long as it belongs to this exact revision.
	if tr, ok := a.liveTrans[line.utterance]; ok && tr.corrected != "" && tr.text == line.text {
		return tr.corrected
	}
	if line.final || line.text == "" {
		return line.text
	}
	if a.liveReveals == nil {
		a.liveReveals = map[int64]*liveReveal{}
	}
	return a.revealText(a.liveReveals, line.utterance, line.text)
}

// liveShownTranslated is the translation of a live line as shown now: final
// lines whole, the open line's draft as far as it has revealed.
func (a *App) liveShownTranslated(line liveLine) string {
	tr := a.liveTrans[line.utterance].translated
	if tr == "" || line.final {
		return tr
	}
	if a.liveTransReveals == nil {
		a.liveTransReveals = map[int64]*liveReveal{}
	}
	return a.revealText(a.liveTransReveals, line.utterance, tr)
}

// correctedLiveLines copies lines with AI-corrected source text applied where
// a translation for the same revision supplied it.
func (a *App) correctedLiveLines(lines []liveLine) []liveLine {
	out := make([]liveLine, len(lines))
	for i, line := range lines {
		if tr, ok := a.liveTrans[line.utterance]; ok && tr.corrected != "" && tr.text == line.text {
			line.text = tr.corrected
		}
		out[i] = line
	}
	return out
}

// clearLiveReveals drops the reveal state of the previous session's lines.
func (a *App) clearLiveReveals() {
	a.liveReveals, a.liveTransReveals = nil, nil
}

func (a *App) forgetLiveUtterance(id int64) {
	delete(a.liveReveals, id)
	delete(a.liveTransReveals, id)
	delete(a.liveTrans, id)
	delete(a.liveTransBusy, id)
	delete(a.liveTransFailed, id)
	delete(a.liveTransDraftAt, id)
}

func (a *App) takeRecordingLiveLines() []liveLine {
	lines := a.correctedLiveLines(a.late)
	a.late = nil
	a.clearLiveReveals()
	a.resetLiveTranslation()
	return lines
}

// liveFollowSig is what changes the height of the live captions while no line
// is added: the revealed text of the open line and its arriving translation.
func (a *App) liveFollowSig() string {
	if len(a.late) == 0 {
		return "0"
	}
	last := a.late[len(a.late)-1]
	return fmt.Sprintf("%d|%s|%t|%s", len(a.late), a.liveShownText(last), last.final, a.liveShownTranslated(last))
}

// liveFollow keeps the live captions scrolled to their newest content while
// the user follows them, and stops as soon as they scroll up to read back. It
// pins the view to the end whenever the content changed — a new line, a
// growing partial line, or a translation landing on the last line — so the
// newest text never sits below the fold until the next line makes the view
// jump. A build whose content did not change leaves a scroll the user asked
// for alone.
func (a *App) liveFollow(live *ui.ScrollState, followDetached *bool) {
	ui.Watch(live.Y, func(y, _ float32) {
		maxY := live.MaxY()
		if a.liveFollowWheel[live] {
			if maxY > liveBottomEpsilon && y >= maxY-liveBottomEpsilon {
				return // the upward wheel has not been presented yet
			}
			delete(a.liveFollowWheel, live)
		}
		detached := maxY > liveBottomEpsilon && y < maxY-liveBottomEpsilon
		if detached != *followDetached {
			*followDetached = detached
			kit.Changed()
		}
	})
	if sig := a.liveFollowSig(); sig != a.liveFollowSigAt[live] {
		if a.liveFollowSigAt == nil {
			a.liveFollowSigAt = map[*ui.ScrollState]string{}
		}
		a.liveFollowSigAt[live] = sig
		if !*followDetached {
			live.ScrollTo(0, math.MaxFloat32)
		}
	}
}

// liveTranscript is the live text: the spoken language and the translation
// as icon menus on the left of its header, a pop-out button on the right
// while recording, then the lines.
func (a *App) liveTranscript(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(4), s.Align(s.Center), s.BorderColor(p.Separator), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			a.liveLanguageMenu(t)
			if a.canTranslateLive() {
				a.liveTargetMenu(t)
			}
			ui.Spacer()
			if a.recording && !a.livePoppedOut {
				kit.IconButton(t, iconFullscreen, a.tr("Pop out"), a.openLivePopout).
					Tooltip(a.tr("Pop out subtitles into a floating window excluded from recording"))
			}
		})
		a.liveTranscriptLines(t)
	})
}

// liveTranscriptLines renders the scrolling live captions and its Jump to
// latest pill, shared by the embedded recording pane and the popped-out window.
func (a *App) liveTranscriptLines(t *ui.Theme) {
	a.liveTranscriptLinesFor(t, a.liveScroll(), &a.liveFollowDetached)
}

// liveTranscriptLinesFor renders one captions view. The recorder pane and its
// pop-out must not share a ScrollState: their different heights would take
// turns writing different bottoms into it, making both views twitch.
func (a *App) liveTranscriptLinesFor(t *ui.Theme, live *ui.ScrollState, followDetached *bool) {
	p := pal(t)
	a.liveFollow(live, followDetached)

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.ScrollView().TrackScroll(live).OnScroll(func(ev ui.ScrollEvent) bool {
			// A wheel/touchpad scroll reaches the view before ScrollState's next
			// presented frame. Detach now, or a growing line pins it back to the
			// bottom in that same frame and the two movements fight each other.
			if ev.DY < 0 && ui.Untrack(live.MaxY) > liveBottomEpsilon {
				if a.liveFollowWheel == nil {
					a.liveFollowWheel = map[*ui.ScrollState]bool{}
				}
				a.liveFollowWheel[live] = true
				if !*followDetached {
					*followDetached = true
					kit.Changed()
				}
			}
			return false
		}).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Padding(10, 16, 16, 16), s.Gap(14)).Children(func() {
				shown := 0
				first := max(len(a.late)-liveRenderMax, 0)
				for _, line := range a.late[first:] {
					if !a.liveMatches(line.text) {
						continue
					}
					shown++
					a.liveLineRow(t, line)
				}
				switch {
				case len(a.late) == 0 && a.liveOff:
					ui.Text(a.tr("Live captions are off.")).Style(s.FontSize(13), s.TextColor(p.Label3))
				case len(a.late) == 0 && a.recording:
					ui.Text(a.tr("Listening for audio…")).Style(s.FontSize(13), s.TextColor(p.Label3))
				case len(a.late) > 0 && shown == 0:
					ui.Text(a.tr("Nothing matches that search.")).Style(s.FontSize(13), s.TextColor(p.Label3))
				}
				if a.liveWarn != "" {
					ui.Text(a.liveWarn).Style(s.FontSize(12), s.TextColor(p.Label3))
				}
				if a.liveTransErr != "" {
					ui.Text(a.liveTransErr).Style(s.FontSize(12), s.TextColor(p.Label3))
				}
			})
		})
		if *followDetached && ui.Untrack(live.MaxY) > 0 {
			btn := ui.ButtonBase().Label(a.tr("Jump to latest")).
				Style(s.Position(s.Absolute), s.Bottom(12), s.Right(14), s.Height(28), s.Padding(0, 10), s.Gap(5), s.Radius(9999), s.Align(s.Center), s.Background(p.Cell), s.BorderWidth(1), s.BorderColor(p.Separator2), s.Cursor(s.CursorPointer))
			btn.Style(s.Hover(s.Background(p.Hover)))
			popoverShadow(btn, t)
			btn.Children(func() {
				ui.Icon(iconArrowDown).Style(s.FontSize(14), s.TextColor(p.Accent))
				ui.Text(a.tr("Latest")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true))
			})
			btn.OnClick(func() {
				defer kit.Changed()

				*followDetached = false
				delete(a.liveFollowWheel, live)
				live.ScrollTo(0, math.MaxFloat32)
			})
		}
	})
}

// liveLineRow is one line of the live captions, set like a saved transcript
// line: a meta line with its time, then the text, the provisional one in the
// secondary colour.
func (a *App) liveLineRow(t *ui.Theme, line liveLine) {
	p := pal(t)
	text := a.liveShownText(line)
	translated := a.liveShownTranslated(line)
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(20)).Children(func() {
			ui.Text(fmtDuration(line.at)).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(p.Label3))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.End), s.Wrap(true)).Children(func() {
			row := ui.Text(text).Style(s.FontSize(a.subtitleSize()-0.5), s.LineHeight(1.55), s.MinWidth(0)).Selectable()
			if line.final {
				row.Style(s.TextColor(p.Label))
			} else {
				row.Style(s.TextColor(p.Label2))
			}
		})
		if translated != "" {
			ui.Text(translated).Style(s.FontSize(max(a.subtitleSize()-1, 10)), s.TextColor(p.Label2)).Selectable()
		}
	})
}

// liveLanguageSelect is Live Subtitles' spoken language: the one setting
// Settings › Speech & translation, the recorder's caption button and the overlay's
// dock also choose, drawn as the quiet select of the rows beside it.
func (a *App) liveLanguageSelect(t *ui.Theme) {
	names, codes := a.langChoices()
	lang := a.langLabel(a.defaultLanguage)
	options := make([]kit.SelectOption[string], len(names))
	for i, name := range names {
		options[i] = kit.SelectOption[string]{Value: name, Label: name}
	}
	kit.Select(t, &lang, options, kit.SelectStyle{Name: a.tr("Spoken language"), Width: 120, Icon: iconCaptionLang, Bare: true}, func(choice string) {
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
func (a *App) liveTranslationControls(t *ui.Theme) {
	ui.Row().Style(s.Padding(4, 20, 10, 20), s.Gap(8), s.Align(s.Center)).Children(func() {
		a.liveTargetSelect(t, 130)
	})
}

// liveTargetSelect is the live translation's target: a language, or Off
// to keep only the original.
func (a *App) liveTargetSelect(t *ui.Theme, width float32) {
	selected := ""
	if a.liveTranslate {
		selected = a.trLang
	}
	options := make([]kit.SelectOption[string], 0, len(langs)+1)
	options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Off")})
	for _, l := range langs {
		options = append(options, kit.SelectOption[string]{Value: l.code, Label: l.name})
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		kit.Select(t, &selected, options, kit.SelectStyle{Name: a.tr("Translate into"), Width: width, Icon: iconLanguages, Bare: true}, a.setLiveTarget)
		if len(a.liveTransBusy) > 0 {
			spinner(t, a.tr("Translating"), 12)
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
	a.prepareLiveTranslation()
	a.pumpLiveTranslation()
}

// prepareLiveTranslation starts the local translation model ahead of the first
// line, so a session's first translation is not held up by the model load.
func (a *App) prepareLiveTranslation() {
	if a.liveTranslate && a.Trans != nil {
		a.Trans.PrepareLocal()
	}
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
	a.liveTransDraftAt = nil
	a.liveTransReveals = nil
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
// after the translator says too many requests (429). liveTransDraftEvery is
// how often the line still being spoken is sent for translation as it grows,
// so the translation follows the original instead of waiting for a pause.
// Variables so tests can shorten them.
var (
	liveLineDeadline    = 15 * time.Second
	liveLimitedPause    = 15 * time.Second
	liveTransDraftEvery = 900 * time.Millisecond
)

const (
	liveTransMaxConcurrent = 2
	liveTransMaxBatch      = 6
	// liveTransDraftMinRunes is the smallest open line worth a draft: short
	// fragments (はい, ええ) are not worth a request of their own.
	liveTransDraftMinRunes = 4
)

type liveTransItem struct {
	utterance int64
	text      string
}

func (a *App) liveSendFunc() func(ctx context.Context, texts []string, sourceLang, targetLang, screenText string) ([]translate.TranslatedLine, error) {
	if a.liveTranslator != nil {
		old := a.liveTranslator
		return func(ctx context.Context, texts []string, sourceLang, targetLang, _ string) ([]translate.TranslatedLine, error) {
			out, err := old(ctx, texts, sourceLang, targetLang)
			if err != nil {
				return nil, err
			}
			lines := make([]translate.TranslatedLine, len(out))
			for i := range out {
				lines[i].Translated = out[i]
			}
			return lines, nil
		}
	}
	if a.Trans != nil {
		return a.Trans.TranslateLiveLinesWithContext
	}
	return nil
}

func (a *App) needsLiveTranslation(line liveLine) bool {
	if strings.TrimSpace(line.text) == "" {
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
	if !line.final {
		// The open line is translated as it grows, so the translation follows
		// the speech instead of appearing only after a pause. Short fragments
		// and fillers are not worth a request, and drafts are spaced out.
		if len([]rune(stripPunctAndSpace(line.text))) < liveTransDraftMinRunes {
			return false
		}
		if at := a.liveTransDraftAt[line.utterance]; !at.IsZero() && time.Since(at) < liveTransDraftEvery {
			return false
		}
	}
	return true
}

// nextLiveTransBatch selects the highest-priority untranslated final lines,
// scanning newest-first so lines currently visible on screen are translated
// immediately when translation is enabled mid-session. In overlay-only Live
// Subtitles mode, only the visible lines (subtitleShown) are considered so
// historical off-screen lines never stall live subtitles. When no final line
// is waiting, the line still being spoken is sent as one draft so its
// translation catches up with the speech.
func (a *App) nextLiveTransBatch() []liveTransItem {
	overlayOnly := a.subtitling && !a.recording
	var batch []liveTransItem
	seenVisible := 0
	for i := len(a.late) - 1; i >= 0 && len(batch) < liveTransMaxBatch; i-- {
		line := a.late[i]
		if !line.final {
			continue
		}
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
	if len(batch) == 0 {
		// Nothing final is waiting: draft the newest open line, if any.
		for i := len(a.late) - 1; i >= 0; i-- {
			line := a.late[i]
			if line.final {
				continue
			}
			if isFillerUtterance(line.text) {
				continue
			}
			if a.needsLiveTranslation(line) {
				return []liveTransItem{{utterance: line.utterance, text: line.text}}
			}
			break // only the newest open line is drafted
		}
		return nil
	}
	// Reverse into chronological order so the translator sees natural flow.
	for i, j := 0, len(batch)-1; i < j; i, j = i+1, j-1 {
		batch[i], batch[j] = batch[j], batch[i]
	}
	return batch
}

// pumpLiveTranslation fills up to liveTransMaxConcurrent in-flight requests
// with newest-first batches of untranslated lines: final lines first, then the
// line still being spoken as a draft when nothing final is waiting.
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
	send func(ctx context.Context, texts []string, sourceLang, targetLang, screenText string) ([]translate.TranslatedLine, error),
	batch []liveTransItem,
) {
	if a.liveTransBusy == nil {
		a.liveTransBusy = map[int64]bool{}
	}
	for _, item := range batch {
		if i := a.liveIndex(item.utterance); i >= 0 && !a.late[i].final {
			if a.liveTransDraftAt == nil {
				a.liveTransDraftAt = map[int64]time.Time{}
			}
			a.liveTransDraftAt[item.utterance] = time.Now()
		}
	}
	texts := make([]string, len(batch))
	for i, item := range batch {
		a.liveTransBusy[item.utterance] = true
		texts[i] = item.text
	}
	a.liveTransInFlight++
	gen, lang, source, parentCtx, screenText := a.liveTransGen, a.trLang, a.lang, a.liveTransCtx, a.liveOCR
	go func() {
		ctx, cancel := context.WithTimeout(parentCtx, liveLineDeadline)
		defer cancel()
		out, err := send(ctx, texts, source, lang, screenText)
		a.update(func() {
			if gen != a.liveTransGen {
				return
			}
			for _, item := range batch {
				delete(a.liveTransBusy, item.utterance)
			}
			if a.liveTransInFlight > 0 {
				a.liveTransInFlight--
			}
			markFailed := func() {
				if a.liveTransFailed == nil {
					a.liveTransFailed = map[int64]string{}
				}
				for _, item := range batch {
					// Only a line that still says this text is the one that failed;
					// a revision that replaced it is translated on its own.
					if cur, ok := a.liveLineText(item.utterance); !ok || cur != item.text {
						continue
					}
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
				if i >= len(out) || strings.TrimSpace(out[i].Translated) == "" {
					continue
				}
				// A draft that a newer revision of the line has overtaken is
				// dropped, so it never overwrites the final translation.
				if cur, ok := a.liveLineText(item.utterance); !ok || cur != item.text {
					continue
				}
				a.liveTrans[item.utterance] = liveTranslation{
					text:       item.text,
					corrected:  strings.TrimSpace(out[i].Corrected),
					translated: out[i].Translated,
				}
				delete(a.liveTransFailed, item.utterance)
				delete(a.liveTransDraftAt, item.utterance)
				saved++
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

// liveLineText returns the text the pane currently holds for an utterance.
func (a *App) liveLineText(utterance int64) (string, bool) {
	if i := a.liveIndex(utterance); i >= 0 {
		return a.late[i].text, true
	}
	return "", false
}

// liveLanguageMenu is the live captions' transcription dropdown: the speech
// recognition model and the spoken language (with Off before a recording),
// matching playback's transcription menu.
func (a *App) liveLanguageMenu(t *ui.Theme) {
	if !a.modelLoaded {
		a.loadModels()
	}
	names, codes := a.langChoices()
	current := a.langLabel(a.defaultLanguage)
	if a.liveOff {
		current = a.tr("Off")
	}
	btn := kit.IconButton(t, iconWaveform, a.tr("Spoken language"), nil).
		Tooltip(a.tr("Spoken language") + " · " + current)
	// Before a recording, Off leaves the live captions out of it; choosing a
	// language puts them back.
	offered := !a.recording && a.liveAvailable()
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		a.asrModelSubmenu(mn, t)
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			if offered {
				kit.MenuChoice(sub, t, a.tr("Off"), a.liveOff).OnClick(func() {
					defer kit.Changed()

					a.setLive(false)
				})
				sub.Separator()
			}
			cur := langCode(a.defaultLanguage)
			for i, name := range names {
				kit.MenuChoice(sub, t, name, codes[i] == cur && !(offered && a.liveOff)).OnClick(func() {
					defer kit.Changed()

					if offered && a.liveOff {
						a.setLive(true)
					}
					if codes[i] != cur {
						a.setDefaultLanguage(codes[i], nil)
					}
				})
			}
		})
	})
}

// liveTargetMenu is the live captions' translation dropdown: the translator
// model and the language final lines are translated into (Off keeping only the
// original), matching playback's translation menu.
func (a *App) liveTargetMenu(t *ui.Theme) {
	p := pal(t)
	current := a.tr("Off")
	for _, l := range langs {
		if a.liveTranslate && l.code == a.trLang {
			current = l.name
		}
	}
	btn := kit.IconButton(t, iconLanguages, a.tr("Translate into"), nil).
		Tooltip(a.tr("Translate into") + " · " + current)
	if a.liveTranslate {
		btn.Style(s.TextColor(p.Accent))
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
			kit.MenuChoice(sub, t, a.tr("Off"), !a.liveTranslate).OnClick(func() {
				defer kit.Changed()
				if a.liveTranslate {
					a.liveTranslate = false
					a.restartLiveTranslation()
				}
			})
			sub.Separator()
			for _, l := range langs {
				kit.MenuChoice(sub, t, l.name, a.liveTranslate && l.code == a.trLang).OnClick(func() {
					defer kit.Changed()
					if !(a.liveTranslate && l.code == a.trLang) {
						a.trLang, a.liveTranslate = l.code, true
						a.restartLiveTranslation()
					}
				})
			}
		})
	})
	if len(a.liveTransBusy) > 0 {
		spinner(t, a.tr("Translating"), 12)
	}
}

// liveScroll is where the live captions are scrolled to.
func (a *App) liveScroll() *ui.ScrollState { return kit.ScrollFor(a, "live") }

// livePopoutScroll is independent of the recorder pane's scroll position.
func (a *App) livePopoutScroll() *ui.ScrollState { return kit.ScrollFor(a, "live-popout") }
