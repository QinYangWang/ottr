package native

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// inkFace draws text in a theme of one family and returns a hash of the drawn
// pixels inside their own bounding box: the same characters in the same face
// hash the same, whatever baseline the family put them on.
func inkFace(t *testing.T, family, text string) string {
	t.Helper()
	tt := ui.NewTester(func() {
		th := themeFor(false)
		th.Font = family
		ui.Themed(th).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(255, 255, 255)), s.Padding(4, 4, 4, 4)).Children(func() {
			ui.Text(text).Style(s.FontSize(24), s.TextColor(s.RGB(0, 0, 0)))
		})
	}, 500, 80)
	tt.Frame()
	img := tt.Image()

	minX, minY, maxX, maxY := 500, 80, 0, 0
	for y := 0; y < 80; y++ {
		for x := 0; x < 500; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r>>8 < 128 {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < minX {
		t.Fatalf("%q drew nothing", text)
	}
	h := sha256.New()
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			fmt.Fprintf(h, "%d;", r>>8)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:12]
}

// Chinese is drawn in the sans face the theme names after the system family,
// not in whatever the text stack picks on its own: the characters beside the
// Latin must not read as a second document.
func TestChineseUsesTheNamedSansFallback(t *testing.T) {
	const chinese = "中文字体测试"
	family := installedSansCJK(t)
	sans := inkFace(t, family, chinese)
	// Compare a glyph at a time: CoreText lays a fallback run out with slightly
	// different subpixel advances across macOS versions, even while every glyph
	// is drawn in the named fallback's face.
	for _, r := range chinese {
		one := string(r)
		want := inkFace(t, family, one)
		if got := inkFace(t, uiFont(), one); got != want {
			t.Fatalf("the window draws %q as %s, %s as %s", one, got, family, want)
		}
	}
	// A Song face draws them differently, which is what says the checks above
	// are not comparing nothing to nothing.
	if inkFace(t, "SimSun", chinese) == sans {
		t.Skip("SimSun draws these characters like the sans fallback here")
	}
	// And the Latin comes from the system's own family, first in the list.
	if !strings.HasPrefix(uiFont(), "system-ui") {
		t.Fatalf("uiFont() = %q", uiFont())
	}
}

// installedSansCJK is the first of the sans CJK fallbacks this machine has:
// Microsoft YaHei UI on Windows, PingFang SC on a Mac, Noto Sans CJK on Linux.
func installedSansCJK(t *testing.T) string {
	have := map[string]bool{}
	for _, f := range ui.FontFamilies() {
		have[strings.ToLower(f.Name)] = true
	}
	for _, f := range cjkFallbacks {
		if have[strings.ToLower(f)] {
			return f
		}
	}
	t.Skip("none of the sans CJK fallbacks is installed")
	return ""
}
