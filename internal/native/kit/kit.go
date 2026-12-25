// Package kit contains Ottr's reusable native UI components, drawn in the
// Hairline system: the palette (palette.go), the radius and type scales
// (look.go), and the controls below, described in docs/design/README.md.
package kit

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Hugeicons Free's stroke-rounded checkmark-circle-02, information-circle and
// chevron-down (@iconify-json/hugeicons 1.2.36, MIT). The circle-check marks,
// on its right, the option a select or a dropdown menu has chosen.
var (
	selectCheckIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none"><g fill="none" stroke="currentColor" stroke-width="1.5"><path d="M22 12c0-5.523-4.477-10-10-10S2 6.477 2 12s4.477 10 10 10s10-4.477 10-10Z"/><path stroke-linecap="round" stroke-linejoin="round" d="m8 12.5l2.5 2.5L16 9"/></g></svg>`))
	infoIcon        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none"><g fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5"><circle cx="12" cy="12" r="10"/><path d="M12 16v-4m.125-3.75H12m.25 0a.25.25 0 1 0-.5 0a.25.25 0 0 0 .5 0"/></g></svg>`))
	chevronIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5" d="M18 9s-4.419 6-6 6s-6-6-6-6"/></svg>`))
)

// inputLogger receives the label of a control pressed, for the app's log.
var inputLogger func(string)

// SetInputLogger lets the app record which labelled control a click hit.
func SetInputLogger(fn func(string)) { inputLogger = fn }

// TrackInput reports clicks on el to the input logger under label.
func TrackInput(el ui.Element, label string) ui.Element {
	if label == "" {
		return el
	}
	return el.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && inputLogger != nil {
			inputLogger(label)
		}
	})
}

// ------------------------------------------------------------------ text

// Mono sets text in Geist Mono with tabular figures: timecodes, durations,
// sizes, paths and keys.
func Mono(e ui.Element) ui.Element {
	return e.Style(s.Font(FontMono), s.FontFeatures("tnum"))
}

// Label is a group header: 13px semibold in the label colour, sentence or
// title case as written, set just above the group it names.
func Label(t *ui.Theme, text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(TextBase), s.FontWeight(600), s.TextColor(P(t).Label), s.SingleLine(true))
}

// SidebarLabel is a sidebar section: 11px semibold in the meta colour.
func SidebarLabel(t *ui.Theme, text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(TextXS), s.FontWeight(600), s.TextColor(P(t).Label3), s.SingleLine(true))
}

// Upper capitalises ASCII letters only, so that 中文 labels stay as written.
func Upper(text string) string { return upper(text) }

// upper capitalises ASCII letters only, so that 中文 labels stay as written.
func upper(text string) string {
	b := []rune(text)
	for i, r := range b {
		if r >= 'a' && r <= 'z' {
			b[i] = r - 32
		}
	}
	return string(b)
}

// Kbd is one key of a shortcut.
func Kbd(t *ui.Theme, key string) {
	p := P(t)
	ui.Row().Style(s.Height(18), s.MinWidth(18), s.Padding(0, 5), s.Radius(RadiusSM), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Fill)).Children(func() {
		Mono(ui.Text(key)).Style(s.FontSize(TextXS), s.TextColor(p.Label2), s.SingleLine(true))
	})
}

// controlGround is the fill and the border of what holds a value or an
// action without being the primary one — a field, a select, a secondary
// button: a white sheet on a hairline in light, a tint without one in dark.
func controlGround(t *ui.Theme) (fill, border s.Color) {
	p := P(t)
	if t.Dark {
		return p.Fill, p.Fill
	}
	return p.Raise, p.Separator2
}

// --------------------------------------------------------------- buttons

// ButtonKind is the look of a Button.
type ButtonKind int

const (
	// Secondary is the quiet button: a white sheet on a hairline in light, a
	// tint in dark.
	Secondary ButtonKind = iota
	// Primary is the blue button; one per view.
	Primary
	// Danger is the red-filled button: Stop, Delete.
	Danger
	// Ghost has no fill or border until hovered.
	Ghost
)

// Button is a 28px button with 6px corners: an optional leading icon and a
// 13px medium label. The caller gives it its OnClick; lg makes it 36px.
func Button(t *ui.Theme, kind ButtonKind, icon *ui.SVG, label string, lg bool) ui.Element {
	p := P(t)
	height, pad := float32(ControlHeight), float32(10)
	if lg {
		height, pad = 36, 14
	}
	btn := ButtonShell(label).Tooltip("").Style(s.Height(height), s.Padding(0, pad), s.Radius(RadiusControl))
	fill, border := controlGround(t)
	ink := p.Label
	switch kind {
	case Primary:
		fill, ink, border = p.Btn, p.BtnInk, p.Btn
	case Danger:
		fill, ink, border = p.RedBtn, s.RGB(255, 255, 255), p.RedBtn
	case Ghost:
		fill, ink, border = s.Transparent, p.Label2, s.Transparent
	}
	hFill, hBorder, hInk := fill, border, ink
	switch kind {
	case Primary, Danger:
		hFill = fill.Mix(s.RGB(255, 255, 255), 0.1)
		hBorder = hFill
	case Ghost:
		hFill, hBorder, hInk = p.Hover, p.Hover, p.Label
	default:
		hFill = fill.Mix(p.Hover, 0.6)
		if t.Dark {
			hFill, hBorder = p.Hover, p.Hover
		}
	}
	btn.Style(s.Background(fill), s.BorderWidth(1), s.BorderColor(border), s.TextColor(ink),
		s.Hover(s.Background(hFill), s.BorderColor(hBorder), s.TextColor(hInk)))
	if kind == Secondary && !t.Dark {
		btn.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: p.Shadow2}))
	}
	if kind == Primary {
		btn.Style(s.Shadow(
			s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(13, 116, 206, 0.22)},
			s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: s.RGBA(255, 255, 255, 0.18), Inset: true},
		))
	}
	btn.Style(s.Disabled(s.Background(fill), s.BorderColor(border), s.TextColor(ink), s.Opacity(0.5), s.Cursor(s.CursorDefault)))
	btn.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.FontSize(16), s.NoShrink(true))
			}
			if label != "" {
				text := ui.Text(label).Style(s.FontSize(TextBase), s.FontWeight(500), s.SingleLine(true))
				if lg {
					text.Style(s.FontSize(TextMD))
				}
			}
		})
	})
	return btn
}

// ButtonShell is the shape every button of the window starts from, the
// kit's and the window's own (the rail, the recorder bar, the player's
// transport, the window controls): one corner radius (RadiusButton), the
// pointer, its name and a tooltip of it, its content centred. A button then
// sets its size and its colours; none sets its own radius, so their corners
// agree.
func ButtonShell(name string) ui.Element {
	btn := ui.ButtonBase().Label(name).Tooltip(name).Style(s.Radius(RadiusButton), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
	return TrackInput(btn, name)
}

// IconButton is a 32px icon-only button with an accessible name and tooltip.
func IconButton(t *ui.Theme, icon *ui.SVG, label string, onClick func()) ui.Element {
	return iconButton(t, icon, label, 32, false, false, false, onClick)
}

// iconButton is the icon-only button; danger draws its icon red, at rest and
// hovered, over the red tint while hovered.
func iconButton(t *ui.Theme, icon *ui.SVG, label string, size float32, bordered, on, danger bool, onClick func()) ui.Element {
	p := P(t)
	btn := ButtonShell(label).Style(s.Width(size), s.Height(size), s.TextColor(p.Label2))
	rest := s.Transparent
	if bordered {
		rest = p.Fill
	}
	switch {
	case danger:
		btn.Style(s.Background(rest), s.TextColor(p.Red), s.Hover(s.Background(p.RedSoft)))
	case on:
		btn.Style(s.Background(p.Hover), s.TextColor(p.Label))
	default:
		btn.Style(s.Background(rest), s.Hover(s.Background(p.Hover), s.TextColor(p.Label)))
	}
	btn.Style(s.Disabled(s.Opacity(0.5)))
	if !on {
		btn.Style(s.Disabled(s.Background(rest)))
	}
	iconSize := float32(16)
	if size >= 36 {
		iconSize = 18
	}
	btn.Children(func() { ui.Icon(icon).Style(s.FontSize(iconSize)) })
	if onClick != nil {
		btn.OnClick(Then(onClick))
	}
	return btn
}

// DeleteButton is an IconButton that deletes or removes something: its icon
// is red, at rest and hovered, over the red tint while hovered.
func DeleteButton(t *ui.Theme, icon *ui.SVG, label string, onClick func()) ui.Element {
	return iconButton(t, icon, label, 32, false, false, true, onClick)
}

// ------------------------------------------------------------------ chips

// ChipKind is the meaning of a Chip.
type ChipKind int

const (
	ChipNeutral ChipKind = iota
	ChipOK               // Transcribed, In use, Works
	ChipAccent           // Transcribing, the accent
	ChipAI               // Summary, translation: online AI work
	ChipBad              // Failed, Can't be used
	ChipLine             // an outlined filter
	ChipRec              // recording in progress
)

// Chip is a 20px status badge with 4px corners: a subtle fill and its ink.
func Chip(t *ui.Theme, kind ChipKind, text string) ui.Element {
	p := P(t)
	fill, ink := p.Hover, p.Label2
	switch kind {
	case ChipOK:
		fill, ink = p.GreenSoft, p.GreenInk
	case ChipAI:
		fill, ink = p.PurpleSoft, p.PurpleInk
	case ChipAccent:
		fill, ink = p.AccentSoft, p.AccentInk
	case ChipBad, ChipRec:
		fill, ink = p.RedSoft, p.RedInk
	case ChipLine:
		fill = s.Transparent
	}
	chip := ui.Row().Style(s.Height(20), s.Padding(0, 6), s.Radius(RadiusSM), s.Gap(4), s.Align(s.Center), s.NoShrink(true), s.Background(fill))
	if kind == ChipLine {
		chip.Style(s.BorderWidth(1), s.BorderColor(p.Separator2))
	}
	chip.Children(func() {
		if kind == ChipRec {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(p.Red))
		}
		ui.Text(text).Style(s.FontSize(TextSM), s.FontWeight(500), s.TextColor(ink), s.SingleLine(true))
	})
	return chip
}

// FilterChip is one of the library's filters: a 28px tab, accent-tinted when
// on.
func FilterChip(t *ui.Theme, text string, on bool) ui.Element {
	p := P(t)
	btn := ui.ButtonBase().Label(text).Style(s.Height(ControlHeight), s.Padding(0, 10), s.Radius(RadiusMD), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
	if on {
		btn.Style(s.Background(p.AccentSoft), s.TextColor(p.AccentInk))
	} else {
		btn.Style(s.Background(p.Fill), s.TextColor(p.Label2), s.Hover(s.Background(p.Hover), s.TextColor(p.Label)))
	}
	btn.Children(func() {
		ui.Text(text).Style(s.FontSize(TextBase), s.FontWeight(500), s.SingleLine(true))
	})
	return btn
}

// ----------------------------------------------------------------- switch

// Switch is the 32×18 switch: the strong border's grey when off, the
// primary blue when on, a white knob with a small shadow. Flipped, it sets
// *on and tells the window it changed.
//
// As the earlier immediate-mode switch did, a flip shows in the view made
// next: a local copy of the state there is the new value, for the code
// after the switch to save.
func Switch(t *ui.Theme, on *bool, label string) ui.Element {
	key := "switch:" + label
	if v, ok := take(key); ok {
		*on = v.(bool)
	}
	return SwitchOf(t, Bound(on, func() { report(key, *on) }), label)
}

// SwitchOf is Switch bound to a signal.
func SwitchOf(t *ui.Theme, on *ui.Signal[bool], label string) ui.Element {
	p := P(t)
	sw := ui.SwitchBase(on).Label(label).Style(s.Width(32), s.Height(18), s.NoShrink(true), s.Radius(RadiusPill), s.Cursor(s.CursorPointer))
	pos := ui.AnimateTo(func() float32 { return b2f(on.Get()) }, ui.Animation{Duration: 140 * time.Millisecond})
	off, lit := p.Separator2, p.SwitchOn
	sw.Style(s.Background(func() s.Color { return off.Mix(lit, pos.Get()) }), s.Disabled(s.Opacity(0.5)))
	knob := s.RGB(255, 255, 255)
	sw.Draw(func(pt *ui.Painter, r ui.Rect) {
		k := ui.Rect{X: r.X + 2 + pos.Peek()*(r.W-r.H), Y: r.Y + 2, W: r.H - 4, H: r.H - 4}
		pt.Shadow(k, k.W/2, 0, 1, 3, 0, s.RGBA(0, 0, 0, 0.25))
		pt.Fill(k, knob, k.W/2)
	})
	ui.Effect(func() {
		pos.Get()
		sw.Repaint()
	})
	return TrackInput(sw, label)
}

// ToggleSwitch is a switch bound to a state the view owns rather than to a
// pending report: clicking it runs onToggle with the next value and remakes
// the window once. It avoids kit.Switch's extra report-driven rebuild, so a
// click plus its async save does not become a burst to the inspector.
func ToggleSwitch(t *ui.Theme, on bool, label string, onToggle func(bool)) ui.Element {
	sw := SwitchOf(t, ui.NewSignal(on), label)
	sw.OnClick(func() {
		if onToggle != nil {
			onToggle(!on)
		}
		Changed()
	})
	return TrackInput(sw, label)
}

// Bound is a signal holding *v, which writes what it is set to back to *v
// and then runs then, if any: the bridge between a widget of 1.0, which
// takes a signal, and the plain fields Ottr keeps its state in. It lasts
// as long as the component that makes it.
func Bound[T comparable](v *T, then func()) *ui.Signal[T] {
	sig := ui.NewSignal(*v)
	changed := changer()
	ui.Watch(sig.Get, func(now, _ T) {
		if *v == now {
			return
		}
		*v = now
		if then != nil {
			then()
		}
		changed()
	})
	return sig
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// ----------------------------------------------------------------- groups

// Group is an inset group: a cell on the grouped ground, with a hairline
// ring, that holds rows (settings, audio sources).
func Group(t *ui.Theme, children func()) ui.Element {
	p := P(t)
	return ui.Column().Style(s.Width(s.Fill), s.Radius(RadiusPanel), s.BorderWidth(1), s.BorderColor(p.Separator), s.Background(p.Cell), s.Overflow(s.Clip),
		s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(0, 0, 0, 0.025)})).Children(children)
}

// SettingRow places a setting's explanation beside its control, as one row of
// a Group; first leaves out the divider above it.
func SettingRow(t *ui.Theme, title, detail string, control func()) {
	GroupRow(t, true, title, detail, control)
}

// GroupRow is SettingRow inside a Group: rows after the first are divided by
// a hairline.
func GroupRow(t *ui.Theme, first bool, title, detail string, control func()) {
	groupRow(t, first, title, detail, nil, control)
}

// GroupPathRow is a GroupRow with a value between its title and its control,
// such as a folder's path: the value takes the room they leave, at the end
// beside the control, and gives way first, cut short, so that the title and
// the control's buttons stay whole however narrow the row.
func GroupPathRow(t *ui.Theme, first bool, title, detail string, value, control func()) {
	groupRow(t, first, title, detail, value, control)
}

func groupRow(t *ui.Theme, first bool, title, detail string, value, control func()) {
	p := P(t)
	if !first {
		GroupDivider(t, 14)
	}
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(50), s.Gap(12), s.Padding(10, 14), s.Align(s.Center))
	row.Children(func() {
		// No line of description under the title: a constraint the row has is
		// an info icon beside it, its detail shown on hover.
		head := ui.Row().Style(s.Gap(6), s.Align(s.Center))
		if value == nil {
			head.Style(s.Grow(1), s.MinWidth(0))
		} else {
			head.Style(s.NoShrink(true))
		}
		head.Children(func() {
			ui.Text(title).Style(s.FontSize(TextBase), s.FontWeight(500), s.LetterSpacing(-0.1), s.TextColor(p.Label), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			if detail != "" {
				ui.Icon(infoIcon).Style(s.FontSize(14), s.TextColor(p.Label3), s.NoShrink(true)).Label(detail).Tooltip(detail)
			}
		})
		if value != nil {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.End), s.Align(s.Center)).Children(value)
		}
		if control != nil {
			ui.Row().Style(s.NoShrink(true)).Children(control) // the control keeps its room; the title gives way
		}
	})
}

// GroupDivider is the hairline between the rows of a group, inset from the
// left like the text above it.
func GroupDivider(t *ui.Theme, inset float32) {
	ui.Row().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Padding(0, 0, 0, inset)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(P(t).Separator))
	})
}

// Segmented is the segmented control: a fill track and the chosen segment as
// a raised cell. It returns the index of a segment clicked, in the view made
// after the click, or -1.
func Segmented(t *ui.Theme, labels []string, chosen int, fill bool) int {
	p := P(t)
	key := "segmented:" + strings.Join(labels, "\x00")
	picked := -1
	if v, ok := take(key); ok {
		picked = v.(int)
	}
	track := ui.Row().Style(s.Height(ControlHeight), s.Padding(2), s.Gap(2), s.Radius(RadiusControl), s.Background(p.Fill), s.NoShrink(true))
	if fill {
		track.Style(s.Width(s.Fill))
	}
	track.Children(func() {
		for i, label := range labels {
			seg := ui.ButtonBase().Key(i).Label(label).Role(ui.RoleTab).Checked(i == chosen).
				Style(s.Height(s.Fill), s.Padding(0, 8), s.Radius(RadiusMD), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer))
			if fill {
				seg.Style(s.Grow(1), s.Width(0))
			}
			if i == chosen {
				Raised(seg.Style(s.Background(p.Raise), s.TextColor(p.Label)))
			} else {
				seg.Style(s.TextColor(p.Label2), s.Hover(s.TextColor(p.Label)))
			}
			seg.Children(func() {
				ui.Text(label).Style(s.FontSize(TextBase), s.FontWeight(500), s.SingleLine(true))
			})
			seg.OnClick(func() {
				report(key, i)
				Changed()
			})
		}
	})
	return picked
}

// UnderlineTabs adapts the Coss underline variant to native tab controls.
// Keep the indicator out of flow so selection never shifts a label.
func UnderlineTabs(t *ui.Theme, labels []string, chosen int, choose func(int)) {
	p := P(t)
	ui.Row().Style(s.Height(36), s.Align(s.Center), s.Gap(2)).Children(func() {
		for i, label := range labels {
			tab := ui.ButtonBase().Key(i).Label(label).Role(ui.RoleTab).Checked(i == chosen).
				Style(s.Height(36), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.TextColor(p.Label2))
			if i == chosen {
				tab.Style(s.TextColor(p.Label))
			}
			tab.Children(func() {
				ui.Row().Style(s.Height(28), s.Align(s.Center), s.Padding(0, 9), s.Radius(RadiusMD), s.Hover(s.Background(p.Fill))).Children(func() {
					ui.Text(label).Style(s.SingleLine(true), s.FontSize(TextBase), s.FontWeight(500))
				})
				if i == chosen {
					ui.Box().Style(s.Position(s.Absolute), s.Left(6), s.Right(6), s.Bottom(0), s.Height(2), s.Radius(1), s.Background(p.Accent))
				}
			})
			tab.OnClick(Then(func() { choose(i) }))
		}
	})
}

// SidePanel is a right-hand panel that enters and leaves horizontally.
func SidePanel(t *ui.Theme, width float32, children func()) {
	p := P(t)
	ui.Column().Style(s.Width(width), s.NoShrink(true), s.Height(s.Fill), s.MinHeight(0), s.Background(p.Menu), s.BorderColor(p.Separator), s.BorderWidth(0, 0, 0, 1),
		s.Enter(s.X(width)), s.Exit(s.X(width)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}, Pose: true})).
		Children(children)
}

// ---------------------------------------------------------------- selects

// SelectOption is one value in a Select.
type SelectOption[T comparable] struct {
	Value T
	Label string
}

func nameOf[T comparable](selected T, options []SelectOption[T]) string {
	for _, option := range options {
		if option.Value == selected {
			return option.Label
		}
	}
	return ""
}

// ---------------------------------------------------------------- avatars

// Avatar is a speaker's round tile: a deterministic dither motif rather than initials.
func Avatar(number int, _ string, size float32) {
	fill := SpeakerColors[max(number-1, 0)%len(SpeakerColors)]
	ink := s.Hex("#111111")
	cell := size * 0.18
	gap := size * 0.08
	seed := number*7 + 3
	ui.Column().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center), s.Background(fill)).Children(func() {
		ui.Column().Style(s.Gap(gap)).Children(func() {
			for row := 0; row < 3; row++ {
				ui.Row().Style(s.Gap(gap)).Children(func() {
					for col := 0; col < 3; col++ {
						on := (seed+row*3+col*5)%4 != 0 || (row == 1 && col == 1)
						opacity := float32(0.14)
						if on {
							opacity = 0.72
						}
						ui.Box().Style(s.Width(cell), s.Height(cell), s.Radius(cell*0.35), s.Background(ink.Alpha(opacity)))
					}
				})
			}
		})
	})
}

// UnknownAvatar is the grey "?" tile of a line no speaker owns yet.
func UnknownAvatar(t *ui.Theme, size float32) {
	p := P(t)
	ui.Column().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Fill)).Children(func() {
		ui.Text("?").Style(s.FontSize(TextXS), s.FontWeight(600), s.TextColor(p.Label3))
	})
}

// ----------------------------------------------------------------- fields

// Field is the text input of the system: a 28px control ground with 8px
// corners whose border turns the accent, with a soft ring, while it has
// focus, an optional leading icon, and the bare input growing inside it. The
// input is returned so the caller can add a placeholder, Password or a font.
// What is typed goes to *value; typing does not remake the view, so what
// must follow the text as it is typed binds FieldOf's signal instead.
func Field(t *ui.Theme, value *string, label string, icon *ui.SVG) *ui.TextInputElement {
	return FieldOf(t, Bound(value, nil), label, icon)
}

// FieldOf is Field bound to a signal.
func FieldOf(t *ui.Theme, value *ui.Signal[string], label string, icon *ui.SVG) *ui.TextInputElement {
	p := P(t)
	var input *ui.TextInputElement
	fill, border := controlGround(t)
	box := ui.Row().Style(s.Height(ControlHeight), s.Grow(1), s.MinWidth(0), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.Radius(RadiusControl), s.Background(fill),
		s.BorderWidth(1), s.BorderColor(border),
		s.FocusWithin(s.BorderColor(p.Accent), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: p.AccentSoft})))
	box.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.FontSize(14), s.TextColor(p.Label3))
		}
		input = ui.TextInputBase(value)
		input.Label(label).Style(s.PlaceholderColor(p.Label3), s.TextColor(p.Label), s.FontSize(TextBase), s.Grow(1), s.MinWidth(0))
	})
	return input
}

// MenuStyle is the look of Ottr's menus: drawn in the window, in the menu
// colour with a hairline, rather than by the system.
func MenuStyle(t *ui.Theme) ui.PopoverMenuButtonOptions {
	p := P(t)
	return ui.PopoverMenuButtonOptions{Open: MenuOpen(), Panel: s.Of(s.Background(p.Menu), s.BorderWidth(1), s.BorderColor(p.Separator), s.Radius(RadiusCard), s.Padding(4), dialogShadow(t))}
}

// MenuButton makes e a button that opens build's menu as GlassMenu.
func MenuButton(e ui.Element, t *ui.Theme, build func(m *ui.Menu)) {
	e.PopoverMenuButton(build, MenuStyle(t))
}

// MenuItem is an item of a menu that runs onClick, and then remakes the
// window's view.
func MenuItem(m *ui.Menu, label string, onClick func()) *ui.MenuItem {
	return m.Item(label).OnClick(Then(onClick))
}

// MenuChoice is a dropdown menu item that is one of a set: the chosen one
// shows a circle-check on its right, as a select's chosen option does,
// rather than a radio mark on its left. The item keeps label as its name;
// the caller gives it its OnClick.
func MenuChoice(m *ui.Menu, t *ui.Theme, label string, chosen bool) *ui.MenuItem {
	accent := P(t).Accent
	return m.Item(label).Content(func(x ui.MenuItemContent) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			if chosen {
				// On the highlight, its own text color, legible on it.
				ui.Icon(selectCheckIcon).Style(s.FontSize(16), s.NoShrink(true), s.Dynamic(func() s.Attr {
					if x.Highlighted != nil && x.Highlighted.Get() {
						return s.Attr{}
					}
					return s.TextColor(accent)
				}))
			}
		})
	})
}

// SelectStyle is how a Select's trigger shows; its options always open in
// the same panel.
type SelectStyle struct {
	Name   string  // its accessible name and tooltip
	Width  float32 // the most it grows to, fitting its text below that; 0 fills the row
	Icon   *ui.SVG // a leading icon, or nil
	Bare   bool    // no fill: the quiet select of a toolbar or a row
	Shrink bool    // allow shrinking below natural text width inside flexible containers
}

// Select is the window's one select: the value and a chevron, with an
// optional leading icon, opening a panel of its options. The options stand
// 2px apart, so the chosen one's accent tint never runs into the grey of the
// one hovered above or below it; the chosen one also shows a circle-check on
// its right. Choosing one sets *selected, runs onChoose and remakes the
// window's view.
func Select[T comparable](t *ui.Theme, selected *T, options []SelectOption[T], style SelectStyle, onChoose func(T)) {
	var sig *ui.Signal[T]
	sig = Bound(selected, func() {
		if onChoose != nil {
			onChoose(sig.Peek())
		}
		Changed()
	})
	p := P(t)
	sel := ui.SelectBaseOpen(sig, MenuOpen())
	// Every select has the hairline border. One with a Width fits its text up
	// to it, so at the end of a row it grows to the left as its text does.
	trigger := sel.Trigger.Label(style.Name).Tooltip(style.Name).Style(s.Height(ControlHeight), s.MinWidth(0), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Radius(RadiusControl), s.BorderWidth(1), s.BorderColor(p.Separator))
	trigger = TrackInput(trigger, style.Name)
	if style.Width > 0 {
		trigger.Style(s.MaxWidth(style.Width))
		if style.Shrink {
			trigger.Style(s.Shrink(1))
		} else {
			trigger.Style(s.NoShrink(true))
		}
	} else {
		trigger.Style(s.Width(s.Fill))
	}
	if style.Bare {
		trigger.Style(s.Padding(0, 6, 0, 8), s.TextColor(p.Label2), s.Hover(s.TextColor(p.Label)))
	} else {
		fill, border := controlGround(t)
		hFill, hBorder := fill.Mix(p.Hover, 0.6), border
		if t.Dark {
			hFill, hBorder = p.Hover, p.Hover
		}
		trigger.Style(s.Padding(0, 6, 0, 10), s.Background(fill), s.BorderWidth(1), s.BorderColor(border), s.TextColor(p.Label),
			s.Hover(s.Background(hFill), s.BorderColor(hBorder)))
	}
	sel.Trigger.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			if style.Icon != nil {
				ui.Icon(style.Icon).Style(s.FontSize(16), s.NoShrink(true), s.TextColor(p.Label2))
			}
			name := func() string { return nameOf(sig.Get(), options) }
			text := ui.Text(name).Style(s.FontSize(TextBase), s.SingleLine(true), s.MinWidth(0)).Tooltip(name)
			if style.Width == 0 {
				text.Style(s.Grow(1)) // a select filling the row keeps its chevron at the end
			}
			ui.Icon(chevronIcon).Style(s.FontSize(16), s.NoShrink(true), s.TextColor(p.Label3))
		})
	})
	sel.Popup(func(panel ui.Element) {
		w := max(style.Width, 200)
		if style.Width == 0 || style.Shrink {
			w = max(sel.Trigger.Bounds().W, 240)
		}
		panel.Style(s.Width(w), s.Radius(RadiusCard), s.Background(p.Menu), s.BorderWidth(1), s.BorderColor(p.Separator), s.Overflow(s.Clip))
		SelectShadow(panel, t)
		// The padding is inside the scroll, so its thin bar stands in it,
		// clear of the options.
		ui.ScrollView().Style(s.MaxHeight(320)).ScrollbarStyle(PopupScrollbar).Children(func() {
			ui.Column().Style(s.Padding(4), s.Gap(2)).Children(func() {
				for _, option := range options {
					chosen := option.Value == sig.Peek()
					item := sel.Item(option.Value).Style(s.Height(30), s.Padding(0, 10), s.Radius(RadiusMD), s.Align(s.Center), s.Gap(8))
					if chosen {
						item.Style(s.Background(p.AccentSoft), s.Hover(s.Background(p.AccentSoft.Mix(p.Accent, 0.1))), s.Focused(s.Background(p.AccentSoft.Mix(p.Accent, 0.1))))
					} else {
						item.Style(s.Hover(s.Background(p.Hover)), s.Focused(s.Background(p.Hover)))
					}
					item.Children(func() {
						ink := p.Label
						if chosen {
							ink = p.AccentInk
						}
						ui.Text(option.Label).Style(s.FontSize(TextBase), s.TextColor(ink), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						if chosen {
							ui.Icon(selectCheckIcon).Style(s.FontSize(16), s.NoShrink(true), s.TextColor(p.Accent))
						}
					})
				}
			})
		})
	})
}
