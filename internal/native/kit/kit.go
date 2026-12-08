// Package kit contains Ottr's reusable native UI components, drawn in the
// Hairline system: the palette (palette.go), the radius and type scales
// (look.go), and the controls below, described in docs/design/README.md.
package kit

import (
	"time"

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

// ------------------------------------------------------------------ text

// Mono sets text in Geist Mono with tabular figures: timecodes, durations,
// sizes, paths and keys.
func Mono(e ui.Element) ui.Element {
	return e.Font(FontMono).FontFeatures("tnum")
}

// Label is a group header: 13px semibold in the label colour, sentence or
// title case as written, set just above the group it names.
func Label(c *ui.Context, t *ui.Theme, text string) ui.Element {
	return ui.Text(c, text).FontSize(TextBase).FontWeight(600).TextColor(P(t).Label).SingleLine()
}

// SidebarLabel is a sidebar section: 11px semibold in the meta colour.
func SidebarLabel(c *ui.Context, t *ui.Theme, text string) ui.Element {
	return ui.Text(c, text).FontSize(TextXS).FontWeight(600).TextColor(P(t).Label3).SingleLine()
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
	ui.Row(c).Height(18).MinWidth(18).Padding(0, 5).Radius(RadiusSM).Center().
		Background(p.Fill).Children(func() {
		Mono(ui.Text(c, key)).FontSize(TextXS).TextColor(p.Label2).SingleLine()
	})
}

// controlGround is the fill and the border of what holds a value or an
// action without being the primary one — a field, a select, a secondary
// button: a white sheet on a hairline in light, a tint without one in dark.
func controlGround(t *ui.Theme) (fill, border ui.Color) {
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
// 13px medium label. The caller reads Clicked on the element it returns; lg
// makes it 36px.
func Button(c *ui.Context, t *ui.Theme, kind ButtonKind, icon *ui.SVG, label string, lg bool) ui.Element {
	p := P(t)
	height, pad := float32(ControlHeight), float32(10)
	if lg {
		height, pad = 36, 14
	}
	btn := ButtonShell(c, label).Tooltip("").Height(height).Padding(0, pad)
	fill, border := controlGround(t)
	ink := p.Label
	switch kind {
	case Primary:
		fill, ink, border = p.Btn, p.BtnInk, p.Btn
	case Danger:
		fill, ink, border = p.RedBtn, ui.RGB(255, 255, 255), p.RedBtn
	case Ghost:
		fill, ink, border = ui.Transparent, p.Label2, ui.Transparent
	}
	if btn.Hovered() && !btn.IsDisabled() {
		switch kind {
		case Primary, Danger:
			fill = fill.Mix(ui.RGB(255, 255, 255), 0.1)
			border = fill
		case Ghost:
			fill, border, ink = p.Hover, p.Hover, p.Label
		default:
			fill = fill.Mix(p.Hover, 0.6)
			if t.Dark {
				fill, border = p.Hover, p.Hover
			}
		}
	}
	btn.Background(fill).Border(1, border).TextColor(ink)
	if kind == Secondary && !t.Dark {
		btn.Shadow(0, 1, 2, 0, p.Shadow2)
	}
	if btn.IsDisabled() {
		btn.Opacity(0.5).Cursor(ui.CursorDefault)
	}
	btn.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if icon != nil {
				ui.Icon(c, icon).FontSize(16).Shrink(0)
			}
			if label != "" {
				text := ui.Text(c, label).FontSize(TextBase).FontWeight(500).SingleLine()
				if lg {
					text.FontSize(TextMD)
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

// Chip is a 20px status badge with 4px corners: a subtle fill and its ink.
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
	chip := ui.Row(c).Height(20).Padding(0, 6).Radius(RadiusSM).Gap(4).AlignItems(ui.Center).
		Shrink(0).Background(fill)
	if kind == ChipLine {
		chip.Border(1, p.Separator2)
	}
	chip.Children(func() {
		if kind == ChipRec {
			ui.Box(c).Size(6, 6).Radius(3).Background(p.Red)
		}
		ui.Text(c, text).FontSize(TextSM).FontWeight(500).TextColor(ink).SingleLine()
	})
	return chip
}

// FilterChip is one of the library's filters: a 28px tab, accent-tinted when
// on.
func FilterChip(c *ui.Context, t *ui.Theme, text string, on bool) ui.Element {
	p := P(t)
	btn := ui.ButtonBase(c).Label(text).Height(ControlHeight).Padding(0, 10).Radius(RadiusMD).Shrink(0).
		Center().Cursor(ui.CursorPointer)
	switch {
	case on:
		btn.Background(p.AccentSoft).TextColor(p.AccentInk)
	case btn.Hovered():
		btn.Background(p.Hover).TextColor(p.Label)
	default:
		btn.Background(p.Fill).TextColor(p.Label2)
	}
	btn.Children(func() { ui.Text(c, text).FontSize(TextBase).FontWeight(500).SingleLine() })
	return btn
}

// ----------------------------------------------------------------- switch

// Switch is the 32×18 switch: the strong border's grey when off, the
// primary blue when on, a white knob with a small shadow.
func Switch(c *ui.Context, t *ui.Theme, on *bool, label string) ui.Element {
	p := P(t)
	sw := ui.SwitchBase(c, on).Label(label).Size(32, 18).Shrink(0).Radius(RadiusPill).Cursor(ui.CursorPointer)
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
	groupRow(c, t, first, title, detail, nil, control)
}

// GroupPathRow is a GroupRow with a value between its title and its control,
// such as a folder's path: the value takes the room they leave, at the end
// beside the control, and gives way first, cut short, so that the title and
// the control's buttons stay whole however narrow the row.
func GroupPathRow(c *ui.Context, t *ui.Theme, first bool, title, detail string, value, control func()) {
	groupRow(c, t, first, title, detail, value, control)
}

func groupRow(c *ui.Context, t *ui.Theme, first bool, title, detail string, value, control func()) {
	p := P(t)
	if !first {
		GroupDivider(c, t, 14)
	}
	row := ui.Row(c).FillWidth().MinHeight(48).Gap(12).Padding(8, 14).AlignItems(ui.Center)
	row.Children(func() {
		// No line of description under the title: a constraint the row has is
		// an info icon beside it, its detail shown on hover.
		head := ui.Row(c).Gap(6).AlignItems(ui.Center)
		if value == nil {
			head.Grow(1).MinWidth(0)
		} else {
			head.Shrink(0)
		}
		head.Children(func() {
			ui.Text(c, title).FontSize(TextBase).FontWeight(500).TextColor(p.Label).SingleLine().MinWidth(0).Shrink(1)
			if detail != "" {
				ui.Icon(c, infoIcon).FontSize(14).TextColor(p.Label3).Shrink(0).Label(detail).Tooltip(detail)
			}
		})
		if value != nil {
			ui.Row(c).Grow(1).MinWidth(0).Justify(ui.End).AlignItems(ui.Center).Children(value)
		}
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
	track := ui.Row(c).Height(ControlHeight).Padding(2).Gap(2).Radius(RadiusControl).Background(p.Fill).Shrink(0)
	if fill {
		track.FillWidth()
	}
	track.Children(func() {
		for i, label := range labels {
			seg := ui.ButtonBase(c.Key(i)).Label(label).Role(ui.RoleTab).Checked(i == chosen).
				FillHeight().Padding(0, 8).Radius(RadiusMD).Center().Cursor(ui.CursorPointer)
			if fill {
				seg.Grow(1).Width(0)
			}
			if i == chosen {
				Raised(seg.Background(p.Raise).TextColor(p.Label))
			} else {
				seg.TextColor(p.Label2)
			}
			seg.Children(func() { ui.Text(c, label).FontSize(TextBase).FontWeight(500).SingleLine() })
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
			TextColor(ui.Hex("#111111")).SingleLine()
	})
}

// UnknownAvatar is the grey "?" tile of a line no speaker owns yet.
func UnknownAvatar(c *ui.Context, t *ui.Theme, size float32) {
	p := P(t)
	ui.Column(c).Size(size, size).Shrink(0).Radius(size / 2).Center().Background(p.Fill).Children(func() {
		ui.Text(c, "?").FontSize(TextXS).FontWeight(600).TextColor(p.Label3)
	})
}

// ----------------------------------------------------------------- fields

// Field is the text input of the system: a 28px control ground with 8px
// corners whose border turns the accent, with a soft ring, while it has
// focus, an optional leading icon, and the bare input growing inside it. The
// input is returned so the caller can add a placeholder, Password or a font.
func Field(c *ui.Context, t *ui.Theme, value *string, label string, icon *ui.SVG) ui.Element {
	p := P(t)
	var input ui.Element
	fill, border := controlGround(t)
	box := ui.Row(c).Height(ControlHeight).Grow(1).MinWidth(0).Padding(0, 10).Gap(8).
		AlignItems(ui.Center).Radius(RadiusControl).Background(fill)
	if box.FocusWithin() {
		border = p.Accent
		box.Shadow(0, 0, 0, 2, p.AccentSoft)
	}
	box.Border(1, border).Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(14).TextColor(p.Label3)
		}
		input = ui.TextInputBase(c, value).Label(label).PlaceholderColor(p.Label3).
			TextColor(p.Label).FontSize(TextBase).Grow(1).MinWidth(0)
	})
	return input
}

// MenuStyle is the look of Ottr's menus: drawn in the window, in the menu
// colour with a hairline, rather than by the system.
func MenuStyle(t *ui.Theme) ui.PopoverMenuButtonOptions {
	p := P(t)
	return ui.PopoverMenuButtonOptions{Panel: func(panel ui.Element) {
		DialogShadow(panel.Background(p.Menu).Border(1, p.Separator).Radius(RadiusCard).Padding(4).ScrollbarStyle(PopupScrollbar), t)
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
// its right.
func Select[T comparable](c *ui.Context, t *ui.Theme, selected *T, options []SelectOption[T], style SelectStyle, onChoose func(T)) {
	p := P(t)
	sel := ui.SelectBase(c, selected)
	// Every select has the hairline border. One with a Width fits its text up
	// to it, so at the end of a row it grows to the left as its text does.
	trigger := sel.Trigger.Label(style.Name).Tooltip(style.Name).Height(ControlHeight).MinWidth(0).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Radius(RadiusControl).Border(1, p.Separator)
	if style.Width > 0 {
		trigger.MaxWidth(style.Width)
		if style.Shrink {
			trigger.Shrink(1)
		} else {
			trigger.Shrink(0)
		}
	} else {
		trigger.FillWidth()
	}
	if style.Bare {
		trigger.Padding(0, 6, 0, 8).TextColor(p.Label2)
		if sel.Trigger.Hovered() {
			trigger.TextColor(p.Label)
		}
	} else {
		fill, border := controlGround(t)
		if sel.Trigger.Hovered() {
			fill = fill.Mix(p.Hover, 0.6)
			if t.Dark {
				fill, border = p.Hover, p.Hover
			}
		}
		trigger.Padding(0, 6, 0, 10).Background(fill).Border(1, border).TextColor(p.Label)
	}
	sel.Trigger.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if style.Icon != nil {
				ui.Icon(c, style.Icon).FontSize(16).Shrink(0).TextColor(p.Label2)
			}
			name := nameOf(*selected, options)
			text := ui.Text(c, name).FontSize(TextBase).SingleLine().MinWidth(0).Tooltip(name)
			if style.Width == 0 {
				text.Grow(1) // a select filling the row keeps its chevron at the end
			}
			ui.Icon(c, chevronIcon).FontSize(16).Shrink(0).TextColor(p.Label3)
		})
	})
	sel.Popup(func(panel ui.Element) {
		w := max(style.Width, 200)
		if style.Width == 0 || style.Shrink {
			w = max(sel.Trigger.Bounds().W, 240)
		}
		panel.Width(w).Radius(RadiusCard).Background(p.Menu).Border(1, p.Separator).Clip()
		SelectShadow(panel, t)
		// The padding is inside the scroll, so its thin bar stands in it,
		// clear of the options.
		ui.Scroll(c).MaxHeight(320).ScrollbarStyle(PopupScrollbar).Children(func() {
			ui.Column(c).Padding(4).Gap(2).Children(func() {
				for _, option := range options {
					chosen := option.Value == *selected
					item := sel.Item(option.Value).Height(30).Padding(0, 10).Radius(RadiusMD).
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
						ui.Text(c, option.Label).FontSize(TextBase).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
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
