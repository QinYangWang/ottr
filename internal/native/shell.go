package native

import (
	"fmt"
	"runtime"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/native/kit/orb"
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
func (a *App) appTopBar(t *ui.Theme) {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().Style(s.Width(s.Fill), s.Height(TitleBarHeight), s.NoShrink(true), s.Padding(0, bar.Get().Right+12, 0, bar.Get().Left+16), s.Gap(10), s.Align(s.Center), s.Background(kit.Chrome(t))).DragWindow().Children(func() {
		a.wordmark(t)
		if a.perfMonitor {
			a.perfBadge(t)
		}
		ui.Spacer()
		a.windowButtons(t)
	})
}

const (
	perfInterval  = time.Second
	perfIdleAfter = 3 * time.Second
)

// perfActive says whether the performance badge should keep ticking: while
// there is work on screen, or for a few seconds after the user's last input.
// An idle window stops redrawing, letting MyGo trim the large Metal drawables
// that otherwise keep macOS's footprint over 100 MB.
func (a *App) perfActive() bool {
	if a.win != nil && (a.win.IsMinimized() || !a.win.IsVisible()) {
		return false
	}
	if a.recording || a.busy || a.job.Running() || a.perfASRProcs > 0 || a.perfLlamaProcs > 0 {
		return true
	}
	return !a.lastInput.IsZero() && time.Since(a.lastInput) < perfIdleAfter
}

func (a *App) perfBadge(t *ui.Theme) {
	p := pal(t)
	now := a.now()
	if a.perfAt.IsZero() || now.Sub(a.perfAt) >= perfInterval {
		a.samplePerfNow()
	}
	if a.perfActive() {
		a.perfTicking = true
		a.perfIdleSampled = false
		a.after(perfInterval)
	} else {
		a.perfTicking = false
		if !a.perfIdleSampled {
			// One last sample after the renderer's idle trim, so the badge
			// shows the low idle footprint and does not freeze at the busy one.
			a.perfIdleSampled = true
			a.after(perfIdleAfter)
		}
	}
	ui.Row().Style(s.Height(22), s.Padding(2, 8, 0, 8), s.Margin(1, 0, 0, 0), s.Radius(kit.RadiusSM), s.Align(s.Center), s.Background(p.Hover), s.NoShrink(true)).Tooltip(a.perfTooltip()).Children(func() {
		ui.Text(a.perfSummary()).Style(s.FontFeatures("tnum"), s.FontSize(11), s.LineHeight(1), s.TextColor(p.Label2), s.SingleLine(true))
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
func (a *App) toolbar(t *ui.Theme, lead, tools func()) {
	c := ui.Current()
	p := pal(t)
	bar := c.TitleBar()
	width, _ := winSize()
	layout := layoutOf(width)
	_, detail := a.current()
	left, right := toolbarLeft(), float32(16)
	if layout == "narrow" {
		right = bar.Get().Right + 8
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(kit.ToolbarHeight), s.NoShrink(true), s.Padding(0, right, 0, left), s.Gap(8), s.Align(s.Center)).
		DragWindow().Children(func() {
		leadRow := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center))
		if a.recording {
			leadRow.Style(s.Basis(0))
		}
		leadRow.Children(func() {
			if a.sidebarToggleShown(layout) {
				label := a.tr("Show Sidebar")
				if a.sidebarVisible(layout) {
					label = a.tr("Hide Sidebar")
				}
				kit.IconButton(t, iconPanelLeft, label, func() { a.sidebarToggled = !a.sidebarToggled })
			}
			if layout == "narrow" && !(detail || a.settingsOpen) {
				a.wordmark(t)
				if lead != nil {
					ui.Box().Style(s.Width(1), s.Height(22), s.NoShrink(true), s.Background(p.Separator))
				}
			}
			if lead != nil {
				lead()
			}
		})
		toolsRow := ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center), s.Justify(s.End))
		if a.recording {
			toolsRow.Style(s.Grow(1), s.Basis(0), s.Shrink(1), s.MinWidth(0))
		}
		toolsRow.Children(func() {
			if tools != nil {
				tools()
			}
			if layout == "narrow" {
				a.windowButtons(t)
			}
		})
	})
}

// toolbarLeft is the toolbar's left padding: room for the window's own
// controls in the narrow pane, 16 elsewhere.
func toolbarLeft() float32 {
	c := ui.Current()
	width, _ := winSize()
	if layoutOf(width) == "narrow" {
		return 10 + c.TitleBar().Get().Left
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
func toolbarRightIcon() float32 {
	width, _ := winSize()
	if layoutOf(width) == "narrow" {
		return 16
	}
	return 16 + (32-16)/2
}

// titleInset is where a toolbar's title starts, from the page's left edge,
// so that what is under the title can line up with it.
func (a *App) titleInset() float32 {
	width, _ := winSize()
	inset := toolbarLeft()
	if a.sidebarToggleShown(layoutOf(width)) {
		inset += 32 + 6 // the button and the lead row's gap
	}
	return inset
}

// toolbarTitle is the single title in a toolbar.
func toolbarTitle(t *ui.Theme, title string) {
	p := pal(t)
	ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.LetterSpacing(-0.2), s.TextColor(p.Label), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
}

// ---------------------------------------------------------------- sidebar

// navSidebar is the 240px sidebar, full height: the wordmark, New Recording,
// the library and its collections, the speakers, and at the bottom the disk
// and Settings.
func (a *App) navSidebar(t *ui.Theme) {
	c := ui.Current()
	bar := c.TitleBar()
	width, _ := winSize()
	ui.Column().Style(s.Width(sidebarWidth), s.NoShrink(true), s.Padding(0, 10, 10, 10), s.Margin(8, 0, 8, 8), s.Radius(kit.RadiusPane), s.Background(pal(t).Sidebar)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(kit.ToolbarHeight), s.NoShrink(true), s.Padding(0, 0, 0, 10+bar.Get().Left), s.Align(s.Center)).DragWindow().Children(func() {
			a.wordmark(t)
			ui.Spacer()
			if layoutOf(width) != "narrow" {
				kit.IconButton(t, iconPanelLeft, a.tr("Hide Sidebar"), func() { a.sidebarToggled = !a.sidebarToggled })
			}
		})
		a.sidebarSearch(t)
		a.navModes(t)
		navLabel(t, a.tr("Library"))
		a.navFilter(t, iconLibrary, "All Media", filterAll)
		a.navFilter(t, iconVideo, "Recordings", filterRecordings)
		a.navFilter(t, iconImport, "Imports", filterImports)
		navLabel(t, a.tr("Collections"))
		a.navFilter(t, iconType, "Summaries", filterSummary)
		a.navFilter(t, iconAlertTriangle, "Needs Attention", filterAttention)
		ui.Spacer()
		a.statusCard(t)
		ui.Box().Style(s.Height(4))
		if a.navRow(t, iconSettings, "Settings", "", a.settingsOpen, false) {
			a.openSettings()
			a.closeDetail()
		}
	})
}

func navLabel(t *ui.Theme, text string) {
	ui.Row().Style(s.Padding(14, 8, 4, 8)).Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(pal(t).Label3), s.SingleLine(true))
	})
}

// navFilter is one library view in the sidebar.
func (a *App) navFilter(t *ui.Theme, icon *ui.SVG, label, filter string) {
	on := a.libraryLit(filter)
	if a.navRow(t, icon, label, strconv.Itoa(a.countOf(filter)), on, false) {
		a.leaveVoiceMode()
		a.closeSettings()
		a.subtitlesOpen = false
		a.filter = filter
		a.recorderOpen = false
		a.closeDetail()
		a.reload()
	}
}

// navRow is one 28px row of the sidebar: a monochrome line icon (a red dot
// when icon is nil), the label, and a count in the meta colour. The icon is
// quiet at rest and accent while its row is current; live tints the row red
// while recording.
func (a *App) navRow(t *ui.Theme, icon *ui.SVG, label, count string, on, live bool) bool {
	p := pal(t)
	tint := p.Label2
	switch {
	case live:
		tint = p.RedInk
	case on:
		tint = p.Accent
	}
	key := "nav-" + label
	label = a.tr(label)
	row := ui.ButtonBase().Key(key).Label(label).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Gap(9), s.Radius(7), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer))
	ink := p.Label
	switch {
	case live:
		row.Style(s.Background(p.RedSoft))
		ink = p.RedInk
	case on:
		row.Style(s.Background(p.Selected))
	default:
		row.Style(s.Hover(s.Background(p.Hover)))
	}
	row.Children(func() {
		if icon == nil {
			ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.NoShrink(true), s.Margin(0, 3, 0, 3), s.Background(p.Red))
		} else {
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(tint), s.NoShrink(true))
		}
		text := ui.Text(label).Style(s.FontSize(13), s.TextColor(ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if on || live {
			text.Style(s.FontWeight(500))
		}
		if count != "" {
			n := ui.Text(count).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(p.Label3))
			if live {
				n.Style(s.TextColor(p.RedInk), s.FontWeight(600))
			}
		}
	})
	return kit.Clicked(row, key)
}

// showRecorder opens the recorder: the capture page, or the live page while
// recording.
func (a *App) showRecorder() {
	a.leaveVoiceMode()
	a.subtitlesOpen = false
	a.audioNotesOpen = false
	a.closeSettings()
	a.closeDetail()
	a.recorderOpen = true
	a.refreshSources(true)
}

// meter is the 4px bar a share is drawn with, a download or the disk.
func meter(t *ui.Theme, value, width float32) {
	p := pal(t)
	bar := ui.Box().Style(s.Height(4), s.Radius(2), s.Background(p.Fill))
	if width > 0 {
		bar.Style(s.Width(width), s.NoShrink(true))
	} else {
		bar.Style(s.Width(s.Fill))
	}
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * min(max(value, 0), 1), H: r.H}, p.Accent, 2)
	})
}

// statusCard is the room left on the volume recordings go to, seen before it
// matters: how much is available, and how much of the disk is used.
func (a *App) statusCard(t *ui.Theme) {
	p := pal(t)
	if !a.details.loaded {
		a.loadDetails()
	}
	d := a.details
	ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(7), s.Radius(kit.RadiusCard), s.BorderWidth(1), s.BorderColor(p.Separator), s.Background(pal(t).Cell)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text(a.tr("Storage")).Style(s.FontSize(12), s.TextColor(p.Label2), s.Grow(1))
			text := "—"
			switch {
			case d.freeErr != "":
				text = a.tr("Unknown")
			case d.free > 0:
				text = a.trf("%s available", fmtSize(int64(d.free)))
			}
			label := ui.Text(text).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(p.Label2))
			if d.freeErr != "" {
				label.Tooltip(d.freeErr)
			}
		})
		used := float32(0)
		if d.total > 0 && d.free < d.total {
			used = float32(d.total-d.free) / float32(d.total)
		}
		meter(t, used, 0)
	})
}

// tabBar is the narrow window's way around, at the bottom: Library, Record,
// Speakers and Settings.
func (a *App) tabBar(t *ui.Theme) {
	p := pal(t)
	_, detail := a.current()
	recorder := !a.settingsOpen && a.recorderOpen && (!detail || a.recording)
	libraryActive := a.voiceMode == 0 && !a.recorderOpen && !a.settingsOpen && !a.subtitlesOpen && !a.audioNotesOpen
	ui.Row().Style(s.Width(s.Fill), s.Height(60), s.NoShrink(true), s.Padding(4, 2, 4, 2), s.Background(p.Window), s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		tab := func(icon *ui.SVG, label string, on bool, open func()) {
			btn := ui.ButtonBase().Key(label).Label(a.tr(label)).Style(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
			ink := p.Label2
			tileColor := s.Transparent
			if on {
				ink, tileColor = p.Accent, p.AccentSoft
			}
			short := map[string]string{
				"Live Subtitles": "Subtitles", "Voice Note": "Notes", "Virtual Mic": "Mic",
			}[label]
			if short == "" {
				short = label
			}
			if a.language == "zh" {
				short = map[string]string{
					"Library": "媒体库", "Record": "录制", "Live Subtitles": "字幕", "Voice Note": "笔记",
					"Practice": "练习", "Virtual Mic": "同传", "Settings": "设置",
				}[label]
			}
			btn.Children(func() {
				ui.Column().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
					ui.Column().Style(s.Width(32), s.Height(26), s.Radius(9), s.Background(tileColor), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if icon == nil {
							ring := p.Label3
							if on {
								ring = p.Red
							}
							ui.Column().Style(s.Width(16), s.Height(16), s.Radius(8), s.BorderWidth(1.8), s.BorderColor(ring), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(p.Red))
							})
						} else {
							ui.Icon(icon).Style(s.FontSize(19), s.TextColor(ink))
						}
					})
					ui.Text(short).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(ink), s.SingleLine(true))
				})
			})
			btn.OnClick(func() {
				defer kit.Changed()

				open()
			})
		}
		tab(iconLibrary, "Library", libraryActive, func() {
			a.leaveVoiceMode()
			a.closeSettings()
			a.subtitlesOpen, a.audioNotesOpen = false, false
			a.filter = filterAll
			a.recorderOpen = false
			a.closeDetail()
			a.reload()
		})
		tab(nil, "Record", recorder, a.showRecorder)
		tab(railSubtitles.outline, "Live Subtitles", a.subtitlesOpen && !a.settingsOpen, a.showSubtitles)
		tab(iconMic, "Voice Note", (a.audioNotesOpen || (a.recording && a.audioRecording)) && !a.settingsOpen, a.showAudioNotes)
		tab(railPractice.outline, "Practice", a.voiceMode == modePractice && !a.settingsOpen, func() { a.showVoiceMode(modePractice) })
		tab(iconMic, "Virtual Mic", a.voiceMode == modeVirtualMic && !a.settingsOpen, func() { a.showVoiceMode(modeVirtualMic) })
		tab(iconSettings, "Settings", a.settingsOpen, func() {
			a.openSettings()
			a.closeDetail()
		})
	})
}

// sidebarSearch is the search at the top of the sidebar: it searches titles
// and transcripts, and shows the library while there is a query.
func (a *App) sidebarSearch(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8, 0, 9), s.Gap(7), s.Margin(2, 0, 6, 0), s.Align(s.Center), s.Radius(kit.RadiusButton), s.Background(p.Fill), s.BorderWidth(1), s.BorderColor(p.Separator)).Children(func() {
		ui.Icon(iconSearch).Style(s.FontSize(14), s.TextColor(p.Label3), s.NoShrink(true))
		query, edited := kit.Value(&a.query, "sidebar-search")
		field := ui.TextInputBase(query)
		field.Placeholder(a.tr("Search")).Label(a.tr("Search the library")).
			Style(s.PlaceholderColor(p.Label3), s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(p.Label))
		if edited {
			a.leaveVoiceMode()
			a.closeSettings()
			a.closeDetail()
			a.subtitlesOpen, a.audioNotesOpen, a.recorderOpen = false, false, false
			a.reload()
		}
		ui.Shortcut(ui.Ctrl, ui.KeyK, func() {
			field.Focus()
		})
		if kit.KeyOn(field.Element, 0, ui.KeyEscape, "sidebar-search") && a.query != "" {
			a.query = ""
			a.reload()
		}
		ui.Text("Ctrl K").Style(s.FontSize(11), s.TextColor(p.Label3), s.NoShrink(true))
	})
}

// windowButtons are the window controls Ottr draws itself on Windows and
// Linux: minimize, maximize and close as 30px buttons, the height of Record,
// at the end of the toolbar. macOS keeps its traffic lights.
func (a *App) windowButtons(t *ui.Theme) {
	if runtime.GOOS == "darwin" || a.win == nil {
		return
	}
	p := pal(t)
	ui.Row().Style(s.Gap(2), s.Margin(0, 0, 0, 6), s.NoShrink(true)).Children(func() {
		btn := func(icon *ui.SVG, label string, danger bool, do func()) {
			b := kit.ButtonShell(label).Style(s.Width(36), s.Height(kit.ControlHeight)).Style(s.TextColor(p.Label2))
			if danger {
				b.Style(s.Hover(s.Background(p.Red), s.TextColor(onMedia())))
			} else {
				b.Style(s.Hover(s.Background(p.Hover), s.TextColor(p.Label)))
			}
			b.Children(func() { ui.Icon(icon).Style(s.FontSize(16)) })
			b.OnClick(func() {
				defer kit.Changed()

				do()
			})
		}
		btn(iconMinus, a.tr("Minimize"), false, a.win.Minimize)
		btn(iconSquare, a.tr("Maximize"), false, a.win.ToggleMaximize)
		btn(iconClose, a.tr("Close"), true, a.win.Close)
	})
}

// Use the full labels whenever there is room on a large display, so starting a
// recording never collapses the rail or changes its style mid-session. Keep the
// compact rail for settings (which has its own section list) and smaller windows.
func (a *App) railSize(width float32) float32 {
	if width >= 1200 && !a.settingsOpen {
		return 188
	}
	return railWidth
}

func (a *App) railSidebar(t *ui.Theme) {
	p := pal(t)
	free := !a.settingsOpen
	width, _ := winSize()
	size := a.railSize(width)
	expanded := size > railWidth
	rail := ui.Column().Style(s.Width(size), s.NoShrink(true), s.Padding(10, 0, 12, 0), s.Gap(6), s.Align(s.Center), s.Background(p.Window), s.BorderColor(p.Separator), s.BorderWidth(0, 1, 0, 0))
	if expanded {
		rail.Style(s.Padding(16, 10), s.Gap(4), s.Background(p.Sidebar))
	}
	rail.Children(func() {
		if a.railButton(t, railRecord, "Record", expanded, a.recordLit()) {
			a.showRecorder()
		}
		if a.railButton(t, railSubtitles, "Live Subtitles", expanded, free && a.subtitlesOpen) {
			a.showSubtitles()
		}
		if a.railButton(t, railMic, "Voice Note", expanded, free && (a.audioNotesOpen || (a.recording && a.audioRecording))) {
			a.showAudioNotes()
		}
		if a.railButton(t, railPractice, "Practice", expanded, free && a.voiceMode == modePractice) {
			a.showVoiceMode(modePractice)
		}
		if a.railButton(t, barSpeaker, "Virtual Mic", expanded, free && a.voiceMode == modeVirtualMic) {
			a.showVoiceMode(modeVirtualMic)
		}
		ui.Box().Style(s.Width(size-20), s.Height(1), s.Margin(10, 0, 10, 0), s.Background(p.Separator))
		if a.railButton(t, railLibrary, "All Media", expanded, a.libraryLit(a.filter)) {
			a.leaveVoiceMode()
			a.closeSettings()
			a.closeDetail()
			a.subtitlesOpen, a.recorderOpen, a.audioNotesOpen = false, false, false
			a.filter = filterAll
			a.reload()
		}
		ui.Spacer()
		if a.railButton(t, railSettings, "Settings", expanded, a.settingsOpen) {
			a.openSettings()
			a.closeDetail()
		}
	})
}

func (a *App) railButton(t *ui.Theme, icon iconPair, label string, expanded, on bool) bool {
	p := pal(t)
	name := a.tr(label)
	b := kit.ButtonShell(name).Style(s.Width(40), s.Height(40))
	shape, ink := icon.outline, p.Label2
	if on {
		shape, ink = icon.filled, p.Accent
	}
	if expanded {
		b.Tooltip("").Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Justify(s.Start), s.Radius(kit.RadiusLG), s.Hover(s.Background(p.Fill)))
		if on {
			b.Style(s.Background(p.Selected))
		}
	} else if !on {
		kit.HoverLift(b.Group(), t)
	}
	b.Children(func() {
		if expanded {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(shape).Style(s.FontSize(17), s.TextColor(ink))
				text := ui.Text(name).Style(s.FontSize(kit.TextBase), s.TextColor(p.Label2), s.SingleLine(true))
				if on {
					text.Style(s.FontWeight(600), s.TextColor(p.Label))
				}
			})
		} else if label == "Practice" {
			orb.Icon(27)
		} else {
			ui.Icon(shape).Style(s.FontSize(20), s.TextColor(ink))
		}
	})
	return kit.Clicked(b, "rail-"+label)
}

// mediaColumn is the list beside the rail in the Record mode: the search on
// top, then every recording and import as a compact row; the one open is
// tinted, the page beside it shows it.
func (a *App) mediaColumn(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(mediaColumnWidth), s.NoShrink(true), s.Padding(0, 0, 8, 8), s.Background(p.Window), s.BorderColor(p.Separator), s.BorderWidth(0, 1, 0, 0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(kit.ToolbarHeight), s.NoShrink(true), s.Padding(0, 8, 0, 0), s.Align(s.Center)).DragWindow().
			Children(func() { a.sidebarSearch(t) })
		kit.ScrollView("shell/1").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			// The rows keep clear of the scroll bar, in the column's right gutter.
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, kit.ScrollGutter, 0, 0), s.Gap(2)).Children(func() {
				items := a.visibleMedia()
				if len(items) == 0 {
					ui.Text(a.tr("Nothing recorded yet.")).Style(s.FontSize(13), s.TextColor(p.Label3), s.Padding(12, 8))
				}
				for _, m := range items {
					a.mediaListRow(t, m)
				}
			})
		})
	})
}

// mediaColumnWidth is the width of the list beside the rail.
const mediaColumnWidth = 272

// mediaListRow is one row of the list: the thumbnail, the title with its
// date, and its length and state under it.
func (a *App) mediaListRow(t *ui.Theme, m library.Media) {
	p := pal(t)
	on := m.ID == a.sel
	row := ui.ButtonBase().Key(m.ID).Label(m.Name).Style(s.Width(s.Fill), s.Height(60), s.Padding(0, 8), s.Gap(10), s.Radius(kit.RadiusCard), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer))
	switch {
	case on:
		row.Style(s.Background(p.Selected))
	default:
		row.Style(s.Hover(s.Background(p.Hover)))
	}
	row.Children(func() {
		ui.Column().Style(s.Width(44), s.Height(44), s.Radius(10), s.Overflow(s.Clip), s.NoShrink(true), s.Background(p.Media), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if picture := a.thumbs[m.ID]; picture != nil {
				ui.Image(picture).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
			} else {
				icon := iconPlay
				if !m.HasVideo {
					icon = iconWaveform
				}
				ui.Icon(icon).Style(s.FontSize(16), s.TextColor(p.Label3))
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(m.Name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.Label), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Text(a.shortDate(m.CreatedAt)).Style(s.FontSize(11), s.TextColor(p.Label3), s.NoShrink(true))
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
			ui.Text(meta).Style(s.FontSize(12), s.TextColor(ink), s.SingleLine(true))
		})
	})
	row.OnClick(func() {
		defer kit.Changed()

		a.openDetail(m.ID)
	})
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
	return a.voiceMode == 0 && !a.settingsOpen && !a.subtitlesOpen && !a.audioNotesOpen && (detail || !a.recorderOpen) && a.filter == filter
}
