package native

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/library"
	"ottr/internal/native/kit"
)

// The library's views: what the sidebar and the filter chips choose.
const (
	filterAll        = ""
	filterRecordings = "recording"
	filterImports    = "import"
	filterSummary    = "summary"
	filterAttention  = "attention"
)

// matchesFilter reports whether a media belongs in a library view.
func matchesFilter(m library.Media, filter string) bool {
	switch filter {
	case filterRecordings, filterImports:
		return m.Source == filter
	case filterSummary:
		return m.SummaryStatus == "done"
	case filterAttention:
		return m.TranscriptStatus == "error"
	}
	return true
}

// visibleMedia is the library as the view chosen shows it.
func (a *App) visibleMedia() []library.Media {
	if a.filter == filterAll {
		return a.media
	}
	var out []library.Media
	for _, m := range a.media {
		if matchesFilter(m, a.filter) {
			out = append(out, m)
		}
	}
	return out
}

func (a *App) countOf(filter string) int {
	n := 0
	for _, m := range a.media {
		if matchesFilter(m, filter) {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------- the frame

// sidebarVisible says whether the sidebar is drawn: shown by default where
// the window is wide, hidden behind the toolbar toggle where it is not, and
// replaced by the tab bar in the narrow window.
func (a *App) sidebarVisible(layout string) bool {
	switch layout {
	case "wide":
		return !a.sidebarToggled
	case "mid":
		return a.sidebarToggled
	}
	return false
}

// toolbar is a page's 52px bar, the strip the window controls sit in: what the
// page is on the left, the recording island in the middle, the page's tools on
// the right, and drag room everywhere else. Where the sidebar is hidden it
// starts with the toggle that shows it and the wordmark.
func (a *App) toolbar(c *ui.Context, t *ui.Theme, lead, tools func()) {
	p := pal(t)
	bar := c.TitleBar()
	width, _ := c.Size()
	layout := layoutOf(width)
	left := float32(20)
	if !a.sidebarVisible(layout) {
		left = 10 + bar.Left
	}
	ui.Row(c).FillWidth().Height(max(bar.Height, float32(kit.ToolbarHeight))).Shrink(0).
		Padding(0, bar.Right+8, 0, left).Gap(8).AlignItems(ui.Center).
		Background(p.Window).BorderWidth(0, 0, 1, 0).BorderColor(p.Separator).DragWindow().Children(func() {
		_, detail := a.current()
		leadRow := ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center)
		if a.recording {
			leadRow.Basis(0)
		}
		leadRow.Children(func() {
			// The way back to a hidden sidebar: the wide window hides it with the
			// sidebar's own toggle, the mid one by default.
			if layout != "narrow" && !a.sidebarVisible(layout) {
				kit.IconButton(c, t, iconPanelLeft, a.tr("Show Sidebar"), func() { a.sidebarToggled = !a.sidebarToggled })
			}
			if !a.sidebarVisible(layout) && !(layout == "narrow" && (detail || a.settingsOpen)) {
				wordmark(c, t)
				ui.Box(c).Width(1).Height(22).Shrink(0).Background(p.Separator)
			}
			if lead != nil {
				lead()
			}
		})
		a.recordingIsland(c, t)
		toolsRow := ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Justify(ui.End)
		if a.recording {
			toolsRow.Grow(1).Basis(0).Shrink(1).MinWidth(0)
		}
		toolsRow.Children(func() {
			if tools != nil {
				tools()
			}
		})
	})
}

// toolbarTitle is the title of a toolbar and the line under it.
func toolbarTitle(c *ui.Context, t *ui.Theme, title, detail string) {
	p := pal(t)
	ui.Column(c).MinWidth(0).Shrink(1).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(700).LetterSpacing(-0.2).TextColor(p.Label).SingleLine()
		if detail != "" {
			ui.Text(c, detail).FontSize(11.5).TextColor(p.Label3).SingleLine()
		}
	})
}

// recordingIsland says a recording runs, for how long, and stops or pauses
// it: a black capsule in the middle of every toolbar while it records.
func (a *App) recordingIsland(c *ui.Context, t *ui.Theme) {
	if !a.recording {
		return
	}
	island := ui.Row(c).Label(a.tr("Recording")).Height(34).Padding(0, 4, 0, 14).Radius(kit.RadiusPill).
		Gap(10).AlignItems(ui.Center).Shrink(0).Background(ui.Hex("#0B0B0C"))
	kit.DialogShadow(island, t)
	island.Children(func() {
		dot := ui.Box(c).Size(9, 9).Radius(4.5).Background(ui.Hex("#FF453A"))
		if !a.recordingPaused {
			dot.Opacity(float32(0.35 + 0.65*dot.Loop("pulse", 1100*time.Millisecond, ui.EaseInOut)))
		}
		ui.Text(c, fmtClock(a.recordingElapsed().Milliseconds())).FontSize(14).FontWeight(600).
			FontFeatures("tnum").TextColor(onMedia()).SingleLine()
		pauseLabel, pauseIcon := a.tr("Pause"), iconPause
		if a.recordingPaused {
			pauseLabel, pauseIcon = a.tr("Resume"), iconPlay
		}
		pause := ui.ButtonBase(c).Label(pauseLabel).Tooltip(pauseLabel).Size(26, 26).Radius(13).Center().
			Background(ui.Hex("#2C2C2E")).TextColor(onMedia()).Disabled(a.busy).Cursor(ui.CursorPointer)
		pause.Children(func() { ui.Icon(c, pauseIcon).FontSize(13) })
		if pause.Clicked() && !a.busy {
			a.Rec.SetPaused(!a.recordingPaused)
		}
		stop := ui.ButtonBase(c).Label(a.tr("Stop recording")).Tooltip(a.tr("Stop")).Size(26, 26).Radius(13).
			Center().Background(ui.Hex("#FF453A")).Disabled(a.busy).Cursor(ui.CursorPointer)
		stop.Children(func() { ui.Box(c).Size(9, 9).Radius(2).Background(onMedia()) })
		if stop.Clicked() && !a.busy {
			a.stopRecording(false)
		}
	})
}

// ---------------------------------------------------------------- sidebar

// navSidebar is the 240px sidebar, full height: the wordmark, New Recording,
// the library and its collections, the speakers, and at the bottom the disk
// and Settings.
func (a *App) navSidebar(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	bar := c.TitleBar()
	width, _ := c.Size()
	ui.Column(c).Width(sidebarWidth).Shrink(0).FillHeight().Padding(0, 10, 10, 10).
		Background(p.Sidebar).BorderWidth(0, 1, 0, 0).BorderColor(p.Separator).Children(func() {
		ui.Row(c).FillWidth().Height(max(bar.Height, float32(kit.ToolbarHeight))).Shrink(0).
			Padding(0, 0, 0, 10+bar.Left).AlignItems(ui.Center).DragWindow().Children(func() {
			wordmark(c, t)
			ui.Spacer(c)
			if layoutOf(width) != "narrow" {
				kit.IconButton(c, t, iconPanelLeft, a.tr("Hide Sidebar"), func() { a.sidebarToggled = !a.sidebarToggled })
			}
		})
		if !a.loadedSpeakers {
			a.loadSpeakers()
		}
		a.navRecord(c, t)
		navLabel(c, t, a.tr("Library"))
		a.navFilter(c, t, iconLibrary, "All Media", filterAll)
		a.navFilter(c, t, iconVideo, "Recordings", filterRecordings)
		a.navFilter(c, t, iconImport, "Imports", filterImports)
		navLabel(c, t, a.tr("Collections"))
		a.navFilter(c, t, iconSparkles, "Summaries", filterSummary)
		a.navFilter(c, t, iconAlertTriangle, "Needs Attention", filterAttention)
		navLabel(c, t, a.tr("People"))
		if a.navRow(c, t, iconSpeakers, "Speakers", strconv.Itoa(len(a.speakerLib)), a.settingsOpen && a.settingsTab == 3, false) {
			a.showSpeakers()
		}
		ui.Spacer(c)
		a.statusCard(c, t)
		ui.Box(c).Height(4)
		if a.navRow(c, t, iconSettings, "Settings", "", a.settingsOpen && a.settingsTab != 3, false) {
			if a.settingsTab == 3 {
				a.settingsTab = 0
			}
			a.openSettings()
			a.closeDetail()
		}
	})
}

func navLabel(c *ui.Context, t *ui.Theme, text string) {
	ui.Row(c).Padding(16, 10, 4, 10).Children(func() { kit.SidebarLabel(c, t, text) })
}

// navRecord is the way to the recorder: "New Recording" with a red dot, or the
// recording that runs and its clock.
func (a *App) navRecord(c *ui.Context, t *ui.Theme) {
	_, detail := a.current()
	on := !a.settingsOpen && a.recorderOpen && (!detail || a.recording)
	label, count := "New Recording", ""
	if a.recording {
		label, count = "Recording", fmtDuration(a.recordingElapsed().Milliseconds())
	}
	if a.navRow(c, t, nil, label, count, on, a.recording) {
		a.showRecorder()
	}
}

// navFilter is one library view in the sidebar.
func (a *App) navFilter(c *ui.Context, t *ui.Theme, icon *ui.SVG, label, filter string) {
	_, detail := a.current()
	on := !a.settingsOpen && !a.recorderOpen && !detail && a.filter == filter
	if a.navRow(c, t, icon, label, strconv.Itoa(a.countOf(filter)), on, false) {
		a.closeSettings()
		a.filter = filter
		a.recorderOpen = false
		a.closeDetail()
		a.reload()
	}
}

// navRow is one 30px row of the sidebar: an accent icon (a red dot when icon
// is nil), the label, and a count. live tints it red while recording.
func (a *App) navRow(c *ui.Context, t *ui.Theme, icon *ui.SVG, label, count string, on, live bool) bool {
	p := pal(t)
	label = a.tr(label)
	row := ui.ButtonBase(c.Key(label)).Label(label).FillWidth().Height(30).Padding(0, 10).Gap(9).
		Radius(kit.RadiusControl).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
	ink := p.Label
	switch {
	case live:
		row.Background(p.RedSoft)
		ink = p.RedInk
	case on:
		row.Background(p.Selected)
	case row.Hovered():
		row.Background(p.Hover)
	}
	row.Children(func() {
		if icon == nil {
			ui.Box(c).Size(12, 12).Radius(6).Shrink(0).Margin(0, 2, 0, 3).Background(p.Red).
				Shadow(0, 0, 0, 2.5, p.RedSoft)
		} else {
			ui.Icon(c, icon).FontSize(17).TextColor(p.Accent).Shrink(0)
		}
		text := ui.Text(c, label).FontSize(13).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		if on || live {
			text.FontWeight(600)
		}
		if count != "" {
			n := ui.Text(c, count).FontSize(12).FontFeatures("tnum").TextColor(p.Label3)
			if live {
				n.TextColor(p.RedInk).FontWeight(600)
			}
		}
	})
	return row.Clicked()
}

// showRecorder opens the recorder: the capture page, or the live page while
// recording.
func (a *App) showRecorder() {
	a.closeSettings()
	a.closeDetail()
	a.recorderOpen = true
}

// showSpeakers opens the speaker library.
func (a *App) showSpeakers() {
	a.settingsTab = 3
	a.openSettings()
	a.closeDetail()
}

// meter is the 4px bar a share is drawn with, a download or the disk.
func meter(c *ui.Context, t *ui.Theme, value, width float32) {
	p := pal(t)
	bar := ui.Box(c).Height(4).Radius(2).Background(p.Fill)
	if width > 0 {
		bar.Width(width).Shrink(0)
	} else {
		bar.FillWidth()
	}
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * min(max(value, 0), 1), H: r.H}, p.Accent, 2)
	})
}

// statusCard is the room left on the volume recordings go to, seen before it
// matters: how much is available, and how much of the disk is used.
func (a *App) statusCard(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if !a.details.loaded {
		a.loadDetails()
	}
	d := a.details
	ui.Column(c).FillWidth().Padding(10).Gap(7).Radius(kit.RadiusCard).Border(1, p.Separator).
		Background(p.Cell).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Storage")).FontSize(11.5).TextColor(p.Label2).Grow(1)
			text := "—"
			switch {
			case d.freeErr != "":
				text = a.tr("Unknown")
			case d.free > 0:
				text = a.trf("%s available", fmtSize(int64(d.free)))
			}
			label := ui.Text(c, text).FontSize(11.5).FontFeatures("tnum").TextColor(p.Label2)
			if d.freeErr != "" {
				label.Tooltip(d.freeErr)
			}
		})
		used := float32(0)
		if d.total > 0 && d.free < d.total {
			used = float32(d.total-d.free) / float32(d.total)
		}
		meter(c, t, used, 0)
	})
}

// tabBar is the narrow window's way around, at the bottom: Library, Record,
// Speakers and Settings.
func (a *App) tabBar(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	_, detail := a.current()
	recorder := !a.settingsOpen && a.recorderOpen && (!detail || a.recording)
	ui.Row(c).FillWidth().Height(60).Shrink(0).Padding(0, 0, 4, 0).Background(p.Sidebar).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
		tab := func(icon *ui.SVG, label string, on bool, open func()) {
			btn := ui.ButtonBase(c.Key(label)).Label(a.tr(label)).Grow(1).Basis(0).FillHeight().Center().
				Cursor(ui.CursorPointer)
			ink := p.Label3
			if on {
				ink = p.Accent
			}
			btn.Children(func() {
				ui.Column(c).AlignItems(ui.Center).Gap(3).Children(func() {
					if icon == nil {
						ui.Column(c).Size(22, 22).Radius(11).Border(2, ink).Center().Children(func() {
							ui.Box(c).Size(12, 12).Radius(6).Background(p.Red)
						})
					} else {
						ui.Icon(c, icon).FontSize(21).TextColor(ink)
					}
					ui.Text(c, a.tr(label)).FontSize(10.5).FontWeight(500).TextColor(ink).SingleLine()
				})
			})
			if btn.Clicked() {
				open()
			}
		}
		tab(iconLibrary, "Library", !a.recorderOpen && !a.settingsOpen, func() {
			a.closeSettings()
			a.filter = filterAll
			a.recorderOpen = false
			a.closeDetail()
			a.reload()
		})
		tab(nil, "Record", recorder, a.showRecorder)
		tab(iconSpeakers, "Speakers", a.settingsOpen && a.settingsTab == 3, a.showSpeakers)
		tab(iconSettings, "Settings", a.settingsOpen && a.settingsTab != 3, func() {
			if a.settingsTab == 3 {
				a.settingsTab = 0
			}
			a.openSettings()
			a.closeDetail()
		})
	})
}

// recordButton is the red capsule that starts a recording: a white dot and
// the label; lg makes it 40px.
func recordButton(c *ui.Context, t *ui.Theme, label string, lg bool) ui.Element {
	p := pal(t)
	height, pad, size := float32(kit.ControlHeight), float32(14), float32(13)
	if lg {
		height, pad, size = 40, 20, 14
	}
	btn := ui.ButtonBase(c).Label(label).Height(height).Padding(0, pad).Radius(kit.RadiusPill).Shrink(0).
		Center().Background(p.Red).Cursor(ui.CursorPointer)
	if btn.Hovered() && !btn.IsDisabled() {
		btn.Background(p.Red.Mix(ui.RGB(0, 0, 0), 0.08))
	}
	if btn.IsDisabled() {
		btn.Opacity(0.5)
	}
	btn.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(size-3, size-3).Radius((size - 3) / 2).Background(onMedia())
			ui.Text(c, label).FontSize(size).FontWeight(600).TextColor(onMedia()).SingleLine()
		})
	})
	return btn
}
