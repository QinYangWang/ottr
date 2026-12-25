package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
	Shell                                     s.Color // the frame: the top bar and the gutter round the page
	Window, Sidebar, Grouped, Cell            s.Color // the page, a column on it, the ground under groups, a card
	Fill, Hover, Selected                     s.Color // a control's fill (component), hovered, pressed or selected
	Raise                                     s.Color // a segment or knob lifted off a fill
	Label, Label2, Label3, Label4             s.Color // text: primary, secondary, tertiary (meta), disabled
	Separator, Separator2                     s.Color // borders: default (hairlines), strong (control outlines)
	Accent, AccentSoft, AccentInk, AccentLine s.Color // brand: foreground, subtle fill, ink on it, border
	Red, RedSoft, RedInk, RedBtn              s.Color // danger: solid, subtle fill, foreground, the fill white text reads on
	Green, GreenSoft, GreenInk                s.Color // positive
	Purple, PurpleSoft, PurpleInk             s.Color // online AI work
	Find, FindSoft                            s.Color // search hits: the current one, the others
	Btn, BtnInk                               s.Color // the primary button: brand solid and the text on it
	Media                                     s.Color // video stage and thumbnails
	Menu                                      s.Color // modal: menus, popovers, dialogs' panels
	SwitchOn                                  s.Color
	Shadow, Shadow2                           s.Color // the drop of a lifted layer: deep, soft
	Ring                                      s.Color // the half-pixel ring round a lifted layer

	// Extra accent colours for badges, status marks and the recording dot.
	Lav, Pink, Coral, Sage, Teal, Amber, Sky s.Color
}

var (
	light = Palette{
		Shell:  s.Hex("#EEF0F3"),
		Window: s.Hex("#FFFFFF"), Sidebar: s.Hex("#F8F9FA"), Grouped: s.Hex("#F4F5F7"), Cell: s.Hex("#FFFFFF"),
		Fill: s.Hex("#EFF1F4"), Hover: s.Hex("#E7EAEE"), Selected: s.Hex("#E3E8EF"), Raise: s.Hex("#FFFFFF"),
		Label: s.Hex("#202020"), Label2: s.Hex("#5E5E5E"), Label3: s.Hex("#737373"), Label4: s.Hex("#BBBBBB"),
		Separator: s.Hex("#E7E9ED"), Separator2: s.Hex("#D5D9E0"),
		Accent: s.Hex("#0D74CE"), AccentSoft: s.Hex("#E6F4FE"), AccentInk: s.Hex("#0A62B0"), AccentLine: s.Hex("#ACD8FC"),
		Red: s.Hex("#E54D2E"), RedSoft: s.Hex("#FEEBE7"), RedInk: s.Hex("#B92D12"), RedBtn: s.Hex("#CE3A1C"),
		Green: s.Hex("#30A46C"), GreenSoft: s.Hex("#E6F6EB"), GreenInk: s.Hex("#1C7550"),
		Purple: s.Hex("#8E4EC6"), PurpleSoft: s.Hex("#F7EDFE"), PurpleInk: s.Hex("#7340A3"),
		Find: s.Hex("#FFD60A"), FindSoft: s.Hex("#FFF3B8"),
		Btn: s.Hex("#0D74CE"), BtnInk: s.Hex("#FFFFFF"),
		Media: s.Hex("#111111"), Menu: s.Hex("#FFFFFF"),
		SwitchOn: s.Hex("#0D74CE"),
		Shadow:   s.RGBA(0, 0, 0, 0.15), Shadow2: s.RGBA(0, 0, 0, 0.06), Ring: s.RGBA(0, 0, 0, 0.08),
		Lav: s.Hex("#7E66D6"), Pink: s.Hex("#C9558E"), Coral: s.Hex("#D9584B"), Sage: s.Hex("#5D8A4E"),
		Teal: s.Hex("#2E9A8C"), Amber: s.Hex("#B98222"), Sky: s.Hex("#3D7FD9"),
	}
	dark = Palette{
		Shell:  s.Hex("#08090B"),
		Window: s.Hex("#131417"), Sidebar: s.Hex("#0E0F11"), Grouped: s.Hex("#0F1012"), Cell: s.Hex("#1A1B1F"),
		Fill: s.Hex("#23252A"), Hover: s.Hex("#2C2E34"), Selected: s.Hex("#32353D"), Raise: s.Hex("#3A3D45"),
		Label: s.Hex("#EEEEEE"), Label2: s.Hex("#B4B4B4"), Label3: s.Hex("#868686"), Label4: s.Hex("#606060"),
		Separator: s.Hex("#25262B"), Separator2: s.Hex("#383A42"),
		Accent: s.Hex("#3B9EFF"), AccentSoft: s.Hex("#0D2847"), AccentInk: s.Hex("#70B8FF"), AccentLine: s.Hex("#104D87"),
		Red: s.Hex("#E54D2E"), RedSoft: s.Hex("#391714"), RedInk: s.Hex("#FF977D"), RedBtn: s.Hex("#CE3A1C"),
		Green: s.Hex("#30A46C"), GreenSoft: s.Hex("#132D21"), GreenInk: s.Hex("#3DD68C"),
		Purple: s.Hex("#8E4EC6"), PurpleSoft: s.Hex("#301C3B"), PurpleInk: s.Hex("#D19DFF"),
		Find: s.Hex("#FFD60A"), FindSoft: s.Hex("#4A3F0B"),
		Btn: s.Hex("#0D74CE"), BtnInk: s.Hex("#FFFFFF"),
		Media: s.Hex("#0B0B0B"), Menu: s.Hex("#222222"),
		SwitchOn: s.Hex("#0D74CE"),
		Shadow:   s.RGBA(0, 0, 0, 0.6), Shadow2: s.RGBA(0, 0, 0, 0.35), Ring: s.RGBA(255, 255, 255, 0.07),
		Lav: s.Hex("#B9A6F2"), Pink: s.Hex("#E79AC1"), Coral: s.Hex("#EE8F84"), Sage: s.Hex("#A8C49A"),
		Teal: s.Hex("#7CCBC0"), Amber: s.Hex("#E5BE7A"), Sky: s.Hex("#8EB8F5"),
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
var SpeakerColors = []s.Color{
	s.Hex("#8EB8F5"), s.Hex("#A8C49A"), s.Hex("#B9A6F2"),
	s.Hex("#E5BE7A"), s.Hex("#E79AC1"), s.Hex("#7CCBC0"),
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
func DialogShadow(e ui.Element, t *ui.Theme) ui.Element { return e.Style(dialogShadow(t)) }

func dialogShadow(t *ui.Theme) s.Attr {
	p := P(t)
	return s.Shadow(s.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: -8, Color: p.Shadow}, s.BoxShadow{X: 0, Y: 8, Blur: 40, Spread: 0, Color: p.Shadow2}, s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: p.Ring})
}

// SelectShadow is Large: select popups stay close to their trigger instead
// of floating over the whole page.
func SelectShadow(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Style(s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 12, Spread: -4, Color: p.Shadow}, s.BoxShadow{X: 0, Y: 2, Blur: 3, Spread: -2, Color: p.Shadow2}, s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: p.Ring}))
}

// Chrome is the window's frame on the desktop: the top bar and the gutter
// around the page. It is the shell, the darkest ground in dark and a light
// grey in light, so that the page reads as a sheet laid on it.
func Chrome(t *ui.Theme) s.Color { return P(t).Shell }

// Floating lifts the page off the shell: Default's ring and drop, following
// its rounded corners.
func Floating(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: p.Shadow2}, s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: p.Ring}))
}

// HoverLift is the subtle lift behind a rail icon under the pointer.
func HoverLift(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Style(s.Hover(s.Background(p.Raise), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: p.Shadow2}, s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: p.Ring})))
}

// Raised is Default: a selected segment and a switch knob.
func Raised(e ui.Element) ui.Element {
	return e.Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 2, Spread: 0, Color: s.RGBA(0, 0, 0, 0.12)}, s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 0.5, Color: s.RGBA(0, 0, 0, 0.08)}))
}
