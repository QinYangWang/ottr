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
	"github.com/egoist/mygo/style"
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
func (a *App) libraryPage(t *ui.Theme) {
	p := pal(t)
	width, _ := winSize()
	narrow := layoutOf(width) == "narrow"
	firstRun := len(a.media) == 0 && strings.TrimSpace(a.query) == "" && a.filter == filterAll && !a.recording
	if firstRun {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Background(p.Window)).Children(func() {
			a.toolbar(t, nil, nil)
			kit.ScrollView("library/1").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(64, 24, 24, 24)).Children(func() { a.emptyLibrary(t) })
			})
		})
		return
	}

	items := a.visibleMedia()
	inspected, hasInspector := a.inspectedMedia(items)
	showInspector := !narrow && hasInspector

	ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Align(style.Stretch), style.Background(p.Window)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
			a.toolbar(t, func() {
				toolbarTitle(t, a.tr("Library"))
				ui.Text(a.itemCount()).Style(style.FontSize(12), style.TextColor(p.Label3), style.SingleLine(true), style.NoShrink(true))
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
					ui.Row().Style(style.Margin(0, 0, 0, 6), style.NoShrink(true)).Children(func() {
						if picked := kit.Segmented(t, labels, chosen, false); picked >= 0 && picked != chosen {
							a.filter = filters[picked].filter
						}
					})
				}
			}, func() {
				if !narrow {
					ui.Row().Style(style.Width(210), style.Shrink(1), style.MinWidth(140)).Children(func() { a.librarySearch(t) })
					a.viewSwitch(t)
					kit.IconButton(t, iconImport, a.tr("Add a media file to the library"), nil).Disabled(a.recording).OnClick(func() {
						defer kit.Changed()
						if !a.recording {
							a.importFiles()
						}
					})
					return
				}
				kit.IconButton(t, iconImport, a.tr("Import"), nil).Disabled(a.recording).OnClick(func() {
					defer kit.Changed()
					if !a.recording {
						a.importFiles()
					}
				})
			})
			if narrow {
				ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(4, 16, 8, 16), style.Gap(8)).Children(func() {
					a.librarySearch(t)
					ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Overflow(style.ClipX)).Children(func() {
						for _, f := range []struct{ label, filter string }{
							{"All", filterAll}, {"Recordings", filterRecordings}, {"Imports", filterImports},
							{"Has summary", filterSummary}, {"Failed", filterAttention},
						} {
							kit.FilterChip(t, a.tr(f.label), a.filter == f.filter).OnClick(func() {
								defer kit.Changed()

								a.filter = f.filter
							})
						}
					})
				})
			}
			a.libraryList(t, items, showInspector, narrow)
		})
		if showInspector {
			a.libraryInspector(t, inspected)
		}
	})
}

// librarySearch is the search field over titles and transcripts, with its
// shortcut.
func (a *App) librarySearch(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Padding(0, 8, 0, 10), style.Gap(6), style.Align(style.Center), style.Radius(kit.RadiusButton), style.Background(p.Fill), style.BorderWidth(1), style.BorderColor(p.Separator)).Children(func() {
		ui.Icon(iconSearch).Style(style.FontSize(14), style.TextColor(p.Label3), style.NoShrink(true))
		query, edited := kit.Value(&a.query, "library-search")
		field := ui.TextInputBase(query)
		field.
			Placeholder(a.tr("Search titles, transcripts…")).Label(a.tr("Search the library")).
			Style(style.PlaceholderColor(p.Label3), style.Grow(1), style.MinWidth(0), style.FontSize(12), style.TextColor(p.Label))
		if edited {
			a.reload()
		}
		ui.Shortcut(ui.Ctrl, ui.KeyK, func() {
			field.Focus()
		})
		if kit.KeyOn(field.Element, 0, ui.KeyEscape, "library-search") && a.query != "" {
			a.query = ""
			a.reload()
		}
	})
}

// viewSwitch is the list/grid segmented pair.
func (a *App) viewSwitch(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(style.Height(30), style.Padding(2), style.Gap(2), style.Radius(kit.RadiusControl), style.Background(p.Fill), style.NoShrink(true)).Children(func() {
		for _, v := range []struct {
			icon  *ui.SVG
			label string
			grid  bool
		}{{iconList, "List view", false}, {iconGrid, "Grid view", true}} {
			on := a.libraryGridView == v.grid
			btn := kit.ButtonShell(a.tr(v.label)).Style(style.Width(30), style.Height(26)).Style(style.TextColor(p.Label2))
			if on {
				btn.Style(style.Background(p.Cell)).Style(style.TextColor(p.Label))
				kit.Raised(btn)
			} else {
				btn.Style(style.Hover(style.TextColor(p.Label)))
			}
			btn.Children(func() { ui.Icon(v.icon).Style(style.FontSize(16)) })
			btn.OnClick(func() {
				defer kit.Changed()

				a.libraryGridView = v.grid
			})
		}
	})
}

// libraryList lists media as a spacious 16:9 card grid (or day-grouped rows in
// list view), plus any recording files no record holds.
func (a *App) libraryList(t *ui.Theme, items []library.Media, showInspector, narrow bool) {
	width, _ := winSize()
	avail := width - railWidth - 16
	if narrow {
		avail = width - 16
	}
	if showInspector {
		avail -= libraryInspectorWidth
	}
	kit.ScrollView("library/2").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 16, 20, 16), style.Gap(2)).Children(func() {
			if len(items) == 0 && !a.recording {
				a.emptyLibrary(t)
				return
			}
			if a.recording {
				a.recordingRow(t)
				ui.Box().Style(style.Height(10))
			}
			if !a.libraryGridView {
				group, now := "", a.now()
				for _, m := range items {
					if g := a.dayGroup(now, m.CreatedAt); g != group {
						group = g
						a.groupHead(t, g)
					}
					a.mediaRow(t, m)
				}
			} else {
				cols, cardW := gridColumns(max(avail-32, 240))
				for i := 0; i < len(items); i += cols {
					row := items[i:min(i+cols, len(items))]
					ui.Row().Key("grid-row-"+strconv.Itoa(i)).Style(style.Width(style.Fill), style.Gap(gridGap), style.Padding(0, 0, gridGap, 0)).
						Children(func() {
							for _, m := range row {
								a.mediaCard(t, m, cardW, narrow)
							}
						})
				}
			}
			if len(a.orphans) > 0 {
				a.orphanNotice(t)
			}
		})
	})
}

func (a *App) groupHead(t *ui.Theme, group string) {
	ui.Row().Style(style.Padding(12, 2, 8, 2)).Children(func() {
		ui.Text(a.groupLabel(group)).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(pal(t).Label3))
	})
}

// recordingRow is the red-tinted row of the recording under way, on top of
// the list.
func (a *App) recordingRow(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(style.Width(style.Fill), style.Padding(8, 12), style.Gap(14), style.Radius(kit.RadiusCard), style.Background(p.RedSoft), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Width(96), style.Height(54), style.NoShrink(true), style.Radius(kit.RadiusControl+2), style.Background(p.Media), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Box().Style(style.Width(12), style.Height(12), style.Radius(6), style.Background(p.Red))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(a.tr("Recording now…")).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Label), style.SingleLine(true))
			mono(ui.Text(fmtClock(a.recordingElapsed().Milliseconds())+" · "+a.sourceName())).
				Style(style.FontSize(12), style.TextColor(p.RedInk), style.SingleLine(true))
			if n := len(a.late); n > 0 {
				ui.Text(a.liveShownText(a.late[n-1])).Style(style.FontSize(12), style.TextColor(p.Label2), style.SingleLine(true))
			}
		})
	})
}

// emptyLibrary says the library is empty, or that nothing matched, and offers
// the two ways to fill it: record, or import.
func (a *App) emptyLibrary(t *ui.Theme) {
	p := pal(t)
	searching := strings.TrimSpace(a.query) != ""
	ui.Column().Style(style.Width(style.Fill), style.Padding(40, 24), style.Align(style.Center), style.Gap(10)).Children(func() {
		if searching || a.filter != filterAll || len(a.media) > 0 {
			ui.Icon(iconSearch).Style(style.FontSize(28), style.TextColor(p.Label4))
			title := a.tr("Nothing in this view yet")
			if searching {
				title = a.trf("No results for “%s”", strings.TrimSpace(a.query))
			}
			ui.Text(title).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.Label))
			ui.Text(a.tr("Try a different search.")).Style(style.FontSize(13), style.TextColor(p.Label3), style.TextAlign(style.Center))
			return
		}
		emptyIllustration(t)
		ui.Text(a.tr("Record your first screen")).Style(style.FontSize(20), style.FontWeight(600), style.LetterSpacing(-0.3), style.TextColor(p.Label), style.Padding(8, 0, 0, 0))
		ui.Text(a.tr("Ottr saves the video and writes the transcript on this computer. Nothing leaves it unless you ask for a translation or a summary.")).
			Style(style.FontSize(13), style.TextColor(p.Label2), style.TextAlign(style.Center), style.MaxWidth(400))
		model := "SenseVoice"
		if d := a.details.model; d != "" {
			model = shortModel(d)
		}
		ui.Row().Style(style.Gap(12), style.Padding(16, 0), style.Align(style.Stretch)).Children(func() {
			for i, step := range []struct{ title, detail string }{
				{a.tr("Record or import"), a.tr("Pick a screen on the right, or bring in a video you already have.")},
				{a.tr("Transcribe offline"), a.trf("%s turns speech into text, with speakers, on your CPU.", model)},
				{a.tr("Read and search"), a.trf("Jump to any line, translate into %s, and get action items.", langName("zh"))},
			} {
				ui.Column().Key(i).Style(style.Width(184), style.Padding(14), style.Gap(6), style.Radius(kit.RadiusCard), style.BorderWidth(1), style.BorderColor(p.Separator), style.Background(p.Window)).Children(func() {
					ui.Column().Style(style.Width(20), style.Height(20), style.Radius(kit.RadiusControl), style.Align(style.Center), style.Justify(style.Center), style.Background(p.AccentSoft)).Children(func() {
						mono(ui.Text(itoa(int64(i+1)))).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.AccentInk))
					})
					ui.Text(step.title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.Label), style.Padding(4, 0, 0, 0))
					ui.Text(step.detail).Style(style.FontSize(12), style.TextColor(p.Label3))
				})
			}
		})
		ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			kit.Button(t, kit.Secondary, iconImport, a.tr("Import media"), false).Disabled(a.recording).OnClick(func() {
				defer kit.Changed()
				if !a.recording {
					a.importFiles()
				}
			})
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				for _, key := range []string{"Ctrl", "Shift", "R"} {
					kit.Kbd(t, key)
				}
				ui.Text(a.tr("starts recording from anywhere")).Style(style.FontSize(12), style.TextColor(p.Label3), style.Padding(0, 0, 0, 4))
			})
		})
		if width, _ := winSize(); layoutOf(width) != "wide" {
			start := kit.Button(t, kit.Primary, nil, a.tr("Start recording"), false).Disabled(a.busy || a.sourceID == "")
			if kit.Clicked(start, "library-start-314") && !a.busy && a.sourceID != "" {
				a.startRecording()
			}
		}
	})
}

// emptyIllustration is a screen with a transcript card beside it, its active
// line in the highlighter: what Ottr makes of a recording.
func emptyIllustration(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(style.Gap(0), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Width(200), style.Height(124), style.Radius(kit.RadiusCard), style.Background(p.Media), style.Padding(12)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(4), style.Background(style.Hex("#FFFFFF")), style.Padding(10), style.Gap(7)).Children(func() {
				for i, w := range []float32{70, 120, 100, 110} {
					bar := ui.Box().Key(i).Style(style.Width(w), style.Height(5), style.Radius(2), style.Background(style.Hex("#D5DAE0")))
					if i == 0 {
						bar.Style(style.Background(style.Hex("#9AA3AE")))
					}
				}
			})
		})
		ui.Column().Style(style.Width(150), style.Padding(10), style.Gap(8), style.Radius(kit.RadiusCard), style.BorderWidth(1), style.BorderColor(p.Separator), style.Background(p.Window), style.Margin(0, 0, 0, -24)).Children(func() {
			for i := 0; i < 3; i++ {
				row := ui.Row().Key(i).Style(style.Gap(6), style.Padding(4), style.Radius(4), style.Align(style.Center))
				if i == 1 {
					row.Style(style.Background(p.AccentSoft), style.BorderColor(p.Accent), style.BorderWidth(0, 0, 0, 2))
				}
				row.Children(func() {
					ui.Box().Style(style.Width(12), style.Height(12), style.Radius(6), style.Background(kit.SpeakerColors[i]))
					ui.Column().Style(style.Gap(3)).Children(func() {
						ui.Box().Style(style.Width(80), style.Height(4), style.Radius(2), style.Background(p.Separator2))
						ui.Box().Style(style.Width(56), style.Height(4), style.Radius(2), style.Background(p.Separator))
					})
				})
			}
		})
	})
}

// mediaRow is one item of the library list: a thumbnail with its duration,
// the title, what it is, its first line, and what has been made of it.
func (a *App) mediaRow(t *ui.Theme, m library.Media) {
	p := pal(t)
	id := m.ID
	card := ui.ButtonBase().Key(id).Label(m.Name).Style(style.Width(style.Fill), style.MinHeight(80), style.Padding(8, 10), style.Gap(14), style.Radius(kit.RadiusCard), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer))
	hovered := kit.Hovered(card, fmt.Sprint("media-row-", id))
	if id == a.sel || hovered {
		card.Style(style.Background(p.Hover))
	}
	a.ensureRowFacts(m)
	facts := a.rowFacts[m.ID]
	card.Children(func() {
		ui.Column().Style(style.Width(112), style.NoShrink(true)).Children(func() { a.mediaThumb(t, m) })
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(m.Name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.Label), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
				ui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() { a.statusChips(t, m) })
				// More actions sits on the chips' line, level with them: 32px to
				// hit, but only their 20px in the row, so the row keeps its height.
				more := kit.IconButton(t, iconMoreH, a.tr("More actions"), nil).Style(style.Margin(-6, 0))
				more.Menu(a.mediaMenuItems(m))
				if !hovered && id != a.sel {
					more.Style(ui.LiveOpacity(0.6))
				}
			})
			meta := a.cardSubtitle(m)
			ui.Text(meta).Style(style.FontSize(12), style.TextColor(p.Label3), style.SingleLine(true))
			switch {
			case m.TranscriptStatus == "error":
				note := a.tr("Transcription failed")
				if at, ok := stoppedAt(a.lastJobs[m.ID], m); ok {
					note += " · " + a.trf("transcript stopped at %s", fmtDuration(at))
				}
				ui.Text(note).Style(style.FontSize(12), style.TextColor(p.Label2), style.SingleLine(true))
			case m.TranscriptStatus == "pending":
				ui.Text(a.tr("Transcribing on this computer…")).Style(style.FontSize(12), style.TextColor(p.Label3), style.SingleLine(true))
			case m.Source == "screenshot":
				ui.Text(a.tr("Still image, no transcript.")).Style(style.FontSize(12), style.TextColor(p.Label3), style.SingleLine(true))
			case facts.line != "":
				ui.Text(facts.line).Style(style.FontSize(12), style.TextColor(p.Label2), style.SingleLine(true))
			}
		})
	})
	card.OnClick(func() {
		defer kit.Changed()

		if m.TranscriptStatus == "error" {
			if job, ok := a.lastJobs[m.ID]; ok && job.Kind == jobs.KindTranscribe {
				a.openDetail(id)
				a.failedJob, a.failedOpen = job, true
				return
			}
		}
		a.openDetail(id)
	})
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
func (a *App) statusChips(t *ui.Theme, m library.Media) {
	if m.Source == "screenshot" {
		kit.Chip(t, kit.ChipNeutral, "PNG")
		return
	}
	switch m.TranscriptStatus {
	case "done":
		kit.Chip(t, kit.ChipOK, a.tr("Transcribed"))
	case "pending":
		kit.Chip(t, kit.ChipAccent, a.tr("Transcribing"))
	case "error":
		kit.Chip(t, kit.ChipBad, a.tr("Failed"))
	}
	if m.SummaryStatus == "done" {
		kit.Chip(t, kit.ChipAI, a.tr("Summary"))
	}
}

// audioWaveGraphic draws a crisp stylized audio waveform on a dark slate card
// for audio-only media, matching the reference library look.
func audioWaveGraphic() {
	heights := []float32{
		10, 18, 28, 16, 36, 46, 26, 40, 52, 34, 48, 60, 42, 30, 54, 44,
		32, 56, 48, 36, 52, 38, 26, 44, 34, 22, 30, 18, 12,
	}
	ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Hex("#202124")), style.Align(style.Center), style.Justify(style.Center), style.Gap(3), style.Padding(0, 18)).Children(func() {
		for i, h := range heights {
			ui.Box().Key(i).Style(style.Width(2.5), style.Height(h), style.Radius(1.5), style.Background(style.RGBA(255, 255, 255, 0.85)))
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
func (a *App) mediaCard(t *ui.Theme, m library.Media, width float32, narrow bool) {
	p := pal(t)
	a.ensureRowFacts(m)
	selected := !narrow && m.ID == a.inspectID
	card := ui.ButtonBase().Key(m.ID).Label(m.Name).Style(style.Width(width), style.NoShrink(true), style.Padding(8), style.Radius(kit.RadiusPanel), style.Background(p.Cell), style.Cursor(style.CursorPointer))
	switch {
	case selected:
		card.Style(style.BorderWidth(2), style.BorderColor(p.Accent))
	case m.TranscriptStatus == "error":
		card.Style(style.BorderWidth(1), style.BorderColor(p.RedSoft))
	default:
		card.Style(style.BorderWidth(1), style.BorderColor(p.Separator), style.Hover(style.BorderColor(p.Separator2)))
	}
	card.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			thumb := ui.Column().Style(style.Width(style.Fill), style.AspectRatio(16.0/9.0), style.Radius(kit.RadiusCard), style.Overflow(style.Clip), style.Background(p.Media))
			thumb.Children(func() {
				if picture := a.thumbs[m.ID]; picture != nil {
					ui.Image(picture).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
				} else if !m.HasVideo && m.Source != "screenshot" {
					audioWaveGraphic()
				} else {
					icon := iconPlay
					if m.Source == "screenshot" {
						icon = iconImage
					}
					ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Icon(icon).Style(style.FontSize(20), style.TextColor(p.Label3))
					})
				}
				if m.DurationMs > 0 {
					ui.Row().Style(style.Attach(style.AnchorBottomRight, style.AnchorBottomRight), style.Bottom(6), style.Right(6), style.Height(18), style.Padding(0, 6), style.Radius(5), style.Background(style.RGBA(0, 0, 0, 0.68)), style.Align(style.Center)).Children(func() {
						mono(ui.Text(fmtDuration(m.DurationMs))).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(onMedia()), style.SingleLine(true))
					})
				}
			})
			ui.Column().Style(style.Width(style.Fill), style.Padding(0, 3, 2, 3), style.Gap(4)).Children(func() {
				ui.Text(m.Name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.Label), style.SingleLine(true), style.MinWidth(0))
				ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center)).Children(func() {
						ui.Icon(mediaSourceIcon(m)).Style(style.FontSize(14), style.TextColor(p.Label3), style.NoShrink(true))
						meta := fmt.Sprintf("%s · %s", mediaFormatExt(m.Path, m.HasVideo), a.dateTime(m.CreatedAt))
						ui.Text(meta).Style(style.FontSize(11), style.TextColor(p.Label3), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					})
					a.cardStatusBadges(t, m)
				})
			})
		})
	})
	key := fmt.Sprint("media-card-", m.ID)
	card.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind != ui.PointerRelease {
			return
		}
		now := time.Now()
		// A click that changes the inspector remakes the view, so the second
		// click of a double click lands on a fresh node and the platform's
		// click count can reset to 1. Remember the last release too, so a
		// double click opens the detail page either way.
		double := ev.Clicks >= 2 || (a.cardClickID == m.ID && now.Sub(a.cardClickAt) <= 500*time.Millisecond)
		if double {
			a.cardClickID, a.cardClickAt = 0, time.Time{}
			kit.Report("open:" + key)()
			return
		}
		a.cardClickID, a.cardClickAt = m.ID, now
	})
	// Read the click once: Clicked consumes the report the button made, and a
	// second Did("click:...") would find nothing, so a single click in the
	// grid selected nothing at all (no highlight, no inspector change).
	open := kit.Did("open:" + key)
	clicked := kit.Clicked(card, key)
	switch {
	case open:
		a.openDetail(m.ID)
	case clicked && narrow:
		a.openDetail(m.ID)
	case clicked:
		a.inspectID = m.ID
	}
	a.mediaMenu(card, m)
}

func (a *App) cardStatusBadges(t *ui.Theme, m library.Media) {
	p := pal(t)
	hasTr := m.TranscriptStatus == "done" || m.TranscriptStatus == "pending" || m.TranscriptStatus == "error"
	hasSum := m.SummaryStatus == "done" || m.SummaryStatus == "pending"
	if !hasTr && !hasSum {
		return
	}
	pill := func(fill, ink style.Color, text string) {
		ui.Row().Style(style.Height(18), style.Padding(0, 5), style.Radius(kit.RadiusSM), style.Align(style.Center), style.NoShrink(true), style.Background(fill)).Children(func() {
			ui.Text(text).Style(style.FontSize(10), style.FontWeight(500), style.TextColor(ink), style.SingleLine(true))
		})
	}
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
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
func (a *App) libraryInspector(t *ui.Theme, m library.Media) {
	p := pal(t)

	ui.Column().Style(style.Width(libraryInspectorWidth), style.NoShrink(true), style.Height(style.Fill), style.MinHeight(0), style.Background(p.Window), style.BorderColor(p.Separator), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		kit.ScrollView("library/3").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16, 20, 16), style.Gap(14)).Children(func() {
				// Preview card: click opens full playback.
				preview := ui.ButtonBase().Key("inspect-play").Label(a.tr("Open")).Tooltip(a.tr("Open")).
					Style(style.Width(style.Fill), style.AspectRatio(16.0/9.0), style.Radius(kit.RadiusPanel), style.Overflow(style.Clip), style.Background(p.Media), style.Cursor(style.CursorPointer))
				preview.Children(func() {
					if picture := a.thumbs[m.ID]; picture != nil {
						ui.Image(picture).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
					} else if !m.HasVideo && m.Source != "screenshot" {
						audioWaveGraphic()
					} else {
						ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Icon(iconPlay).Style(style.FontSize(24), style.TextColor(onMedia()), style.Opacity(0.8))
						})
					}
					ui.Column().Style(style.Attach(style.AnchorBottomLeft, style.AnchorBottomLeft), style.Bottom(10), style.Left(10), style.Width(32), style.Height(32), style.Radius(16), style.Align(style.Center), style.Justify(style.Center), style.Background(style.RGBA(255, 255, 255, 0.88))).Children(func() {
						ui.Icon(iconPlay).Style(style.FontSize(14), style.TextColor(style.Hex("#111111")))
					})
					if m.DurationMs > 0 {
						ui.Row().Style(style.Attach(style.AnchorBottomRight, style.AnchorBottomRight), style.Bottom(10), style.Right(10), style.Height(20), style.Padding(0, 6), style.Radius(5), style.Background(style.RGBA(0, 0, 0, 0.68)), style.Align(style.Center)).Children(func() {
							mono(ui.Text(fmtDuration(m.DurationMs))).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(onMedia()), style.SingleLine(true))
						})
					}
				})
				preview.OnClick(func() {
					defer kit.Changed()

					a.openDetail(m.ID)
				})

				// Title.
				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					ui.Text(m.Name).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.Label)).Selectable()
				})

				// Quick action strip matching the reference: square bordered icons on left, red Delete on right.
				ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					actBtn := func(icon *ui.SVG, label string, disabled bool, do func()) {
						b := kit.ButtonShell(label).Style(style.Width(30), style.Height(30)).
							Style(style.BorderWidth(1), style.BorderColor(p.Separator2), style.Background(p.Cell), style.TextColor(p.Label2)).Disabled(disabled)
						if disabled {
							b.Style(ui.LiveOpacity(0.45), style.Cursor(style.CursorDefault))
						} else {
							b.Style(style.Hover(style.Background(p.Hover), style.TextColor(p.Label)))
						}
						b.Children(func() { ui.Icon(icon).Style(style.FontSize(16)) })
						b.OnClick(func() {
							defer kit.Changed()
							if !disabled {
								do()
							}
						})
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
					ui.Spacer()
					del := kit.ButtonShell(a.tr("Delete")).Style(style.Height(30)).Style(style.Padding(0, 8)).Style(style.TextColor(p.Red))
					del.Style(style.Hover(style.Background(p.RedSoft)))
					del.Children(func() {
						ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							ui.Icon(iconTrash).Style(style.FontSize(14), style.TextColor(p.Red))
							ui.Text(a.tr("Delete")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.Red), style.SingleLine(true))
						})
					})
					del.OnClick(func() {
						defer kit.Changed()

						a.askDelete(m.ID)
					})
				})

				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Separator))

				// Metadata table ("Info").
				ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					ui.Text(a.tr("Info")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.Label2))
					infoRow := func(label, val, tip string) {
						ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
							ui.Text(a.tr(label)).Style(style.FontSize(12), style.TextColor(p.Label3), style.Width(64), style.NoShrink(true), style.SingleLine(true))
							txt := ui.Text(val).Style(style.FontSize(12), style.TextColor(p.Label), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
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

				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Separator))

				// Processing section: transcript & summary status + quick open/run buttons.
				ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					ui.Text(a.tr("Processing")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.Label2))
					kit.Group(t, func() {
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
						kit.GroupRow(t, true, a.tr("Transcript"), "", func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								kit.Chip(t, trKind, trStatus)
								if m.TranscriptStatus == "done" {
									kit.Button(t, kit.Ghost, nil, a.tr("Open"), false).Label(a.tr("Open transcript")).OnClick(func() {
										defer kit.Changed()

										a.openDetail(m.ID)
										a.tab = tabTranscript
									})
								} else if m.HasAudio && m.TranscriptStatus != "pending" {
									kit.Button(t, kit.Secondary, nil, a.tr("Transcribe"), false).OnClick(func() {
										defer kit.Changed()

										a.startTranscribe(m.ID)
									})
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
						kit.GroupRow(t, false, a.tr("Summary"), "", func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								kit.Chip(t, sumKind, sumStatus)
								if m.SummaryStatus == "done" {
									kit.Button(t, kit.Ghost, nil, a.tr("Open"), false).Label(a.tr("Open summary")).OnClick(func() {
										defer kit.Changed()

										a.openDetail(m.ID)
										a.tab = tabSummary
									})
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
func (a *App) mediaThumb(t *ui.Theme, m library.Media) {
	p := pal(t)
	thumb := ui.Column().Style(style.Width(style.Fill), style.AspectRatio(16.0/9.0), style.Radius(kit.RadiusControl+2), style.Overflow(style.Clip), style.Background(p.Media))
	thumb.Children(func() {
		if picture := a.thumbs[m.ID]; picture != nil {
			ui.Image(picture).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
		} else {
			icon := iconPlay
			switch {
			case m.Source == "screenshot":
				icon = iconImage
			case !m.HasVideo:
				icon = iconWaveform
			}
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Icon(icon).Style(style.FontSize(20), style.TextColor(onMedia()), style.Opacity(0.7))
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
			ui.Row().Style(style.Attach(style.AnchorBottomRight, style.AnchorBottomRight), style.Right(5), style.Bottom(5), style.Padding(1, 5), style.Radius(4), style.Background(style.RGBA(0, 0, 0, 0.62))).Children(func() {
				mono(ui.Text(label)).Style(style.FontSize(11), style.TextColor(onMedia()), style.SingleLine(true))
			})
		}
	})
}

// orphanNotice says that recordings on disk are not in the library, and offers
// the two things to do about it: add them back, or delete them.
func (a *App) orphanNotice(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(10), style.Radius(kit.RadiusCard), style.BorderWidth(1), style.BorderColor(p.AccentLine), style.Background(p.AccentSoft), style.Align(style.Center), style.Margin(12, 0, 0, 0)).Children(func() {
		n := len(a.orphans)
		said := a.trf("%d recording files are not in the library.", n)
		if n == 1 {
			said = a.tr("1 recording file is not in the library.")
		}
		ui.Icon(iconAlertTriangle).Style(style.FontSize(16), style.TextColor(p.AccentInk), style.NoShrink(true))
		ui.Text(said).Style(style.FontSize(13), style.TextColor(p.Label), style.Grow(1), style.MinWidth(0))
		kit.Button(t, kit.Secondary, nil, a.tr("Add back"), false).Tooltip(a.tr("Add these files to the library again")).OnClick(func() {
			defer kit.Changed()

			a.addOrphans()
		})
		kit.Button(t, kit.Ghost, nil, a.tr("Delete files…"), false).Tooltip(a.tr("Delete these files from disk")).OnClick(func() {
			defer kit.Changed()

			a.confirmOrphans = true
		})
	})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// detail reports whether one media's page is shown instead of the grid.
func (a *App) detail() bool { return a.sel != 0 }

// iconButton is a button showing only an icon, named by label for assistive
// technology and by its tooltip for the pointer.
func (a *App) iconButton(t *ui.Theme, icon *ui.SVG, label string, onClick func()) {
	kit.IconButton(t, icon, a.tr(label), onClick)
}

// loadAudioDevices selects the default speaker and keeps the microphone off.
// shortcut: endpoints load at startup; add WASAPI notifications for hot-plug refresh.
func (a *App) loadAudioDevices() {
	go func() {
		speakers, microphones, err := a.Rec.AudioDevices()
		a.queueVisualUpdate(func() {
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
		mn.Item(a.tr("Transcript")).OnClick(func() {
			defer kit.Changed()

			a.openDetail(m.ID)
			a.tab = 0
		})
		mn.Item(a.tr("Translate")).OnClick(func() {
			defer kit.Changed()

			a.openDetail(m.ID)
			a.tab = 0
			if current, ok := a.current(); ok {
				a.setTranslationVisible(current, true)
			}
		})
		mn.Item(a.tr("Summary")).OnClick(func() {
			defer kit.Changed()

			a.openDetail(m.ID)
			a.tab = 1
		})
		mn.Separator()
		mn.Item(a.tr("Show the file")).OnClick(func() {
			defer kit.Changed()

			mygo.Shell.ShowItemInFolder(m.Path)
		})
		mn.Item(a.tr("Delete…")).OnClick(func() {
			defer kit.Changed()

			a.askDelete(m.ID)
		})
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

func sameSources(a, b []capture.Source) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Kind != b[i].Kind || a[i].Name != b[i].Name {
			return false
		}
	}
	return true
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
		a.updateQuiet(func() {
			a.sourcesRefreshing = false
			wasGranted := a.screenGranted
			if errors.Is(err, capture.ErrPermission) {
				a.screenGranted = false
			}
			changed := wasGranted != a.screenGranted
			if err == nil && len(srcs) > 0 {
				if !sameSources(a.sources, srcs) {
					a.sources = srcs
					changed = true
				}
				if a.sourceID == "" || !a.hasSource(a.sourceID) {
					a.pickSource()
					changed = true
				} else if name := a.sourceName(); name != a.source {
					a.source = name
					changed = true
				}
				if a.sourcePickerOpen {
					a.loadSourceThumbs(false)
				}
			}
			if changed {
				kit.ChangedIn(a)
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
	a.leaveVoiceMode()
	a.stopAudioMonitors()
	a.stopLiveOCR()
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
	a.prepareLiveTranslation()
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
	a.runRecordingWork(func() {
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
			a.clearLiveReveals()
			a.liveFollowDetached = false
			a.liveScroll().ScrollTo(0, 0)
			a.resetLiveTranslation()
			a.startLiveOCR()
			a.err = ""
		})
	})
}

func (a *App) runRecordingWork(work func()) {
	done := make(chan struct{})
	a.recordingWork = done
	go func() {
		defer close(done)
		work()
	}()
}

func (a *App) closeMainWindow() {
	a.leaveVoiceMode()
	a.stopVoiceTest()
	a.stopSubtitles()
	a.stopLiveOCR()
	a.stopAudioMonitors()
	if a.recordingWork != nil {
		<-a.recordingWork
	}
	if a.Rec != nil && a.Rec.State().Recording {
		if _, err := a.Rec.Stop(); err != nil {
			a.logEvent("error", err.Error())
		}
	}
	a.recording, a.audioRecording = false, false
	a.takeRecordingLiveLines()
}

// stopRecording ends the recording; discard deletes the file it made.
func (a *App) stopRecording(discard bool) {
	if a.busy {
		return
	}
	a.stopLiveOCR()
	a.busy = true
	a.runRecordingWork(func() {
		m, err := a.Rec.Stop()
		a.update(func() {
			a.busy = false
			lines := a.takeRecordingLiveLines()
			a.recording, a.audioRecording, a.preview = false, false, nil
			a.previewImg, a.previewW, a.previewH = nil, 0, 0
			a.closeLivePopout(true)
			a.stopAudioMonitors() // the monitors take the histories back
			if a.Trans != nil && !a.subtitling {
				go a.Trans.StopLocalWorker()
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
	})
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

// grabPreview takes the latest picture of what is being recorded, or of what
// will be, into the bitmap. A picture is new each time it changes and never
// changes after, so the same one again is skipped by comparing pointers.
func (a *App) grabPreview() {
	var img *image.RGBA
	if a.recording {
		img = a.Rec.Preview()
	} else if a.Preview != nil {
		img = a.Preview.Frame()
	}
	if img == nil || img == a.previewImg && a.preview != nil {
		return
	}
	a.previewImg = img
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
