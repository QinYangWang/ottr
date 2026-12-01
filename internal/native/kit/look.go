package kit

import (
	"runtime"

	"github.com/egoist/mygo/ui"
)

// Look is the platform design the window follows: Fluent on Windows, the
// macOS look everywhere else. The text is the system's own font in both
// (SystemFont: Segoe UI on Windows, SF on macOS).
type Look int

const (
	LookMac    Look = iota // rounded 6px buttons, the Night desk palette
	LookFluent             // 4px corners, Windows 11 layers and accent
)

// Current is the look of this build.
var Current = lookFor(runtime.GOOS)

func lookFor(goos string) Look {
	if goos == "windows" {
		return LookFluent
	}
	return LookMac
}

// Fluent says whether the window follows Fluent.
func Fluent() bool { return Current == LookFluent }

// Shapes of the look. Fluent squares everything to 4px controls and 8px
// layers; macOS rounds a little more.
var (
	RadiusControl float32 = 8
	RadiusItem    float32 = 8 // a sidebar or list row
	RadiusCard    float32 = 10
	RadiusPanel   float32 = 14
	RadiusDialog  float32 = 16
	RadiusButton  float32 = 8  // every button (ButtonShell)
	RadiusPane    float32 = 18 // the sidebar and content panes
)

// RadiusPill rounds chips and round buttons fully in both looks.
const RadiusPill = 9999

func init() { SetLook(Current) }

// SetLook applies a look and its shapes; previews use it to draw both.
func SetLook(l Look) {
	Current = l
	if l == LookFluent {
		RadiusControl, RadiusItem, RadiusCard, RadiusPanel, RadiusDialog, RadiusButton, RadiusPane = 4, 4, 8, 8, 8, 8, 8
		return
	}
	RadiusControl, RadiusItem, RadiusCard, RadiusPanel, RadiusDialog, RadiusButton, RadiusPane = 6, 6, 10, 12, 14, 8, 14
}

// The Fluent palettes: the Windows 11 base, layers on a hairline stroke, the
// Windows accent, and the same pastel icon colours as the macOS look.
var (
	fluentLight = Palette{
		Window: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#F3F3F3"), Grouped: ui.Hex("#F3F3F3"), Cell: ui.Hex("#FFFFFF"),
		Fill: ui.Hex("#FDFDFD"), Hover: ui.Hex("#F0F0F0"), Selected: ui.Hex("#EAEAEA"),
		Label: ui.Hex("#1A1A1A"), Label2: ui.Hex("#5D5D5D"), Label3: ui.Hex("#8A8A8A"), Label4: ui.Hex("#C2C2C2"),
		Separator: ui.Hex("#E5E5E5"), Separator2: ui.Hex("#D1D1D1"),
		Accent: ui.Hex("#005FB8"), AccentSoft: ui.Hex("#E5F0FA"), AccentInk: ui.Hex("#003E92"), AccentLine: ui.Hex("#99C2E8"),
		Red: ui.Hex("#C42B1C"), RedSoft: ui.Hex("#FDE7E9"), RedInk: ui.Hex("#C42B1C"),
		Green: ui.Hex("#0F7B0F"), GreenSoft: ui.Hex("#DFF6DD"), GreenInk: ui.Hex("#0F7B0F"),
		Purple: ui.Hex("#8764B8"), PurpleSoft: ui.Hex("#EFE9F8"), PurpleInk: ui.Hex("#6B4C9A"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#FFF4CE"),
		Btn: ui.Hex("#005FB8"), BtnInk: ui.Hex("#FFFFFF"),
		Media: ui.Hex("#1C1C1C"), Menu: ui.Hex("#F9F9F9"),
		SwitchOn: ui.Hex("#005FB8"),
		Shadow:   ui.RGBA(0, 0, 0, 0.14), Shadow2: ui.RGBA(0, 0, 0, 0.1),
		Lav: ui.Hex("#7E66D6"), Pink: ui.Hex("#C9558E"), Coral: ui.Hex("#D9584B"), Sage: ui.Hex("#5D8A4E"),
		Teal: ui.Hex("#2E9A8C"), Amber: ui.Hex("#B98222"), Sky: ui.Hex("#3D7FD9"),
	}
	fluentDark = Palette{
		Window: ui.Hex("#272727"), Sidebar: ui.Hex("#202020"), Grouped: ui.Hex("#202020"), Cell: ui.Hex("#2B2B2B"),
		Fill: ui.Hex("#2D2D2D"), Hover: ui.Hex("#323232"), Selected: ui.Hex("#2D2D2D"),
		Label: ui.Hex("#FFFFFF"), Label2: ui.Hex("#C5C5C5"), Label3: ui.Hex("#9E9E9E"), Label4: ui.Hex("#5D5D5D"),
		Separator: ui.Hex("#1D1D1D"), Separator2: ui.Hex("#3C3C3C"),
		Accent: ui.Hex("#60CDFF"), AccentSoft: ui.Hex("#1F3A4A"), AccentInk: ui.Hex("#99EBFF"), AccentLine: ui.Hex("#2E5F7A"),
		Red: ui.Hex("#E5484D"), RedSoft: ui.Hex("#442726"), RedInk: ui.Hex("#FF99A4"),
		Green: ui.Hex("#6CCB5F"), GreenSoft: ui.Hex("#2A3D27"), GreenInk: ui.Hex("#6CCB5F"),
		Purple: ui.Hex("#B9A6F2"), PurpleSoft: ui.Hex("#2E2840"), PurpleInk: ui.Hex("#C7B8F5"),
		Find: ui.Hex("#FFD60A"), FindSoft: ui.Hex("#4A3F0B"),
		Btn: ui.Hex("#60CDFF"), BtnInk: ui.Hex("#000000"),
		Media: ui.Hex("#141414"), Menu: ui.Hex("#2C2C2C"),
		SwitchOn: ui.Hex("#60CDFF"),
		Shadow:   ui.RGBA(0, 0, 0, 0.42), Shadow2: ui.RGBA(0, 0, 0, 0.26),
		Lav: ui.Hex("#B9A6F2"), Pink: ui.Hex("#E79AC1"), Coral: ui.Hex("#EE8F84"), Sage: ui.Hex("#A8C49A"),
		Teal: ui.Hex("#7CCBC0"), Amber: ui.Hex("#E5BE7A"), Sky: ui.Hex("#8EB8F5"),
	}
)
