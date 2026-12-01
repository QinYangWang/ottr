// Package kit contains Ottr's reusable native UI components, drawn in the
// "studio console + highlighter" system (palette.go, docs/design/tokens.css).
package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Vadivam's outline circle-check and chevron-down (vadivam 0.0.82, MIT). The
// circle-check marks, on its right, the option a select or a dropdown menu
// has chosen.
var (
	selectCheckIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12a10 10 0 0 1 20 0c0 2.626-1.072 5.214-2.929 7.071A10.1 10.1 0 0 1 12 22a10.1 10.1 0 0 1-7.071-2.929A10.1 10.1 0 0 1 2 12"/><path d="m8.25 12.357 2.344 2.143s2.86-4 5.156-5"/></svg>`))
	infoIcon        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12a10 10 0 0 1 20 0c0 2.626-1.072 5.214-2.929 7.071A10.1 10.1 0 0 1 12 22a10.1 10.1 0 0 1-7.071-2.929A10.1 10.1 0 0 1 2 12m10 5.25v-5.893m0-3.607v-1"/></svg>`))
	chevronIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M19 8.5a18 18 0 0 0-7 7 18 18 0 0 0-7-7"/></svg>`))
)

// ------------------------------------------------------------------ text

// Mono sets text in Geist Mono with tabular figures: timecodes, durations,
// sizes, paths and keys.
func Mono(e ui.Element) ui.Element {
	return e.Font(FontMono).FontFeatures("tnum")
}

// Label is a group header: 13px semibold in the label colour, sentence or
// title case as written, set just above the group it names.
func Label(c *ui.Context, t *ui.Theme, text string) ui.Element {
	return ui.Text(c, text).FontSize(13).FontWeight(600).TextColor(P(t).Label).SingleLine()
}

// SidebarLabel is a sidebar section: 11px semibold in the meta colour.
func SidebarLabel(c *ui.Context, t *ui.Theme, text string) ui.Element {
	return ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(P(t).Label3).SingleLine()
}

// Upper capitalises ASCII letters only, so that 中文 labels stay as written.
func Upper(s string) string { return upper(s) }

// upper capitalises ASCII letters only, so that 中文 labels stay as written.
func upper(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'a' && r <= 'z' {
			b[i] = r - 32
		}
	}
	return string(b)
}

// Kbd is one key of a shortcut.
func Kbd(c *ui.Context, t *ui.Theme, key string) {
	p := P(t)
	ui.Row(c).Height(18).MinWidth(18).Padding(0, 5).Radius(5).Center().
		Background(p.Fill).Children(func() {
		Mono(ui.Text(c, key)).FontSize(10.5).TextColor(p.Label2).SingleLine()
	})
}

// --------------------------------------------------------------- buttons

// ButtonKind is the look of a Button.
type ButtonKind int

const (
	// Secondary is the outline capsule, filled with the top bar's color
	// (Chrome), so the theme sets both.
	Secondary ButtonKind = iota
	// Primary is the blue capsule; one per view.
	Primary
	// Danger is the red-filled button: Stop, Delete.
	Danger
	// Ghost has no fill or border until hovered.
	Ghost
)

// Button is a 30px capsule: an optional leading icon and a label. The caller
// reads Clicked on the element it returns; lg makes it 40px.
func Button(c *ui.Context, t *ui.Theme, kind ButtonKind, icon *ui.SVG, label string, lg bool) ui.Element {
	p := P(t)
	height := float32(ControlHeight)
	if lg {
		height = 40
	}
	pad := float32(14)
	if lg {
		pad = 20
	}
	btn := ButtonShell(c, label).Tooltip("").Height(height).Padding(0, pad)
	fill, ink, border := Chrome(t), p.Label, Chrome(t)
	switch kind {
	case Primary:
		fill, ink, border = p.Btn, p.BtnInk, p.Btn
	case Danger:
		fill, ink, border = p.Red, ui.RGB(255, 255, 255), p.Red
	case Ghost:
		fill, ink, border = ui.Transparent, p.Label2, ui.Transparent
	}
	if btn.Hovered() && !btn.IsDisabled() {
		switch kind {
		case Primary, Danger:
			fill = fill.Mix(ui.RGB(128, 128, 128), 0.14)
			border = fill
		default:
			fill, border = p.Hover, p.Hover
		}
	}
	btn.Background(fill).Border(1, border).TextColor(ink)
	if btn.IsDisabled() {
		btn.Opacity(0.5).Cursor(ui.CursorDefault)
	}
	btn.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			if icon != nil {
				ui.Icon(c, icon).FontSize(16).Shrink(0)
			}
			if label != "" {
				text := ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine()
				if lg {
					text.FontSize(14).FontWeight(600)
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
func ButtonShell(c *ui.Context, name string) ui.Element {
	return ui.ButtonBase(c).Label(name).Tooltip(name).Radius(RadiusButton).Shrink(0).Center().
		Cursor(ui.CursorPointer)
}

// IconButton is a 32px icon-only button with an accessible name and tooltip.
func IconButton(c *ui.Context, t *ui.Theme, icon *ui.SVG, label string, onClick func()) ui.Element {
	return iconButton(c, t, icon, label, 32, false, false, false, onClick)
}

// iconButton is the icon-only button; danger draws its icon red, at rest and
// hovered, over the red tint while hovered.
func iconButton(c *ui.Context, t *ui.Theme, icon *ui.SVG, label string, size float32, bordered, on, danger bool, onClick func()) ui.Element {
	p := P(t)
	btn := ButtonShell(c, label).Size(size, size).TextColor(p.Label2)
	if bordered {
		btn.Background(p.Fill)
	}
	hovered := btn.Hovered() && !btn.IsDisabled()
	switch {
	case danger && hovered:
		btn.Background(p.RedSoft).TextColor(p.Red)
	case danger:
		btn.TextColor(p.Red)
	case on, hovered:
		btn.Background(p.Hover).TextColor(p.Label)
	}
	if btn.IsDisabled() {
		btn.Opacity(0.5)
	}
	iconSize := float32(16)
	if size >= 36 {
		iconSize = 18
	}
	btn.Children(func() { ui.Icon(c, icon).FontSize(iconSize) })
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

// DeleteButton is an IconButton that deletes or removes something: its icon
// is red, at rest and hovered, over the red tint while hovered.
func DeleteButton(c *ui.Context, t *ui.Theme, icon *ui.SVG, label string, onClick func()) ui.Element {
	return iconButton(c, t, icon, label, 32, false, false, true, onClick)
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

// Chip is a 20px rounded status label.
func Chip(c *ui.Context, t *ui.Theme, kind ChipKind, text string) ui.Element {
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
		fill = ui.Transparent
	}
	chip := ui.Row(c).Height(20).Padding(0, 8).Radius(9999).Gap(4).AlignItems(ui.Center).
		Shrink(0).Background(fill)
	if kind == ChipLine {
		chip.Border(1, p.Separator2)
	}
	chip.Children(func() {
		if kind == ChipRec {
			ui.Box(c).Size(6, 6).Radius(3).Background(p.Red)
		}
		ui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(ink).SingleLine()
	})
	return chip
}

// FilterChip is one of the library's filters: a 28px pill, ink-filled when on.
func FilterChip(c *ui.Context, t *ui.Theme, text string, on bool) ui.Element {
	p := P(t)
	btn := ui.ButtonBase(c).Label(text).Height(26).Padding(0, 10).Radius(9999).Shrink(0).
		Center().Cursor(ui.CursorPointer)
	switch {
	case on:
		btn.Background(p.AccentSoft).TextColor(p.AccentInk)
	case btn.Hovered():
		btn.Background(p.Hover).TextColor(p.Label)
	default:
		btn.Background(p.Fill).TextColor(p.Label2)
	}
	btn.Children(func() { ui.Text(c, text).FontSize(12).FontWeight(500).SingleLine() })
	return btn
}

// ----------------------------------------------------------------- switch

// Switch is the 38×22 switch: separator2 when off, the accent when on, a
// white knob with a small shadow.
func Switch(c *ui.Context, t *ui.Theme, on *bool, label string) ui.Element {
	p := P(t)
	sw := ui.SwitchBase(c, on).Label(label).Size(38, 22).Shrink(0).Radius(11).Cursor(ui.CursorPointer)
	pos := sw.Animate("knob", b2f(*on), 140*time.Millisecond)
	sw.Background(p.Separator2.Mix(p.SwitchOn, pos))
	knob := ui.RGB(255, 255, 255)
	sw.Draw(func(pt *ui.Painter, r ui.Rect) {
		k := ui.Rect{X: r.X + 2 + pos*(r.W-r.H), Y: r.Y + 2, W: r.H - 4, H: r.H - 4}
		pt.Shadow(k, k.W/2, 0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.25))
		pt.Fill(k, knob, k.W/2)
	})
	if sw.IsDisabled() {
		sw.Opacity(0.5)
	}
	return sw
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
func Group(c *ui.Context, t *ui.Theme, children func()) ui.Element {
	p := P(t)
	return ui.Column(c).FillWidth().Radius(RadiusPanel).Border(1, p.Separator).Background(p.Cell).
		Clip().Children(children)
}

// SettingRow places a setting's explanation beside its control, as one row of
// a Group; first leaves out the divider above it.
func SettingRow(c *ui.Context, t *ui.Theme, title, detail string, control func()) {
	GroupRow(c, t, true, title, detail, control)
}

// GroupRow is SettingRow inside a Group: rows after the first are divided by
// a hairline.
func GroupRow(c *ui.Context, t *ui.Theme, first bool, title, detail string, control func()) {
	p := P(t)
	if !first {
		GroupDivider(c, t, 14)
	}
	row := ui.Row(c).FillWidth().MinHeight(52).Gap(12).Padding(9, 14).AlignItems(ui.Center)
	row.Children(func() {
		// No line of description under the title: a constraint the row has is
		// an info icon beside it, its detail shown on hover.
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine().MinWidth(0).Shrink(1)
			if detail != "" {
				ui.Icon(c, infoIcon).FontSize(14).TextColor(p.Label3).Shrink(0).Label(detail).Tooltip(detail)
			}
		})
		if control != nil {
			ui.Row(c).Shrink(0).Children(control) // the control keeps its room; the title gives way
		}
	})
}

// GroupDivider is the hairline between the rows of a group, inset from the
// left like the text above it.
func GroupDivider(c *ui.Context, t *ui.Theme, inset float32) {
	ui.Row(c).FillWidth().Height(1).Shrink(0).Padding(0, 0, 0, inset).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(P(t).Separator)
	})
}

// Segmented is the segmented control: a fill track and the chosen segment as
// a raised cell. It returns the index clicked, or -1.
func Segmented(c *ui.Context, t *ui.Theme, labels []string, chosen int, fill bool) int {
	p := P(t)
	clicked := -1
	track := ui.Row(c).Height(30).Padding(2).Gap(2).Radius(RadiusControl).Background(p.Fill).Shrink(0)
	if fill {
		track.FillWidth()
	}
	track.Children(func() {
		for i, label := range labels {
			seg := ui.ButtonBase(c.Key(i)).Label(label).Role(ui.RoleTab).Checked(i == chosen).
				FillHeight().Padding(0, 10).Radius(6).Center().Cursor(ui.CursorPointer)
			if fill {
				seg.Grow(1).Width(0)
			}
			if i == chosen {
				seg.Background(p.Cell).TextColor(p.Label)
				if t.Dark {
					seg.Background(ui.Hex("#636366"))
				}
				Raised(seg)
			} else {
				seg.TextColor(p.Label2)
			}
			seg.Children(func() { ui.Text(c, label).FontSize(12.5).FontWeight(500).SingleLine() })
			if seg.Clicked() {
				clicked = i
			}
		}
	})
	return clicked
}

// SidePanel is a right-hand panel that enters and leaves horizontally.
func SidePanel(c *ui.Context, t *ui.Theme, width float32, children func()) {
	p := P(t)
	ui.Column(c).Width(width).Shrink(0).FillHeight().MinHeight(0).
		Background(p.Menu).BorderWidth(0, 0, 0, 1).BorderColor(p.Separator).
		Transition(ui.ElementTransition{
			Duration: 200 * time.Millisecond, Ease: ui.EaseOut,
			Enter: &ui.Motion{X: width, Opacity: 1},
			Exit:  &ui.Motion{X: width, Opacity: 1},
		}).Children(children)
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

// Avatar is a speaker's round tile: a colour by number and white initials.
func Avatar(c *ui.Context, number int, initials string, size float32) {
	fill := SpeakerColors[max(number-1, 0)%len(SpeakerColors)]
	ui.Column(c).Size(size, size).Shrink(0).Radius(size / 2).Center().Background(fill).Children(func() {
		ui.Text(c, initials).FontSize(max(9, float32(int(size*0.4)))).FontWeight(600).
			TextColor(ui.Hex("#1B1B1D")).SingleLine()
	})
}

// UnknownAvatar is the grey "?" tile of a line no speaker owns yet.
func UnknownAvatar(c *ui.Context, t *ui.Theme, size float32) {
	p := P(t)
	ui.Column(c).Size(size, size).Shrink(0).Radius(size / 2).Center().Background(p.Fill).Children(func() {
		ui.Text(c, "?").FontSize(11).FontWeight(600).TextColor(p.Label3)
	})
}

// ----------------------------------------------------------------- fields

// Field is the bordered text input of the system (.field in tokens.css): a
// 32px sheet with a control border that turns amber while it has focus, an
// optional leading icon, and the bare input growing inside it. The input is
// returned so the caller can add a placeholder, Password or a font.
func Field(c *ui.Context, t *ui.Theme, value *string, label string, icon *ui.SVG) ui.Element {
	p := P(t)
	var input ui.Element
	box := ui.Row(c).Height(ControlHeight).Grow(1).MinWidth(0).Padding(0, 10).Gap(8).
		AlignItems(ui.Center).Radius(RadiusControl).Background(p.Grouped)
	border := p.Separator
	if box.FocusWithin() {
		border = p.Accent
		box.Background(p.Cell).Shadow(0, 0, 0, 3, p.AccentSoft)
	}
	box.Border(1, border).Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(14).TextColor(p.Label3)
		}
		input = ui.TextInputBase(c, value).Label(label).PlaceholderColor(p.Label3).
			TextColor(p.Label).FontSize(13).Grow(1).MinWidth(0)
	})
	return input
}

// MenuStyle is the look of Ottr's menus: drawn in the window, in the menu
// colour with a hairline, rather than by the system.
func MenuStyle(t *ui.Theme) ui.PopoverMenuButtonOptions {
	p := P(t)
	return ui.PopoverMenuButtonOptions{Panel: func(panel ui.Element) {
		panel.Background(p.Menu).Border(1, p.Separator).Radius(RadiusCard)
	}}
}

// MenuButton makes e a button that opens build's menu as GlassMenu.
func MenuButton(e ui.Element, t *ui.Theme, build func(m *ui.Menu)) {
	e.PopoverMenuButton(build, MenuStyle(t))
}

// MenuChoice is a dropdown menu item that is one of a set: the chosen one
// shows a circle-check on its right, as a select's chosen option does,
// rather than a radio mark on its left. The item keeps label as its name.
func MenuChoice(m *ui.Menu, t *ui.Theme, label string, chosen bool) *ui.MenuItem {
	accent := P(t).Accent
	return m.Item(label).Content(func(x ui.MenuItemContent) {
		ui.Row(x.Context).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(x.Context, label).TextColor(x.Text).SingleLine().Grow(1).MinWidth(0)
			if chosen {
				ink := accent
				if x.Highlighted {
					ink = x.Text // the highlight's own text color, legible on it
				}
				ui.Icon(x.Context, selectCheckIcon).FontSize(15).TextColor(ink).Shrink(0)
			}
		})
	})
}

// SelectStyle is how a Select's trigger shows; its options always open in
// the same panel.
type SelectStyle struct {
	Name  string  // its accessible name and tooltip
	Width float32 // the most it grows to, fitting its text below that; 0 fills the row
	Icon  *ui.SVG // a leading icon, or nil
	Bare  bool    // no fill: the quiet select of a toolbar or a row
}

// Select is the window's one select: the value and a chevron, with an
// optional leading icon, opening a panel of its options. The options stand
// 2px apart, so the chosen one's accent tint never runs into the grey of the
// one hovered above or below it; the chosen one also shows a circle-check on
// its right.
func Select[T comparable](c *ui.Context, t *ui.Theme, selected *T, options []SelectOption[T], style SelectStyle, onChoose func(T)) {
	p := P(t)
	sel := ui.SelectBase(c, selected)
	// Every select has the hairline border. One with a Width fits its text up
	// to it, so at the end of a row it grows to the left as its text does.
	trigger := sel.Trigger.Label(style.Name).Tooltip(style.Name).Height(ControlHeight).MinWidth(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Radius(RadiusControl).Border(1, p.Separator)
	if style.Width > 0 {
		trigger.MaxWidth(style.Width).Shrink(0)
	} else {
		trigger.FillWidth()
	}
	if style.Bare {
		trigger.Padding(0, 6, 0, 8).TextColor(p.Label2)
		if sel.Trigger.Hovered() {
			trigger.TextColor(p.Label)
		}
	} else {
		trigger.Padding(0, 6, 0, 10).Radius(RadiusControl).Background(Chrome(t)).TextColor(p.Label)
		if sel.Trigger.Hovered() {
			trigger.Background(p.Hover)
		}
	}
	sel.Trigger.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if style.Icon != nil {
				ui.Icon(c, style.Icon).FontSize(16).Shrink(0).TextColor(p.Label2)
			}
			name := nameOf(*selected, options)
			text := ui.Text(c, name).FontSize(13).SingleLine().MinWidth(0).Tooltip(name)
			if style.Width == 0 {
				text.Grow(1) // a select filling the row keeps its chevron at the end
			}
			ui.Icon(c, chevronIcon).FontSize(16).Shrink(0).TextColor(p.Label3)
		})
	})
	sel.Popup(func(panel ui.Element) {
		w := max(style.Width, 200)
		if style.Width == 0 {
			w = max(sel.Trigger.Bounds().W, 200)
		}
		panel.Width(w).Padding(4).Radius(RadiusCard).Background(p.Menu).Border(1, p.Separator).Clip()
		SelectShadow(panel, t)
		ui.Scroll(c).MaxHeight(320).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				for _, option := range options {
					chosen := option.Value == *selected
					item := sel.Item(option.Value).Height(34).Padding(0, 10).Radius(RadiusControl).
						AlignItems(ui.Center).Gap(8)
					switch {
					case chosen && item.Highlighted():
						item.Background(p.AccentSoft.Mix(p.Accent, 0.1))
					case chosen:
						item.Background(p.AccentSoft)
					case item.Highlighted():
						item.Background(p.Hover)
					}
					item.Children(func() {
						ink := p.Label
						if chosen {
							ink = p.AccentInk
						}
						ui.Text(c, option.Label).FontSize(13).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
						if chosen {
							ui.Icon(c, selectCheckIcon).FontSize(15).Shrink(0).TextColor(p.Accent)
						}
					})
					if item.Clicked() {
						onChoose(option.Value)
					}
				}
			})
		})
	})
}
