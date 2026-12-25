package native

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
	"ottr/internal/sysres"
)

// openSourcePicker opens the visual thumbnail grid modal for choosing a screen
// or window to record, refreshes the source list, and starts grabbing live
// preview thumbnails in the background.
func (a *App) openSourcePicker(mode string) {
	if a.recording || a.busy {
		return
	}
	if mode != "screen" && mode != "window" {
		mode = "screen"
	}
	a.sourcePickerMode = mode
	a.sourcePickerOpen = true
	a.refreshSources(false)
	a.loadSourceThumbs(false)
}

func (a *App) closeSourcePicker() {
	a.sourcePickerOpen = false
	a.stopSourceThumbs()
}

func (a *App) stopSourceThumbs() {
	hadThumbs := len(a.sourceThumbs) > 0
	if a.sourceThumbCancel != nil {
		a.sourceThumbCancel()
		a.sourceThumbCancel = nil
	}
	a.sourceThumbQueue = nil
	a.sourceThumbMode = ""
	a.sourceThumbGen++
	a.sourceThumbLoading = nil
	a.sourceThumbs = nil
	a.sourceThumbFailed = nil
	if hadThumbs {
		sysres.ScheduleReclaim(300 * time.Millisecond)
	}
}

func (a *App) pickerSources(mode string) []capture.Source {
	if mode == "window" {
		return a.sourcesOfKind("window")
	}
	displays := a.sourcesOfKind("display")
	if len(displays) == 0 {
		displays = a.sourcesOfKind("screen")
	}
	return displays
}

// loadSourceThumbs captures 320px thumbnails sequentially on one background
// worker per picker session (one OS capture session at a time to keep GPU
// memory flat). Periodic source refreshes only enqueue newly discovered
// sources: they never cancel work already in flight, so slow or lower cards
// always get their turn. force cancels the current pass and retries everything,
// including sources whose previous capture failed.
func (a *App) loadSourceThumbs(force bool) {
	restart := force || a.sourceThumbCancel == nil || a.sourceThumbMode != a.sourcePickerMode
	if restart && a.sourceThumbCancel != nil {
		a.sourceThumbCancel()
	}
	if a.Preview == nil {
		if restart {
			a.sourceThumbCancel = nil
			a.sourceThumbQueue = nil
		}
		a.sourceThumbLoading = nil
		return
	}

	if restart {
		ctx, cancel := context.WithCancel(context.Background())
		queue := make(chan string, 512)
		a.sourceThumbCancel = cancel
		a.sourceThumbQueue = queue
		a.sourceThumbMode = a.sourcePickerMode
		a.sourceThumbGen++
		gen := a.sourceThumbGen
		if force || a.sourceThumbs == nil {
			a.sourceThumbs = make(map[string]*ui.Bitmap)
		}
		if force || a.sourceThumbFailed == nil {
			a.sourceThumbFailed = make(map[string]bool)
		}
		a.sourceThumbLoading = make(map[string]bool)

		previewer := a.Preview
		go func() {
			defer cancel()
			for {
				select {
				case <-ctx.Done():
					return
				case id := <-queue:
					if id == "" || ctx.Err() != nil {
						continue
					}
					img, err := previewer.CaptureSnapshot(ctx, id, 320)
					a.update(func() {
						if gen != a.sourceThumbGen {
							return
						}
						delete(a.sourceThumbLoading, id)
						if ctx.Err() != nil {
							return
						}
						if err == nil && img != nil {
							if a.sourceThumbs == nil {
								a.sourceThumbs = make(map[string]*ui.Bitmap)
							}
							a.sourceThumbs[id] = ui.NewBitmap(img)
							delete(a.sourceThumbFailed, id)
						} else {
							if a.sourceThumbFailed == nil {
								a.sourceThumbFailed = make(map[string]bool)
							}
							a.sourceThumbFailed[id] = true
						}
					})
				}
			}
		}()
	}

	sources := a.pickerSources(a.sourcePickerMode)
	for _, src := range sources {
		if !force && (a.sourceThumbs[src.ID] != nil || a.sourceThumbFailed[src.ID] || a.sourceThumbLoading[src.ID]) {
			continue
		}
		if a.sourceThumbLoading == nil {
			a.sourceThumbLoading = make(map[string]bool)
		}
		a.sourceThumbLoading[src.ID] = true
		select {
		case a.sourceThumbQueue <- src.ID:
		default:
			// Queue capacity is far above any real window count; if a synthetic
			// overflow ever happens, clear loading so a later refresh retries it.
			delete(a.sourceThumbLoading, src.ID)
		}
	}

}

// sourcePickerDialog renders the standalone popup modal with live visual
// thumbnails of available screens and windows.
func (a *App) sourcePickerDialog(t *ui.Theme) {
	if !a.sourcePickerOpen {
		if a.sourceThumbCancel != nil || len(a.sourceThumbs) > 0 {
			a.stopSourceThumbs()
		}
		return
	}
	if kit.Shortcut(0, ui.KeyEscape, "source-picker-escape") {
		a.closeSourcePicker()
		return
	}
	p := pal(t)
	winW, winH := winSize()
	modalW := min(max(winW-64, 480), 860)
	cols := 3
	if modalW < 660 {
		cols = 2
	}

	title := a.tr("Select screen")
	subtitle := a.tr("Choose the screen you want to record")
	emptyText := a.tr("No display to record")
	if a.sourcePickerMode == "window" {
		title = a.tr("Select windows")
		subtitle = a.tr("Choose the window you want to record")
		emptyText = a.tr("No visible window to record")
	}

	sources := a.pickerSources(a.sourcePickerMode)

	a.modal(t, &a.sourcePickerOpen, modalW, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(title).Style(s.FontSize(19), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
				ui.Text(subtitle).Style(s.FontSize(13), s.TextColor(p.Label2))
			})
			kit.IconButton(t, iconClose, a.tr("Close"), a.closeSourcePicker)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Height(34), s.Padding(3), s.Gap(2), s.Radius(kit.RadiusControl), s.Background(p.Fill)).Children(func() {
				a.sourcePickerTab(t, "screen", barScreen.outline, a.tr("Screen"))
				a.sourcePickerTab(t, "window", barWindow.outline, a.tr("Window"))
			})
			ui.Spacer()
			refreshBtn := kit.Button(t, kit.Secondary, iconRefresh, a.tr("Refresh"), false)
			refreshBtn.OnClick(func() {
				defer kit.Changed()

				a.refreshSources(true)
				a.loadSourceThumbs(true)
			})
		})

		// Thumbnail grid body.
		if len(sources) == 0 {
			ui.Column().Style(s.Width(s.Fill), s.Height(220), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Radius(kit.RadiusCard), s.Background(p.Fill)).Children(func() {
				ic := barScreen.outline
				if a.sourcePickerMode == "window" {
					ic = barWindow.outline
				}
				ui.Icon(ic).Style(s.FontSize(28), s.TextColor(p.Label3))
				ui.Text(emptyText).Style(s.FontSize(13), s.TextColor(p.Label2))
			})
			return
		}

		thumbH := float32(142)
		if cols == 2 {
			thumbH = 160
		}

		gridMaxH := min(float32(640), max(float32(220), winH-280))
		kit.ScrollView("source_picker/1").Style(s.Width(s.Fill), s.MaxHeight(gridMaxH)).ScrollbarStyle(kit.PopupScrollbar).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(2, 16, 4, 2)).Children(func() {
				for rowStart := 0; rowStart < len(sources); rowStart += cols {
					ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Stretch)).Children(func() {
						for col := 0; col < cols; col++ {
							idx := rowStart + col
							if idx >= len(sources) {
								ui.Box().Style(s.Grow(1), s.MinWidth(0))
								continue
							}
							a.sourcePickerCard(t, sources[idx], thumbH)
						}
					})
				}
			})
		})
	})
}

func (a *App) sourcePickerTab(t *ui.Theme, mode string, icon *ui.SVG, label string) {
	p := pal(t)
	active := a.sourcePickerMode == mode
	b := kit.ButtonShell(label).Style(s.Height(s.Fill)).Style(s.Padding(0, 11)).Style(s.Radius(kit.RadiusMD)).Style(s.Cursor(s.CursorPointer))
	ink := p.Label2
	hoverInk := ink
	if active {
		kit.Raised(b.Style(s.Background(p.Raise), s.TextColor(p.Label)))
		ink = p.Accent
	} else {
		b.Group().Style(s.Hover(s.Background(p.Hover)))
		hoverInk = p.Label
	}
	b.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.FontSize(14), s.TextColor(ink), s.GroupHover(s.TextColor(hoverInk)), s.NoShrink(true))
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(ink), s.GroupHover(s.TextColor(hoverInk)), s.SingleLine(true))
		})
	})
	b.OnClick(func() {
		defer kit.Changed()
		if !active {
			a.sourcePickerMode = mode
			a.refreshSources(false)
			a.loadSourceThumbs(false)
		}
	})
}

func (a *App) sourcePickerCard(t *ui.Theme, src capture.Source, thumbH float32) {
	p := pal(t)
	selected := src.ID == a.sourceID
	thumb := a.sourceThumbs[src.ID]
	loading := a.sourceThumbLoading[src.ID]

	card := ui.Column().Key("src-card-"+src.ID).
		Style(s.Grow(1), s.MinWidth(0), s.Padding(8), s.Gap(8), s.Radius(12), s.Cursor(s.CursorPointer)).Label(src.Name).Role(ui.RoleButton)

	bg := p.Fill
	border := p.Separator2
	borderW := float32(1)
	if selected {
		bg = p.AccentSoft
		border = p.Accent
		borderW = 2
	}
	card.Style(s.Background(bg), s.BorderWidth(borderW), s.BorderColor(border))
	if !selected {
		card.Style(s.Hover(s.Background(p.Hover), s.BorderColor(p.Label3)))
	}

	card.Children(func() {
		// 16:9 thumbnail preview box.
		// Until a real image lands (loading or capture failed) the box uses a
		// neutral surface and readable ink, never a black media rectangle.
		thumbBox := ui.Column().Style(s.Width(s.Fill), s.Height(thumbH), s.Radius(8), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center))
		if thumb != nil {
			thumbBox.Style(s.Background(p.Media))
		} else {
			thumbBox.Style(s.Background(p.Cell))
		}
		thumbBox.Children(func() {
			if thumb != nil {
				ui.Image(thumb).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill)).Label(src.Name)
			} else {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
					if loading {
						spinner(t, a.tr("Loading preview"), 18).Style(s.TextColor(p.Label2))
					} else {
						ic := barScreen.outline
						if src.Kind == "window" {
							ic = barWindow.outline
						}
						ui.Icon(ic).Style(s.FontSize(24), s.TextColor(p.Label2))
					}
					if loading {
						ui.Text(a.tr("Loading preview")).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true))
					} else {
						ui.Text(a.tr("Preview unavailable")).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true))
					}
				})
			}
			if selected {
				ui.Row().Style(s.Attach(s.AnchorTopRight, s.AnchorTopRight), s.Top(6), s.Right(6), s.Padding(2, 7), s.Radius(99), s.Background(p.Accent), s.Align(s.Center)).
					Children(func() {
						ui.Text(a.tr("Selected")).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(onMedia()), s.SingleLine(true))
					})
			}
		})

		// Caption row: small source icon + title + optional resolution.
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(0, 2)).Children(func() {
			ic := barScreen.outline
			if src.Kind == "window" {
				ic = barWindow.outline
			}
			iconColor := p.Label2
			if selected {
				iconColor = p.Accent
			}
			ui.Icon(ic).Style(s.FontSize(16), s.TextColor(iconColor), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(src.Name).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true))
				if src.Detail != "" {
					ui.Text(src.Detail).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true))
				}
			})
		})
	})

	card.OnClick(func() {
		defer kit.Changed()

		if src.ID != a.sourceID {
			a.chooseSource(src.ID)
		}
		a.closeSourcePicker()
	})
}
