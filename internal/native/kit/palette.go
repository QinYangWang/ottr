package kit

import "github.com/egoist/mygo/ui"

// Palette is the "Desk app" system the Doop canvas is drawn in
// (docs/design/tokens.css, the canvas tokens --color-*): white content on a
// light grey sidebar, system blue as the one accent for what is current, red
// only for recording and destruction, green for done and purple for the
// online AI work. ui.Theme carries the few colours MyGo's own widgets read;
// everything the app draws itself takes its colour from here. Field names
// follow the token names so a reviewer can diff them.
type Palette struct {
	Window, Sidebar, Grouped, Cell            ui.Color // content, sidebar, ground under groups, group cell
	Fill, Hover, Selected                     ui.Color // fields and tracks, hover, the selected sidebar row
	Label, Label2, Label3, Label4             ui.Color // text: primary, secondary, meta, disabled
	Separator, Separator2                     ui.Color // hairlines; control outlines
	Accent, AccentSoft, AccentInk, AccentLine ui.Color
	Red, RedSoft, RedInk                      ui.Color
	Green, GreenSoft, GreenInk                ui.Color
	Purple, PurpleSoft, PurpleInk             ui.Color
	Find, FindSoft                            ui.Color // search hits: the current one, the others
	Btn, BtnInk                               ui.Color // the primary button's fill and text
	Media                                     ui.Color // video stage and thumbnails
	SwitchOn                                  ui.Color
	Shadow, Shadow2                           ui.Color
}

var (
	light = Palette{
		Window: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#F4F4F6"), Grouped: ui.Hex("#F5F5F7"), Cell: ui.Hex("#FFFFFF"),
		Fill: ui.Hex("#EEEEF0"), Hover: ui.Hex("#E8E8EC"), Selected: ui.Hex("#E2E2E7"),
		Label: ui.Hex("#1D1D1F"), Label2: ui.Hex("#6E6E73"), Label3: ui.Hex("#86868B"), Label4: ui.Hex("#C7C7CC"),
		Separator: ui.Hex("#E5E5EA"), Separator2: ui.Hex("#D1D1D6"),
		Accent: ui.Hex("#007AFF"), AccentSoft: ui.Hex("#E8F1FE"), AccentInk: ui.Hex("#0062CC"), AccentLine: ui.Hex("#A9CCF7"),
		Red: ui.Hex("#FF3B30"), RedSoft: ui.Hex("#FFEBEA"), RedInk: ui.Hex("#D70015"),
		Green: ui.Hex("#34C759"), GreenSoft: ui.Hex("#E7F8EC"), GreenInk: ui.Hex("#248A3D"),
		Purple: ui.Hex("#AF52DE"), PurpleSoft: ui.Hex("#F5EAFB"), PurpleInk: ui.Hex("#8944AB"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#FFF3B8"),
		Btn: ui.Hex("#007AFF"), BtnInk: ui.Hex("#FFFFFF"),
		Media:    ui.Hex("#0B0B0C"),
		SwitchOn: ui.Hex("#007AFF"),
		Shadow:   ui.RGBA(0, 0, 0, 0.18),
		Shadow2:  ui.RGBA(0, 0, 0, 0.08),
	}
	dark = Palette{
		Window: ui.Hex("#1C1C1E"), Sidebar: ui.Hex("#252527"), Grouped: ui.Hex("#1C1C1E"), Cell: ui.Hex("#2C2C2E"),
		Fill: ui.Hex("#323235"), Hover: ui.Hex("#36363A"), Selected: ui.Hex("#3A3A3E"),
		Label: ui.Hex("#F5F5F7"), Label2: ui.Hex("#A1A1A6"), Label3: ui.Hex("#8D8D93"), Label4: ui.Hex("#545458"),
		Separator: ui.Hex("#38383A"), Separator2: ui.Hex("#48484A"),
		Accent: ui.Hex("#0A84FF"), AccentSoft: ui.Hex("#0D2A4A"), AccentInk: ui.Hex("#64AEFF"), AccentLine: ui.Hex("#1F4E80"),
		Red: ui.Hex("#FF453A"), RedSoft: ui.Hex("#3B1715"), RedInk: ui.Hex("#FF6961"),
		Green: ui.Hex("#30D158"), GreenSoft: ui.Hex("#132E1B"), GreenInk: ui.Hex("#30D158"),
		Purple: ui.Hex("#BF5AF2"), PurpleSoft: ui.Hex("#301A3B"), PurpleInk: ui.Hex("#D48CF8"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#4A3F0B"),
		Btn: ui.Hex("#0A84FF"), BtnInk: ui.Hex("#FFFFFF"),
		Media:    ui.Hex("#000000"),
		SwitchOn: ui.Hex("#0A84FF"),
		Shadow:   ui.RGBA(0, 0, 0, 0.5),
		Shadow2:  ui.RGBA(0, 0, 0, 0.3),
	}
)

// P is the palette of the look the theme is in.
func P(t *ui.Theme) Palette {
	if t.Dark {
		return dark
	}
	return light
}

// SpeakerColors fill speaker avatars, with white initials. They tell voices
// apart; they are not identities.
var SpeakerColors = []ui.Color{
	ui.Hex("#007AFF"), ui.Hex("#34A853"), ui.Hex("#AF52DE"),
	ui.Hex("#FF9500"), ui.Hex("#FF2D55"), ui.Hex("#5AC8FA"),
}

// Fonts. Text is set in the system's own display font; numbers and timecodes are
// set in Geist Mono (OFL), which the app registers at start.
const (
	SystemFont = "system-ui"
	FontMono   = "Geist Mono"
)

// Radii and heights of the system.
const (
	RadiusControl = 8
	RadiusItem    = 8 // a sidebar or list row
	RadiusCard    = 10
	RadiusPanel   = 12
	RadiusDialog  = 16
	RadiusPill    = 9999
	ControlHeight = 30
	ToolbarHeight = 52
)

// DialogShadow is the "pop" shadow: dialogs, popovers and the recording
// island. Groups and cards sit on the grouped ground with a hairline instead.
func DialogShadow(e ui.Element, t *ui.Theme) ui.Element {
	p := P(t)
	return e.Shadow(0, 18, 44, 0, p.Shadow).Shadow(0, 2, 8, 0, p.Shadow2)
}

// Raised is the small shadow of a selected segment and a switch knob.
func Raised(e ui.Element) ui.Element {
	return e.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06))
}
