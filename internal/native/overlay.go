package native

import (
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/settings"
)

// The Live Subtitles overlay is a transparent window over the whole work area
// of the primary display, above every other window and kept out of screen
// recordings. It takes no mouse of its own: a goroutine watches the pointer
// (watchOverlay), and only once it rests on the lines does the part of the
// window under them take the mouse (SetInputRegion), so the rest of the
// screen works as if the overlay were not there. The lines then sit on a dark
// plate with the dock above them, are moved by dragging and made wider or
// narrower by their edges. Locked, resting on them shows only Unlock and
// Close.

// overlayPlace is where the lines sit: their centre and width as shares of
// the work area's width, and their bottom's height above its bottom, DIPs.
type overlayPlace struct {
	x, width, bottom float32
}

// defaultOverlayPlace is centred, three fifths wide, 64 DIPs over the taskbar.
var defaultOverlayPlace = overlayPlace{x: 0.5, width: 0.6, bottom: 64}

// The overlay's limits: its lines between three tenths and nineteen
// twentieths of the screen wide, and their bottom from the work area's
// bottom to 80 DIPs short of its top.
const (
	overlayMinWidth, overlayMaxWidth = 0.3, 0.95
	overlayTopRoom                   = 80
)

// clamped keeps a place on a screen ww by wh DIPs.
func (p overlayPlace) clamped(ww, wh float32) overlayPlace {
	p.width = min(max(p.width, overlayMinWidth), overlayMaxWidth)
	p.x = min(max(p.x, p.width/2), 1-p.width/2)
	if wh > 0 {
		p.bottom = min(max(p.bottom, 0), max(wh-overlayTopRoom, 0))
	}
	return p
}

// overlayState is the overlay window's state beside the App's: where its
// lines are, what the pointer is doing over them, and the rectangles the view
// lays out for the watcher. mu guards hit and unlock, which the watcher reads
// off the UI thread; locked mirrors subLocked for it. spokenMenu and
// targetMenu are each dock menu button's, true while its menu shows; menuOpen
// is either, for the watcher.
type overlayState struct {
	place       overlayPlace
	hover, peek bool
	toastUntil  time.Time
	drag        *overlayDrag
	stop        chan struct{}
	offDisplays func()
	locked      atomic.Bool

	spokenMenu, targetMenu bool
	menuOpen               atomic.Bool

	mu          sync.Mutex
	hit, unlock ui.Rect
}

// overlayPlate is the semi-transparent dark plate under the lines while the
// pointer rests on them.
var overlayPlate = s.RGBA(18, 18, 20, 0.72)

// openOverlay opens the overlay over the primary display's work area, its
// mouse passing through until the pointer rests on the lines.
func (a *App) openOverlay() {
	if a.overlay != nil || a.win == nil {
		return // no window under test
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:  "Ottr Subtitles",
		X:      area.X,
		Y:      area.Y,
		Width:  area.Width,
		Height: area.Height,
		Hidden: true, Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true,
		DisableShadow: true, DisableResize: true, DisableFullScreen: true,
		BackgroundColor: "#00000000",
		Content:         ui.View(a.overlayView),
	})
	toolWindow(w)
	w.SetContentProtection(true)
	w.SetIgnoreMouseEvents(true)
	w.ShowInactive()
	a.overlay = w
	a.ov.locked.Store(a.subLocked)
	a.ov.hover, a.ov.peek = false, false
	a.ov.spokenMenu, a.ov.targetMenu = false, false
	a.ov.menuOpen.Store(false)
	stop := make(chan struct{})
	a.ov.stop = stop
	go a.watchOverlay(w, stop)
	// A display added, removed or rearranged moves the work area.
	a.ov.offDisplays = mygo.Screen.OnDisplaysChanged(func() {
		w.Update(func() {
			if a.overlay == w {
				w.SetBounds(mygo.Screen.PrimaryDisplay().WorkArea)
			}
		})
	})
}

func (a *App) closeOverlay() {
	if a.overlay == nil {
		return
	}
	close(a.ov.stop)
	if a.ov.offDisplays != nil {
		a.ov.offDisplays()
	}
	a.overlay.Close()
	a.overlay, a.ov.stop, a.ov.offDisplays = nil, nil, nil
	a.ov.hover, a.ov.peek, a.ov.drag = false, false, nil
	a.ov.spokenMenu, a.ov.targetMenu = false, false
	a.ov.menuOpen.Store(false)
}

// setSubtitlesLocked locks the overlay in place, or unlocks it. Locked, the
// lines never take the mouse; resting the pointer on them shows Unlock, which
// alone does. Locking says so for a moment.
func (a *App) setSubtitlesLocked(locked bool) {
	a.subLocked = locked
	a.ov.locked.Store(locked)
	if locked {
		a.ov.hover, a.ov.drag = false, nil
		a.ov.spokenMenu, a.ov.targetMenu = false, false
		a.ov.menuOpen.Store(false)
		a.ov.toastUntil = time.Now().Add(overlayToastFor)
	} else {
		a.ov.peek, a.ov.toastUntil = false, time.Time{}
	}
}

// redrawMain draws the main window again after the overlay changed what it
// shows; the overlay is redrawn with every frame of the main window.
func (a *App) redrawMain() {
	a.noteUI("redraw", callerSite())
	if a.win != nil {
		a.win.Update(func() { kit.ChangedIn(a) })
	}
}

// How the overlay answers the pointer: it rests on the lines overlayDwell
// before they take it, keeps them overlayLinger after it leaves, and the lock
// says so for overlayToastFor.
const (
	overlayTick     = 50 * time.Millisecond
	overlayDwell    = 350 * time.Millisecond
	overlayLinger   = 500 * time.Millisecond
	overlayToastFor = 2600 * time.Millisecond
)

// pointerTracker decides from where the pointer is whether the overlay
// shows its chrome: hover while unlocked, peek (Unlock alone) while locked.
// After locking, the pointer must leave the lines once before Unlock shows,
// so that it does not come back under the click that locked them.
type pointerTracker struct {
	hover, peek   bool
	enteredAt     time.Time
	leftAt        time.Time
	leftSinceLock bool
	lastWasLocked bool
}

// step moves the tracker on to now, the pointer over the lines or not. An
// open dock menu counts as the pointer over them: their chrome must stay up
// while it shows, wherever the pointer is.
func (t *pointerTracker) step(now time.Time, over, locked, menu bool) {
	over = over || menu
	switch {
	case over && t.enteredAt.IsZero():
		t.enteredAt, t.leftAt = now, time.Time{}
	case !over:
		t.enteredAt = time.Time{}
		if (t.hover || t.peek) && t.leftAt.IsZero() {
			t.leftAt = now
		}
	}
	rested := over && now.Sub(t.enteredAt) >= overlayDwell
	lingers := !over && !t.leftAt.IsZero() && now.Sub(t.leftAt) < overlayLinger
	if locked {
		if !t.lastWasLocked {
			t.leftSinceLock = false
		}
		t.leftSinceLock = t.leftSinceLock || !over
		t.hover = false
		t.peek = t.leftSinceLock && (rested || t.peek && (over || lingers))
	} else {
		t.peek = false
		t.hover = rested || t.hover && (over || lingers)
	}
	t.lastWasLocked = locked
	if !t.hover && !t.peek {
		t.leftAt = time.Time{}
	}
}

// overlayRegion is the part of the overlay window that takes the mouse: the
// whole window while a dock menu shows, so its presses land and one outside
// it closes it; the lines and the dock while hovered; Unlock while peeking;
// else none (nil).
func overlayRegion(hover, peek, menu bool, win mygo.Rectangle, hit, unlock ui.Rect) []mygo.Rectangle {
	switch {
	case menu:
		return []mygo.Rectangle{{Width: win.Width, Height: win.Height}}
	case hover:
		return []mygo.Rectangle{rectAround(hit)}
	case peek:
		return []mygo.Rectangle{rectAround(unlock)}
	}
	return nil
}

// rectAround is the smallest whole-DIP rectangle around r.
func rectAround(r ui.Rect) mygo.Rectangle {
	x, y := int(math.Floor(float64(r.X))), int(math.Floor(float64(r.Y)))
	return mygo.Rectangle{X: x, Y: y, Width: int(math.Ceil(float64(r.X+r.W))) - x, Height: int(math.Ceil(float64(r.Y+r.H))) - y}
}

// within says whether screen point p is in r, laid out in a window at b.
func within(p mygo.Point, b mygo.Rectangle, r ui.Rect) bool {
	x, y := float32(p.X-b.X), float32(p.Y-b.Y)
	return r.W > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// watchOverlay follows the pointer until stop closes, and gives the window
// the mouse over the lines (or Unlock) only while the tracker says so.
func (a *App) watchOverlay(w *mygo.Window, stop chan struct{}) {
	ticker := time.NewTicker(overlayTick)
	defer ticker.Stop()
	var t pointerTracker
	var taking []mygo.Rectangle
	hover, peek := false, false
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		a.ov.mu.Lock()
		hit, unlock := a.ov.hit, a.ov.unlock
		a.ov.mu.Unlock()
		menu := a.ov.menuOpen.Load()
		t.step(time.Now(), within(mygo.Screen.CursorScreenPoint(), w.Bounds(), hit), a.ov.locked.Load(), menu)
		region := overlayRegion(t.hover, t.peek, menu, w.Bounds(), hit, unlock)
		if t.hover == hover && t.peek == peek && slices.Equal(region, taking) {
			continue
		}
		hover, peek, taking = t.hover, t.peek, region
		w.Update(func() {
			if a.overlay != w {
				return
			}
			a.ov.hover, a.ov.peek = hover, peek
			if region == nil {
				w.SetIgnoreMouseEvents(true)
				w.SetInputRegion(nil)
				return
			}
			w.SetInputRegion(region)
			w.SetIgnoreMouseEvents(false)
		})
	}
}

// overlayView is the overlay window: the lines where they were put, alone
// with a light shadow at rest; on the dark plate with the dock above, to drag
// and size, while the pointer rests on them; with Unlock above while locked
// and the pointer rests on them.
func (a *App) overlayView() { kit.Root(a, remakeEveryFrame, a.overlayBuild) }

func (a *App) overlayBuild() {
	c := ui.Current()
	t := a.applyTheme()
	// The window covers the screen: its root would take the theme's opaque
	// background, so it is cleared, and only the lines show.
	c.Root().Style(s.Background(s.Transparent))
	a.subtitleStyle()
	ww, wh := winSize()
	place := a.ov.place.clamped(ww, wh)
	lines := a.subtitleLines()
	hover, peek := a.ov.hover && !a.subLocked, a.ov.peek && a.subLocked
	width := place.width * ww
	var plate, unlock ui.Element
	column := ui.Column().Key("lines").Style(s.Position(s.Absolute), s.Left(place.x*ww-width/2), s.Width(width), s.Bottom(place.bottom), s.Gap(8), s.Align(s.Center))
	column.Children(func() {
		if until := time.Until(a.ov.toastUntil); until > 0 {
			a.after(until)
			ui.Text(a.tr("Locked. Rest the pointer on the subtitles to unlock them.")).Style(s.FontSize(12), s.TextColor(onMedia()), s.Background(s.RGBA(0, 0, 0, 0.55)), s.Radius(kit.RadiusPill), s.Padding(4, 12))
		}
		if a.subLocked {
			unlock = a.overlayUnlock(peek)
		} else {
			a.overlayDock(t, hover)
		}
		plate = ui.Column().Key("plate").Style(s.Width(s.Fill), s.Padding(12, 22, 14, 22), s.Radius(kit.RadiusDialog), s.Align(s.Start), s.BorderWidth(1), s.BorderColor(s.Transparent))
		if hover {
			plate.Style(s.Background(overlayPlate), s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.12)))
		}
		plate.Children(func() {
			a.subtitleBlock(lines, !hover)
			if hover {
				a.overlayHandles(ww, wh)
			}
		})
	})
	// The watcher hears where the lines and Unlock are as they paint: laid
	// out by then.
	column.Draw(func(*ui.Painter, ui.Rect) {
		var hit, at ui.Rect
		switch {
		case hover:
			hit = column.Bounds()
		case plate.Valid():
			hit = plate.Bounds()
		}
		if unlock.Valid() {
			at = unlock.Bounds()
		}
		a.ov.mu.Lock()
		a.ov.hit, a.ov.unlock = hit, at
		a.ov.mu.Unlock()
	})
}

// overlayBarRadius rounds the bars above the lines (the dock and the one
// holding Unlock): the buttons' radius continued out by the bar's padding,
// as the segmented control's track continues its segments'.
func overlayBarRadius() float32 { return kit.RadiusButton + 4 }

// overlayUnlock is Unlock, above the locked lines while the pointer rests
// on them, and the one part of them that takes the mouse then.
func (a *App) overlayUnlock(shown bool) ui.Element {
	bar := ui.Row().Key("unlock").Style(s.Height(40), s.Padding(0, 4), s.Radius(overlayBarRadius()), s.Align(s.Center), s.Background(overlayPlate))
	bar.Style(s.Opacity(b2f(shown)))
	bar.Children(func() {
		overlayButton(iconLockOpen, a.tr("Unlock"), false, func() {
			a.setSubtitlesLocked(false)
			a.redrawMain()
		})
		a.overlayClose()
	})
	return bar
}

// The parts of the lines that drag: all of them moves them, an edge sizes
// them.
const (
	dragMove = iota
	dragLeft
	dragRight
)

// overlayDrag is a drag under way: what it does, where the pointer went
// down, and where the lines were then.
type overlayDrag struct {
	kind   int
	x0, y0 float32
	from   overlayPlace
}

// dragged is where a drag of kind by dx, dy DIPs puts lines that were at
// from, on a screen ww by wh: a move follows the pointer, an edge makes the
// lines wider or narrower on both sides, so they stay centred.
func dragged(kind int, from overlayPlace, dx, dy, ww, wh float32) overlayPlace {
	p := from
	switch kind {
	case dragMove:
		p.x, p.bottom = from.x+dx/ww, from.bottom-dy
	case dragLeft:
		p.width = from.width - 2*dx/ww
	case dragRight:
		p.width = from.width + 2*dx/ww
	}
	return p.clamped(ww, wh)
}

// overlayHandles lays the drag areas over the plate: all of it to move, its
// left and right edges to size, the edges marked by a bar.
func (a *App) overlayHandles(ww, wh float32) {
	move := ui.ButtonBase().Key("move").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Cursor(s.CursorMove)).Label(a.tr("Drag to move the subtitles"))
	a.overlayFollow(move, dragMove, ww, wh)
	for _, kind := range []int{dragLeft, dragRight} {
		edge := ui.ButtonBase().Key(kind).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(14), s.Cursor(s.CursorResizeEW), s.Justify(s.Center), s.Align(s.Center)).Label(a.tr("Drag to resize the subtitles"))

		if kind == dragLeft {
			edge.Style(s.Left(0))
		} else {
			edge.Style(s.Right(0))
		}
		edge.Group().Children(func() {
			lit := s.Background(s.RGBA(255, 255, 255, 0.75))
			ui.Box().Style(s.Width(3), s.Height(28), s.Radius(1.5), s.Background(s.RGBA(255, 255, 255, 0.3)), s.GroupHover(lit), s.GroupPressed(lit))
		})
		a.overlayFollow(edge, kind, ww, wh)
	}
}

// overlayFollow moves or sizes the lines while h is dragged, and saves where
// they end up when it is let go.
func (a *App) overlayFollow(h ui.Element, kind int, ww, wh float32) {
	h.OnPointer(func(ev ui.PointerEvent) {
		// The pointer's place in the window, wherever the move has carried
		// the handle.
		x, y := ev.Window.X, ev.Window.Y
		switch ev.Kind {
		case ui.PointerPress:
			a.ov.drag = &overlayDrag{kind: kind, x0: x, y0: y, from: a.ov.place}
		case ui.PointerMove:
			if d := a.ov.drag; d != nil && d.kind == kind {
				a.ov.place = dragged(kind, d.from, x-d.x0, y-d.y0, ww, wh)
				kit.Changed()
			}
		case ui.PointerRelease, ui.PointerCancel:
			if a.ov.drag != nil && a.ov.drag.kind == kind {
				a.ov.drag = nil
				a.saveOverlayPlace()
				kit.Changed()
			}
		}
	})
}

// saveOverlayPlace remembers where the lines are.
func (a *App) saveOverlayPlace() {
	f := func(v float32) string { return strconv.FormatFloat(float64(v), 'f', 4, 32) }
	a.saveSubtitlePref(settings.LiveSubtitleX, f(a.ov.place.x))
	a.saveSubtitlePref(settings.LiveSubtitleWidth, f(a.ov.place.width))
	a.saveSubtitlePref(settings.LiveSubtitleBottom, f(a.ov.place.bottom))
}

// resetOverlayPlace puts the lines back where they start, and saves it.
func (a *App) resetOverlayPlace() {
	a.ov.place = defaultOverlayPlace
	a.saveOverlayPlace()
}

// loadOverlayPlace reads where the lines were left, each value that is not a
// number keeping its default.
func (a *App) loadOverlayPlace() {
	a.ov.place = defaultOverlayPlace
	if a.Prefs == nil {
		return
	}
	read := func(key string, into *float32) {
		if v, err := strconv.ParseFloat(a.Prefs.Get(key), 32); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			*into = float32(v)
		}
	}
	read(settings.LiveSubtitleX, &a.ov.place.x)
	read(settings.LiveSubtitleWidth, &a.ov.place.width)
	read(settings.LiveSubtitleBottom, &a.ov.place.bottom)
	a.ov.place = a.ov.place.clamped(0, 0)
}

// overlayDock is the bar above the lines while the pointer rests on them:
// Lock, the spoken language, the language translated into, translation on
// or off, and Close. It is always built, faded out at rest, so that a
// language chosen from its menus still reaches it once the pointer has left
// the dock's area. The menus draw in the window, as the other dropdown
// buttons' do — the window covers the screen, so nothing clips them — and
// the button whose menu shows stays lit; the watcher then gives the window
// the whole screen's mouse, so the menu's presses land and a press outside
// it closes it.
func (a *App) overlayDock(t *ui.Theme, shown bool) {
	dock := ui.Row().Key("dock").Style(s.Height(40), s.Padding(0, 4), s.Gap(2), s.Radius(overlayBarRadius()), s.Align(s.Center), s.Background(overlayPlate))
	dock.Style(s.Opacity(b2f(shown)))
	menu := kit.MenuStyle(t)
	menu.Placement = ui.Placement{Side: ui.SideTop} // over the dock, which sits low on the screen
	if a.MM != nil && !a.modelLoaded {
		a.loadModels()
	}
	if a.Trans != nil && !a.loadedTrans {
		a.loadTransSettings()
	}
	dock.Children(func() {
		defer a.overlayClose() // last, whichever buttons come before it
		overlayButton(iconLock, a.tr("Lock in place"), false, func() {
			a.setSubtitlesLocked(true)
			a.redrawMain()
		}).Tooltip(a.tr("Lock in place. Rest the pointer on the subtitles to unlock them."))
		spoken := a.langLabel(a.defaultLanguage)
		spokenMenu := menu
		spokenMenu.Open = kit.Bound(&a.ov.spokenMenu, a.syncOverlayMenu)
		kit.HoldWhile(spokenMenu.Open)
		overlayButton(iconCaptionLang, a.tr("Spoken language"), a.ov.spokenMenu, nil).
			Tooltip(a.tr("Spoken language")+" · "+spoken).
			PopoverMenuButton(func(m *ui.Menu) {
				if a.MM != nil || len(a.modelList) > 0 {
					a.asrModelSubmenu(m, t)
					m.Separator()
				}
				names, codes := a.langChoices()
				for i, name := range names {
					kit.MenuChoice(m, t, name, name == spoken).OnClick(func() {
						defer kit.Changed()
						if name != spoken {
							a.setDefaultLanguage(codes[i], nil)
							a.redrawMain()
						}
					})
				}
			}, spokenMenu)
		if !a.canTranslateLive() {
			return
		}
		target := a.tr("Off")
		if a.liveTranslate {
			target = langName(a.trLang)
		}
		targetMenu := menu
		targetMenu.Open = kit.Bound(&a.ov.targetMenu, a.syncOverlayMenu)
		kit.HoldWhile(targetMenu.Open)
		overlayButton(iconLanguages, a.tr("Translate into"), a.ov.targetMenu, nil).
			Tooltip(a.tr("Translate into")+" · "+target).
			PopoverMenuButton(func(m *ui.Menu) {
				if a.Trans != nil {
					a.translatorModelSubmenu(m, t, func() {
						if a.liveTranslate {
							a.restartLiveTranslation()
						}
						a.redrawMain()
					})
					m.Separator()
				}
				kit.MenuChoice(m, t, a.tr("Off"), !a.liveTranslate).OnClick(func() {
					defer kit.Changed()

					a.setLiveTarget("")
					a.redrawMain()
				})
				m.Separator()
				for _, l := range langs {
					kit.MenuChoice(m, t, l.name, a.liveTranslate && l.code == a.trLang).OnClick(func() {
						defer kit.Changed()

						a.setLiveTarget(l.code)
						a.redrawMain()
					})
				}
			}, targetMenu)
		icon, label := iconCaptionsOff, a.tr("Turn translation on")
		if a.liveTranslate {
			icon, label = iconCaptions, a.tr("Turn translation off")
		}
		overlayButton(icon, label, a.liveTranslate, func() {
			a.toggleLiveTranslation()
			a.redrawMain()
		})
	})
	a.syncOverlayMenu()
}

// syncOverlayMenu tells the watcher whether a dock menu shows, as one opens
// or closes.
func (a *App) syncOverlayMenu() { a.ov.menuOpen.Store(a.ov.spokenMenu || a.ov.targetMenu) }

// overlayClose is Close, at the end of the dock and beside Unlock: it stops
// the subtitles, which closes the overlay. The overlay window closes on the
// next frame of the main one, not inside its own frame.
func (a *App) overlayClose() {
	ui.Box().Style(s.Width(1), s.Height(16), s.Margin(0, 4), s.Background(s.RGBA(255, 255, 255, 0.16)))
	overlayButton(iconClose, a.tr("Close subtitles"), false, func() {
		a.update(a.stopSubtitles)
		a.redrawMain()
	})
}
