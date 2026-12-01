package kit

import "github.com/egoist/mygo/ui"

// Palette is the "Night desk" system: a near-black content area, a slightly
// lighter sidebar, cards on a hairline, and line icons in muted pastels that
// tell sections apart. Blue is the one accent for what is current, red is for
// recording and destruction only. Dark is the designed look; Light mirrors it.
type Palette struct {
	Window, Sidebar, Grouped, Cell            ui.Color // content, sidebar, ground under groups, card
	Fill, Hover, Selected                     ui.Color // fields and tracks, hover, the selected row
	Label, Label2, Label3, Label4             ui.Color // text: primary, secondary, meta, disabled
	Separator, Separator2                     ui.Color // hairlines; control outlines
	Accent, AccentSoft, AccentInk, AccentLine ui.Color
	Red, RedSoft, RedInk                      ui.Color
	Green, GreenSoft, GreenInk                ui.Color
	Purple, PurpleSoft, PurpleInk             ui.Color
	Find, FindSoft                            ui.Color // search hits: the current one, the others
	Btn, BtnInk                               ui.Color // the primary button fill and text
	Media                                     ui.Color // video stage and thumbnails
	Menu                                      ui.Color // menus and popovers
	SwitchOn                                  ui.Color
	Shadow, Shadow2                           ui.Color

	// The pastel icon colours of the sidebar, menus and badges.
	Lav, Pink, Coral, Sage, Teal, Amber, Sky ui.Color
}

var (
	light = Palette{
		Window: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#F1F1F3"), Grouped: ui.Hex("#F4F4F6"), Cell: ui.Hex("#FFFFFF"),
		Fill: ui.Hex("#EAEAED"), Hover: ui.Hex("#E6E6EA"), Selected: ui.Hex("#DEDEE3"),
		Label: ui.Hex("#1B1B1D"), Label2: ui.Hex("#5F5F66"), Label3: ui.Hex("#8A8A91"), Label4: ui.Hex("#C4C4CA"),
		Separator: ui.Hex("#E3E3E8"), Separator2: ui.Hex("#D0D0D6"),
		Accent: ui.Hex("#0A7AFF"), AccentSoft: ui.Hex("#E6F0FE"), AccentInk: ui.Hex("#0062CC"), AccentLine: ui.Hex("#A9CCF7"),
		Red: ui.Hex("#FF3B30"), RedSoft: ui.Hex("#FFEBEA"), RedInk: ui.Hex("#D70015"),
		Green: ui.Hex("#34C759"), GreenSoft: ui.Hex("#E7F8EC"), GreenInk: ui.Hex("#248A3D"),
		Purple: ui.Hex("#8E6FE0"), PurpleSoft: ui.Hex("#F0EBFC"), PurpleInk: ui.Hex("#6A4BC4"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#FFF3B8"),
		Btn: ui.Hex("#0A7AFF"), BtnInk: ui.Hex("#FFFFFF"),
		Media: ui.Hex("#141416"), Menu: ui.Hex("#FFFFFF"),
		SwitchOn: ui.Hex("#0A7AFF"),
		Shadow:   ui.RGBA(0, 0, 0, 0.16), Shadow2: ui.RGBA(0, 0, 0, 0.08),
		Lav: ui.Hex("#7E66D6"), Pink: ui.Hex("#C9558E"), Coral: ui.Hex("#D9584B"), Sage: ui.Hex("#5D8A4E"),
		Teal: ui.Hex("#2E9A8C"), Amber: ui.Hex("#B98222"), Sky: ui.Hex("#3D7FD9"),
	}
	dark = Palette{
		Window: ui.Hex("#1B1B1D"), Sidebar: ui.Hex("#232325"), Grouped: ui.Hex("#1B1B1D"), Cell: ui.Hex("#262628"),
		Fill: ui.Hex("#2E2E31"), Hover: ui.Hex("#2C2C2F"), Selected: ui.Hex("#3A3A3E"),
		Label: ui.Hex("#EDEDEF"), Label2: ui.Hex("#A1A1A6"), Label3: ui.Hex("#7C7C82"), Label4: ui.Hex("#4E4E54"),
		Separator: ui.Hex("#333336"), Separator2: ui.Hex("#3F3F43"),
		Accent: ui.Hex("#0A84FF"), AccentSoft: ui.Hex("#16304F"), AccentInk: ui.Hex("#8EB8F5"), AccentLine: ui.Hex("#1F4E80"),
		Red: ui.Hex("#FF453A"), RedSoft: ui.Hex("#3A1C1A"), RedInk: ui.Hex("#EE8F84"),
		Green: ui.Hex("#30D158"), GreenSoft: ui.Hex("#1D2B1E"), GreenInk: ui.Hex("#A8C49A"),
		Purple: ui.Hex("#B9A6F2"), PurpleSoft: ui.Hex("#2A2438"), PurpleInk: ui.Hex("#B9A6F2"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#4A3F0B"),
		Btn: ui.Hex("#0A84FF"), BtnInk: ui.Hex("#FFFFFF"),
		Media: ui.Hex("#141416"), Menu: ui.Hex("#2C2C2F"),
		SwitchOn: ui.Hex("#0A84FF"),
		Shadow:   ui.RGBA(0, 0, 0, 0.55), Shadow2: ui.RGBA(0, 0, 0, 0.3),
		Lav: ui.Hex("#B9A6F2"), Pink: ui.Hex("#E79AC1"), Coral: ui.Hex("#EE8F84"), Sage: ui.Hex("#A8C49A"),
		Teal: ui.Hex("#7CCBC0"), Amber: ui.Hex("#E5BE7A"), Sky: ui.Hex("#8EB8F5"),
	}
)

// P is the palette of the look the theme is in.
func P(t *ui.Theme) Palette {
	switch {
	case Fluent() && t.Dark:
		return fluentDark
	case Fluent():
		return fluentLight
	case t.Dark:
		return dark
	}
	return light
}

// SpeakerColors fill speaker avatars, with white initials. They tell voices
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

// Radii and heights of the system.
const (
	ControlHeight = 30
	ToolbarHeight = 48
)

// DialogShadow is the "pop" shadow: dialogs, popovers and the recording
// island. Groups and cards sit on the grouped ground with a hairline instead.
func DialogShadow(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Shadow(0, 18, 44, 0, p.Shadow).Shadow(0, 2, 8, 0, p.Shadow2)
}

// SelectShadow is shallower than a dialog: select popups stay close to their
// trigger instead of floating over the whole page.
func SelectShadow(e ui.Element, t *ui.Theme) ui.Element {
	return e.Shadow(0, 6, 16, 0, P(t).Shadow2)
}

// Chrome is the window's frame on the desktop: the top bar and the gutter
// around the lower section. It is the sidebar ground tinted with the theme's
// accent, so the frame follows the theme.
func Chrome(t *ui.Theme) ui.Color {
	p := P(t)
	if t.Dark {
		return p.Sidebar.Mix(p.Accent, 0.07)
	}
	return p.Sidebar.Mix(p.Accent, 0.06)
}

// Floating lifts the desktop's lower section off the frame: a soft shadow
// and a hairline that follow its rounded corners.
func Floating(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Shadow(0, 0, 14, 0, p.Shadow2).Shadow(0, 0, 0, 0.5, p.Shadow2)
}

// HoverLift is the subtle shadow behind a rail icon under the pointer.
func HoverLift(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Background(p.Cell).Shadow(0, 1, 4, 0, p.Shadow2).Shadow(0, 0, 0, 0.5, p.Shadow2)
}

// Raised is the small shadow of a selected segment and a switch knob.
func Raised(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06))
}
