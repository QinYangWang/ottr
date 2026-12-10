package native

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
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

const libraryInspectorWidth = 316

// inspectedMedia returns the media currently highlighted in the library's
// right-hand inspector, falling back to the first visible item.
func (a *App) inspectedMedia(items []library.Media) (library.Media, bool) {
	if len(items) == 0 {
		a.inspectID = 0
		return library.Media{}, false
	}
	for _, m := range items {
		if m.ID == a.inspectID {
			return m, true
		}
	}
	a.inspectID = items[0].ID
	return items[0], true
}

// libraryPage is the library: header bar with title, count, filter pills,
// search and layout toggle on the left; spacious thumbnail grid (or list)
// below; and the right-hand inspector panel beside it on desktop.
func (a *App) libraryPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	width, _ := c.Size()
	narrow := layoutOf(width) == "narrow"
	firstRun := len(a.media) == 0 && strings.TrimSpace(a.query) == "" && a.filter == filterAll && !a.recording
	if firstRun {
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
			a.toolbar(c, t, nil, nil)
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Padding(64, 24, 24, 24).Children(func() { a.emptyLibrary(c, t) })
			})
		})
		return
	}

	items := a.visibleMedia()
	inspected, hasInspector := a.inspectedMedia(items)
	showInspector := !narrow && hasInspector

	ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Stretch).Background(p.Window).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			a.toolbar(c, t, func() {
				toolbarTitle(c, t, a.tr("Library"))
				ui.Text(c, a.itemCount()).FontSize(12).TextColor(p.Label3).SingleLine().Shrink(0)
				if !narrow {
					filters := []struct{ label, filter string }{
						{"All", filterAll},
						{"Recordings", filterRecordings},
						{"Imports", filterImports},
						{"Summaries", filterSummary},
					}
					labels := make([]string, len(filters))
					chosen := 0
					for i, f := range filters {
						labels[i] = a.tr(f.label)
						if a.filter == f.filter {
							chosen = i
						}
					}
					ui.Row(c).Margin(0, 0, 0, 6).Shrink(0).Children(func() {
						if picked := kit.Segmented(c, t, labels, chosen, false); picked >= 0 && picked != chosen {
							a.filter = filters[picked].filter
						}
					})
				}
			}, func() {
				if !narrow {
					ui.Row(c).Width(210).Shrink(1).MinWidth(140).Children(func() { a.librarySearch(c, t) })
					a.viewSwitch(c, t)
					if kit.IconButton(c, t, iconImport, a.tr("Add a media file to the library"), nil).Disabled(a.recording).Clicked() && !a.recording {
						a.importFiles()
					}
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
			a.libraryList(c, t, items, showInspector, narrow)
		})
		if showInspector {
			a.libraryInspector(c, t, inspected)
		}
	})
}

// librarySearch is the search field over titles and transcripts, with its
// shortcut.
func (a *App) librarySearch(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).Grow(1).MinWidth(0).Height(30).Padding(0, 8, 0, 10).Gap(6).AlignItems(ui.Center).
		Radius(kit.RadiusButton).Background(p.Fill).Border(1, p.Separator).Children(func() {
		ui.Icon(c, iconSearch).FontSize(14).TextColor(p.Label3).Shrink(0)
		field := ui.TextInputBase(c, &a.query).Label(a.tr("Search the library")).
			Placeholder(a.tr("Search titles, transcripts…")).PlaceholderColor(p.Label3).
			Grow(1).MinWidth(0).FontSize(12).TextColor(p.Label)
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
			btn := kit.ButtonShell(c.Key(v.label), a.tr(v.label)).Size(30, 26).TextColor(p.Label2)
			if on {
				btn.Background(p.Cell).TextColor(p.Label)
				kit.Raised(btn)
			} else if btn.Hovered() {
				btn.TextColor(p.Label)
			}
			btn.Children(func() { ui.Icon(c, v.icon).FontSize(15) })
			if btn.Clicked() {
				a.libraryGridView = v.grid
			}
		}
	})
}

// libraryList lists media as a spacious 16:9 card grid (or day-grouped rows in
// list view), plus any recording files no record holds.
func (a *App) libraryList(c *ui.Context, t *ui.Theme, items []library.Media, showInspector, narrow bool) {
	width, _ := c.Size()
	avail := width - railWidth - 16
	if narrow {
		avail = width - 16
	}
	if showInspector {
		avail -= libraryInspectorWidth
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(8, 16, 20, 16).Gap(2).Children(func() {
			if len(items) == 0 && !a.recording {
				a.emptyLibrary(c, t)
				return
			}
			if a.recording {
				a.recordingRow(c, t)
				ui.Box(c).Height(10)
			}
			if !a.libraryGridView {
				group, now := "", time.Now()
				for _, m := range items {
					if g := a.dayGroup(now, m.CreatedAt); g != group {
						group = g
						a.groupHead(c.Key("group-"+g), t, g)
					}
					a.mediaRow(c, t, m)
				}
			} else {
				cols, cardW := gridColumns(max(avail-32, 240))
				for i := 0; i < len(items); i += cols {
					row := items[i:min(i+cols, len(items))]
					ui.Row(c.Key("grid-row-"+strconv.Itoa(i))).FillWidth().Gap(gridGap).Padding(0, 0, gridGap, 0).
						Children(func() {
							for _, m := range row {
								a.mediaCard(c, t, m, cardW, narrow)
							}
						})
				}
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

// audioWaveGraphic draws a crisp stylized audio waveform on a dark slate card
// for audio-only media, matching the reference library look.
func audioWaveGraphic(c *ui.Context) {
	heights := []float32{
		10, 18, 28, 16, 36, 46, 26, 40, 52, 34, 48, 60, 42, 30, 54, 44,
		32, 56, 48, 36, 52, 38, 26, 44, 34, 22, 30, 18, 12,
	}
	ui.Row(c).Grow(1).Fill().Background(ui.Hex("#202124")).Center().Gap(3).Padding(0, 18).Children(func() {
		for i, h := range heights {
			ui.Box(c.Key(i)).Width(2.5).Height(h).Radius(1.5).Background(ui.RGBA(255, 255, 255, 0.85))
		}
	})
}

func mediaFormatExt(path string, hasVideo bool) string {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext != "" {
		return ext
	}
	if hasVideo {
		return "MP4"
	}
	return "AUDIO"
}

func mediaSourceIcon(m library.Media) *ui.SVG {
	switch m.Source {
	case "screenshot":
		return iconImage
	case "import":
		if !m.HasVideo {
			return iconWaveform
		}
		return iconFilm
	default:
		return iconVideo
	}
}

// mediaCard is one tile of the library grid: a rounded card with a clean 16:9
// thumbnail (duration pill at bottom-right) and the title + source/format/date
// metadata directly underneath. Clicking selects it in the right-hand
// inspector; double-clicking opens full playback.
func (a *App) mediaCard(c *ui.Context, t *ui.Theme, m library.Media, width float32, narrow bool) {
	p := pal(t)
	a.ensureRowFacts(m)
	selected := !narrow && m.ID == a.inspectID
	card := ui.ButtonBase(c.Key(m.ID)).Label(m.Name).Width(width).Shrink(0).
		Padding(8).Radius(kit.RadiusPanel).Background(p.Cell).Cursor(ui.CursorPointer)
	switch {
	case selected:
		card.Border(2, p.Accent)
	case m.TranscriptStatus == "error":
		card.Border(1, p.RedSoft)
	case card.Hovered():
		card.Border(1, p.Separator2)
	default:
		card.Border(1, p.Separator)
	}
	card.Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			thumb := ui.Column(c).FillWidth().AspectRatio(16.0 / 9.0).Radius(kit.RadiusCard).Clip().Background(p.Media)
			thumb.Children(func() {
				if picture := a.thumbs[m.ID]; picture != nil {
					ui.Image(c, picture).Fit(ui.Cover).Grow(1)
				} else if !m.HasVideo && m.Source != "screenshot" {
					audioWaveGraphic(c)
				} else {
					icon := iconPlay
					if m.Source == "screenshot" {
						icon = iconImage
					}
					ui.Column(c).Grow(1).Center().Children(func() {
						ui.Icon(c, icon).FontSize(22).TextColor(p.Label3)
					})
				}
				if m.DurationMs > 0 {
					ui.Row(c).Attach(ui.AnchorBottomRight, ui.AnchorBottomRight).Bottom(6).Right(6).Height(18).Padding(0, 6).
						Radius(5).Background(ui.RGBA(0, 0, 0, 0.68)).AlignItems(ui.Center).Children(func() {
						mono(ui.Text(c, fmtDuration(m.DurationMs))).FontSize(11).FontWeight(600).
							TextColor(onMedia()).SingleLine()
					})
				}
			})
			ui.Column(c).FillWidth().Padding(0, 3, 2, 3).Gap(4).Children(func() {
				ui.Text(c, m.Name).FontSize(13).FontWeight(600).TextColor(p.Label).SingleLine().MinWidth(0)
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, mediaSourceIcon(m)).FontSize(12).TextColor(p.Label3).Shrink(0)
						meta := fmt.Sprintf("%s · %s", mediaFormatExt(m.Path, m.HasVideo), a.dateTime(m.CreatedAt))
						ui.Text(c, meta).FontSize(11).TextColor(p.Label3).SingleLine().Grow(1).MinWidth(0)
					})
					a.cardStatusBadges(c, t, m)
				})
			})
		})
	})
	switch {
	case narrow && card.Clicked():
		a.openDetail(m.ID)
	case card.DoubleClicked():
		a.openDetail(m.ID)
	case card.Clicked():
		a.inspectID = m.ID
	}
	a.mediaMenu(card, m)
}

func (a *App) cardStatusBadges(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	hasTr := m.TranscriptStatus == "done" || m.TranscriptStatus == "pending" || m.TranscriptStatus == "error"
	hasSum := m.SummaryStatus == "done" || m.SummaryStatus == "pending"
	if !hasTr && !hasSum {
		return
	}
	pill := func(fill, ink ui.Color, text string) {
		ui.Row(c).Height(18).Padding(0, 5).Radius(kit.RadiusSM).AlignItems(ui.Center).Shrink(0).
			Background(fill).Children(func() {
			ui.Text(c, text).FontSize(10).FontWeight(500).TextColor(ink).SingleLine()
		})
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		switch m.TranscriptStatus {
		case "done":
			pill(p.GreenSoft, p.GreenInk, a.tr("Transcribed"))
		case "pending":
			pill(p.AccentSoft, p.AccentInk, a.tr("Transcribing"))
		case "error":
			pill(p.RedSoft, p.RedInk, a.tr("Failed"))
		}
		switch m.SummaryStatus {
		case "done":
			pill(p.PurpleSoft, p.PurpleInk, a.tr("Summary"))
		case "pending":
			pill(p.AccentSoft, p.AccentInk, a.tr("Working…"))
		}
	})
}

// libraryInspector is the right-hand detail panel of the library: large 16:9
// preview with a Play overlay, title & excerpt, quick actions, metadata table,
// and transcript/summary processing controls.
func (a *App) libraryInspector(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)

	ui.Column(c).Width(libraryInspectorWidth).Shrink(0).FillHeight().MinHeight(0).
		Background(p.Window).BorderWidth(0, 0, 0, 1).BorderColor(p.Separator).Children(func() {
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(14, 16, 20, 16).Gap(14).Children(func() {
				// Preview card: click opens full playback.
				preview := ui.ButtonBase(c.Key("inspect-play")).Label(a.tr("Open")).Tooltip(a.tr("Open")).
					FillWidth().AspectRatio(16.0 / 9.0).Radius(kit.RadiusPanel).Clip().Background(p.Media).
					Cursor(ui.CursorPointer)
				preview.Children(func() {
					if picture := a.thumbs[m.ID]; picture != nil {
						ui.Image(c, picture).Fit(ui.Cover).Grow(1)
					} else if !m.HasVideo && m.Source != "screenshot" {
						audioWaveGraphic(c)
					} else {
						ui.Column(c).Grow(1).Center().Children(func() {
							ui.Icon(c, iconPlay).FontSize(26).TextColor(onMedia()).Opacity(0.8)
						})
					}
					ui.Column(c).Attach(ui.AnchorBottomLeft, ui.AnchorBottomLeft).Bottom(10).Left(10).
						Size(32, 32).Radius(16).Center().Background(ui.RGBA(255, 255, 255, 0.88)).Children(func() {
						ui.Icon(c, iconPlay).FontSize(14).TextColor(ui.Hex("#111111"))
					})
					if m.DurationMs > 0 {
						ui.Row(c).Attach(ui.AnchorBottomRight, ui.AnchorBottomRight).Bottom(10).Right(10).
							Height(20).Padding(0, 6).Radius(5).Background(ui.RGBA(0, 0, 0, 0.68)).AlignItems(ui.Center).Children(func() {
							mono(ui.Text(c, fmtDuration(m.DurationMs))).FontSize(11).FontWeight(600).
								TextColor(onMedia()).SingleLine()
						})
					}
				})
				if preview.Clicked() {
					a.openDetail(m.ID)
				}

				// Title.
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, m.Name).FontSize(15).FontWeight(600).TextColor(p.Label).Selectable()
				})

				// Quick action strip matching the reference: square bordered icons on left, red Delete on right.
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					actBtn := func(icon *ui.SVG, label string, disabled bool, do func()) {
						b := kit.ButtonShell(c.Key("ins-"+label), label).Size(30, 30).
							Border(1, p.Separator2).Background(p.Cell).TextColor(p.Label2).Disabled(disabled)
						if b.Hovered() && !disabled {
							b.Background(p.Hover).TextColor(p.Label)
						}
						if disabled {
							b.Opacity(0.45).Cursor(ui.CursorDefault)
						}
						b.Children(func() { ui.Icon(c, icon).FontSize(15) })
						if b.Clicked() && !disabled {
							do()
						}
					}
					actBtn(iconPlay, a.tr("Open"), false, func() { a.openDetail(m.ID) })
					actBtn(iconFolderOpen, a.tr("Show the file in its folder"), m.Path == "", func() {
						mygo.Shell.ShowItemInFolder(m.Path)
					})
					actBtn(iconWaveform, a.tr("Transcribe"), !m.HasAudio || m.TranscriptStatus == "pending", func() {
						a.startTranscribe(m.ID)
					})
					actBtn(iconShare, a.tr("Export"), m.TranscriptStatus != "done", func() {
						a.openDetail(m.ID)
						a.openExport(m)
					})
					ui.Spacer(c)
					del := kit.ButtonShell(c.Key("ins-del"), a.tr("Delete")).Height(30).Padding(0, 8).TextColor(p.Red)
					if del.Hovered() {
						del.Background(p.RedSoft)
					}
					del.Children(func() {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, iconTrash).FontSize(14).TextColor(p.Red)
							ui.Text(c, a.tr("Delete")).FontSize(12).FontWeight(500).TextColor(p.Red).SingleLine()
						})
					})
					if del.Clicked() {
						a.askDelete(m.ID)
					}
				})

				ui.Box(c).FillWidth().Height(1).Background(p.Separator)

				// Metadata table ("Info").
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Text(c, a.tr("Info")).FontSize(12).FontWeight(600).TextColor(p.Label2)
					infoRow := func(label, val, tip string) {
						ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, a.tr(label)).FontSize(12).TextColor(p.Label3).Width(64).Shrink(0).SingleLine()
							txt := ui.Text(c, val).FontSize(12).TextColor(p.Label).SingleLine().Grow(1).MinWidth(0)
							if tip != "" {
								txt.Tooltip(tip)
							}
						})
					}
					srcText := a.tr("Recording")
					if m.Source == "import" {
						srcText = a.tr("Import")
					} else if m.Source == "screenshot" {
						srcText = a.tr("Screenshot")
					}
					infoRow("Source", srcText, "")
					infoRow("Format", mediaFormatExt(m.Path, m.HasVideo), "")
					if m.Width > 0 && m.Height > 0 {
						infoRow("Resolution", fmt.Sprintf("%d×%d", m.Width, m.Height), "")
					}
					if m.DurationMs > 0 {
						infoRow("Duration", fmtDuration(m.DurationMs), "")
					}
					if m.Size > 0 {
						infoRow("Size", fmtSize(m.Size), "")
					}
					if !m.CreatedAt.IsZero() {
						infoRow("Created", m.CreatedAt.Local().Format("2006-01-02 15:04"), "")
					}
					if m.Path != "" {
						dir := filepath.Dir(m.Path)
						infoRow("Location", filepath.Base(dir), dir)
					}
				})

				ui.Box(c).FillWidth().Height(1).Background(p.Separator)

				// Processing section: transcript & summary status + quick open/run buttons.
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Text(c, a.tr("Processing")).FontSize(12).FontWeight(600).TextColor(p.Label2)
					kit.Group(c, t, func() {
						trStatus := a.tr("Not transcribed")
						trKind := kit.ChipNeutral
						switch m.TranscriptStatus {
						case "done":
							trStatus, trKind = a.tr("Transcribed"), kit.ChipOK
						case "pending":
							trStatus, trKind = a.tr("Transcribing"), kit.ChipAccent
						case "error":
							trStatus, trKind = a.tr("Failed"), kit.ChipBad
						}
						kit.GroupRow(c, t, true, a.tr("Transcript"), "", func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								kit.Chip(c, t, trKind, trStatus)
								if m.TranscriptStatus == "done" {
									if kit.Button(c, t, kit.Ghost, nil, a.tr("Open"), false).Label(a.tr("Open transcript")).Clicked() {
										a.openDetail(m.ID)
										a.tab = tabTranscript
									}
								} else if m.HasAudio && m.TranscriptStatus != "pending" {
									if kit.Button(c, t, kit.Secondary, nil, a.tr("Transcribe"), false).Clicked() {
										a.startTranscribe(m.ID)
									}
								}
							})
						})
						sumStatus := a.tr("Not summarized")
						sumKind := kit.ChipNeutral
						if m.SummaryStatus == "done" {
							sumStatus, sumKind = a.tr("Summary"), kit.ChipAI
						} else if m.SummaryStatus == "pending" {
							sumStatus, sumKind = a.tr("Working…"), kit.ChipAccent
						}
						kit.GroupRow(c, t, false, a.tr("Summary"), "", func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								kit.Chip(c, t, sumKind, sumStatus)
								if m.SummaryStatus == "done" {
									if kit.Button(c, t, kit.Ghost, nil, a.tr("Open"), false).Label(a.tr("Open summary")).Clicked() {
										a.openDetail(m.ID)
										a.tab = tabSummary
									}
								}
							})
						})
					})
				})
			})
		})
	})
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

// refreshSources re-enumerates displays and windows asynchronously so newly
// opened windows (such as meeting pop-outs) appear without restarting Ottr.
func (a *App) refreshSources(force bool) {
	if a.Rec == nil || a.recording || a.sourcesRefreshing {
		return
	}
	if !a.screenGranted {
		if a.screenGranted = a.Rec.ScreenAccess(); !a.screenGranted {
			return
		}
	}
	if !force && !a.sourcesRefreshedAt.IsZero() && time.Since(a.sourcesRefreshedAt) < 2*time.Second {
		return
	}
	a.sourcesRefreshing = true
	a.sourcesRefreshedAt = time.Now()
	go func() {
		srcs, err := a.Rec.Sources()
		a.update(func() {
			a.sourcesRefreshing = false
			if errors.Is(err, capture.ErrPermission) {
				a.screenGranted = false
			}
			if err != nil || len(srcs) == 0 {
				return
			}
			a.sources = srcs
			if a.sourceID == "" || !a.hasSource(a.sourceID) {
				a.pickSource()
			} else {
				a.source = a.sourceName()
			}
			if a.sourcePickerOpen {
				a.loadSourceThumbs(false)
			}
		})
	}()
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
	a.audioNotesOpen = false
	a.audioRecording = false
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
			a.recording, a.audioRecording, a.late, a.preview = false, false, nil, nil
			a.previewImg, a.previewW, a.previewH = nil, 0, 0
			a.closeLivePopout(true)
			a.stopAudioMonitors() // the monitors take the histories back
			if a.Trans != nil && !a.subtitling {
				go a.Trans.Close()
			}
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
			a.finishImport(imported, chain, lang, spoken)
		})
	}()
}

func (a *App) finishImport(imported []library.ImportEntry, chain bool, lang, spoken string) {
	a.reload()
	if len(imported) > 0 {
		a.selectMedia(imported[0].ID)
	}
	for _, entry := range imported {
		if entry.Added && entry.HasAudio {
			a.startImportIn(entry.ID, chain, lang, spoken)
		}
	}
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
		_, err := a.Lib.RecoverRecordings(paths)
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
const gridGap = 14

// gridColumns fits spacious 16:9 cards (~240px wide, 3 columns alongside the
// right-hand inspector on wide desktop windows) into width.
func gridColumns(width float32) (int, float32) {
	cols := max(1, min(5, int((width+gridGap)/(240+gridGap))))
	return cols, (width - float32(cols-1)*gridGap) / float32(cols)
}

// itemCount is the toolbar's count of what the library view shows.
func (a *App) itemCount() string {
	if n := len(a.visibleMedia()); n != 1 {
		return a.trf("%d items", n)
	}
	return a.tr("1 item")
}
