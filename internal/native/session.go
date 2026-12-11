package native

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

// Tabs of an item page, in their indices; the bar shows Transcript then
// Summary.
const (
	tabTranscript = 0
	tabSummary    = 1
)

func (a *App) sessionPage(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	width, _ := c.Size()
	layout := layoutOf(width)
	if m.SummaryStatus == "done" && !a.sumLoaded && !a.sumLoading {
		a.loadSummary() // the chapters under the player come from it
	}
	// The player's left edge is the title's, and its top the document card's.
	inset := a.titleInset(c)
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
		a.sessionHead(c, t, m)
		if layout == "narrow" {
			ui.Column(c).Shrink(0).Padding(4, 16, 12, inset).Gap(12).Children(func() { a.playerStage(c, t, m) })
			ui.Column(c).Grow(1).MinHeight(0).BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
				a.docPanel(c, t, m)
			})
			return
		}
		panel := float32(docWidth)
		if layout == "mid" {
			panel = docWidthMid
		}
		ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Padding(docPanelTop, 24, 14, inset).Gap(14).Children(func() {
				a.playerStage(c, t, m)
				a.waveformTimeline(c, t, m)
			})
			ui.Column(c).Width(panel).Shrink(0).FillHeight().MinWidth(0).Padding(docPanelTop, toolbarRightIcon(c), 14, 0).Children(func() {
				ui.Column(c).Label(a.tr("Transcript and summary")).Fill().MinHeight(0).Radius(kit.RadiusPanel).
					Border(1, p.Separator).Background(pal(t).Cell).Clip().Children(func() { a.docPanel(c, t, m) })
			})
		})
	})
}

// docPanelTop is the room between the item page's toolbar and both the
// player and the document card, whose tops line up.
const docPanelTop = 4

// sessionHead is the item page's toolbar: the title (edited in place), and
// what to do with the file — show it, export, delete — then close.
func (a *App) sessionHead(c *ui.Context, t *ui.Theme, m library.Media) {
	a.toolbar(c, t, func() {
		a.sessionTitle(c, t, m)
	}, func() {
		kit.IconButton(c, t, iconFolderOpen, a.tr("Show the file in its folder"), func() {
			mygo.Shell.ShowItemInFolder(m.Path)
		})
		if len(a.segs) > 0 {
			kit.IconButton(c, t, iconShare, a.tr("Export"), func() { a.openExport(m) })
		}
		// Deleting under a running transcription would leave it writing to a
		// record that is gone.
		if m.TranscriptStatus != "pending" {
			del := kit.DeleteButton(c, t, iconTrash, a.tr("Delete this media from the library"), func() { a.askDelete(m.ID) })
			del.TextColor(pal(t).Red)
		}
		kit.IconButton(c, t, iconCloseCircle, a.tr("Close"), a.closeDetail)
	})
}

// sessionTitle is the media name, edited in place.
func (a *App) sessionTitle(c *ui.Context, t *ui.Theme, m library.Media) {
	a.editable(c, t, "title-"+strconv.FormatInt(m.ID, 10), a.tr("Rename"), m.Name, 15, 700, pal(t).Label,
		func(name string) { a.saveRename(m.ID, name) })
}

// playerStage presents the media with MyGo's in-window player.
func (a *App) playerStage(c *ui.Context, t *ui.Theme, m library.Media) {
	a.nativePlayerStage(c, t, m)
}

// ---------------------------------------------------------- document panel

// docPanel is the right pane of a media's page: its tabs with search, export
// and the settings menu across the top, and the chosen tab below.
func (a *App) docPanel(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	width, _ := c.Size()
	gap, pad := float32(20), float32(20)
	if layoutOf(width) == "mid" {
		gap, pad = 16, 16
	}
	ui.Column(c).Fill().MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Height(54).Shrink(0).Padding(0, 10, 0, pad).Gap(gap/2).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Children(func() {
				tabs := []int{tabTranscript, tabSummary}
				chosen := 0
				if a.tab == tabSummary {
					chosen = 1
				}
				if i := kit.Segmented(c, t, []string{a.tr("Transcript"), a.tr("Summary")}, chosen, true); i >= 0 {
					a.tab = tabs[i]
				}
			})
			// Search and export always show, disabled while there is nothing
			// for them; then the tab's model and language dropdowns.
			ui.Row(c).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() {
				a.searchButton(c, t)
				a.exportButton(c, t, m)
				if a.tab == tabSummary {
					a.summaryModelMenu(c, t)
					a.summaryLanguageMenu(c, t)
				} else {
					a.transcriptionMenu(c, t, m)
					a.translationMenu(c, t, m)
				}
			})
		})
		if a.segSearchOpen {
			ui.Row(c).FillWidth().Shrink(0).Padding(8, 12).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Background(p.Grouped).Children(func() {
				a.searchBar(c, t, a.activeSearchCount())
			})
		}
		switch a.tab {
		case tabSummary:
			a.summaryTab(c, t, m)
		default:
			a.transcriptTab(c, t, m)
		}
	})
}

// exportButton opens the export dialog, from any tab.
func (a *App) exportButton(c *ui.Context, t *ui.Theme, m library.Media) {
	label, ready := a.tr("Export the transcript"), len(a.segs) > 0
	if a.tab == tabSummary {
		label, ready = a.tr("Export the summary"), a.sum.ContentMarkdown != ""
	}
	btn := kit.IconButton(c, t, iconDownload, label, nil).Disabled(!ready)
	if !ready {
		btn.Tooltip(label + " · " + a.tr("Nothing to export yet"))
		return
	}
	if btn.Clicked() {
		if a.tab == tabSummary && len(a.segs) == 0 {
			a.exportSummary(m.ID)
			return
		}
		a.openExport(m)
		if a.tab == tabSummary {
			a.exportKind = 2
		}
	}
}

// ------------------------------------------------------------- transcript

func (a *App) transcriptTab(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	if m.TranscriptStatus == "pending" {
		if a.job.Kind == jobs.KindTranscribe {
			a.transcribingPanel(c, t, m)
			return
		}
		a.working(c, t, "Transcribing", "Recognizing the speech in this file on this computer.")
		return
	}
	if m.TranscriptStatus != "done" && a.provisionalID == m.ID && len(a.provisional) > 0 {
		a.liveTranscriptTab(c, t, m)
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
		a.emptyTab(c, t, "No transcript yet", detail,
			[]action{{"Transcribe", m.HasAudio, func() { a.startTranscribe(m.ID) }}})
		return
	}
	if !a.trLoaded {
		a.loadTranscript()
		a.working(c, t, "Loading", "Reading the transcript.")
		return
	}
	if len(a.segs) == 0 {
		a.emptyTab(c, t, "The transcript is empty",
			"No speech was recognized in this file.",
			[]action{{"Transcribe again", true, func() { a.startTranscribe(m.ID) }}})
		return
	}
	hits := a.searchHits()
	translated := map[int64]string{}
	if a.showTranslation {
		for _, seg := range a.trans.Segments {
			translated[seg.SegmentID] = seg.TranslatedText
		}
	}
	active := a.activeSegment(m)
	current := int64(-1)
	if len(hits) > 0 {
		current = hits[min(a.segHit, len(hits)-1)]
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(10, 10, 16, 10).Gap(2).Children(func() {
			for _, seg := range a.segs {
				a.transcriptRow(c.Key(seg.ID), t, m, seg, translated[seg.ID], seg.ID == active, seg.ID == current)
			}
		})
	})
	a.docFooter(c, t, func() {
		again := kit.IconButton(c, t, iconRefresh, a.tr("Transcribe again"), nil).Disabled(a.recording)
		if again.Clicked() && !a.recording {
			a.startTranscribe(m.ID)
		}
		ui.Spacer(c)
		mono(ui.Text(c, a.trf("%d lines", len(a.segs)))).FontSize(11).TextColor(p.Label3)
	})
}

// docFooter is the strip at the bottom of the document panel.
func (a *App) docFooter(c *ui.Context, t *ui.Theme, children func()) {
	ui.Row(c).FillWidth().Height(44).Shrink(0).Padding(0, 20, 0, 12).Gap(8).AlignItems(ui.Center).Children(children)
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

// transcriptRow is one line: the speaker's avatar, name and time, the text,
// and the translation under it. The line playing gets the highlighter: an
// amber-soft fill and a 3px amber bar.
func (a *App) transcriptRow(c *ui.Context, t *ui.Theme, m library.Media, seg asr.Segment, translation string, active, currentHit bool) {
	p := pal(t)
	at := fmtDuration(seg.StartMs)
	row := ui.ButtonBase(c).Label(a.tr("Seek to ")+at).Tooltip(a.tr("Seek to ")+at).FillWidth().
		Padding(9, 10, 9, 10).Radius(kit.RadiusCard).Cursor(ui.CursorPointer)
	switch {
	case active:
		row.Background(p.AccentSoft)
	case row.Hovered():
		row.Background(p.Grouped)
	}
	if currentHit || seg.ID == a.scrollToSegID {
		row.ScrollIntoView()
		if seg.ID == a.scrollToSegID {
			a.scrollToSegID = 0
		}
	}
	seek := func() {
		a.seekPlayback(m, time.Duration(seg.StartMs)*time.Millisecond)
	}
	row.Children(func() {
		a.lineContent(c, t, at, seg.Text, translation, active, currentHit, seek)
	})
	row.OnClick(seek)
}

// lineContent is a transcript line, set like a live caption: its timestamp,
// then the text and its translation.
func (a *App) lineContent(c *ui.Context, t *ui.Theme, at, text, translation string, active, current bool, seek func()) {
	p := pal(t)
	seekFromText := func(el ui.Element) {
		el.OnClick(func() {
			start, end := el.TextSelection()
			if start == end {
				seek()
			}
		})
	}
	ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(20).Children(func() {
				ink := p.Label3
				if active {
					ink = p.AccentInk
				}
				ui.Text(c, at).FontSize(11).FontFeatures("tnum").TextColor(ink)
			})
			seekFromText(a.highlightedText(c, t, text, a.subtitleSize(), p.Label, current))
			if translation != "" {
				seekFromText(ui.Text(c, translation).FontSize(max(a.subtitleSize()-0.5, 10)).TextColor(p.Label3).Selectable())
			}
		})
	})
}

// highlightedText draws text with the search query marked: amber-soft with an
// amber underline, and solid amber on the match shown.
func (a *App) highlightedText(c *ui.Context, t *ui.Theme, text string, size float32, ink ui.Color, current bool) ui.Element {
	p := pal(t)
	q := strings.TrimSpace(a.segQuery)
	if !a.segSearchOpen || q == "" {
		return ui.Text(c, text).FontSize(size).TextColor(ink).Selectable()
	}
	lower, lq := strings.ToLower(text), strings.ToLower(q)
	var spans []ui.Span
	for {
		i := strings.Index(lower, lq)
		if i < 0 {
			spans = append(spans, ui.Span{Text: text, Color: ink, Size: size})
			break
		}
		if i > 0 {
			spans = append(spans, ui.Span{Text: text[:i], Color: ink, Size: size})
		}
		hit := ui.Span{Text: text[i : i+len(lq)], Color: ink, Size: size,
			Background: p.FindSoft}
		if current {
			hit.Background, hit.Color = p.Find, ui.Hex("#1D1D1F")
		}
		spans = append(spans, hit)
		text, lower = text[i+len(lq):], lower[i+len(lq):]
		if text == "" {
			break
		}
	}
	return ui.RichText(c, spans...).Selectable()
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
func (a *App) searchButton(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ready := len(a.segs) > 0
	if a.tab == tabSummary {
		ready = a.summaryHasContent()
	}
	btn := kit.IconButton(c, t, iconSearch, a.tr("Search the subtitles"), nil).Disabled(!ready)
	if !ready {
		btn.Tooltip(a.tr("Search the subtitles") + " · " + a.tr("Nothing to search yet"))
		return
	}
	if a.segSearchOpen {
		btn.Background(p.Hover).TextColor(p.Label)
	}
	if btn.Clicked() {
		a.segSearchOpen = !a.segSearchOpen
		if !a.segSearchOpen {
			a.segQuery = ""
		}
	}
}

// searchBar is the docked search row inside the document panel: the field,
// "3 of 5", up and down through the hits, and close (Esc).
func (a *App) searchBar(c *ui.Context, t *ui.Theme, hitCount int) {
	p := pal(t)
	if a.segHit >= hitCount {
		a.segHit = 0
	}
	placeholder := a.tr("Search the transcript")
	if a.tab == tabSummary {
		placeholder = a.tr("Search the summary")
	}
	ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Height(32).Padding(0, 10).Gap(8).AlignItems(ui.Center).
			Radius(kit.RadiusButton).Border(1, p.Accent).
			Background(p.Window).Children(func() {
			ui.Icon(c, iconSearch).FontSize(16).TextColor(p.Label3).Shrink(0)
			field := ui.TextInputBase(c, &a.segQuery).Label(a.tr("Search the subtitles")).
				Placeholder(placeholder).PlaceholderColor(p.Label3).
				Grow(1).MinWidth(0).FontSize(13).TextColor(p.Label).AutoFocus()
			if field.Changed() {
				a.segHit = 0
			}
			if field.Shortcut(0, ui.KeyEscape) {
				a.segSearchOpen, a.segQuery = false, ""
			}
			if field.Submitted() && hitCount > 0 {
				a.segHit = (a.segHit + 1) % hitCount
			}
			if strings.TrimSpace(a.segQuery) != "" {
				count := a.trf("%d of %d", min(a.segHit+1, hitCount), hitCount)
				if hitCount == 0 {
					count = a.tr("No matches")
				}
				mono(ui.Text(c, count)).FontSize(12).TextColor(p.Label3).SingleLine().Shrink(0)
			}
		})
		kit.IconButton(c, t, iconArrowUp, a.tr("Previous match"), func() {
			if hitCount > 0 {
				a.segHit = (a.segHit + hitCount - 1) % hitCount
			}
		})
		kit.IconButton(c, t, iconArrowDown, a.tr("Next match"), func() {
			if hitCount > 0 {
				a.segHit = (a.segHit + 1) % hitCount
			}
		})
		kit.IconButton(c, t, iconClose, a.tr("Close search"), func() {
			a.segSearchOpen, a.segQuery = false, ""
		})
	})
}

// transcriptSearchButton is kept for the live pane: the magnifier that opens
// the search field.
func (a *App) transcriptSearchButton(c *ui.Context, t *ui.Theme) {
	kit.IconButton(c, t, iconSearch, a.tr("Search the subtitles"), func() {
		a.segSearchOpen = !a.segSearchOpen
		if !a.segSearchOpen {
			a.segQuery = ""
		}
	})
}

// ---------------------------------------------------------------- summary

func (a *App) summaryTab(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	if m.TranscriptStatus != "done" {
		a.emptyTab(c, t, "A transcript comes first", "",
			[]action{{"Go to Transcript", true, func() { a.tab = tabTranscript }}})
		return
	}
	if m.SummaryStatus == "pending" || a.jobRunning(jobs.KindSummarize) {
		a.working(c, t, "Summarizing", "Asking the AI model for the overview, key points and chapters.")
		return
	}
	if !a.sumLoaded {
		if !a.sumLoading {
			a.loadSummary()
		}
		a.working(c, t, "Loading", "Reading the summary.")
		return
	}
	if a.sum.ContentMarkdown == "" {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		// An AI provider writes the summary: without one, the way to choose
		// it takes Generate's place.
		if _, ok := a.summaryProvider(); !ok {
			a.emptyTab(c, t, "No summary yet", "",
				[]action{{"Choose an AI provider", true, func() {
					a.settingsTab = tabTranslate
					a.openSettings()
				}}})
			return
		}
		a.emptyTab(c, t, "No summary yet",
			"Generate an overview, key points, action items, chapters and highlights from the transcript.",
			[]action{{"Generate", true, func() { a.startSummary(m.ID) }}})
		return
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(16, 20, 20, 20).Gap(18).Children(func() {
			if a.sum.Overview != "" {
				ui.Column(c).Gap(8).Children(func() {
					kit.Label(c, t, a.tr("Overview"))
					a.highlightedText(c, t, a.sum.Overview, 13, p.Label, false)
				})
			}
			if len(a.sum.KeyPoints) > 0 {
				ui.Column(c).Gap(8).Children(func() {
					kit.Label(c, t, a.tr("Key points"))
					for i, point := range a.sum.KeyPoints {
						ui.Row(c.Key(i)).Gap(10).AlignItems(ui.Start).Children(func() {
							mono(ui.Text(c, fmt.Sprintf("%02d", i+1))).FontSize(11).TextColor(p.Label3).Padding(2, 0, 0, 0).Shrink(0)
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								a.highlightedText(c, t, point, 13, p.Label, false)
							})
						})
					}
				})
			}
			if len(a.sum.ActionItems) > 0 {
				ui.Column(c).Gap(0).Children(func() {
					ui.Row(c).Padding(0, 0, 8, 0).Children(func() {
						kit.Label(c, t, a.tr("Action items")).Grow(1)
						mono(ui.Text(c, fmt.Sprintf("%d", len(a.sum.ActionItems)))).FontSize(11).TextColor(p.Label3)
					})
					for i, item := range a.sum.ActionItems {
						ui.Row(c.Key(i)).FillWidth().Padding(8, 0).Gap(10).AlignItems(ui.Center).
							BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).Children(func() {
							ui.Box(c).Size(16, 16).Radius(4).Border(1, p.Separator2).Shrink(0)
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								a.highlightedText(c, t, item, 13, p.Label, false)
							})
						})
					}
				})
			}
			if len(a.sum.Chapters) > 0 {
				ui.Column(c).Gap(2).Children(func() {
					kit.Label(c, t, a.tr("Chapters"))
					for i, ch := range a.sum.Chapters {
						a.timedRow(c.Key(i), t, m, ch.StartMs, ch.Title, ch.Summary)
					}
				})
			}
			if len(a.sum.Highlights) > 0 {
				ui.Column(c).Gap(8).Children(func() {
					kit.Label(c, t, a.tr("Highlights"))
					for i, h := range a.sum.Highlights {
						a.highlight(c.Key(i), t, m, h.StartMs, h.Note)
					}
				})
			}
		})
	})
	a.docFooter(c, t, func() {
		kit.IconButton(c, t, iconRefresh, a.tr("Generate again"), func() {
			a.startSummary(m.ID)
		})
		ui.Spacer(c)
		kit.IconButton(c, t, iconCopy, a.tr("Copy the summary"), func() {
			mygo.Clipboard.WriteText(a.sum.ContentMarkdown)
		})
	})
}

// numbered is a key point: its mono number and the text.
func numbered(c *ui.Context, t *ui.Theme, n, text string) {
	p := pal(t)
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		mono(ui.Text(c, n)).FontSize(11).TextColor(p.Label3).Padding(2, 0, 0, 0).Shrink(0)
		ui.Text(c, text).FontSize(13).TextColor(p.Label).Grow(1).Selectable()
	})
}

// timedRow is a chapter: its start, which seeks the player there, beside its
// title and what it covers.
func (a *App) timedRow(c *ui.Context, t *ui.Theme, m library.Media, at int64, title, detail string) {
	p := pal(t)
	clock := fmtDuration(at)
	row := ui.ButtonBase(c).Label(a.tr("Seek to ")+clock).Tooltip(a.tr("Seek to ")+clock).FillWidth().
		Padding(6, 8).Radius(kit.RadiusControl).Justify(ui.Start).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(p.Grouped)
	}
	row.Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			mono(ui.Text(c, clock)).FontSize(12).TextColor(p.AccentInk).Width(44).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(13).TextColor(p.Label)
				if detail != "" {
					ui.Text(c, detail).FontSize(12).TextColor(p.Label3)
				}
			})
		})
	})
	if row.Clicked() {
		a.seekPlayback(m, time.Duration(at)*time.Millisecond)
	}
}

// highlight is a key moment as a quote in the highlighter, its time under it
// seeking there.
func (a *App) highlight(c *ui.Context, t *ui.Theme, m library.Media, at int64, note string) {
	p := pal(t)
	clock := fmtDuration(at)
	quote := ui.ButtonBase(c).Label(a.tr("Seek to ")+clock).Tooltip(a.tr("Seek to ")+clock).FillWidth().
		Padding(12, 14).Radius(0, kit.RadiusControl, kit.RadiusControl, 0).BorderWidth(0, 0, 0, 3).
		BorderColor(p.Accent).Background(p.AccentSoft).Justify(ui.Start).Cursor(ui.CursorPointer)
	quote.Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			ui.Text(c, "“"+note+"”").FontSize(13).TextColor(p.Label).Selectable()
			mono(ui.Text(c, clock)).FontSize(12).TextColor(p.AccentInk)
		})
	})
	if quote.Clicked() {
		a.seekPlayback(m, time.Duration(at)*time.Millisecond)
	}
}

// ---------------------------------------------------------------- shared

// emptyTab says why a tab has nothing, and offers what would fill it.
func (a *App) emptyTab(c *ui.Context, t *ui.Theme, title, detail string, actions []action) {
	p := pal(t)
	ui.Column(c).Grow(1).FillWidth().Center().Padding(24).Gap(8).Children(func() {
		ui.Text(c, a.tr(title)).FontSize(15).FontWeight(600).TextColor(p.Label).TextAlign(ui.Center)
		if detail != "" {
			ui.Text(c, a.tr(detail)).FontSize(13).TextColor(p.Label3).MaxWidth(340).TextAlign(ui.Center)
		}
		ui.Row(c).Gap(8).Padding(6, 0, 0, 0).Children(func() {
			for _, act := range actions {
				if !act.enabled {
					continue
				}
				if kit.Button(c, t, kit.Primary, nil, a.tr(act.label), false).Clicked() {
					act.onChoose()
				}
			}
		})
	})
}

// working shows what a long job is doing, how far it has come, and how to
// stop it.
func (a *App) working(c *ui.Context, t *ui.Theme, title, detail string) {
	p := pal(t)
	ui.Column(c).Grow(1).FillWidth().Center().Padding(24).Gap(8).Children(func() {
		spinner(c, t, a.tr(title), 20)
		ui.Text(c, a.tr(title)+"…").FontSize(13).FontWeight(500).TextColor(p.Label)
		ui.Text(c, a.tr(detail)).FontSize(13).TextColor(p.Label3).MaxWidth(340).TextAlign(ui.Center)
		if !a.job.Running() {
			return
		}
		value := a.job.Progress
		if value <= 0 {
			value = -1
		}
		progressBar(c, t, value, 240)
		if kit.Button(c, t, kit.Secondary, nil, a.tr("Cancel"), false).Label(a.tr("Stop this job")).Clicked() {
			a.cancelJob()
		}
	})
}

// progressBar is the 6px amber bar of a job; a negative value is a bar of
// unknown length.
func progressBar(c *ui.Context, t *ui.Theme, value float64, width float32) {
	p := pal(t)
	if value < 0 {
		ui.Progress(c, -1).Width(width)
		return
	}
	bar := ui.Box(c).Height(6).Radius(3).Background(p.Hover)
	if width > 0 {
		bar.Width(width)
	} else {
		bar.FillWidth()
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
