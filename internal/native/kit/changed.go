package kit

import (
	"path/filepath"
	"runtime"
	"strconv"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Ottr keeps its state in plain fields, and a window shows them through a
// Root: a ui.Dynamic that one signal remakes. Changed remakes the roots of
// the windows of the app whose handler runs; ChangedIn those of a group.

type root struct {
	group    any
	bump     func()
	building bool
	made     int    // the views made so far
	again    bool   // a report was taken: make the view once more
	held     bool   // a press is held in the window
	open     int    // the menus and selects showing
	posted   bool   // a remake is posted
	deferred bool   // a remake waits for the press to end
	focus    string // the key of the control KeepFocus saw take the focus
}

var roots sync.Map // *ui.Context → *root

// Root shows view in the window, made anew when ChangedIn is called for
// group (and every frame while everyFrame). A remake asked for while a press
// is held waits for its release, so a drag goes on on the element pressed.
func Root(group any, everyFrame bool, view func()) {
	c := ui.Current()
	rev := ui.NewSignal(0)
	r := &root{group: group}
	r.bump = func() {
		switch {
		case r.building:
			r.again = true
		case r.held || r.open > 0:
			r.deferred = true
		case !r.posted:
			// Made in a frame of its own, so that the handlers and watchers
			// of this change all run before the view they are in goes.
			r.posted = true
			c.Post(func() {
				r.posted = false
				if r.held || r.open > 0 {
					r.deferred = true
					return
				}
				rev.Set(rev.Peek() + 1)
			})
		}
	}
	roots.Store(c, r)
	ui.OnCleanup(func() { roots.CompareAndDelete(c, r) })
	if everyFrame {
		// The frame lays out what it remade, as the earlier UI made the view
		// in every frame.
		ui.OnFrame(func(ui.Frame) bool {
			if r.building || r.held || r.open > 0 {
				r.bump()
			} else {
				rev.Set(rev.Peek() + 1)
			}
			return true
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).ObserveInput(func(in ui.InputEvent) {
		switch in.Kind {
		case ui.InputPointerDown:
			r.held = true
		case ui.InputPointerUp:
			r.held = false
			if r.deferred && r.open == 0 {
				r.deferred = false
				r.bump()
			}
		}
	}).Children(func() {
		ui.Dynamic(func() {
			rev.Get()
			r.building = true
			defer func() {
				r.building = false
				// What the widgets of the last view reported and this one
				// did not take is stale.
				pending.Range(func(k, v any) bool {
					if v.(pend).c == c && v.(pend).made < r.made {
						pending.Delete(k)
					}
					return true
				})
				if r.again {
					r.again = false
					c.Post(r.bump)
				}
			}()
			r.made++
			view()
		})
	})
}

// pend is a value a widget reported, for the view made next to take.
type pend struct {
	c    *ui.Context
	made int // the view of the root that reported it
	v    any
}

var pending sync.Map // string → pend

// report keeps v under key for the next view of the window, as an
// immediate-mode widget reported a change in the frame after it.
func report(key string, v any) {
	c := ui.Current()
	if r, ok := roots.Load(c); ok {
		pending.Store(key, pend{c, r.(*root).made, v})
	}
}

// take returns what the widget under key reported in the last view.
// What is done with it changes the state, which the view made once more
// then shows.
func take(key string) (any, bool) {
	p, ok := pending.LoadAndDelete(key)
	if !ok {
		return nil, false
	}
	if r, ok := roots.Load(ui.Current()); ok {
		r.(*root).again = true
	}
	return p.(pend).v, true
}

// changer returns Changed for the window whose view is being made, to run
// later from its effects.
func changer() func() {
	v, ok := roots.Load(ui.Current())
	if !ok {
		return func() {}
	}
	group := v.(*root).group
	return func() { ChangedIn(group) }
}

// ChangedIn remakes the roots of group's windows. It runs on the main
// thread: from a handler, or in a window's Update.
func ChangedIn(group any) {
	roots.Range(func(_, v any) bool {
		if r := v.(*root); r.group == group {
			r.bump()
		}
		return true
	})
}

var changeLogger func(string)

// SetChangeLogger lets the app note which handler asked for a remake, for
// the warning context in logs.
func SetChangeLogger(fn func(string)) { changeLogger = fn }

// Changed tells the windows of the app whose handler runs that what they
// show changed: run it after changing the app's state in a handler.
func Changed() {
	if v, ok := roots.Load(ui.Current()); ok {
		if changeLogger != nil {
			if _, file, line, ok := runtime.Caller(1); ok {
				changeLogger(filepath.Base(file) + ":" + strconv.Itoa(line))
			}
		}
		ChangedIn(v.(*root).group)
	}
}

// Then returns fn followed by Changed, for a handler.
func Then(fn func()) func() {
	return func() {
		if fn != nil {
			fn()
		}
		Changed()
	}
}

// Value is a signal holding *v for a widget kept under key: what the user
// sets it to goes to *v and makes the view anew, in which changed is true
// (and *v the new value, were it a local copy), as the earlier widget's
// Changed was in the frame after.
func Value[T comparable](v *T, key string) (sig *ui.Signal[T], changed bool) {
	if nv, ok := take(key); ok {
		*v, changed = nv.(T), true
	}
	return Bound(v, func() { report(key, *v) }), changed
}

// Report returns a handler that reports what happened under key, for Did to
// see in the view made next.
func Report(key string) func() {
	return func() {
		report(key, true)
		Changed()
	}
}

// Did is whether what is under key happened since the last view, as the
// earlier immediate-mode polls (Clicked, Submitted, Shortcut) told.
func Did(key string) bool {
	_, ok := take(key)
	return ok
}

// Clicked is whether el was clicked since the last view.
func Clicked(el ui.Element, key string) bool {
	key = "click:" + key
	el.OnClick(Report(key))
	return Did(key)
}

// Shortcut is whether the window's shortcut mods+k was pressed since the
// last view.
func Shortcut(mods ui.Modifiers, k ui.Key, key string) bool {
	key = "shortcut:" + key
	ui.Shortcut(mods, k, Report(key))
	return Did(key)
}

// KeyOn is whether mods+k was pressed in el since the last view.
func KeyOn(el ui.Element, mods ui.Modifiers, k ui.Key, key string) bool {
	key = "key:" + key
	el.OnShortcut(mods, k, Report(key))
	return Did(key)
}

// Submitted is whether Return was pressed in the input since the last view.
func Submitted(in *ui.TextInputElement, key string) bool {
	key = "submit:" + key
	in.OnSubmit(Report(key))
	return Did(key)
}

// RepaintOn repaints el as sig changes: what it draws reads sig with Peek.
func RepaintOn[T any](el ui.Element, sig *ui.Signal[T]) {
	ui.Effect(func() {
		sig.Get()
		el.Repaint()
	})
}

// MenuOpen is the open signal of a menu or a select: while it shows, the
// window's view is made anew only once it closes, which would close it.
func MenuOpen() *ui.Signal[bool] {
	open := ui.NewSignal(false)
	HoldWhile(open)
	return open
}

// HoldWhile has the window's view wait to be made anew while open is true.
func HoldWhile(open *ui.Signal[bool]) {
	v, ok := roots.Load(ui.Current())
	if !ok {
		return
	}
	r := v.(*root)
	held := false
	hold := func() {
		if !held {
			held = true
			r.open++
		}
	}
	release := func() {
		if !held {
			return
		}
		held = false
		r.open--
		if r.open == 0 && !r.held && r.deferred {
			r.deferred = false
			r.bump()
		}
	}
	if open.Peek() {
		hold()
	}
	ui.Watch(open.Get, func(now, _ bool) {
		if now {
			hold()
		} else {
			release()
		}
	})
	ui.OnCleanup(release)
}

// KeepFocus has the control made anew under key take the focus back when the
// one before it had it: a remake made in its place may have moved it.
func KeepFocus(el ui.Element, key string) ui.Element {
	v, ok := roots.Load(ui.Current())
	if !ok {
		return el
	}
	r := v.(*root)
	el.OnFocus(func(on bool) {
		switch {
		case on:
			r.focus = key
		case r.focus == key && !r.building && el.Valid():
			r.focus = ""
		}
	})
	if r.focus == key && !ui.Untrack(el.Focused) {
		el.Focus(ui.FocusOptions{PreventScroll: true})
	}
	return el
}
