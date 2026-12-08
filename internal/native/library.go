package native

import (
	"context"
	"errors"
	"image"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

// libraryPage is the library: its title and import, the search and the
// list/grid switch, the filter chips, then the media grouped by day.
func (a *App) libraryPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	width, _ := c.Size()
	narrow := layoutOf(width) == "narrow"
	firstRun := len(a.media) == 0 && strings.TrimSpace(a.query) == "" && a.filter == filterAll && !a.recording
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
		if firstRun {
			a.toolbar(c, t, nil, nil)
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Padding(64, 24, 24, 24).Children(func() { a.emptyLibrary(c, t) })
			})
			return
		}
		// The search is the page's head, the list/grid switch and Import beside
		// it; the count stands at the far right.
		a.toolbar(c, t, func() {
			if !narrow {
				ui.Row(c).Grow(1).MinWidth(0).MaxWidth(420).Children(func() { a.librarySearch(c, t) })
				a.viewSwitch(c, t)
				if kit.IconButton(c, t, iconImport, a.tr("Add a media file to the library"), nil).Disabled(a.recording).Clicked() && !a.recording {
					a.importFiles()
				}
			}
		}, func() {
			if !narrow {
				ui.Text(c, a.itemCount()).FontSize(13).TextColor(p.Label3).SingleLine()
				return
			}
			if kit.IconButton(c, t, iconImport, a.tr("Import"), nil).Disabled(a.recording).Clicked() && !a.recording {
				a.importFiles()
			}
		})
		if narrow {
			ui.Column(c).FillWidth().Shrink(0).Padding(4, 16, 8, 16).Gap(8).Children(func() {
				a.librarySearch(c, t)
				ui.Row(c).FillWidth().Gap(6).ClipX().Children(func() {
					for _, f := range []struct{ label, filter string }{
						{"All", filterAll}, {"Recordings", filterRecordings}, {"Imports", filterImports},
						{"Has summary", filterSummary}, {"Failed", filterAttention},
					} {
						if kit.FilterChip(c.Key(f.filter), t, a.tr(f.label), a.filter == f.filter).Clicked() {
							a.filter = f.filter
						}
					}
				})
			})
		}
		a.libraryList(c, t)
	})
}

// librarySearch is the search field over titles and transcripts, with its
// shortcut.
func (a *App) librarySearch(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).Grow(1).MinWidth(0).Height(32).Padding(0, 6, 0, 10).Gap(7).AlignItems(ui.Center).
		Radius(kit.RadiusButton).Background(p.Fill).Border(1, p.Separator).Children(func() {
		ui.Icon(c, iconSearch).FontSize(15).TextColor(p.Label3).Shrink(0)
		field := ui.TextInputBase(c, &a.query).Label(a.tr("Search the library")).
			Placeholder(a.tr("Search")).PlaceholderColor(p.Label3).
			Grow(1).MinWidth(0).FontSize(13).TextColor(p.Label)
		if field.Changed() {
			a.reload()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyK) {
			field.Focus()
		}
		if field.Shortcut(0, ui.KeyEscape) && a.query != "" {
			a.query = ""
			a.reload()
		}
		ui.Row(c).Gap(3).Children(func() {
			kit.Kbd(c, t, "Ctrl K")
		})
	})
}

// viewSwitch is the list/grid segmented pair.
func (a *App) viewSwitch(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).Height(30).Padding(2).Gap(2).Radius(kit.RadiusControl).
		Background(p.Fill).Shrink(0).Children(func() {
		for _, v := range []struct {
			icon  *ui.SVG
			label string
			grid  bool
		}{{iconList, "List view", false}, {iconGrid, "Grid view", true}} {
			on := a.libraryGridView == v.grid
			btn := kit.ButtonShell(c.Key(v.label), a.tr(v.label)).Size(32, 26).TextColor(p.Label2)
			if on {
				btn.Background(p.Cell).TextColor(p.Label)
				kit.Raised(btn)
			} else if btn.Hovered() {
				btn.TextColor(p.Label)
			}
			btn.Children(func() { ui.Icon(c, v.icon).FontSize(16) })
			if btn.Clicked() {
				a.libraryGridView = v.grid
			}
		}
	})
}

// libraryList lists media grouped by day, as a dense grid of thumbnails or as
// rows, and any recording files no record holds.
func (a *App) libraryList(c *ui.Context, t *ui.Theme) {
	items := a.visibleMedia()
	width, _ := c.Size()
	if a.sidebarVisible(layoutOf(width)) {
		width -= sidebarWidth
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(2, 16, 20, 16).Gap(2).Children(func() {
			if len(items) == 0 && !a.recording {
				a.emptyLibrary(c, t)
				return
			}
			group, now := "", time.Now()
			if a.recording {
				group = a.dayGroup(now, now)
				a.groupHead(c, t, group)
				a.recordingRow(c, t)
			}
			if !a.libraryGridView {
				for _, m := range items {
					if g := a.dayGroup(now, m.CreatedAt); g != group {
						group = g
						a.groupHead(c.Key("group-"+g), t, g)
					}
					a.mediaRow(c, t, m)
				}
			} else {
				cols, cardW := gridColumns(width - 24)
				var day []library.Media
				flush := func() {
					for i := 0; i < len(day); i += cols {
						row := day[i:min(i+cols, len(day))]
						ui.Row(c.Key("row-"+group+strconv.Itoa(i))).FillWidth().Gap(gridGap).Padding(0, 0, gridGap, 0).
							Children(func() {
								for _, m := range row {
									a.mediaCard(c, t, m, cardW)
								}
							})
					}
					day = day[:0]
				}
				for _, m := range items {
					if g := a.dayGroup(now, m.CreatedAt); g != group {
						flush()
						group = g
						a.groupHead(c.Key("group-"+g), t, g)
					}
					day = append(day, m)
				}
				flush()
			}
			if len(a.orphans) > 0 {
				a.orphanNotice(c, t)
			}
		})
	})
}

func (a *App) groupHead(c *ui.Context, t *ui.Theme, group string) {
	ui.Row(c).Padding(12, 2, 8, 2).Children(func() {
		ui.Text(c, a.groupLabel(group)).FontSize(12).FontWeight(600).TextColor(pal(t).Label3)
	})
}

// recordingRow is the red-tinted row of the recording under way, on top of
// the list.
func (a *App) recordingRow(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).FillWidth().Padding(8, 12).Gap(14).Radius(kit.RadiusCard).Background(p.RedSoft).
		AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(96).Height(54).Shrink(0).Radius(kit.RadiusControl + 2).Background(p.Media).
			Center().Children(func() {
			ui.Box(c).Size(12, 12).Radius(6).Background(p.Red)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, a.tr("Recording now…")).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine()
			mono(ui.Text(c, fmtClock(a.recordingElapsed().Milliseconds())+" · "+a.sourceName())).
				FontSize(12).TextColor(p.RedInk).SingleLine()
			if n := len(a.late); n > 0 {
				ui.Text(c, a.late[n-1].text).FontSize(12).TextColor(p.Label2).SingleLine()
			}
		})
	})
}

// emptyLibrary says the library is empty, or that nothing matched, and offers
// the two ways to fill it: record, or import.
func (a *App) emptyLibrary(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	searching := strings.TrimSpace(a.query) != ""
	ui.Column(c).FillWidth().Padding(40, 24).AlignItems(ui.Center).Gap(10).Children(func() {
		if searching || a.filter != filterAll || len(a.media) > 0 {
			ui.Icon(c, iconSearch).FontSize(28).TextColor(p.Label4)
			title := a.tr("Nothing in this view yet")
			if searching {
				title = a.trf("No results for “%s”", strings.TrimSpace(a.query))
			}
			ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(p.Label)
			ui.Text(c, a.tr("Try a different search.")).FontSize(13).TextColor(p.Label3).TextAlign(ui.Center)
			return
		}
		emptyIllustration(c, t)
		ui.Text(c, a.tr("Record your first screen")).FontSize(20).FontWeight(600).LetterSpacing(-0.3).
			TextColor(p.Label).Padding(8, 0, 0, 0)
		ui.Text(c, a.tr("Ottr saves the video and writes the transcript on this computer. Nothing leaves it unless you ask for a translation or a summary.")).
			FontSize(13).TextColor(p.Label2).TextAlign(ui.Center).MaxWidth(400)
		model := "SenseVoice"
		if d := a.details.model; d != "" {
			model = shortModel(d)
		}
		ui.Row(c).Gap(12).Padding(16, 0).AlignItems(ui.Stretch).Children(func() {
			for i, step := range []struct{ title, detail string }{
				{a.tr("Record or import"), a.tr("Pick a screen on the right, or bring in a video you already have.")},
				{a.tr("Transcribe offline"), a.trf("%s turns speech into text, with speakers, on your CPU.", model)},
				{a.tr("Read and search"), a.trf("Jump to any line, translate into %s, and get action items.", langName("zh"))},
			} {
				ui.Column(c.Key(i)).Width(184).Padding(14).Gap(6).Radius(kit.RadiusCard).Border(1, p.Separator).
					Background(p.Window).Children(func() {
					ui.Column(c).Size(20, 20).Radius(kit.RadiusControl).Center().Background(p.AccentSoft).Children(func() {
						mono(ui.Text(c, itoa(int64(i+1)))).FontSize(11).FontWeight(600).TextColor(p.AccentInk)
					})
					ui.Text(c, step.title).FontSize(13).FontWeight(600).TextColor(p.Label).Padding(4, 0, 0, 0)
					ui.Text(c, step.detail).FontSize(12).TextColor(p.Label3)
				})
			}
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if kit.Button(c, t, kit.Secondary, iconImport, a.tr("Import media"), false).Disabled(a.recording).Clicked() && !a.recording {
				a.importFiles()
			}
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				for _, key := range []string{"Ctrl", "Shift", "R"} {
					kit.Kbd(c, t, key)
				}
				ui.Text(c, a.tr("starts recording from anywhere")).FontSize(12).TextColor(p.Label3).Padding(0, 0, 0, 4)
			})
		})
		if width, _ := c.Size(); layoutOf(width) != "wide" {
			start := kit.Button(c, t, kit.Primary, nil, a.tr("Start recording"), false).Disabled(a.busy || a.sourceID == "")
			if start.Clicked() && !a.busy && a.sourceID != "" {
				a.startRecording()
			}
		}
	})
}

// emptyIllustration is a screen with a transcript card beside it, its active
// line in the highlighter: what Ottr makes of a recording.
func emptyIllustration(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).Gap(0).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Size(200, 124).Radius(kit.RadiusCard).Background(p.Media).Padding(12).Children(func() {
			ui.Column(c).Fill().Radius(4).Background(ui.Hex("#FFFFFF")).Padding(10).Gap(7).Children(func() {
				for i, w := range []float32{70, 120, 100, 110} {
					bar := ui.Box(c.Key(i)).Size(w, 5).Radius(2).Background(ui.Hex("#D5DAE0"))
					if i == 0 {
						bar.Background(ui.Hex("#9AA3AE"))
					}
				}
			})
		})
		ui.Column(c).Width(150).Padding(10).Gap(8).Radius(kit.RadiusCard).Border(1, p.Separator).
			Background(p.Window).Margin(0, 0, 0, -24).Children(func() {
			for i := 0; i < 3; i++ {
				row := ui.Row(c.Key(i)).Gap(6).Padding(4).Radius(4).AlignItems(ui.Center)
				if i == 1 {
					row.Background(p.AccentSoft).BorderWidth(0, 0, 0, 2).BorderColor(p.Accent)
				}
				row.Children(func() {
					ui.Box(c).Size(12, 12).Radius(6).Background(kit.SpeakerColors[i])
					ui.Column(c).Gap(3).Children(func() {
						ui.Box(c).Size(80, 4).Radius(2).Background(p.Separator2)
						ui.Box(c).Size(56, 4).Radius(2).Background(p.Separator)
					})
				})
			}
		})
	})
}

// mediaRow is one item of the library list: a thumbnail with its duration,
// the title, what it is, its first line, and what has been made of it.
func (a *App) mediaRow(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	id := m.ID
	card := ui.ButtonBase(c.Key(id)).Label(m.Name).FillWidth().MinHeight(80).Padding(8, 10).Gap(14).
		Radius(kit.RadiusCard).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
	hovered := card.Hovered()
	if id == a.sel || hovered {
		card.Background(p.Hover)
	}
	a.ensureRowFacts(m)
	facts := a.rowFacts[m.ID]
	card.Children(func() {
		ui.Column(c).Width(112).Shrink(0).Children(func() { a.mediaThumb(c, t, m) })
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, m.Name).FontSize(13).FontWeight(600).TextColor(p.Label).SingleLine().
					Grow(1).MinWidth(0)
				ui.Row(c).Gap(4).Shrink(0).Children(func() { a.statusChips(c, t, m) })
				// More actions sits on the chips' line, level with them: 32px to
				// hit, but only their 20px in the row, so the row keeps its height.
				more := kit.IconButton(c, t, iconMoreH, a.tr("More actions"), nil).Margin(-6, 0)
				more.Menu(a.mediaMenuItems(m))
				if !hovered && id != a.sel {
					more.Opacity(0.6)
				}
			})
			meta := a.cardSubtitle(m)
			if facts.speakers > 0 {
				meta += " · " + a.speakersText(facts.speakers)
			}
			ui.Text(c, meta).FontSize(12).TextColor(p.Label3).SingleLine()
			switch {
			case m.TranscriptStatus == "error":
				note := a.tr("Transcription failed")
				if at, ok := stoppedAt(a.lastJobs[m.ID], m); ok {
					note += " · " + a.trf("transcript stopped at %s", fmtDuration(at))
				}
				ui.Text(c, note).FontSize(12).TextColor(p.Label2).SingleLine()
			case m.TranscriptStatus == "pending":
				ui.Text(c, a.tr("Transcribing on this computer…")).FontSize(12).TextColor(p.Label3).SingleLine()
			case m.Source == "screenshot":
				ui.Text(c, a.tr("Still image, no transcript.")).FontSize(12).TextColor(p.Label3).SingleLine()
			case facts.line != "":
				ui.Text(c, facts.line).FontSize(12).TextColor(p.Label2).SingleLine()
			}
		})
	})
	if card.Clicked() {
		if m.TranscriptStatus == "error" {
			if job, ok := a.lastJobs[m.ID]; ok && job.Kind == jobs.KindTranscribe {
				a.openDetail(id)
				a.failedJob, a.failedOpen = job, true
				return
			}
		}
		a.openDetail(id)
	}
	a.mediaMenu(card, m)
}

func (a *App) speakersText(n int) string {
	if n == 1 {
		return a.tr("1 speaker")
	}
	return a.trf("%d speakers", n)
}

// statusChips say what has been made of a media: Transcribed, Summary,
// Failed, PNG.
func (a *App) statusChips(c *ui.Context, t *ui.Theme, m library.Media) {
	if m.Source == "screenshot" {
		kit.Chip(c, t, kit.ChipNeutral, "PNG")
		return
	}
	switch m.TranscriptStatus {
	case "done":
		kit.Chip(c, t, kit.ChipOK, a.tr("Transcribed"))
	case "pending":
		kit.Chip(c, t, kit.ChipAccent, a.tr("Transcribing"))
	case "error":
		kit.Chip(c, t, kit.ChipBad, a.tr("Failed"))
	}
	if m.SummaryStatus == "done" {
		kit.Chip(c, t, kit.ChipAI, a.tr("Summary"))
	}
}

// mediaCard is one tile of the grid: the thumbnail filling it, what has been
// made of the media as small badges on top, the duration, and the title on a
// dark strip at the bottom.
func (a *App) mediaCard(c *ui.Context, t *ui.Theme, m library.Media, width float32) {
	p := pal(t)
	card := ui.ButtonBase(c.Key(m.ID)).Label(m.Name).Width(width).Shrink(0).AspectRatio(16.0 / 10.0).
		Radius(kit.RadiusControl).Clip().Background(p.Media).Cursor(ui.CursorPointer)
	switch {
	case m.ID == a.sel:
		card.Border(2, p.Accent)
	case m.TranscriptStatus == "error":
		card.Border(1, p.RedSoft)
	case card.Hovered():
		card.Border(1, p.Separator2)
	}
	card.Children(func() {
		if picture := a.thumbs[m.ID]; picture != nil {
			ui.Image(c, picture).Fit(ui.Cover).Grow(1)
		} else {
			icon := iconPlay
			switch {
			case m.Source == "screenshot":
				icon = iconImage
			case !m.HasVideo:
				icon = iconWaveform
			}
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Icon(c, icon).FontSize(22).TextColor(p.Label3)
			})
		}
		ui.Row(c).Attach(ui.AnchorTopLeft, ui.AnchorTopLeft).Top(6).Left(6).Gap(3).Children(func() {
			badge := func(icon *ui.SVG, ink ui.Color, label string) {
				ui.Column(c).Size(20, 20).Radius(6).Center().Background(ui.RGBA(0, 0, 0, 0.6)).Tooltip(label).
					Children(func() { ui.Icon(c, icon).FontSize(12).TextColor(ink) })
			}
			switch m.TranscriptStatus {
			case "done":
				badge(iconType, p.Sage, a.tr("Transcribed"))
			case "pending":
				badge(iconWaveform, p.Sky, a.tr("Transcribing"))
			case "error":
				badge(iconAlertTriangle, p.Coral, a.tr("Failed"))
			}
			if m.SummaryStatus == "done" {
				badge(iconSparkles, p.Lav, a.tr("Summary"))
			}
		})
		if m.DurationMs > 0 {
			ui.Row(c).Attach(ui.AnchorTopRight, ui.AnchorTopRight).Top(6).Right(6).Height(18).Padding(0, 5).
				Radius(5).Background(ui.RGBA(0, 0, 0, 0.6)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmtDuration(m.DurationMs)).FontSize(11).FontWeight(600).FontFeatures("tnum").
					TextColor(onMedia())
			})
		}
		ui.Row(c).Attach(ui.AnchorBottomLeft, ui.AnchorBottomLeft).Bottom(0).Left(0).Width(width).
			Padding(5, 8).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
			ui.Text(c, m.Name).FontSize(12).FontWeight(500).TextColor(onMedia()).SingleLine().MinWidth(0)
		})
	})
	if card.Clicked() {
		a.openDetail(m.ID)
	}
	a.mediaMenu(card, m)
}

// mediaThumb shows a decoded video poster or screenshot on the media ground,
// with a source glyph while it loads or when the file cannot be decoded, and
// the duration in a mono badge.
func (a *App) mediaThumb(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	thumb := ui.Column(c).FillWidth().AspectRatio(16.0 / 9.0).Radius(kit.RadiusControl + 2).Clip().
		Background(p.Media)
	thumb.Children(func() {
		if picture := a.thumbs[m.ID]; picture != nil {
			ui.Image(c, picture).Fit(ui.Cover).Grow(1)
		} else {
			icon := iconPlay
			switch {
			case m.Source == "screenshot":
				icon = iconImage
			case !m.HasVideo:
				icon = iconWaveform
			}
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Icon(c, icon).FontSize(20).TextColor(onMedia()).Opacity(0.7)
			})
		}
		label := ""
		switch {
		case m.TranscriptStatus == "pending" || m.SummaryStatus == "pending":
			label = a.tr("Working…")
		case m.DurationMs > 0:
			label = fmtDuration(m.DurationMs)
		}
		if label != "" {
			ui.Row(c).Attach(ui.AnchorBottomRight, ui.AnchorBottomRight).Right(5).Bottom(5).
				Padding(1, 5).Radius(4).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
				mono(ui.Text(c, label)).FontSize(11).TextColor(onMedia()).SingleLine()
			})
		}
	})
}

// orphanNotice says that recordings on disk are not in the library, and offers
// the two things to do about it: add them back, or delete them.
func (a *App) orphanNotice(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).FillWidth().Padding(10, 14).Gap(10).Radius(kit.RadiusCard).Border(1, p.AccentLine).
		Background(p.AccentSoft).AlignItems(ui.Center).Margin(12, 0, 0, 0).Children(func() {
		n := len(a.orphans)
		said := a.trf("%d recording files are not in the library.", n)
		if n == 1 {
			said = a.tr("1 recording file is not in the library.")
		}
		ui.Icon(c, iconAlertTriangle).FontSize(16).TextColor(p.AccentInk).Shrink(0)
		ui.Text(c, said).FontSize(13).TextColor(p.Label).Grow(1).MinWidth(0)
		if kit.Button(c, t, kit.Secondary, nil, a.tr("Add back"), false).Tooltip(a.tr("Add these files to the library again")).Clicked() {
			a.addOrphans()
		}
		if kit.Button(c, t, kit.Ghost, nil, a.tr("Delete files…"), false).Tooltip(a.tr("Delete these files from disk")).Clicked() {
			a.confirmOrphans = true
		}
	})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// detail reports whether one media's page is shown instead of the grid.
func (a *App) detail() bool { return a.sel != 0 }

// iconButton is a button showing only an icon, named by label for assistive
// technology and by its tooltip for the pointer.
func (a *App) iconButton(c *ui.Context, t *ui.Theme, icon *ui.SVG, label string, onClick func()) {
	kit.IconButton(c, t, icon, a.tr(label), onClick)
}

// loadAudioDevices selects the default speaker and keeps the microphone off.
// shortcut: endpoints load at startup; add WASAPI notifications for hot-plug refresh.
func (a *App) loadAudioDevices() {
	go func() {
		speakers, microphones, err := a.Rec.AudioDevices()
		a.update(func() {
			a.speakers, a.microphones = speakers, microphones
			if len(speakers) > 0 {
				a.speaker = speakers[0]
			}
			if err != nil {
				a.setError(err)
			}
		})
	}()
}

func (a *App) sourceMode() string {
	for _, source := range a.sources {
		if source.ID == a.sourceID && source.Kind == "window" {
			return "window"
		}
	}
	return "screen"
}

// displaySource is the chosen display, or the first available one.
func (a *App) displaySource() capture.Source {
	for _, source := range a.sources {
		if source.ID == a.sourceID && (source.Kind == "display" || source.Kind == "screen") {
			return source
		}
	}
	if displays := a.sourcesOfKind("display"); len(displays) > 0 {
		return displays[0]
	}
	if screens := a.sourcesOfKind("screen"); len(screens) > 0 {
		return screens[0]
	}
	return capture.Source{}
}

// windowSource is the chosen window, or the first available one.
func (a *App) windowSource() capture.Source {
	for _, source := range a.sources {
		if source.ID == a.sourceID && source.Kind == "window" {
			return source
		}
	}
	if windows := a.sourcesOfKind("window"); len(windows) > 0 {
		return windows[0]
	}
	return capture.Source{}
}

func (a *App) mediaMenu(card ui.Element, m library.Media) {
	card.ContextMenu(a.mediaMenuItems(m))
}

// mediaMenuItems are what a library item offers, from its context menu and
// from its ⋯ button.
func (a *App) mediaMenuItems(m library.Media) func(mn *ui.Menu) {
	return func(mn *ui.Menu) {
		if mn.Item(a.tr("Transcript")).Chosen() {
			a.openDetail(m.ID)
			a.tab = 0
		}
		if mn.Item(a.tr("Translate")).Chosen() {
			a.openDetail(m.ID)
			a.tab = 0
			if current, ok := a.current(); ok {
				a.setTranslationVisible(current, true)
			}
		}
		if mn.Item(a.tr("Summary")).Chosen() {
			a.openDetail(m.ID)
			a.tab = 1
		}
		mn.Separator()
		if mn.Item(a.tr("Show the file")).Chosen() {
			mygo.Shell.ShowItemInFolder(m.Path)
		}
		if mn.Item(a.tr("Delete…")).Chosen() {
			a.askDelete(m.ID)
		}
	}
}

// cardSubtitle is the line under a card's name: what it is and when it was
// made.
func (a *App) cardSubtitle(m library.Media) string {
	switch m.Source {
	case "screenshot":
		return a.trf("Screenshot · %s", a.dateTime(m.CreatedAt))
	case "import":
		return a.trf("Imported · %s", a.dateTime(m.CreatedAt))
	}
	return a.trf("Recorded · %s", a.dateTime(m.CreatedAt))
}

// sourcesOfKind returns the sources of one kind, in the order the platform
// listed them.
func (a *App) sourcesOfKind(kind string) []capture.Source {
	var list []capture.Source
	for _, s := range a.sources {
		if s.Kind == kind {
			list = append(list, s)
		}
	}
	return list
}

// sourceName is the label of the source chosen, or the kind when it is gone.
func (a *App) sourceName() string {
	for _, s := range a.sources {
		if s.ID == a.sourceID {
			return s.Name
		}
	}
	return a.tr("Window")
}

// sourceDetail is the size the platform reports for the source chosen.
func (a *App) sourceDetail() string {
	for _, s := range a.sources {
		if s.ID == a.sourceID {
			return s.Detail
		}
	}
	return ""
}

// chooseSource makes one source the one recorded, and shows it.
func (a *App) chooseSource(id string) {
	a.sourceID = id
	a.source = a.sourceName()
	a.showPreview()
}

func (a *App) hasSource(id string) bool {
	for _, s := range a.sources {
		if s.ID == id {
			return true
		}
	}
	return false
}

// pickSource chooses a display when one is available, else the first source.
func (a *App) pickSource() {
	if len(a.sources) == 0 {
		a.sourceID = ""
		return
	}
	if display := a.displaySource(); display.ID != "" {
		a.chooseSource(display.ID)
		return
	}
	a.chooseSource(a.sources[0].ID)
}

func (a *App) startRecording() {
	a.stopAudioMonitors()
	a.stopSubtitles() // one listener at a time: the recording takes the sound
	a.subtitlesOpen = false
	a.recorderOpen = true
	if a.busy || a.recording {
		return
	}
	a.closePlayback()
	a.busy = true
	a.closeDetail() // the live recording shows in this window
	if a.Preview != nil {
		a.Preview.Stop() // the recording draws its own preview
	}
	cfg := capture.Config{
		SourceID: a.sourceID, SystemAudio: a.speaker.ID != "", Mic: a.microphone.ID != "",
		SpeakerID: a.speaker.ID, MicrophoneID: a.microphone.ID,
		SkipLive: !a.captionsOpen || a.liveOff,
		Levels:   a.recordingLevels(),
	}
	go func() {
		err := a.Rec.Start(cfg)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.setError(err)
				a.stopAudioMonitors() // the monitors take the histories back
				a.showPreview()
				return
			}
			st := a.Rec.State()
			a.recording, a.startedAt = st.Recording, st.StartedAt
			a.late, a.preview = nil, nil
			a.liveFollowDetached = false
			a.liveScroll.Y = 0
			a.resetLiveTranslation()
			a.err = ""
		})
	}()
}

// stopRecording ends the recording; discard deletes the file it made.
func (a *App) stopRecording(discard bool) {
	if a.busy {
		return
	}
	a.busy = true
	go func() {
		m, err := a.Rec.Stop()
		a.update(func() {
			a.busy = false
			lines := a.late
			a.recording, a.late, a.preview = false, nil, nil
			a.stopAudioMonitors() // the monitors take the histories back
			if err != nil {
				a.setError(err)
				a.reload()
				return
			}
			if discard {
				a.removeMedia(m.ID, true)
				return
			}
			// What the live pass heard is the transcript for now; the full pass
			// (speakers, mistakes fixed) is one click away on its transcript tab.
			a.provisional, a.provisionalID = lines, m.ID
			a.reload()
			a.selectMedia(m.ID)
			a.tab = 0
			a.reload()
			a.loadDetails() // the recording took room on the disk
			a.showPreview() // back to showing the source, not the recording
		})
	}()
}

type importConfig struct {
	chain  bool
	trLang string
}

func (a *App) importFiles() {
	chain, lang, spoken := a.importChain, a.trLang, a.defaultLanguage
	go func() {
		imported, err := a.Lib.Import(context.Background())
		a.update(func() {
			if err != nil {
				a.setError(a.importError(err))
			}
			a.reload()
			if len(imported) > 0 {
				a.selectMedia(imported[0].ID)
			}
			for _, m := range imported {
				if m.HasAudio {
					a.startImportIn(m.ID, chain, lang, spoken)
				}
			}
		})
	}()
}

// startImport runs what importing does once the file is in the library: the
// offline transcription recording does too, and when the import asked for it,
// translation into lang and a summary — all as one job, so one Cancel stops
// the chain.
func (a *App) startImport(id int64, chain bool, lang string) {
	a.startImportIn(id, chain, lang, a.defaultLanguage)
}

func (a *App) startImportIn(id int64, chain bool, lang, spoken string) {
	if a.Jobs == nil || a.ASR == nil {
		return
	}
	spoken = langCode(spoken)
	if a.importJobs == nil {
		a.importJobs = map[int64]importConfig{}
	}
	a.importJobs[id] = importConfig{chain: chain, trLang: lang}
	if a.mediaLang == nil {
		a.mediaLang = map[int64]string{}
	}
	a.mediaLang[id] = spoken
	if id == a.sel {
		a.lang = spoken
	}
	_, err := a.Jobs.Run(id, jobs.KindImport, func(ctx context.Context, progress func(float64)) error {
		share := 1.0
		if chain {
			share = 0.6
		}
		if err := a.ASR.TranscribeNowIn(ctx, id, spoken, func(p float64) { progress(p * share) }); err != nil {
			return err
		}
		if !chain {
			return nil
		}
		progress(0.6)
		// Translating into the language it is already in would spend the
		// provider's quota saying nothing.
		translated := asr.Transcript{Language: lang}
		if tr, err := a.ASR.Get(id); err == nil {
			translated = tr
		}
		if translated.Language != lang {
			if _, err := a.Trans.Translate(ctx, id, lang); err != nil {
				return err
			}
		}
		progress(0.8)
		_, err := a.Sum.Generate(ctx, id)
		return err
	})
	if err != nil {
		a.setError(err)
	}
}

// removeMedia deletes a record, and its file when withFile is set.
func (a *App) removeMedia(id int64, withFile bool) {
	if a.sel == id {
		a.closePlayback()
	}
	go func() {
		err := a.Lib.Remove(id, withFile)
		a.update(func() {
			if err != nil {
				a.setError(err)
			}
			if a.sel == id {
				a.forget()
			}
			delete(a.thumbs, id)
			delete(a.mediaLang, id)
			delete(a.mediaLangGen, id)
			delete(a.retranscribing, id)
			delete(a.importJobs, id)
			a.reload()
		})
	}()
}

// grabPreview decodes the latest frame of what is being recorded, or of what
// will be, into the bitmap — at most five times a second: the frame is a JPEG.
func (a *App) grabPreview() {
	if time.Since(a.previewAt) < 200*time.Millisecond {
		return
	}
	var img *image.RGBA
	if a.recording {
		img = a.Rec.Preview()
	} else if a.Preview != nil {
		img = a.Preview.Frame()
	}
	// The picture is new each time it changes and never changes after, so
	// the bitmap takes it as it is; the same one again is shown already.
	if img == nil || img == a.previewImg && a.preview != nil {
		return
	}
	a.previewAt, a.previewImg = time.Now(), img
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if a.preview == nil || w != a.previewW || h != a.previewH {
		// A new source, or a new recording: the size may have changed.
		a.preview = ui.NewBitmap(img)
		a.previewW, a.previewH = w, h
		return
	}
	a.preview.Update(img)
}

// addOrphans puts the files Ottr made back in the library.
func (a *App) addOrphans() {
	paths := a.orphans
	go func() {
		_, err := a.Lib.AddFiles(paths)
		a.update(func() {
			if err != nil {
				a.setError(err)
			}
			a.reload()
		})
	}()
}

// deleteOrphans deletes the files Ottr made and nothing else; the records are
// already gone.
func (a *App) deleteOrphans() {
	paths := a.orphans
	go func() {
		err := a.Lib.DeleteFiles(paths)
		a.update(func() {
			if err != nil {
				a.setError(err)
			}
			a.reload()
		})
	}()
}

// importError says what to do about a file Ottr cannot import, in the language
// of the window: an MKV or WebM has to be converted first.
func (a *App) importError(err error) error {
	if errors.Is(err, library.ErrNeedsConvert) {
		return errors.New(a.tr("Only MP4 can be imported. Convert the file to MP4 first."))
	}
	return err
}

// gridGap is the gutter of the library grid.
const gridGap = 8

// gridColumns fits thumbnails of about 220px into width: how many, and how
// wide each is.
func gridColumns(width float32) (int, float32) {
	cols := max(2, min(7, int((width+gridGap)/(220+gridGap))))
	return cols, (width - float32(cols-1)*gridGap) / float32(cols)
}

// itemCount is the toolbar's count of what the library view shows.
func (a *App) itemCount() string {
	if n := len(a.visibleMedia()); n != 1 {
		return a.trf("%d items", n)
	}
	return a.tr("1 item")
}
