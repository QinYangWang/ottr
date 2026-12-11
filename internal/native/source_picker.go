package native

import (
	"context"
	"time"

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
	a.sourceThumbGen++
	a.sourceThumbLoading = nil
	a.sourceThumbs = nil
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

// loadSourceThumbs captures a single 320px thumbnail snapshot sequentially for
// each source in the active picker tab (one OS capture session at a time to
// keep GPU/staging memory flat), reusing the live preview bitmap for the active
// display and skipping sources already captured unless force is true.
func (a *App) loadSourceThumbs(force bool) {
	if a.sourceThumbCancel != nil {
		a.sourceThumbCancel()
		a.sourceThumbCancel = nil
	}
	a.sourceThumbGen++
	gen := a.sourceThumbGen

	if force || a.sourceThumbs == nil {
		a.sourceThumbs = make(map[string]*ui.Bitmap)
	}
	sources := a.pickerSources(a.sourcePickerMode)
	if a.Preview == nil || len(sources) == 0 {
		a.sourceThumbLoading = nil
		return
	}

	var pending []capture.Source
	a.sourceThumbLoading = make(map[string]bool)
	for _, src := range sources {
		if a.sourcePickerMode != "window" && src.ID == a.sourceID && a.preview != nil {
			a.sourceThumbs[src.ID] = a.preview
		}
		if !force && a.sourceThumbs[src.ID] != nil {
			continue
		}
		a.sourceThumbLoading[src.ID] = true
		pending = append(pending, src)
	}
	if len(pending) == 0 {
		a.sourceThumbLoading = nil
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.sourceThumbCancel = cancel
	previewer := a.Preview

	go func() {
		defer cancel()
		for _, src := range pending {
			if ctx.Err() != nil {
				return
			}
			img, err := previewer.CaptureSnapshot(ctx, src.ID, 320)
			a.update(func() {
				if gen != a.sourceThumbGen || !a.sourcePickerOpen {
					return
				}
				delete(a.sourceThumbLoading, src.ID)
				if err == nil && img != nil {
					if a.sourceThumbs == nil {
						a.sourceThumbs = make(map[string]*ui.Bitmap)
					}
					a.sourceThumbs[src.ID] = ui.NewBitmap(img)
				}
			})
		}
	}()
}

// sourcePickerDialog renders the standalone popup modal with live visual
// thumbnails of available screens and windows.
func (a *App) sourcePickerDialog(c *ui.Context, t *ui.Theme) {
	if !a.sourcePickerOpen {
		if a.sourceThumbCancel != nil || len(a.sourceThumbs) > 0 {
			a.stopSourceThumbs()
		}
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		a.closeSourcePicker()
		return
	}
	p := pal(t)
	winW, _ := c.Size()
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

	a.modal(c, t, &a.sourcePickerOpen, modalW, func() {
		// Header row: title/subtitle on left, mode switcher + refresh + close on right.
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(17).FontWeight(600).LetterSpacing(-0.2).TextColor(p.Label)
				ui.Text(c, subtitle).FontSize(12).TextColor(p.Label3)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				a.sourcePickerTab(c, t, "screen", barScreen.outline, a.tr("Screen"))
				a.sourcePickerTab(c, t, "window", barWindow.outline, a.tr("Window"))
				refreshBtn := kit.Button(c.Key("source-picker-refresh"), t, kit.Secondary, iconRefresh, a.tr("Refresh"), false)
				if refreshBtn.Clicked() {
					a.refreshSources(true)
					a.loadSourceThumbs(true)
				}
				closeBtn := kit.ButtonShell(c.Key("source-picker-close"), a.tr("Close")).Size(28, 28).Background(p.Fill).TextColor(p.Label2)
				closeBtn.Children(func() { ui.Icon(c, iconClose).FontSize(13) })
				if closeBtn.Clicked() {
					a.closeSourcePicker()
				}
			})
		})

		// Thumbnail grid body.
		if len(sources) == 0 {
			ui.Column(c).FillWidth().Height(220).Center().Gap(8).Radius(kit.RadiusCard).Background(p.Fill).Children(func() {
				ic := barScreen.outline
				if a.sourcePickerMode == "window" {
					ic = barWindow.outline
				}
				ui.Icon(c, ic).FontSize(28).TextColor(p.Label3)
				ui.Text(c, emptyText).FontSize(13).TextColor(p.Label2)
			})
			return
		}

		thumbH := float32(142)
		if cols == 2 {
			thumbH = 160
		}

		ui.Scroll(c).FillWidth().MaxHeight(460).ScrollbarStyle(kit.PopupScrollbar).Children(func() {
			ui.Column(c).FillWidth().Gap(12).Padding(2, 16, 4, 2).Children(func() {
				for rowStart := 0; rowStart < len(sources); rowStart += cols {
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Stretch).Children(func() {
						for col := 0; col < cols; col++ {
							idx := rowStart + col
							if idx >= len(sources) {
								ui.Box(c).Grow(1).MinWidth(0)
								continue
							}
							a.sourcePickerCard(c, t, sources[idx], thumbH)
						}
					})
				}
			})
		})
	})
}

func (a *App) sourcePickerTab(c *ui.Context, t *ui.Theme, mode string, icon *ui.SVG, label string) {
	p := pal(t)
	active := a.sourcePickerMode == mode
	b := kit.ButtonShell(c.Key("picker-tab-"+mode), label).Height(28).Padding(0, 10).Radius(8).Cursor(ui.CursorPointer)
	ink := p.Label2
	if active {
		b.Background(p.AccentSoft).Border(1, p.Accent)
		ink = p.AccentInk
	} else {
		b.Background(p.Fill).Border(1, p.Separator2)
		if b.Hovered() {
			b.Background(p.Hover)
			ink = p.Label
		}
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(14).TextColor(ink).Shrink(0)
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ink).SingleLine()
		})
	})
	if b.Clicked() && !active {
		a.sourcePickerMode = mode
		a.refreshSources(false)
		a.loadSourceThumbs(false)
	}
}

func (a *App) sourcePickerCard(c *ui.Context, t *ui.Theme, src capture.Source, thumbH float32) {
	p := pal(t)
	selected := src.ID == a.sourceID
	thumb := a.sourceThumbs[src.ID]
	loading := a.sourceThumbLoading[src.ID]

	card := ui.Column(c.Key("src-card-" + src.ID)).
		Grow(1).MinWidth(0).Padding(8).Gap(8).Radius(12).
		Label(src.Name).Role(ui.RoleButton).Cursor(ui.CursorPointer)

	bg := p.Fill
	border := p.Separator2
	borderW := float32(1)
	if selected {
		bg = p.AccentSoft
		border = p.Accent
		borderW = 2
	} else if card.Hovered() {
		bg = p.Hover
		border = p.Label3
	}
	card.Background(bg).Border(borderW, border)

	card.Children(func() {
		// 16:9 thumbnail preview box.
		ui.Column(c).FillWidth().Height(thumbH).Radius(8).Clip().Background(p.Media).Center().Children(func() {
			if thumb != nil {
				ui.Image(c, thumb).Fill().Fit(ui.Contain).Label(src.Name)
			} else {
				ui.Column(c).FillWidth().FillHeight().Center().Gap(6).Children(func() {
					if loading {
						spinner(c, t, a.tr("Loading preview"), 18).TextColor(onMedia())
					} else {
						ic := barScreen.outline
						if src.Kind == "window" {
							ic = barWindow.outline
						}
						ui.Icon(c, ic).FontSize(26).TextColor(onMedia()).Opacity(0.6)
					}
					if src.Detail != "" {
						ui.Text(c, src.Detail).FontSize(11).TextColor(onMedia()).Opacity(0.6).SingleLine()
					}
				})
			}
			if selected {
				ui.Row(c).Attach(ui.AnchorTopRight, ui.AnchorTopRight).Top(6).Right(6).
					Padding(2, 7).Radius(99).Background(p.Accent).AlignItems(ui.Center).
					Children(func() {
						ui.Text(c, a.tr("Selected")).FontSize(10).FontWeight(600).TextColor(onMedia()).SingleLine()
					})
			}
		})

		// Caption row: small source icon + title + optional resolution.
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(0, 2).Children(func() {
			ic := barScreen.outline
			if src.Kind == "window" {
				ic = barWindow.outline
			}
			iconColor := p.Label2
			if selected {
				iconColor = p.Accent
			}
			ui.Icon(c, ic).FontSize(16).TextColor(iconColor).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, src.Name).FontSize(12.5).FontWeight(500).TextColor(p.Label).SingleLine()
				if src.Detail != "" {
					ui.Text(c, src.Detail).FontSize(11).TextColor(p.Label3).SingleLine()
				}
			})
		})
	})

	if card.Clicked() {
		if src.ID != a.sourceID {
			a.chooseSource(src.ID)
		}
		a.closeSourcePicker()
	}
}
