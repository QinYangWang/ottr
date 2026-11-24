package native

import (
	"embed"
	"strings"
	"sync"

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
		{"Geist-Regular.ttf", kit.FontUI},
		{"Geist-Medium.ttf", kit.FontUI},
		{"Geist-SemiBold.ttf", kit.FontUI},
		{"Geist-Bold.ttf", kit.FontUI},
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

// themeFor maps the "studio console + highlighter" palette onto the colours
// MyGo's own widgets read. The accent of ui.Theme is the ink, because that is
// what fills a primary button, a checked control and a selected tab; the
// highlighter amber is drawn by the app itself (kit.Palette).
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

	t.Background = p.Sheet
	t.Surface = p.Sunk
	t.SurfaceHover = p.Hover
	t.SurfacePressed = p.Line
	t.Border = p.Line
	t.Text = p.Ink
	t.TextMuted = p.Ink3
	t.Accent = p.Btn
	t.AccentHover = p.Btn.Mix(ui.RGB(128, 128, 128), 0.14)
	t.AccentPressed = p.Btn.Mix(ui.RGB(128, 128, 128), 0.24)
	t.AccentText = p.BtnInk
	t.Danger = p.Red
	t.Warning = p.Amber
	t.Success = p.Green
	t.Selection = p.Amber.Alpha(0.35)
	t.Focus = p.Amber
	t.Inverse = p.Ink
	t.InverseText = p.Sheet
	t.Scrollbar = p.Ink.Alpha(0.18)
	t.ScrollbarWidth = 6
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

// fontFamily is the family list a chosen family is drawn with: the family
// itself, then the sans CJK fallbacks. A family that already supplies CJK keeps
// it, because the list is tried in order.
//
// No choice means the system's own display font — Segoe UI on Windows, which is
// what every other window on the desktop uses — followed by the same CJK
// fallbacks. Geist stays offered as a choice, not as the default: it has no
// Chinese, and a recorder's interface is mostly Chinese to a Chinese user.
func fontFamily(chosen string) string {
	family := chosen
	if family == "" {
		family = kit.SystemFont
	}
	parts := []string{family}
	seen := map[string]bool{strings.ToLower(family): true}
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
func (a *App) applyTheme(c *ui.Context) *ui.Theme {
	_ = registerFonts()
	t := themeFor(c.Theme().Dark)
	t.Font = fontFamily(a.font)
	c.SetTheme(t)
	return t
}

// pal is the palette of the look t is in.
func pal(t *ui.Theme) kit.Palette { return kit.P(t) }

// popoverShadow is the system's one shadow, for menus and popovers.
func popoverShadow(e ui.Element, t *ui.Theme) ui.Element { return kit.DialogShadow(e, t) }

// mono sets text in Geist Mono with tabular figures.
func mono(e ui.Element) ui.Element { return kit.Mono(e) }

// onMedia is the text drawn over media — a duration, a badge — which is light
// in both looks, because the ground under it always is dark.
func onMedia() ui.Color { return ui.Hex("#FFFFFF") }
