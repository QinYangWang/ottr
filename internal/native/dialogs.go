package native

import (
	"context"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

func (a *App) modal(t *ui.Theme, open *bool, width float32, build func()) {
	p := pal(t)
	winW, _ := winSize()
	if winW > 0 {
		width = min(width, max(280, winW-32))
	}
	ui.DialogBase(kit.Bound(open, nil), func(back, panel ui.Element) {
		back.Style(s.Background(s.RGBA(0, 0, 0, 0.42)))
		panel.Style(s.Width(width), s.Padding(24, 24, 22, 24), s.Gap(16), s.Radius(kit.RadiusDialog), s.Background(p.Cell), s.BorderWidth(1), s.BorderColor(p.Separator))
		kit.DialogShadow(panel, t)
		build()
	})
}

// dialogHead is the top of a dialog. An alert (an icon and no close button)
// is centred, macOS style: a 52px tinted tile, the title and what it means. A
// sheet (a close button) has its title on the left and the close on the right.
func dialogHead(t *ui.Theme, icon *ui.SVG, danger bool, title, detail string, close *bool) {
	p := pal(t)
	if icon != nil && close == nil {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
			fill, ink := p.AccentSoft, p.AccentInk
			if danger {
				fill, ink = p.RedSoft, p.Red
			}
			ui.Column().Style(s.Width(52), s.Height(52), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(fill), s.Margin(0, 0, 10, 0)).
				Children(func() {
					ui.Icon(icon).Style(s.FontSize(24), s.TextColor(ink))
				})
			ui.Text(title).Style(s.FontSize(17), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label), s.TextAlign(s.Center))
			if detail != "" {
				ui.Text(detail).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.Label2), s.TextAlign(s.Center))
			}
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(17), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
			if detail != "" {
				ui.Text(detail).Style(s.FontSize(13), s.LineHeight(1.4), s.TextColor(p.Label2))
			}
		})
		if close != nil {
			btn := kit.ButtonShell("Close").Style(s.Width(28), s.Height(28)).Style(s.Background(s.Transparent), s.TextColor(p.Label2), s.Hover(s.Background(p.Fill)))
			btn.Children(func() { ui.Icon(iconClose).Style(s.FontSize(14)) })
			btn.OnClick(func() {
				defer kit.Changed()

				*close = false
			})
		}
	})
}

// dialogFooter is the row of a dialog's buttons, right-aligned, with
// something quiet on the left when left is set.
func (a *App) dialogFooter(t *ui.Theme, left, right func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
		if left != nil {
			left()
		}
		ui.Spacer()
		right()
	})
}

// ------------------------------------------------------------------ delete

// askDelete opens the delete dialog for one media.
func (a *App) askDelete(id int64) {
	a.delID, a.confirmDel, a.keepText = id, true, false
}

// deleteDialog confirms deleting a media: the recording's file goes with it,
// an imported file stays where the user keeps it, and the transcript can be
// kept as text.
func (a *App) deleteDialog(t *ui.Theme) {
	if !a.confirmDel {
		return
	}
	m, ok := a.byID(a.delID)
	if !ok {
		a.confirmDel = false
		return
	}
	imported := m.Source == "import"
	p := pal(t)
	a.modal(t, &a.confirmDel, 440, func() {
		detail := a.tr("The video, transcript and summary are removed from this computer. This can't be undone.")
		if imported {
			detail = a.tr("The transcript and summary are removed from the library. The original file stays where it is.")
		}
		title := a.tr("Delete this recording?")
		if imported {
			title = a.tr("Remove this file from the library?")
		}
		dialogHead(t, iconTrash, true, title, detail, nil)
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(12, 14), s.Radius(kit.RadiusCard), s.Background(p.Grouped), s.Align(s.Center)).Children(func() {
			ui.Icon(iconFilm).Style(s.FontSize(16), s.TextColor(p.Label3))
			ui.Text(m.Name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			facts := durationOrDash(m)
			if m.Size > 0 {
				facts += " · " + fmtSize(m.Size)
			}
			ui.Text(facts).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(p.Label3))
		})
		if m.TranscriptStatus == "done" {
			ui.Checkbox(kit.Bound(&a.keepText, nil), a.tr("Keep the transcript as a .txt file"))
		}
		a.dialogFooter(t, nil, func() {
			kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(func() {
				defer kit.Changed()

				a.confirmDel = false
			})
			label := a.tr("Delete recording")
			if imported {
				label = a.tr("Remove")
			}
			kit.Button(t, kit.Danger, iconTrash, label, false).OnClick(func() {
				defer kit.Changed()

				a.confirmDel = false
				a.deleteMedia(m, !imported, a.keepText && m.TranscriptStatus == "done")
			})
		})
	})
}

// deleteMedia removes a media, writing its transcript beside the file first
// when asked; a transcript that cannot be kept stops the deletion.
func (a *App) deleteMedia(m library.Media, withFile, keepText bool) {
	if !keepText {
		a.removeMedia(m.ID, withFile)
		return
	}
	path := strings.TrimSuffix(m.Path, filepath.Ext(m.Path)) + ".txt"
	go func() {
		err := a.ASR.ExportToUnique(m.ID, "txt", asr.ExportOptions{Speakers: false, Timestamps: true}, path)
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.removeMedia(m.ID, withFile)
		})
	}()
}

// ------------------------------------------------------------------ export

// exportFormats are the transcript's formats; exportTransFormats the
// translation's. The summary saves as Markdown.
var exportFormats = []struct{ ext, name, detail string }{
	{"srt", "SRT subtitles", ".srt · timed lines for any player"},
	{"txt", "Plain text", ".txt · one line per segment"},
	{"md", "Markdown", ".md · with the summary on top"},
	{"docx", "Word document", ".docx · formatted document"},
}

var exportTransFormats = []struct{ ext, name, detail string }{
	{"srt", "SRT subtitles", ".srt · the translated lines, timed"},
	{"bilingual_srt", "Bilingual SRT", ".srt · both languages, line under line"},
	{"txt", "Plain text", ".txt · the translated lines"},
}

// openExport shows the export dialog for the media shown.
func (a *App) openExport(m library.Media) {
	if a.exportFormat == "" {
		a.exportFormat, a.exportSpeakers, a.exportTimestamps = "srt", false, true
	}
	if a.exportTransFormat == "" {
		a.exportTransFormat = "srt"
	}
	a.exportKind = 0
	a.exportTranslation = a.showTranslation && len(a.trans.Segments) > 0
	a.exportOpen = true
	if m.SummaryStatus == "done" && !a.sumLoaded {
		a.loadSummary() // the Markdown file opens with it
	}
}

func (a *App) exportDialog(t *ui.Theme) {
	if !a.exportOpen {
		return
	}
	m, ok := a.current()
	if !ok {
		a.exportOpen = false
		return
	}
	if !a.trLoaded && m.TranscriptStatus == "done" {
		return
	}
	if len(a.segs) == 0 {
		a.exportOpen = false
		return
	}
	p := pal(t)
	a.modal(t, &a.exportOpen, 460, func() {
		dialogHead(t, nil, false, a.tr("Export"),
			a.trf("%s · %d segments", m.Name, len(a.segs)), &a.exportOpen)
		a.exportKinds(t)
		ext := a.exportFormat
		switch a.exportKind {
		case 1:
			if len(a.trans.Segments) == 0 {
				ui.Text(a.tr("Translate the transcript first")).Style(s.FontSize(13), s.TextColor(p.Label3), s.Padding(12, 0))
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, f := range exportTransFormats {
					a.formatOption(t, &a.exportTransFormat, f.ext, f.name, f.detail)
				}
			})
			ext = strings.TrimPrefix(a.exportTransFormat, "bilingual_")
		case 2:
			if a.sum.ContentMarkdown == "" {
				ui.Text(a.tr("Generate the summary first")).Style(s.FontSize(13), s.TextColor(p.Label3), s.Padding(12, 0))
			}
			md := "md"
			a.formatOption(t, &md, "md", "Markdown", ".md · overview, chapters, key points")
			ext = "md"
		default:
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, f := range exportFormats {
					a.formatOption(t, &a.exportFormat, f.ext, f.name, f.detail)
				}
			})
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				transWhy := ""
				if len(a.trans.Segments) == 0 {
					transWhy = a.tr("Translate the transcript first")
				}
				transLabel := a.tr("Include translation")
				if name := langName(a.transLang); name != "" {
					transLabel = a.trf("Include %s under each line", name)
				}
				a.exportSwitch(t, transLabel, &a.exportTranslation, transWhy)
				timesWhy := ""
				if a.exportFormat == "srt" {
					timesWhy = a.tr("Subtitles are always timed")
				}
				a.exportSwitch(t, "Timestamps", &a.exportTimestamps, timesWhy)
			})
		}
		a.dialogFooter(t, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
				ui.Icon(iconFolderOpen).Style(s.FontSize(14), s.TextColor(p.Label3))
				ui.Text(displayPath(filepath.Dir(m.Path))).Style(s.FontSize(12), s.TextColor(p.Label3), s.SingleLine(true), s.MinWidth(0)).Tooltip(filepath.Dir(m.Path))
			})
		}, func() {
			kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(func() {
				defer kit.Changed()

				a.exportOpen = false
			})
			ready := a.exportKind == 0 || a.exportKind == 1 && len(a.trans.Segments) > 0 ||
				a.exportKind == 2 && a.sum.ContentMarkdown != ""
			kit.Button(t, kit.Primary, iconDownload, a.trf("Export .%s", ext), false).Disabled(!ready).OnClick(func() {
				defer kit.Changed()
				if ready {
					a.exportOpen = false
					switch a.exportKind {
					case 1:
						a.exportTranslated(m)
					case 2:
						a.exportSummary(m.ID)
					default:
						a.runExport(m)
					}
				}
			})
		})
	})
}

// exportKinds is the segmented control over what is exported.
func (a *App) exportKinds(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Padding(3), s.Gap(2), s.Radius(kit.RadiusControl), s.Background(p.Fill)).Children(func() {
		for i, name := range []string{"Transcript", "Translation", "Summary"} {
			seg := ui.ButtonBase().Key(i).Label(a.tr(name)).Role(ui.RoleTab).Checked(a.exportKind == i).
				Style(s.Grow(1), s.Width(0), s.Height(s.Fill), s.Radius(kit.RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
			if a.exportKind == i {
				kit.Raised(seg.Style(s.Background(p.Raise), s.TextColor(p.Label)))
			} else {
				seg.Style(s.TextColor(p.Label2))
			}
			seg.Children(func() { ui.Text(a.tr(name)).Style(s.FontSize(13), s.FontWeight(500)) })
			seg.OnClick(func() {
				defer kit.Changed()

				a.exportKind = i
			})
		}
	})
}

// formatOption is one format, a radio row chosen by a click.
func (a *App) formatOption(t *ui.Theme, chosen *string, ext, name, detail string) {
	p := pal(t)
	on := *chosen == ext
	card := ui.ButtonBase().Key(ext).Label(a.tr(name)).Role(ui.RoleRadio).Checked(on).
		Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(12), s.Radius(kit.RadiusCard), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Background(p.Window))
	if on {
		card.Style(s.Background(p.AccentSoft), s.BorderWidth(1), s.BorderColor(p.AccentLine))
	} else {
		card.Style(s.BorderWidth(1), s.BorderColor(p.Separator))
		card.Style(s.Hover(s.Background(p.Grouped)))
	}
	card.Children(func() {
		radio(t, on)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(a.tr(name)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label))
			ui.Text(a.tr(detail)).Style(s.FontSize(12), s.TextColor(p.Label2), s.SingleLine(true))
		})
	})
	card.OnClick(func() {
		defer kit.Changed()

		*chosen = ext
	})
}

// radio is the round mark of a choice: ink with a white dot when on.
func radio(t *ui.Theme, on bool) {
	p := pal(t)
	mark := ui.Column().Style(s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	if on {
		mark.Style(s.Background(p.Label)).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(p.Window))
		})
		return
	}
	mark.Style(s.BorderWidth(1), s.BorderColor(p.Separator2), s.Background(p.Window))
}

// exportSwitch is one option row; why, when set, says why it is off.
func (a *App) exportSwitch(t *ui.Theme, label string, on *bool, why string) {
	p := pal(t)
	label = a.tr(label)
	ui.Row().Key(label).Style(s.Width(s.Fill), s.Padding(6, 0), s.Align(s.Center)).Children(func() {
		text := ui.Text(label).Style(s.FontSize(13), s.TextColor(p.Label), s.Grow(1))
		sw := kit.ToggleSwitch(t, *on, label, func(v bool) { *on = v })
		if why != "" {
			text.Style(s.TextColor(p.Label4))
			sw.Disabled(true).Tooltip(why)
		}
	})
}

// exportTranslated saves the translation in the format chosen.
func (a *App) exportTranslated(m library.Media) {
	lang, format := a.transLang, a.exportTransFormat
	go func() {
		if _, err := a.Trans.Export(context.Background(), m.ID, lang, format); err != nil {
			a.update(func() { a.setError(err) })
		}
	}()
}

// exportOptions are the dialog's choices as the transcript service takes them.
func (a *App) exportOptions(m library.Media) asr.ExportOptions {
	opts := asr.ExportOptions{
		Speakers: a.exportSpeakers, Timestamps: a.exportTimestamps, Title: m.Name,
	}
	if a.exportTranslation && len(a.trans.Segments) > 0 {
		opts.Translation = map[int64]string{}
		for _, seg := range a.trans.Segments {
			opts.Translation[seg.SegmentID] = seg.TranslatedText
		}
	}
	if a.exportFormat == "md" {
		opts.Preamble = a.sum.ContentMarkdown
	}
	return opts
}

func (a *App) runExport(m library.Media) {
	format, opts := a.exportFormat, a.exportOptions(m)
	go func() {
		if _, err := a.ASR.ExportWith(context.Background(), m.ID, format, opts); err != nil {
			a.update(func() { a.setError(err) })
		}
	}()
}

// speakerCount is how many voices a transcript tells apart.
func speakerCount(segs []asr.Segment) int {
	seen := map[int]bool{}
	for _, seg := range segs {
		seen[seg.Speaker] = true
	}
	return len(seen)
}

// ------------------------------------------------------------------ failed

// failedDialog says a transcription stopped, where, and what to do next:
// retry, choose another model, or leave it for later.
func (a *App) failedDialog(t *ui.Theme) {
	if !a.failedOpen {
		return
	}
	m, ok := a.byID(a.failedJob.MediaID)
	if !ok {
		a.failedOpen = false
		return
	}
	p := pal(t)
	a.modal(t, &a.failedOpen, 460, func() {
		meta := []string{m.Name, durationOrDash(m)}
		if model := a.modelInUseName(); model != "" {
			meta = append(meta, model)
		}
		dialogHead(t, iconAlertTriangle, true, a.tr("Transcription failed"), strings.Join(meta, " · "), nil)
		if a.failedJob.Error != "" {
			mono(ui.Text(a.failedJob.Error)).Style(s.FontSize(12), s.TextColor(p.Label), s.Padding(10, 12), s.Radius(kit.RadiusControl), s.Background(p.Grouped), s.BorderWidth(1), s.BorderColor(p.Separator), s.Width(s.Fill)).Selectable()

		}
		detail := a.trf("“%s” could not be transcribed. The video is safe — only the text is missing.", m.Name)
		if at, ok := stoppedAt(a.failedJob, m); ok {
			detail = a.trf("“%s” stopped at %s of %s. The video is safe — only the text is incomplete.",
				m.Name, fmtDuration(at), fmtDuration(m.DurationMs))
		}
		ui.Text(detail+" "+a.tr("Check that system audio or the microphone was on while recording, or try another model in Settings › Speech.")).
			Style(s.FontSize(13), s.TextColor(p.Label2))
		a.dialogFooter(t, func() {
			kit.Button(t, kit.Ghost, nil, a.tr("Dismiss"), false).OnClick(func() {
				defer kit.Changed()

				a.failedOpen = false
			})
		}, func() {
			kit.Button(t, kit.Secondary, nil, a.tr("Open settings"), false).OnClick(func() {
				defer kit.Changed()

				a.failedOpen = false
				a.settingsTab = tabSpeech
				a.openSettings()
			})
			kit.Button(t, kit.Primary, iconRefresh, a.tr("Try again"), false).OnClick(func() {
				defer kit.Changed()

				a.failedOpen = false
				a.startTranscribe(m.ID)
			})
		})
	})
}
