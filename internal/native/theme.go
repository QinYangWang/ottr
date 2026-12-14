package native

import (
	"embed"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// The UI is set in Geist and its numbers in Geist Mono (SIL Open Font
// License 1.1, fonts/OFL.txt). They are registered once, before the first
// frame; the system's fonts supply what they lack, such as CJK.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

var registerFonts = sync.OnceValue(func() error {
	files := []struct{ name, family string }{
		{"GeistMono-Regular.ttf", kit.FontMono},
		{"GeistMono-Medium.ttf", kit.FontMono},
		{"GeistMono-SemiBold.ttf", kit.FontMono},
	}
	for _, f := range files {
		data, err := fontFiles.ReadFile("fonts/" + f.name)
		if err != nil {
			return err
		}
		if err := ui.RegisterFont(data, f.family); err != nil {
			return err
		}
	}
	return nil
})

// themeFor maps the "Desk app" palette onto the colours MyGo's own widgets
// read. The accent of ui.Theme is the system blue, which fills a primary
// button, a checked control and a selected tab, as the app's own controls do.
func themeFor(dark bool) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	p := kit.P(&ui.Theme{Dark: dark})
	t.Dark = dark
	t.Radius = kit.RadiusControl
	t.Spacing = 4
	t.FontSize = 13

	t.Background = p.Menu // menus and popovers drawn in the window stay opaque
	t.Surface = p.Menu
	t.SurfaceHover = p.Hover
	t.SurfacePressed = p.Separator
	t.Border = p.Separator
	t.Text = p.Label
	t.TextMuted = p.Label3
	t.Accent = p.Btn
	t.AccentHover = p.Btn.Mix(s.RGB(128, 128, 128), 0.14)
	t.AccentPressed = p.Btn.Mix(s.RGB(128, 128, 128), 0.24)
	t.AccentText = p.BtnInk
	t.Danger = p.RedBtn
	t.Warning = p.Find
	t.Success = p.Green
	t.Selection = p.Accent.Alpha(0.28)
	t.Focus = p.Accent
	t.Inverse = p.Label
	t.InverseText = p.Window
	t.Scrollbar = p.Label.Alpha(0.18)
	t.ScrollbarWidth = kit.ScrollThumb
	t.ScrollbarStyle = ui.ScrollbarStyle{TrackWidth: kit.ScrollGutter}
	return t
}

// cjkFallbacks are the sans faces text falls back to for characters the chosen
// family has none of, in order. A family list is what MyGo resolves a glyph
// through, so the first installed one supplies Chinese, Japanese and Korean
// while the chosen family still supplies Latin.
//
// They are sans on purpose: without them the system's own fallback is a Song
// face, and Chinese beside Geist's geometric Latin reads as two documents. The
// names that are not on this platform are skipped, which is why one list
// serves every platform.
var cjkFallbacks = []string{
	"Microsoft YaHei UI", "Microsoft YaHei", "PingFang SC", "Hiragino Sans GB",
	"Noto Sans CJK SC", "Noto Sans SC", "Source Han Sans SC", "Microsoft JhengHei",
}

// uiFont is the family list the window is drawn in: the system's own display
// font — Segoe UI on Windows, what every other window on the desktop uses —
// then the sans CJK families for the characters it lacks. A family list is what
// MyGo resolves a missing glyph through, so Chinese beside the Latin is the
// same sans whatever the system picks on its own.
//
// There is no font setting: a list of installed families to choose from invited
// exactly the wrong choice (a display face with no bold and no Chinese), and the
// window then reads as "the font did not change". The size is the user's to set.
func uiFont() string {
	parts := []string{kit.SystemFont}
	seen := map[string]bool{strings.ToLower(kit.SystemFont): true}
	for _, fallback := range cjkFallbacks {
		key := strings.ToLower(fallback)
		if seen[key] {
			continue
		}
		seen[key] = true
		parts = append(parts, fallback)
	}
	return strings.Join(parts, ", ")
}

// applyTheme is the look of the frame, applied before anything is drawn so
// that the window, its widgets and the elements built here all share it.
func (a *App) applyTheme() *ui.Theme {
	c := ui.Current()
	_ = registerFonts()
	if _, set := themed.LoadOrStore(c, true); !set {
		light, dark := themeFor(false), themeFor(true)
		light.Font, dark.Font = uiFont(), uiFont()
		c.SetThemes(light, dark)
	}
	return c.Theme()
}

// themed holds the windows whose looks are set: once, as setting them makes
// the views that read the look anew.
var themed sync.Map // *ui.Context → bool

// pal is the palette of the look t is in.
func pal(t *ui.Theme) kit.Palette { return kit.P(t) }

// popoverShadow is the system's one shadow, for menus and popovers.
func popoverShadow(e ui.Element, t *ui.Theme) ui.Element { return kit.DialogShadow(e, t) }

// mono sets text in Geist Mono with tabular figures.
func mono(e ui.Element) ui.Element { return kit.Mono(e) }

// onMedia is the text drawn over media — a duration, a badge — which is light
// in both looks, because the ground under it always is dark.
func onMedia() s.Color { return s.Hex("#FFFFFF") }

// spinner is the one loading mark: Vadivam's refresh-cw turning once a
// second, named for what is loading. It is drawn in the meta colour; over
// media, set its colour to onMedia.
func spinner(t *ui.Theme, label string, size float32) ui.Element {
	spin := ui.Icon(iconRefresh).Style(s.FontSize(size), s.TextColor(pal(t).Label3), s.NoShrink(true)).Label(label).Role(ui.RoleProgress)

	turn := ui.Loop(time.Second, ui.Linear)
	return spin.Style(s.Rotate(func() float32 { return turn.Get() * 360 }))
}
