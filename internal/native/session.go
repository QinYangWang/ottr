package native

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"

	"ottr/internal/summary"
)

// Tabs of an item page, in their indices; the bar shows Transcript then
// Summary.
const (
	tabTranscript = 0
	tabSummary    = 1
)

func (a *App) sessionPage(t *ui.Theme, m library.Media) {
	p := pal(t)
	width, height := winSize()

	if m.SummaryStatus == "done" && !a.sumLoaded && !a.sumLoading {
		a.loadSummary() // the chapters under the player come from it
	}
	// The player's left edge is the title's, and its top the document card's.
	inset := a.titleInset()
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Background(p.Window)).Children(func() {
		a.sessionHead(t, m)
		if width < stackPlayerBelow {
			ui.Column().Style(style.NoShrink(true), style.Padding(4, 16, 12, inset), style.Gap(8)).Children(func() {
				a.playerStage(t, m)
				if width >= narrowMaxWidth && m.DurationMs > 0 && m.Source != "screenshot" {
					timelineHeight := float32(172)
					if height < 680 {
						timelineHeight = 96
					}
					ui.Column().Style(style.Width(style.Fill), style.Height(timelineHeight)).Children(func() { a.waveformTimeline(t, m) })
				}
			})
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.BorderColor(p.Separator), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				a.docPanel(t, m)
			})
			return
		}
		// Give longer bilingual lines more room as the window grows.
		panel := min(max(width*0.33, docWidthMin), 520)
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(docPanelTop, 24, 14, inset), style.Gap(14)).Children(func() {
				a.playerStage(t, m)
				a.waveformTimeline(t, m)
			})
			ui.Column().Style(style.Width(panel), style.NoShrink(true), style.Height(style.Fill), style.MinWidth(0), style.Padding(docPanelTop, toolbarRightIcon(), 14, 0)).Children(func() {
				ui.Column().Label(a.tr("Transcript and summary")).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Radius(kit.RadiusPanel), style.Background(p.Cell), style.Overflow(style.Clip)).Children(func() { a.docPanel(t, m) })
			})
		})
	})
}

// docPanelTop is the room between the item page's toolbar and both the
// player and the document card, whose tops line up.
const docPanelTop = 10

// sessionHead is the item page's toolbar: the title (edited in place), and
// what to do with the file — show it, export, delete — then close.
func (a *App) sessionHead(t *ui.Theme, m library.Media) {
	width, _ := winSize()
	narrow := layoutOf(width) == "narrow"
	a.toolbar(t, func() {
		if !narrow {
			a.sessionTitle(t, m)
		}
	}, func() {
		kit.IconButton(t, iconFolderOpen, a.tr("Show the file in its folder"), func() {
			mygo.Shell.ShowItemInFolder(m.Path)
		})
		if len(a.segs) > 0 {
			if width >= stackPlayerBelow {
				kit.Button(t, kit.Primary, iconShare, a.tr("Export"), false).Style(style.Height(32), style.Radius(kit.RadiusLG), style.Padding(0, 11)).OnClick(kit.Then(func() { a.openExport(m) }))
			} else {
				kit.IconButton(t, iconShare, a.tr("Export"), func() { a.openExport(m) })
			}
		}
		// Deleting under a running transcription would leave it writing to a
		// record that is gone.
		if m.TranscriptStatus != "pending" {
			kit.IconButton(t, iconTrash, a.tr("Delete this media from the library"), func() { a.askDelete(m.ID) }).Style(style.Hover(style.Background(pal(t).RedSoft), style.TextColor(pal(t).RedInk)))
		}
		kit.IconButton(t, iconCloseCircle, a.tr("Close"), a.closeDetail)
	})
	if narrow {
		ui.Row().Style(style.Width(style.Fill), style.Padding(0, 16, 8, toolbarLeft()), style.NoShrink(true)).Children(func() { a.sessionTitle(t, m) })
	}
}

// sessionTitle is the media name, edited in place.
func (a *App) sessionTitle(t *ui.Theme, m library.Media) {
	a.editable(t, "title-"+strconv.FormatInt(m.ID, 10), a.tr("Rename"), m.Name, kit.TextLG, 600, pal(t).Label,
		func(name string) { a.saveRename(m.ID, name) })
}

// playerStage presents the media with MyGo's in-window player.
func (a *App) playerStage(t *ui.Theme, m library.Media) {
	a.nativePlayerStage(t, m)
}

// ---------------------------------------------------------- document panel

// docPanel is the right pane of a media's page: its tabs with search, export
// and the settings menu across the top, and the chosen tab below.
func (a *App) docPanel(t *ui.Theme, m library.Media) {
	p := pal(t)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 8, 0, 8), style.Align(style.Center), style.BorderColor(p.Separator), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			kit.UnderlineTabs(t, []string{a.tr("Transcript"), a.tr("Summary")}, a.tab, func(i int) { a.tab = i })
			ui.Spacer()
			// Search and export always show, disabled while there is nothing
			// for them; then the tab's model and language dropdowns.
			ui.Row().Style(style.Gap(2), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				a.searchButton(t)
				a.exportButton(t, m)
				if a.tab == tabSummary {
					a.summaryModelMenu(t)
					a.summaryLanguageMenu(t)
				} else {
					a.transcriptionMenu(t, m)
					a.translationMenu(t, m)
				}
			})
		})
		if a.segSearchOpen {
			ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 12), style.BorderColor(p.Separator), style.Background(p.Grouped), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				a.searchBar(t, a.activeSearchCount())
			})
		}
		switch a.tab {
		case tabSummary:
			a.summaryTab(t, m)
		default:
			a.transcriptTab(t, m)
		}
	})
}

// exportButton opens the export dialog, from any tab.
func (a *App) exportButton(t *ui.Theme, m library.Media) {
	label, ready := a.tr("Export the transcript"), len(a.segs) > 0
	if a.tab == tabSummary {
		label, ready = a.tr("Export the summary"), a.sum.ContentMarkdown != ""
	}
	btn := kit.IconButton(t, iconDownload, label, nil).Disabled(!ready)
	if !ready {
		btn.Tooltip(label + " · " + a.tr("Nothing to export yet"))
		return
	}
	btn.OnClick(func() {
		defer kit.Changed()

		if a.tab == tabSummary && len(a.segs) == 0 {
			a.exportSummary(m.ID)
			return
		}
		a.openExport(m)
		if a.tab == tabSummary {
			a.exportKind = 2
		}
	})
}

// ------------------------------------------------------------- transcript

func (a *App) transcriptTab(t *ui.Theme, m library.Media) {
	p := pal(t)
	if m.TranscriptStatus == "pending" {
		if a.job.Kind == jobs.KindTranscribe {
			a.transcribingPanel(t, m)
			return
		}
		a.working(t, "Transcribing", "Recognizing the speech in this file on this computer.")
		return
	}
	if m.TranscriptStatus != "done" && a.provisionalID == m.ID && len(a.provisional) > 0 {
		a.liveTranscriptTab(t, m)
		return
	}
	if m.TranscriptStatus != "done" {
		detail := ""
		switch {
		case a.job.Kind == jobs.KindTranscribe && a.job.State == jobs.StateFailed && a.job.Error != "":
			detail = a.job.Error
		case a.trErr != "":
			detail = a.trErr
		}
		a.emptyTab(t, "No transcript yet", detail,
			[]action{{"Transcribe", m.HasAudio, func() { a.startTranscribe(m.ID) }}})
		return
	}
	if !a.trLoaded {
		a.loadTranscript()
		a.working(t, "Loading", "Reading the transcript.")
		return
	}
	if len(a.segs) == 0 {
		a.emptyTab(t, "The transcript is empty",
			"No speech was recognized in this file.",
			[]action{{"Transcribe again", true, func() { a.startTranscribe(m.ID) }}})
		return
	}
	hits := a.searchHits()
	translated := map[int64]string{}
	corrected := map[int64]string{}
	for _, seg := range a.trans.Segments {
		if seg.OriginalText != "" {
			corrected[seg.SegmentID] = seg.OriginalText
		}
		if a.showTranslation {
			translated[seg.SegmentID] = seg.TranslatedText
		}
	}
	active := a.activeSegment(m)
	current := int64(-1)
	if len(hits) > 0 {
		current = hits[min(a.segHit, len(hits)-1)]
	}
	kit.ScrollView("session/1").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Padding(10, 8, 16, 8), style.Gap(3)).Children(func() {
			for _, seg := range a.segs {
				text := seg.Text
				if c := corrected[seg.ID]; c != "" {
					text = c
				}
				a.transcriptRow(t, m, seg, text, translated[seg.ID], seg.ID == active, seg.ID == current)
			}
		})
	})
	a.docFooter(t, func() {
		again := kit.IconButton(t, iconRefresh, a.tr("Transcribe again"), nil).Disabled(a.recording)
		again.OnClick(func() {
			defer kit.Changed()
			if !a.recording {
				a.startTranscribe(m.ID)
			}
		})
		ui.Spacer()
		ui.Text(a.trf("%d lines", len(a.segs))).Style(style.FontSize(12), style.TextColor(p.Label3))
	})
}

// docFooter is the strip at the bottom of the document panel.
func (a *App) docFooter(t *ui.Theme, children func()) {
	ui.Row().Style(style.Width(style.Fill), style.Height(44), style.NoShrink(true), style.Padding(0, 20, 0, 12), style.Gap(8), style.Align(style.Center)).Children(children)
}

// activeSegment is the line under the playhead, or -1 when nothing plays.
func (a *App) activeSegment(m library.Media) int64 {
	if a.playback.id != m.ID || a.playback.loading || a.playbackError() != "" {
		return -1
	}
	at := a.playbackPosition(m).Milliseconds()
	for _, seg := range a.segs {
		if at >= seg.StartMs && at < max(seg.EndMs, seg.StartMs+1) {
			return seg.ID
		}
	}
	return -1
}

// Keep timestamps in a fixed gutter so the original text and its
// translation share a reading edge, even across the hour boundary.
func (a *App) transcriptRow(t *ui.Theme, m library.Media, seg asr.Segment, text, translation string, active, currentHit bool) {
	p := pal(t)
	at := fmtDuration(seg.StartMs)
	row := ui.ButtonBase().Label(a.tr("Seek to ")+at).Tooltip(a.tr("Seek to ")+at).Style(style.Width(style.Fill), style.Padding(12, 10), style.Radius(kit.RadiusLG), style.Cursor(style.CursorPointer))
	switch {
	case active:
		row.Style(style.Background(p.AccentSoft))
	default:
		row.Style(style.Hover(style.Background(p.Fill)))
	}
	if currentHit || seg.ID == a.scrollToSegID {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		if seg.ID == a.scrollToSegID {
			a.scrollToSegID = 0
		}
	}
	seek := func() {
		a.seekPlayback(m, time.Duration(seg.StartMs)*time.Millisecond)
	}
	row.Children(func() {
		a.lineContent(t, at, text, translation, m.DurationMs >= 3600000, active, currentHit, seek)
	})
	row.OnClick(seek)
}

// lineContent is a transcript line, set like a live caption: its timestamp,
// then the text and its translation.
func (a *App) lineContent(t *ui.Theme, at, text, translation string, long, active, current bool, seek func()) {
	p := pal(t)
	seekFromText := func(el ui.Element) {
		// A press dragged across the text selects it, and does not seek.
		var x0, y0 float32
		dragged := false
		el.ObserveInput(func(in ui.InputEvent) {
			switch in.Kind {
			case ui.InputPointerDown:
				x0, y0, dragged = in.X, in.Y, false
			case ui.InputPointerUp:
				dragged = max(in.X-x0, x0-in.X, in.Y-y0, y0-in.Y) > 3
			}
		})
		el.OnClick(func() {
			if !dragged {
				seek()
				kit.Changed()
			}
		})
	}
	gutter := float32(44)
	if long {
		gutter = 64
	}
	ink := p.Label2
	if active {
		ink = p.AccentInk
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
		ui.Text(at).Style(style.Width(gutter), style.NoShrink(true), style.Padding(1, 0), style.FontSize(12), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(ink), style.SingleLine(true))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			seekFromText(a.highlightedText(t, text, a.subtitleSize(), p.Label, current))
			if translation != "" {
				seekFromText(ui.Text(translation).Style(style.FontSize(max(a.subtitleSize()-0.5, 10)), style.TextColor(p.Label2)).Selectable())
			}
		})
	})
}

// highlightedText draws text with the search query marked: amber-soft with an
// amber underline, and solid amber on the match shown.
func (a *App) highlightedText(t *ui.Theme, text string, size float32, ink style.Color, current bool) ui.Element {
	p := pal(t)
	q := strings.TrimSpace(a.segQuery)
	if !a.segSearchOpen || q == "" {
		return ui.Text(text).Style(style.FontSize(size), style.TextColor(ink)).Selectable()
	}
	lower, lq := strings.ToLower(text), strings.ToLower(q)
	var spans []ui.Span
	for {
		i := strings.Index(lower, lq)
		if i < 0 {
			spans = append(spans, ui.Span{Text: text, Style: style.Of(style.TextColor(ink), style.FontSize(size))})
			break
		}
		if i > 0 {
			spans = append(spans, ui.Span{Text: text[:i], Style: style.Of(style.TextColor(ink), style.FontSize(size))})
		}
		hit := ui.Span{Text: text[i : i+len(lq)], Style: style.Of(style.TextColor(ink), style.FontSize(size),
			style.Background(p.FindSoft))}
		if current {
			hit.Style = style.Of(style.TextColor(style.Hex("#1D1D1F")), style.FontSize(size), style.Background(p.Find))
		}
		spans = append(spans, hit)
		text, lower = text[i+len(lq):], lower[i+len(lq):]
		if text == "" {
			break
		}
	}
	return ui.Spans(spans).Selectable()
}

// searchHits are the transcript lines that contain the query, in order.
func (a *App) searchHits() []int64 {
	q := strings.TrimSpace(strings.ToLower(a.segQuery))
	if !a.segSearchOpen || q == "" {
		return nil
	}
	var hits []int64
	for _, s := range a.segs {
		if strings.Contains(strings.ToLower(s.Text), q) {
			hits = append(hits, s.ID)
		}
	}
	return hits
}

func (a *App) summaryHasContent() bool {
	return a.sum.ContentMarkdown != "" || a.sum.Overview != "" ||
		len(a.sum.KeyPoints) > 0 || len(a.sum.ActionItems) > 0 ||
		len(a.sum.Chapters) > 0 || len(a.sum.Highlights) > 0
}

func (a *App) summarySearchHitCount() int {
	q := strings.TrimSpace(strings.ToLower(a.segQuery))
	if !a.segSearchOpen || q == "" {
		return 0
	}
	n := 0
	check := func(s string) {
		if strings.Contains(strings.ToLower(s), q) {
			n++
		}
	}
	check(a.sum.Overview)
	for _, kp := range a.sum.KeyPoints {
		check(kp)
	}
	for _, item := range a.sum.ActionItems {
		check(item)
	}
	for _, ch := range a.sum.Chapters {
		check(ch.Title)
		check(ch.Summary)
	}
	for _, h := range a.sum.Highlights {
		check(h.Note)
	}
	return n
}

func (a *App) activeSearchCount() int {
	if a.tab == tabSummary {
		return a.summarySearchHitCount()
	}
	return len(a.searchHits())
}

// searchButton toggles the inline search bar inside the document panel without
// switching away from the active tab.
func (a *App) searchButton(t *ui.Theme) {
	p := pal(t)
	ready := len(a.segs) > 0
	if a.tab == tabSummary {
		ready = a.summaryHasContent()
	}
	btn := kit.IconButton(t, iconSearch, a.tr("Search the subtitles"), nil).Disabled(!ready)
	if !ready {
		btn.Tooltip(a.tr("Search the subtitles") + " · " + a.tr("Nothing to search yet"))
		return
	}
	if a.segSearchOpen {
		btn.Style(style.Background(p.Hover)).Style(style.TextColor(p.Label))
	}
	btn.OnClick(func() {
		defer kit.Changed()

		a.segSearchOpen = !a.segSearchOpen
		if !a.segSearchOpen {
			a.segQuery = ""
		}
	})
}

// searchBar is the docked search row inside the document panel: the field,
// "3 of 5", up and down through the hits, and close (Esc).
func (a *App) searchBar(t *ui.Theme, hitCount int) {
	p := pal(t)
	if a.segHit >= hitCount {
		a.segHit = 0
	}
	placeholder := a.tr("Search the transcript")
	if a.tab == tabSummary {
		placeholder = a.tr("Search the summary")
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(32), style.Padding(0, 10), style.Gap(8), style.Align(style.Center), style.Radius(kit.RadiusButton), style.BorderWidth(1), style.BorderColor(p.Accent), style.Background(p.Window)).Children(func() {
			ui.Icon(iconSearch).Style(style.FontSize(16), style.TextColor(p.Label3), style.NoShrink(true))
			query, edited := kit.Value(&a.segQuery, "segment-search")
			field := ui.TextInputBase(query)
			field.
				Placeholder(placeholder).Label(a.tr("Search the subtitles")).
				Style(style.PlaceholderColor(p.Label3), style.Grow(1), style.MinWidth(0), style.FontSize(13), style.TextColor(p.Label)).AutoFocus()
			if edited {
				a.segHit = 0
			}
			if kit.KeyOn(field.Element, 0, ui.KeyEscape, "segment-search") {
				a.segSearchOpen, a.segQuery = false, ""
			}
			field.OnSubmit(func() {
				defer kit.Changed()
				if hitCount > 0 {
					a.segHit = (a.segHit + 1) % hitCount
				}
			})
			if strings.TrimSpace(a.segQuery) != "" {
				count := a.trf("%d of %d", min(a.segHit+1, hitCount), hitCount)
				if hitCount == 0 {
					count = a.tr("No matches")
				}
				ui.Text(count).Style(style.FontFeatures("tnum"), style.FontSize(12), style.TextColor(p.Label3), style.SingleLine(true), style.NoShrink(true))
			}
		})
		kit.IconButton(t, iconArrowUp, a.tr("Previous match"), func() {
			if hitCount > 0 {
				a.segHit = (a.segHit + hitCount - 1) % hitCount
			}
		})
		kit.IconButton(t, iconArrowDown, a.tr("Next match"), func() {
			if hitCount > 0 {
				a.segHit = (a.segHit + 1) % hitCount
			}
		})
		kit.IconButton(t, iconClose, a.tr("Close search"), func() {
			a.segSearchOpen, a.segQuery = false, ""
		})
	})
}

// transcriptSearchButton is kept for the live pane: the magnifier that opens
// the search field.
func (a *App) transcriptSearchButton(t *ui.Theme) {
	kit.IconButton(t, iconSearch, a.tr("Search the subtitles"), func() {
		a.segSearchOpen = !a.segSearchOpen
		if !a.segSearchOpen {
			a.segQuery = ""
		}
	})
}

// ---------------------------------------------------------------- summary

func (a *App) summaryTab(t *ui.Theme, m library.Media) {
	p := pal(t)
	if m.TranscriptStatus != "done" {
		a.emptyTab(t, "A transcript comes first", "",
			[]action{{"Go to Transcript", true, func() { a.tab = tabTranscript }}})
		return
	}
	if m.SummaryStatus == "pending" || a.jobRunning(jobs.KindSummarize) {
		a.working(t, "Summarizing", "Asking the AI model for the overview, key points and chapters.")
		return
	}
	if !a.sumLoaded {
		if !a.sumLoading {
			a.loadSummary()
		}
		a.working(t, "Loading", "Reading the summary.")
		return
	}
	if a.sum.ContentMarkdown == "" {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		// An AI provider or local Qwen model writes the summary: without a
		// usable one, choosing it takes Generate's place.
		if !a.summaryReady() {
			if a.sumCfg.Provider == summary.ProviderLocal {
				a.emptyTab(t, "No summary yet",
					"Download a local Qwen model in Settings › Translation & summary, or choose another provider.",
					[]action{{"Choose a summary model", true, func() {
						a.settingsTab = tabTranslate
						a.openSettings()
					}}})
				return
			}
			if _, ok := a.activeLocalLLM(); ok {
				a.emptyTab(t, "No summary yet", "",
					[]action{{"Use local Qwen for summaries", true, func() {
						a.useSummaryProvider(summary.ProviderLocal)
					}}})
				return
			}
			a.emptyTab(t, "No summary yet", "",
				[]action{{"Choose an AI provider", true, func() {
					a.settingsTab = tabTranslate
					a.openSettings()
				}}})
			return
		}
		a.emptyTab(t, "No summary yet",
			"Generate an overview, key points, action items, chapters and highlights from the transcript.",
			[]action{{"Generate", true, func() { a.startSummary(m.ID) }}})
		return
	}
	kit.ScrollView("session/2").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Padding(16, 20, 20, 20), style.Gap(18)).Children(func() {
			if a.sum.Overview != "" {
				ui.Column().Style(style.Gap(8)).Children(func() {
					kit.Label(t, a.tr("Overview"))
					a.highlightedText(t, a.sum.Overview, 13, p.Label, false)
				})
			}
			if len(a.sum.KeyPoints) > 0 {
				ui.Column().Style(style.Gap(8)).Children(func() {
					kit.Label(t, a.tr("Key points"))
					for i, point := range a.sum.KeyPoints {
						ui.Row().Key(i).Style(style.Gap(10), style.Align(style.Start)).Children(func() {
							ui.Textf("%d.", i+1).Style(style.FontFeatures("tnum"), style.FontSize(11), style.TextColor(p.Label3), style.Padding(2, 0, 0, 0), style.NoShrink(true))
							ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
								a.highlightedText(t, point, 13, p.Label, false)
							})
						})
					}
				})
			}
			if len(a.sum.ActionItems) > 0 {
				ui.Column().Style(style.Gap(0)).Children(func() {
					ui.Row().Style(style.Padding(0, 0, 8, 0)).Children(func() {
						kit.Label(t, a.tr("Action items")).Style(style.Grow(1))
						ui.Textf("%d", len(a.sum.ActionItems)).Style(style.FontFeatures("tnum"), style.FontSize(11), style.TextColor(p.Label3))
					})
					for i, item := range a.sum.ActionItems {
						ui.Row().Key(i).Style(style.Width(style.Fill), style.Padding(8, 0), style.Gap(10), style.Align(style.Center), style.BorderColor(p.Separator), style.BorderWidth(0, 0, 1, 0)).Children(func() {
							ui.Box().Style(style.Width(16), style.Height(16), style.Radius(4), style.BorderWidth(1), style.BorderColor(p.Separator2), style.NoShrink(true))
							ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
								a.highlightedText(t, item, 13, p.Label, false)
							})
						})
					}
				})
			}
			if len(a.sum.Chapters) > 0 {
				ui.Column().Style(style.Gap(2)).Children(func() {
					kit.Label(t, a.tr("Chapters"))
					for _, ch := range a.sum.Chapters {
						a.timedRow(t, m, ch.StartMs, ch.Title, ch.Summary)
					}
				})
			}
			if len(a.sum.Highlights) > 0 {
				ui.Column().Style(style.Gap(8)).Children(func() {
					kit.Label(t, a.tr("Highlights"))
					for _, h := range a.sum.Highlights {
						a.highlight(t, m, h.StartMs, h.Note)
					}
				})
			}
		})
	})
	a.docFooter(t, func() {
		kit.IconButton(t, iconRegenerate, a.tr("Generate again"), func() {
			a.startSummary(m.ID)
		})
		ui.Spacer()
		kit.IconButton(t, iconCopy, a.tr("Copy the summary"), func() {
			mygo.Clipboard.WriteText(a.sum.ContentMarkdown)
		})
	})
}

// numbered is a key point: its number and the text.
func numbered(t *ui.Theme, n, text string) {
	p := pal(t)
	ui.Row().Style(style.Gap(10), style.Align(style.Start)).Children(func() {
		ui.Text(n).Style(style.FontSize(11), style.TextColor(p.Label3), style.Padding(2, 0, 0, 0), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(13), style.TextColor(p.Label), style.Grow(1)).Selectable()
	})
}

// timedRow is a chapter: its start, which seeks the player there, beside its
// title and what it covers.
func (a *App) timedRow(t *ui.Theme, m library.Media, at int64, title, detail string) {
	p := pal(t)
	clock := fmtDuration(at)
	row := ui.ButtonBase().Label(a.tr("Seek to ")+clock).Tooltip(a.tr("Seek to ")+clock).Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(kit.RadiusControl), style.Justify(style.Start), style.Cursor(style.CursorPointer))
	row.Style(style.Hover(style.Background(p.Grouped)))
	row.Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
			ui.Text(clock).Style(style.FontFeatures("tnum"), style.FontSize(12), style.TextColor(p.AccentInk), style.Width(44), style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(title).Style(style.FontSize(13), style.TextColor(p.Label))
				if detail != "" {
					ui.Text(detail).Style(style.FontSize(12), style.TextColor(p.Label3))
				}
			})
		})
	})
	row.OnClick(func() {
		defer kit.Changed()

		a.seekPlayback(m, time.Duration(at)*time.Millisecond)
	})
}

// highlight is a key moment as a quote in the highlighter, its time under it
// seeking there.
func (a *App) highlight(t *ui.Theme, m library.Media, at int64, note string) {
	p := pal(t)
	clock := fmtDuration(at)
	quote := ui.ButtonBase().Label(a.tr("Seek to ")+clock).Tooltip(a.tr("Seek to ")+clock).Style(style.Width(style.Fill), style.Padding(12, 14), style.BorderColor(p.Accent), style.Background(p.AccentSoft), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.BorderWidth(0, 0, 0, 3), style.Radius(0, kit.RadiusControl, kit.RadiusControl, 0))
	quote.Children(func() {
		ui.Column().Style(style.Gap(6)).Children(func() {
			ui.Text("“"+note+"”").Style(style.FontSize(13), style.TextColor(p.Label)).Selectable()
			ui.Text(clock).Style(style.FontFeatures("tnum"), style.FontSize(12), style.TextColor(p.AccentInk))
		})
	})
	quote.OnClick(func() {
		defer kit.Changed()

		a.seekPlayback(m, time.Duration(at)*time.Millisecond)
	})
}

// ---------------------------------------------------------------- shared

// emptyTab says why a tab has nothing, and offers what would fill it.
func (a *App) emptyTab(t *ui.Theme, title, detail string, actions []action) {
	p := pal(t)
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(24), style.Gap(8)).Children(func() {
		ui.Text(a.tr(title)).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.Label), style.TextAlign(style.Center))
		if detail != "" {
			ui.Text(a.tr(detail)).Style(style.FontSize(13), style.TextColor(p.Label3), style.MaxWidth(340), style.TextAlign(style.Center))
		}
		ui.Row().Style(style.Gap(8), style.Padding(6, 0, 0, 0)).Children(func() {
			for _, act := range actions {
				if !act.enabled {
					continue
				}
				kit.Button(t, kit.Primary, nil, a.tr(act.label), false).OnClick(func() {
					defer kit.Changed()

					act.onChoose()
				})
			}
		})
	})
}

// working shows what a long job is doing, how far it has come, and how to
// stop it.
func (a *App) working(t *ui.Theme, title, detail string) {
	p := pal(t)
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(24), style.Gap(8)).Children(func() {
		spinner(t, a.tr(title), 20)
		ui.Text(a.tr(title)+"…").Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Label))
		ui.Text(a.tr(detail)).Style(style.FontSize(13), style.TextColor(p.Label3), style.MaxWidth(340), style.TextAlign(style.Center))
		if !a.job.Running() {
			return
		}
		value := a.job.Progress
		if value <= 0 {
			value = -1
		}
		progressBar(t, value, 240)
		kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).Label(a.tr("Stop this job")).OnClick(func() {
			defer kit.Changed()

			a.cancelJob()
		})
	})
}

// progressBar is the 6px amber bar of a job; a negative value is a bar of
// unknown length.
func progressBar(t *ui.Theme, value float64, width float32) {
	p := pal(t)
	if value < 0 {
		ui.ProgressBar(-1).Style(style.Width(width))
		return
	}
	bar := ui.Box().Style(style.Height(6), style.Radius(3), style.Background(p.Hover))
	if width > 0 {
		bar.Style(style.Width(width))
	} else {
		bar.Style(style.Width(style.Fill))
	}
	fraction := float32(min(max(value, 0), 1))
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * fraction, H: r.H}, p.Accent, 3)
	})
}

// langs are the languages Ottr names. spoken is true for the ones the
// recognizer can be told to listen for; every one of them can be a translation
// target.
var langs = []struct {
	code, name string
	spoken     bool
}{
	{"en", "English", true},
	{"zh", "中文", true},
	{"ja", "日本語", true},
	{"ko", "한국어", false},
	{"es", "Español", false},
	{"fr", "Français", false},
	{"de", "Deutsch", false},
	{"it", "Italiano", false},
	{"pt", "Português", false},
	{"ru", "Русский", false},
	{"ar", "العربية", false},
	{"hi", "हिन्दी", false},
}

func langName(code string) string {
	for _, l := range langs {
		if l.code == code {
			return l.name
		}
	}
	return code
}

// langChoices are the spoken languages the user can set, in the order the
// select shows them: what was detected first, then the ones the recognizer
// knows.
func (a *App) langChoices() (names, codes []string) {
	names = append(names, a.tr("Auto"))
	codes = append(codes, asr.DefaultLanguage)
	for _, l := range langs {
		if !l.spoken {
			continue
		}
		names = append(names, l.name)
		codes = append(codes, l.code)
	}
	return names, codes
}

func langCode(code string) string {
	if code == "" {
		return asr.DefaultLanguage
	}
	return code
}

func (a *App) langLabel(code string) string {
	if code == "" || code == asr.DefaultLanguage {
		return a.tr("Auto")
	}
	return langName(code)
}

// saveRename renames a media; editable has trimmed name and kept it from
// being blank.
func (a *App) saveRename(id int64, name string) {
	go func() {
		if err := a.Lib.Rename(id, name); err != nil {
			a.update(func() { a.setError(err) })
			return
		}
		a.update(a.reload)
	}()
}

func durationOrDash(m library.Media) string {
	if m.DurationMs <= 0 {
		return "—"
	}
	return fmtDuration(m.DurationMs)
}

// mediaStatus says what has been made of the media, in words.
func (a *App) mediaStatus(m library.Media) string {
	var parts []string
	switch m.TranscriptStatus {
	case "done":
		parts = append(parts, a.tr("Transcribed"))
	case "pending":
		status := a.tr("Transcribing")
		if a.job.Running() && a.job.MediaID == m.ID && a.job.Progress > 0 {
			status += a.trf(" · %d%%", int(a.job.Progress*100))
		}
		parts = append(parts, status)
	case "error":
		parts = append(parts, a.tr("Transcription failed"))
	default:
		parts = append(parts, a.tr("No transcript"))
	}
	if m.SummaryStatus == "done" {
		parts = append(parts, a.tr("Summarized"))
	}
	return strings.Join(parts, " · ")
}

func (a *App) setTranslationVisible(m library.Media, visible bool) {
	a.showTranslation = visible
	if !visible {
		return
	}
	if a.transLang == "" {
		a.transLang = a.trLang
		a.loadTranslation()
		return
	}
	if len(a.trans.Segments) == 0 && !a.transLoading && !a.jobRunning(jobs.KindTranslate) {
		a.startTranslate(m.ID)
	}
}

// speakerNumber is the number a speaker is shown with: the digits of a generated
// name ("Speaker 3", "讲话者 3"), else one past the zero-based id.
func speakerNumber(name string, speaker int) int {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] < '0' || name[i] > '9' {
			if n, err := strconv.Atoi(strings.TrimSpace(name[i+1:])); err == nil && n > 0 {
				return n
			}
			break
		}
	}
	return speaker + 1
}

func speakerInitials(name string, speaker int) string {
	parts := strings.Fields(name)
	if len(parts) == 0 || strings.HasPrefix(name, "Speaker ") {
		return fmt.Sprintf("S%d", speakerNumber(name, speaker))
	}
	var initials strings.Builder
	for _, part := range parts[:min(2, len(parts))] {
		for _, r := range part {
			initials.WriteString(strings.ToUpper(string(r)))
			break
		}
	}
	return initials.String()
}

// saveSpeakerName renames a speaker of the transcript shown: a library voice
// everywhere they were heard, a speaker who is no voice on this recording
// only. editable has trimmed name and kept it from being blank.
func (a *App) saveSpeakerName(id int, name string) {
	mediaID := a.transcript.MediaID
	go func() {
		if err := a.ASR.RenameSpeakerIn(mediaID, id, name); err != nil {
			a.update(func() { a.setError(err) })
			return
		}
		a.update(func() {
			if a.transcript.MediaID != mediaID {
				return
			}
			if a.transcript.SpeakerNames == nil {
				a.transcript.SpeakerNames = map[int]string{}
			}
			a.transcript.SpeakerNames[id] = name
		})
	}()
}

func (a *App) filteredSegments() []asr.Segment {
	q := strings.TrimSpace(strings.ToLower(a.segQuery))
	if q == "" {
		return a.segs
	}
	out := make([]asr.Segment, 0, len(a.segs))
	for _, s := range a.segs {
		if strings.Contains(strings.ToLower(s.Text), q) {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) startTranscribe(id int64) {
	lang := a.lang
	if saved, ok := a.mediaLang[id]; ok {
		lang = saved
	}
	a.startTranscribeIn(id, lang)
}

func (a *App) startTranscribeIn(id int64, lang string) {
	lang = langCode(lang)
	if a.mediaLang == nil {
		a.mediaLang = map[int64]string{}
	}
	a.mediaLang[id] = lang
	if id == a.sel {
		a.lang = lang
	}
	if _, err := a.ASR.TranscribeIn(id, lang); err != nil {
		a.setError(err)
		return
	}
	if id == a.sel {
		a.trLoaded = false
		a.refreshJob()
	}
	// The full pass replaces the live lines; keeping them would show two
	// transcripts for one recording once it lands.
	if a.provisionalID == id {
		a.provisional, a.provisionalID = nil, 0
	}
	a.reload()
}

// setLanguage says what language a media file is transcribed in, which
// translation also takes as its source.
func (a *App) setLanguage(id int64, code string) {
	code = langCode(code)
	if a.mediaLang == nil {
		a.mediaLang = map[int64]string{}
	}
	if a.mediaLangGen == nil {
		a.mediaLangGen = map[int64]int{}
	}
	a.mediaLang[id] = code
	gen := a.mediaLangGen[id] + 1
	a.mediaLangGen[id] = gen
	if id == a.sel {
		a.lang = code
	}

	if a.Jobs != nil {
		if job, has := a.Jobs.Latest(id); has && job.Running() && (job.Kind == jobs.KindTranscribe || job.Kind == jobs.KindImport) {
			if a.retranscribing == nil {
				a.retranscribing = map[int64]int{}
			}
			a.retranscribing[id] = gen
			_ = a.Jobs.Cancel(job.ID)
			go func() {
				a.Jobs.Wait(job.ID)
				a.update(func() {
					if a.retranscribing[id] == gen {
						delete(a.retranscribing, id)
					}
					if a.mediaLangGen[id] != gen {
						return
					}
					if _, exists := a.byID(id); !exists {
						return
					}
					if job.Kind == jobs.KindImport {
						opts := a.importJobs[id]
						a.startImportIn(id, opts.chain, opts.trLang, code)
						return
					}
					a.startTranscribeIn(id, code)
				})
			}()
			return
		}
	}
	m, ok := a.byID(id)
	if !ok || m.TranscriptStatus != "done" || a.ASR == nil {
		return
	}
	go func() {
		if err := a.ASR.SetLanguage(id, code); err != nil {
			a.update(func() { a.setError(err) })
		}
	}()
}

// -------------------------------------------------------------- translate

func langNames() []string {
	out := make([]string, len(langs))
	for i, l := range langs {
		out[i] = l.name
	}
	return out
}

func (a *App) loadSavedTranslation(id int64) {
	preferred, gen := a.trLang, a.transLookupGen
	go func() {
		tr, err := a.Trans.GetSaved(id, preferred)
		a.update(func() {
			if gen != a.transLookupGen || id != a.sel || a.transLang != "" || a.showTranslation {
				return
			}
			if err != nil {
				a.setError(err)
				return
			}
			if len(tr.Segments) > 0 {
				a.trans, a.transLang, a.showTranslation = tr, tr.TargetLang, true
			}
		})
	}()
}

func (a *App) loadTranslation() {
	if a.transLang == "" {
		a.transLang = a.trLang
	}
	id, lang, gen := a.sel, a.transLang, a.transLookupGen
	a.transLoading = true
	go func() {
		tr, err := a.Trans.Get(id, lang)
		a.update(func() {
			if id != a.sel || lang != a.transLang || gen != a.transLookupGen {
				return
			}
			a.transLoading = false
			if err != nil {
				a.setError(err)
				return
			}
			a.trans, a.transLang = tr, tr.TargetLang
			if a.showTranslation && len(tr.Segments) == 0 && !a.jobRunning(jobs.KindTranslate) {
				a.startTranslate(id)
			}
		})
	}()
}

func (a *App) startTranslate(id int64) {
	if _, err := a.Trans.StartTranslate(id, a.transLang); err != nil {
		a.setError(err)
	}
}

// ---------------------------------------------------------------- summary

func (a *App) modelName(model, status string) string {
	if model != "" {
		return model
	}
	if status == "error" {
		return a.tr("the last attempt failed")
	}
	return a.tr("not generated")
}

func (a *App) loadSummary() {
	id := a.sel
	a.sumLoading = true
	go func() {
		s, err := a.Sum.Get(id)
		a.update(func() {
			if id != a.sel {
				return
			}
			a.sumLoading = false
			a.sumLoaded = true
			if err != nil {
				a.setError(err)
				return
			}
			a.sum = s
		})
	}()
}

func (a *App) startSummary(id int64) {
	if _, err := a.Sum.StartGenerate(id); err != nil {
		a.setError(err)
	}
}

func (a *App) exportSummary(id int64) {
	go func() {
		_, err := a.Sum.Export(context.Background(), id)
		if err != nil {
			a.update(func() { a.setError(err) })
		}
	}()
}

// ---------------------------------------------------------------- shared

type action struct {
	label    string
	enabled  bool
	onChoose func()
}

// loadTranscript reads the transcript of the media shown.
func (a *App) loadTranscript() {
	id := a.sel
	gen := a.mediaLangGen[id]
	go func() {
		tr, err := a.ASR.Get(id)
		a.update(func() {
			if id != a.sel {
				return
			}
			a.trLoaded = true
			if err != nil {
				a.setError(err)
				return
			}
			a.transcript, a.segs = tr, tr.Segments
			if a.mediaLangGen[id] == gen && a.retranscribing[id] == 0 {
				a.lang = langCode(tr.Language)
				if tr.ID != 0 {
					delete(a.mediaLang, id)
				}
			}
		})
	}()
}
