package native

import (
	"fmt"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/sysres"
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

// appTopBar is QQ's full-width desktop title strip: the brand on the left,
// optional performance stats beside it, window controls on the right, and drag
// room between them.
func (a *App) appTopBar(c *ui.Context, t *ui.Theme) {
	bar := c.TitleBar()
	ui.Row(c).FillWidth().Height(TitleBarHeight).Shrink(0).
		Padding(0, bar.Right+12, 0, bar.Left+16).Gap(10).AlignItems(ui.Center).
		Background(kit.Chrome(t)).DragWindow().Children(func() {
		wordmark(c, t)
		if a.perfMonitor {
			a.perfBadge(c, t)
		}
		ui.Spacer(c)
		a.windowButtons(c, t)
	})
}

const perfInterval = time.Second

func (a *App) perfBadge(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	now := time.Now()
	if a.perfAt.IsZero() || now.Sub(a.perfAt) >= perfInterval {
		a.samplePerfNow()
	}
	c.After(perfInterval)
	ui.Row(c).Height(22).Padding(2, 8, 0, 8).Margin(1, 0, 0, 0).Radius(kit.RadiusSM).AlignItems(ui.Center).
		Background(p.Hover).Shrink(0).Tooltip(a.perfTooltip()).Children(func() {
		mono(ui.Text(c, a.perfSummary())).FontSize(11).LineHeight(1).TextColor(p.Label2).SingleLine()
	})
}

func (a *App) perfSummary() string {
	return formatPerfFull(a.perfCPU, a.perfMem, a.perfASRProcs, a.perfASRCPU, a.perfASRMem,
		a.perfLlamaProcs, a.perfLlamaCPU, a.perfLlamaMem)
}

func (a *App) perfTooltip() string {
	ottrCPU := max(0, a.perfCPU-a.perfASRCPU-a.perfLlamaCPU)
	var ottrMem uint64
	sidecarMem := a.perfASRMem + a.perfLlamaMem
	if a.perfMem >= sidecarMem {
		ottrMem = a.perfMem - sidecarMem
	}
	asrLine := a.tr("Idle")
	if a.perfASRProcs > 0 {
		asrLine = formatPerf(a.perfASRCPU, a.perfASRMem)
	}
	llamaLine := a.tr("Idle")
	if a.perfLlamaProcs > 0 {
		llamaLine = formatPerf(a.perfLlamaCPU, a.perfLlamaMem)
	}
	return fmt.Sprintf("Ottr: %s\nCrispASR: %s\nllama-server: %s",
		formatPerf(ottrCPU, ottrMem), asrLine, llamaLine)
}

func (a *App) samplePerfNow() {
	now := time.Now()
	nextCPU := map[int]uint64{}

	selfMem := sysres.Process().RSS
	selfCPU := sysres.CPUTime()
	nextCPU[0] = selfCPU

	var selfDelta, asrDelta, llamaDelta uint64
	if prev, ok := a.perfPrevCPU[0]; ok && selfCPU >= prev {
		selfDelta = selfCPU - prev
	}
	sampleSidecar := func(pids []int) (procs int, mem uint64, delta uint64) {
		procs = len(pids)
		for _, pid := range pids {
			mem += sysres.ProcessByPID(pid).RSS
			wCPU := sysres.CPUTimeByPID(pid)
			nextCPU[pid] = wCPU
			if prev, ok := a.perfPrevCPU[pid]; ok {
				if wCPU >= prev {
					delta += wCPU - prev
				}
			} else if !a.perfAt.IsZero() {
				delta += wCPU
			}
		}
		return procs, mem, delta
	}

	var asrMem, llamaMem uint64
	var asrProcs, llamaProcs int
	if a.ASR != nil {
		asrProcs, asrMem, asrDelta = sampleSidecar(a.ASR.WorkerPIDs())
	}
	if a.Trans != nil {
		llamaProcs, llamaMem, llamaDelta = sampleSidecar(a.Trans.WorkerPIDs())
	}

	if !a.perfAt.IsZero() {
		if dt := now.Sub(a.perfAt).Seconds(); dt > 0 {
			cores := float64(max(runtime.NumCPU(), 1))
			toPct := func(ticks uint64) float64 {
				return min(100, max(0, (float64(ticks)/1e7)/(dt*cores)*100))
			}
			a.perfASRCPU = toPct(asrDelta)
			a.perfLlamaCPU = toPct(llamaDelta)
			a.perfCPU = toPct(selfDelta + asrDelta + llamaDelta)
		}
	} else {
		a.perfCPU = 0
		a.perfASRCPU = 0
		a.perfLlamaCPU = 0
	}
	a.perfASRMem = asrMem
	a.perfASRProcs = asrProcs
	a.perfLlamaMem = llamaMem
	a.perfLlamaProcs = llamaProcs
	a.perfMem = selfMem + asrMem + llamaMem
	a.perfAt = now
	a.perfPrevCPU = nextCPU

	if a.perfMonitor {
		cpuDiff := a.perfCPU - a.perfLoggedCPU
		if cpuDiff < 0 {
			cpuDiff = -cpuDiff
		}
		var memDiff uint64
		if a.perfMem >= a.perfLoggedMem {
			memDiff = a.perfMem - a.perfLoggedMem
		} else {
			memDiff = a.perfLoggedMem - a.perfMem
		}
		procsChanged := a.perfASRProcs != a.perfLoggedProcs || a.perfLlamaProcs != a.perfLoggedLlamaProcs
		if a.perfLoggedAt.IsZero() || procsChanged || now.Sub(a.perfLoggedAt) >= 5*time.Second || cpuDiff >= 5 || memDiff >= 20<<20 {
			a.perfLoggedAt = now
			a.perfLoggedCPU = a.perfCPU
			a.perfLoggedMem = a.perfMem
			a.perfLoggedProcs = a.perfASRProcs
			a.perfLoggedLlamaProcs = a.perfLlamaProcs
			a.logEvent("perf", a.perfSummary())
		}
	}
}

func formatMem(mem uint64) string {
	switch {
	case mem >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(mem)/float64(1<<30))
	default:
		return fmt.Sprintf("%d MB", (mem+(1<<19))>>20)
	}
}

func formatPerf(cpu float64, mem uint64) string {
	return fmt.Sprintf("CPU %.1f%% · RAM %s", cpu, formatMem(mem))
}

func formatPerfFull(cpu float64, mem uint64, asrProcs int, asrCPU float64, asrMem uint64, llamaProcs int, llamaCPU float64, llamaMem uint64) string {
	out := formatPerf(cpu, mem)
	if asrProcs > 0 {
		out += fmt.Sprintf(" · ASR %.1f%% %s", asrCPU, formatMem(asrMem))
	}
	if llamaProcs > 0 {
		out += fmt.Sprintf(" · MT %.1f%% %s", llamaCPU, formatMem(llamaMem))
	}
	return out
}

// toolbar is a page's second-row title and tools. On desktop the global top
// bar owns the brand and window controls; the narrow pane keeps them here.
func (a *App) toolbar(c *ui.Context, t *ui.Theme, lead, tools func()) {
	p := pal(t)
	bar := c.TitleBar()
	width, _ := c.Size()
	layout := layoutOf(width)
	_, detail := a.current()
	left, right := toolbarLeft(c), float32(16)
	if layout == "narrow" {
		right = bar.Right + 8
	}
	ui.Row(c).FillWidth().Height(kit.ToolbarHeight).Shrink(0).
		Padding(0, right, 0, left).Gap(8).AlignItems(ui.Center).
		DragWindow().Children(func() {
		leadRow := ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center)
		if a.recording {
			leadRow.Basis(0)
		}
		leadRow.Children(func() {
			if a.sidebarToggleShown(layout) {
				label := a.tr("Show Sidebar")
				if a.sidebarVisible(layout) {
					label = a.tr("Hide Sidebar")
				}
				kit.IconButton(c, t, iconPanelLeft, label, func() { a.sidebarToggled = !a.sidebarToggled })
			}
			if layout == "narrow" && !(detail || a.settingsOpen) {
				wordmark(c, t)
				if lead != nil {
					ui.Box(c).Width(1).Height(22).Shrink(0).Background(p.Separator)
				}
			}
			if lead != nil {
				lead()
			}
		})
		toolsRow := ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Justify(ui.End)
		if a.recording {
			toolsRow.Grow(1).Basis(0).Shrink(1).MinWidth(0)
		}
		toolsRow.Children(func() {
			if tools != nil {
				tools()
			}
			if layout == "narrow" {
				a.windowButtons(c, t)
			}
		})
	})
}

// toolbarLeft is the toolbar's left padding: room for the window's own
// controls in the narrow pane, 16 elsewhere.
func toolbarLeft(c *ui.Context) float32 {
	width, _ := c.Size()
	if layoutOf(width) == "narrow" {
		return 10 + c.TitleBar().Left
	}
	return 16
}

// sidebarToggleShown is false: playback uses the full pane without a left
// media list column or collapse button.
func (a *App) sidebarToggleShown(layout string) bool {
	_ = layout
	return false
}

// toolbarRightIcon is a page's right margin when its toolbar ends in an icon
// button: the toolbar's 16 DIPs of room plus the icon's inset in the button
// ((32 − 16)/2), so the margin lines up with the icon, not the button's
// edge. In the narrow layout the window's own buttons are the right edge.
func toolbarRightIcon(c *ui.Context) float32 {
	width, _ := c.Size()
	if layoutOf(width) == "narrow" {
		return 16
	}
	return 16 + (32-16)/2
}

// titleInset is where a toolbar's title starts, from the page's left edge,
// so that what is under the title can line up with it.
func (a *App) titleInset(c *ui.Context) float32 {
	width, _ := c.Size()
	inset := toolbarLeft(c)
	if a.sidebarToggleShown(layoutOf(width)) {
		inset += 32 + 6 // the button and the lead row's gap
	}
	return inset
}

// toolbarTitle is the single title in a toolbar.
func toolbarTitle(c *ui.Context, t *ui.Theme, title string) {
	p := pal(t)
	ui.Text(c, title).FontSize(15).FontWeight(600).LetterSpacing(-0.2).
		TextColor(p.Label).SingleLine().MinWidth(0).Shrink(1)
}

// ---------------------------------------------------------------- sidebar

// navSidebar is the 240px sidebar, full height: the wordmark, New Recording,
// the library and its collections, the speakers, and at the bottom the disk
// and Settings.
func (a *App) navSidebar(c *ui.Context, t *ui.Theme) {
	bar := c.TitleBar()
	width, _ := c.Size()
	ui.Column(c).Width(sidebarWidth).Shrink(0).Padding(0, 10, 10, 10).
		Margin(8, 0, 8, 8).Radius(kit.RadiusPane).Background(pal(t).Sidebar).Children(func() {
		ui.Row(c).FillWidth().Height(kit.ToolbarHeight).Shrink(0).
			Padding(0, 0, 0, 10+bar.Left).AlignItems(ui.Center).DragWindow().Children(func() {
			wordmark(c, t)
			ui.Spacer(c)
			if layoutOf(width) != "narrow" {
				kit.IconButton(c, t, iconPanelLeft, a.tr("Hide Sidebar"), func() { a.sidebarToggled = !a.sidebarToggled })
			}
		})
		a.sidebarSearch(c, t)
		a.navModes(c, t)
		navLabel(c, t, a.tr("Library"))
		a.navFilter(c, t, iconLibrary, "All Media", filterAll)
		a.navFilter(c, t, iconVideo, "Recordings", filterRecordings)
		a.navFilter(c, t, iconImport, "Imports", filterImports)
		navLabel(c, t, a.tr("Collections"))
		a.navFilter(c, t, iconSparkles, "Summaries", filterSummary)
		a.navFilter(c, t, iconAlertTriangle, "Needs Attention", filterAttention)
		ui.Spacer(c)
		a.statusCard(c, t)
		ui.Box(c).Height(4)
		if a.navRow(c, t, iconSettings, "Settings", "", a.settingsOpen, false) {
			a.openSettings()
			a.closeDetail()
		}
	})
}

func navLabel(c *ui.Context, t *ui.Theme, text string) {
	ui.Row(c).Padding(14, 8, 4, 8).Children(func() {
		ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(pal(t).Label3).SingleLine()
	})
}

// navFilter is one library view in the sidebar.
func (a *App) navFilter(c *ui.Context, t *ui.Theme, icon *ui.SVG, label, filter string) {
	on := a.libraryLit(filter)
	if a.navRow(c, t, icon, label, strconv.Itoa(a.countOf(filter)), on, false) {
		a.closeSettings()
		a.subtitlesOpen = false
		a.filter = filter
		a.recorderOpen = false
		a.closeDetail()
		a.reload()
	}
}

// navRow is one 28px row of the sidebar: a pastel line icon (a red dot when
// icon is nil), the label, and a count in the meta colour. live tints it red
// while recording.
func (a *App) navRow(c *ui.Context, t *ui.Theme, icon *ui.SVG, label, count string, on, live bool) bool {
	p := pal(t)
	tint := navTint(p, label)
	key := "nav-" + label
	label = a.tr(label)
	row := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().Height(28).Padding(0, 8).Gap(9).
		Radius(7).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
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
			ui.Box(c).Size(10, 10).Radius(5).Shrink(0).Margin(0, 3, 0, 3).Background(p.Red)
		} else {
			ui.Icon(c, icon).FontSize(16).TextColor(tint).Shrink(0)
		}
		text := ui.Text(c, label).FontSize(13).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		if on || live {
			text.FontWeight(500)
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
	a.subtitlesOpen = false
	a.audioNotesOpen = false
	a.closeSettings()
	a.closeDetail()
	a.recorderOpen = true
	a.refreshSources(true)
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
		Background(pal(t).Cell).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Storage")).FontSize(12).TextColor(p.Label2).Grow(1)
			text := "—"
			switch {
			case d.freeErr != "":
				text = a.tr("Unknown")
			case d.free > 0:
				text = a.trf("%s available", fmtSize(int64(d.free)))
			}
			label := ui.Text(c, text).FontSize(12).FontFeatures("tnum").TextColor(p.Label2)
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
					ui.Text(c, a.tr(label)).FontSize(11).FontWeight(500).TextColor(ink).SingleLine()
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
		tab(iconSettings, "Settings", a.settingsOpen, func() {
			a.openSettings()
			a.closeDetail()
		})
	})
}

// navTint is the pastel a sidebar entry's icon is drawn in, so that sections
// tell apart at a glance.
func navTint(p kit.Palette, label string) ui.Color {
	switch label {
	case "All Media", "Settings":
		return p.Label2
	case "Recordings", "Record", "Recording":
		return p.Coral
	case "Imports":
		return p.Teal
	case "Summaries", "Virtual Mic":
		return p.Lav
	case "Needs Attention":
		return p.Amber
	case "Speakers":
		return p.Pink
	case "Live Subtitles":
		return p.Sky
	case "Practice":
		return p.Sage
	}
	return p.Label2
}

// sidebarSearch is the search at the top of the sidebar: it searches titles
// and transcripts, and shows the library while there is a query.
func (a *App) sidebarSearch(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).FillWidth().Height(30).Padding(0, 8, 0, 9).Gap(7).Margin(2, 0, 6, 0).AlignItems(ui.Center).
		Radius(kit.RadiusButton).Background(p.Fill).Border(1, p.Separator).Children(func() {
		ui.Icon(c, iconSearch).FontSize(14).TextColor(p.Label3).Shrink(0)
		field := ui.TextInputBase(c, &a.query).Label(a.tr("Search the library")).Placeholder(a.tr("Search")).
			PlaceholderColor(p.Label3).Grow(1).MinWidth(0).FontSize(13).TextColor(p.Label)
		if field.Changed() {
			a.closeSettings()
			a.closeDetail()
			a.subtitlesOpen, a.recorderOpen = false, false
			a.reload()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyK) {
			field.Focus()
		}
		if field.Shortcut(0, ui.KeyEscape) && a.query != "" {
			a.query = ""
			a.reload()
		}
		ui.Text(c, "Ctrl K").FontSize(11).TextColor(p.Label3).Shrink(0)
	})
}

// windowButtons are the window controls Ottr draws itself on Windows and
// Linux: minimize, maximize and close as 30px buttons, the height of Record,
// at the end of the toolbar. macOS keeps its traffic lights.
func (a *App) windowButtons(c *ui.Context, t *ui.Theme) {
	if runtime.GOOS == "darwin" || a.win == nil {
		return
	}
	p := pal(t)
	ui.Row(c).Gap(2).Margin(0, 0, 0, 6).Shrink(0).Children(func() {
		btn := func(icon *ui.SVG, label string, danger bool, do func()) {
			b := kit.ButtonShell(c.Key(label), label).Size(36, kit.ControlHeight).TextColor(p.Label2)
			if b.Hovered() {
				if danger {
					b.Background(p.Red).TextColor(onMedia())
				} else {
					b.Background(p.Hover).TextColor(p.Label)
				}
			}
			b.Children(func() { ui.Icon(c, icon).FontSize(15) })
			if b.Clicked() {
				do()
			}
		}
		btn(iconMinus, a.tr("Minimize"), false, a.win.Minimize)
		btn(iconSquare, a.tr("Maximize"), false, a.win.ToggleMaximize)
		btn(iconClose, a.tr("Close"), true, a.win.Close)
	})
}

// railSidebar is the narrow column of icons below the desktop title strip:
// modes first, library and people under them, and Settings at the bottom.
func (a *App) railSidebar(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	free := !a.settingsOpen
	ui.Column(c).Width(railWidth).Shrink(0).Padding(10, 0, 12, 0).Gap(6).AlignItems(ui.Center).
		Background(p.Window).BorderWidth(0, 1, 0, 0).BorderColor(p.Separator).Children(func() {
		if a.railButton(c, t, railRecord, "Record", false, a.recordLit()) {
			a.showRecorder()
		}
		if a.railButton(c, t, railSubtitles, "Live Subtitles", false, free && a.subtitlesOpen) {
			a.showSubtitles()
		}
		if a.railButton(c, t, railMic, "Voice Note", false, free && (a.audioNotesOpen || (a.recording && a.audioRecording))) {
			a.showAudioNotes()
		}
		a.railButton(c, t, railPractice, "Practice", true, false)
		a.railButton(c, t, railMic, "Virtual Mic", true, false)
		ui.Box(c).Width(24).Height(1).Margin(4, 0).Background(p.Separator2)
		if a.railButton(c, t, railLibrary, "All Media", false, a.libraryLit(a.filter)) {
			a.closeSettings()
			a.closeDetail()
			a.subtitlesOpen, a.recorderOpen, a.audioNotesOpen = false, false, false
			a.filter = filterAll
			a.reload()
		}
		ui.Spacer(c)
		if a.railButton(c, t, railSettings, "Settings", false, a.settingsOpen) {
			a.openSettings()
			a.closeDetail()
		}
	})
}

// railButton is one quiet 40px icon, drawn as an outline. The current mode
// swaps it for the filled shape in blue, with nothing behind it; the pointer
// lifts the others on a subtle shadow.
func (a *App) railButton(c *ui.Context, t *ui.Theme, icon iconPair, label string, soon, on bool) bool {
	p := pal(t)
	name := a.tr(label)
	if soon {
		name += " · " + a.tr("Coming soon")
	}
	b := kit.ButtonShell(c.Key("rail-"+label), a.tr(label)).Tooltip(name).Size(40, 40)
	shape, ink := icon.outline, p.Label2
	switch {
	case soon:
		b.Disabled(true).Opacity(0.4).Cursor(ui.CursorDefault)
	case on:
		b.Cursor(ui.CursorPointer)
		shape, ink = icon.filled, p.Accent
	default:
		b.Cursor(ui.CursorPointer)
		if b.Hovered() {
			kit.HoverLift(b, t)
			ink = p.Label
		}
	}
	b.Children(func() {
		ui.Icon(c, shape).FontSize(22).TextColor(ink)
	})
	return !soon && b.Clicked()
}

// mediaColumn is the list beside the rail in the Record mode: the search on
// top, then every recording and import as a compact row; the one open is
// tinted, the page beside it shows it.
func (a *App) mediaColumn(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).Width(mediaColumnWidth).Shrink(0).Padding(0, 0, 8, 8).
		Background(p.Window).BorderWidth(0, 1, 0, 0).BorderColor(p.Separator).Children(func() {
		ui.Row(c).FillWidth().Height(kit.ToolbarHeight).Shrink(0).Padding(0, 8, 0, 0).AlignItems(ui.Center).DragWindow().
			Children(func() { a.sidebarSearch(c, t) })
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			// The rows keep clear of the scroll bar, in the column's right gutter.
			ui.Column(c).FillWidth().Padding(0, kit.ScrollGutter, 0, 0).Gap(2).Children(func() {
				items := a.visibleMedia()
				if len(items) == 0 {
					ui.Text(c, a.tr("Nothing recorded yet.")).FontSize(13).TextColor(p.Label3).Padding(12, 8)
				}
				for _, m := range items {
					a.mediaListRow(c, t, m)
				}
			})
		})
	})
}

// mediaColumnWidth is the width of the list beside the rail.
const mediaColumnWidth = 272

// mediaListRow is one row of the list: the thumbnail, the title with its
// date, and its length and state under it.
func (a *App) mediaListRow(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	on := m.ID == a.sel
	row := ui.ButtonBase(c.Key(m.ID)).Label(m.Name).FillWidth().Height(60).Padding(0, 8).Gap(10).
		Radius(kit.RadiusCard).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
	switch {
	case on:
		row.Background(p.Selected)
	case row.Hovered():
		row.Background(p.Hover)
	}
	row.Children(func() {
		ui.Column(c).Size(44, 44).Radius(10).Clip().Shrink(0).Background(p.Media).Center().Children(func() {
			if picture := a.thumbs[m.ID]; picture != nil {
				ui.Image(c, picture).Fit(ui.Cover).Grow(1).FillWidth()
			} else {
				icon := iconPlay
				if !m.HasVideo {
					icon = iconWaveform
				}
				ui.Icon(c, icon).FontSize(16).TextColor(p.Label3)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, m.Name).FontSize(13).FontWeight(600).TextColor(p.Label).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, a.shortDate(m.CreatedAt)).FontSize(11).TextColor(p.Label3).Shrink(0)
			})
			meta := fmtDuration(m.DurationMs)
			ink := p.Label3
			switch m.TranscriptStatus {
			case "done":
				meta += " · " + a.tr("Transcribed")
			case "pending":
				meta += " · " + a.tr("Transcribing")
			case "error":
				meta += " · " + a.tr("Failed")
				ink = p.RedInk
			}
			ui.Text(c, meta).FontSize(12).TextColor(ink).SingleLine()
		})
	})
	if row.Clicked() {
		a.openDetail(m.ID)
	}
	a.mediaMenu(row, m)
}

// shortDate is a row's date: the time today, the month and day otherwise.
func (a *App) shortDate(at time.Time) string {
	at = at.Local()
	now := time.Now()
	if at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		return at.Format("15:04")
	}
	return at.Format("01/02")
}

// recordLit and libraryLit say what the sidebar and the rail light: Record
// while the recorder is the page, and the library view (filter) otherwise. A
// media item's page is the library's, whichever page opened it: playing a
// recording opened from the recorder lit Record.
func (a *App) recordLit() bool {
	_, detail := a.current()
	return !a.settingsOpen && !a.subtitlesOpen && !a.audioNotesOpen && a.recorderOpen && !detail
}

func (a *App) libraryLit(filter string) bool {
	_, detail := a.current()
	return !a.settingsOpen && !a.subtitlesOpen && !a.audioNotesOpen && (detail || !a.recorderOpen) && a.filter == filter
}
