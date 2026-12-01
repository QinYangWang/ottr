package kit

import "github.com/egoist/mygo/ui"

// Palette is the "Hairline" system, after Interfere's (design.interfere.com):
// achromatic grounds that step from the shell (the frame) to the page to
// cards, controls drawn as tints of the text colour rather than hues, hairline
// borders, and colour only where it means something. Blue is the accent for
// what is current and the primary action, red is for recording and
// destruction, green for done, purple for online AI work. Dark is the
// designed look; Light mirrors it. The values are the reference's tokens
// composited over their grounds, in sRGB; where its tertiary text and its
// blue under white text fall short of WCAG AA (4.5:1), they are darkened
// until they do not.
type Palette struct {
	Shell                                     ui.Color // the frame: the top bar and the gutter round the page
	Window, Sidebar, Grouped, Cell            ui.Color // the page, a column on it, the ground under groups, a card
	Fill, Hover, Selected                     ui.Color // a control's fill (component), hovered, pressed or selected
	Raise                                     ui.Color // a segment or knob lifted off a fill
	Label, Label2, Label3, Label4             ui.Color // text: primary, secondary, tertiary (meta), disabled
	Separator, Separator2                     ui.Color // borders: default (hairlines), strong (control outlines)
	Accent, AccentSoft, AccentInk, AccentLine ui.Color // brand: foreground, subtle fill, ink on it, border
	Red, RedSoft, RedInk, RedBtn              ui.Color // danger: solid, subtle fill, foreground, the fill white text reads on
	Green, GreenSoft, GreenInk                ui.Color // positive
	Purple, PurpleSoft, PurpleInk             ui.Color // online AI work
	Find, FindSoft                            ui.Color // search hits: the current one, the others
	Btn, BtnInk                               ui.Color // the primary button: brand solid and the text on it
	Media                                     ui.Color // video stage and thumbnails
	Menu                                      ui.Color // modal: menus, popovers, dialogs' panels
	SwitchOn                                  ui.Color
	Shadow, Shadow2                           ui.Color // the drop of a lifted layer: deep, soft
	Ring                                      ui.Color // the half-pixel ring round a lifted layer

	// The pastel icon colours of the sidebar, menus and badges.
	Lav, Pink, Coral, Sage, Teal, Amber, Sky ui.Color
}

var (
	light = Palette{
		Shell:  ui.Hex("#F6F6F6"),
		Window: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#FCFCFC"), Grouped: ui.Hex("#FFFFFF"), Cell: ui.Hex("#FCFCFC"),
		Fill: ui.Hex("#EFEFEF"), Hover: ui.Hex("#E8E8E8"), Selected: ui.Hex("#E0E0E0"), Raise: ui.Hex("#FFFFFF"),
		Label: ui.Hex("#202020"), Label2: ui.Hex("#5E5E5E"), Label3: ui.Hex("#737373"), Label4: ui.Hex("#BBBBBB"),
		Separator: ui.Hex("#EBEBEB"), Separator2: ui.Hex("#D8D8D8"),
		Accent: ui.Hex("#0D74CE"), AccentSoft: ui.Hex("#E6F4FE"), AccentInk: ui.Hex("#0A62B0"), AccentLine: ui.Hex("#ACD8FC"),
		Red: ui.Hex("#E54D2E"), RedSoft: ui.Hex("#FEEBE7"), RedInk: ui.Hex("#B92D12"), RedBtn: ui.Hex("#CE3A1C"),
		Green: ui.Hex("#30A46C"), GreenSoft: ui.Hex("#E6F6EB"), GreenInk: ui.Hex("#1C7550"),
		Purple: ui.Hex("#8E4EC6"), PurpleSoft: ui.Hex("#F7EDFE"), PurpleInk: ui.Hex("#7340A3"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#FFF3B8"),
		Btn: ui.Hex("#0D74CE"), BtnInk: ui.Hex("#FFFFFF"),
		Media: ui.Hex("#111111"), Menu: ui.Hex("#FFFFFF"),
		SwitchOn: ui.Hex("#0D74CE"),
		Shadow:   ui.RGBA(0, 0, 0, 0.15), Shadow2: ui.RGBA(0, 0, 0, 0.06), Ring: ui.RGBA(0, 0, 0, 0.08),
		Lav: ui.Hex("#7E66D6"), Pink: ui.Hex("#C9558E"), Coral: ui.Hex("#D9584B"), Sage: ui.Hex("#5D8A4E"),
		Teal: ui.Hex("#2E9A8C"), Amber: ui.Hex("#B98222"), Sky: ui.Hex("#3D7FD9"),
	}
	dark = Palette{
		Shell:  ui.Hex("#000000"),
		Window: ui.Hex("#111111"), Sidebar: ui.Hex("#0B0B0B"), Grouped: ui.Hex("#111111"), Cell: ui.Hex("#191919"),
		Fill: ui.Hex("#222222"), Hover: ui.Hex("#2A2A2A"), Selected: ui.Hex("#313131"), Raise: ui.Hex("#3A3A3A"),
		Label: ui.Hex("#EEEEEE"), Label2: ui.Hex("#B4B4B4"), Label3: ui.Hex("#868686"), Label4: ui.Hex("#606060"),
		Separator: ui.Hex("#222222"), Separator2: ui.Hex("#3A3A3A"),
		Accent: ui.Hex("#3B9EFF"), AccentSoft: ui.Hex("#0D2847"), AccentInk: ui.Hex("#70B8FF"), AccentLine: ui.Hex("#104D87"),
		Red: ui.Hex("#E54D2E"), RedSoft: ui.Hex("#391714"), RedInk: ui.Hex("#FF977D"), RedBtn: ui.Hex("#CE3A1C"),
		Green: ui.Hex("#30A46C"), GreenSoft: ui.Hex("#132D21"), GreenInk: ui.Hex("#3DD68C"),
		Purple: ui.Hex("#8E4EC6"), PurpleSoft: ui.Hex("#301C3B"), PurpleInk: ui.Hex("#D19DFF"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#4A3F0B"),
		Btn: ui.Hex("#0D74CE"), BtnInk: ui.Hex("#FFFFFF"),
		Media: ui.Hex("#0B0B0B"), Menu: ui.Hex("#222222"),
		SwitchOn: ui.Hex("#0D74CE"),
		Shadow:   ui.RGBA(0, 0, 0, 0.6), Shadow2: ui.RGBA(0, 0, 0, 0.35), Ring: ui.RGBA(255, 255, 255, 0.07),
		Lav: ui.Hex("#B9A6F2"), Pink: ui.Hex("#E79AC1"), Coral: ui.Hex("#EE8F84"), Sage: ui.Hex("#A8C49A"),
		Teal: ui.Hex("#7CCBC0"), Amber: ui.Hex("#E5BE7A"), Sky: ui.Hex("#8EB8F5"),
	}
)

// P is the palette of the theme.
func P(t *ui.Theme) Palette {
	if t.Dark {
		return dark
	}
	return light
}

// SpeakerColors fill speaker avatars, with dark initials. They tell voices
// apart; they are not identities.
var SpeakerColors = []ui.Color{
	ui.Hex("#8EB8F5"), ui.Hex("#A8C49A"), ui.Hex("#B9A6F2"),
	ui.Hex("#E5BE7A"), ui.Hex("#E79AC1"), ui.Hex("#7CCBC0"),
}

// Fonts. Text is set in the system's own display font; numbers and timecodes are
// set in Geist Mono (OFL), which the app registers at start.
const (
	SystemFont = "system-ui"
	FontMono   = "Geist Mono"
)

// Heights of the system: a control (button, field, select, segmented
// control) and the top bar.
const (
	ControlHeight = 28
	ToolbarHeight = 48
)

// The shadows, as the reference's scale: Default lifts a small thing off its
// ground (a raised segment, a hovered rail icon, the page off the shell),
// Large a popup that stays by its trigger (a select's options), ExtraLarge
// what floats over the page (dialogs, menus, the recording island). Each is a
// half-pixel ring and a drop; on dark grounds the ring does the work.

// DialogShadow is ExtraLarge: dialogs, popovers and the recording island.
func DialogShadow(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Shadow(0, 12, 32, -8, p.Shadow).Shadow(0, 8, 40, 0, p.Shadow2).Shadow(0, 0, 0, 0.5, p.Ring)
}

// SelectShadow is Large: select popups stay close to their trigger instead
// of floating over the whole page.
func SelectShadow(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Shadow(0, 3, 12, -4, p.Shadow).Shadow(0, 2, 3, -2, p.Shadow2).Shadow(0, 0, 0, 0.5, p.Ring)
}

// Chrome is the window's frame on the desktop: the top bar and the gutter
// around the page. It is the shell, the darkest ground in dark and a light
// grey in light, so that the page reads as a sheet laid on it.
func Chrome(t *ui.Theme) ui.Color { return P(t).Shell }

// Floating lifts the page off the shell: Default's ring and drop, following
// its rounded corners.
func Floating(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Shadow(0, 1, 2, 0, p.Shadow2).Shadow(0, 0, 0, 0.5, p.Ring)
}

// HoverLift is the subtle lift behind a rail icon under the pointer.
func HoverLift(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Background(p.Raise).Shadow(0, 1, 2, 0, p.Shadow2).Shadow(0, 0, 0, 0.5, p.Ring)
}

// Raised is Default: a selected segment and a switch knob.
func Raised(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.08))
}
