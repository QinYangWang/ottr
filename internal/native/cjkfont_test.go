package native

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

// inkFace draws text in the theme a chosen font makes and returns a hash of the
// drawn pixels inside their own bounding box: the same characters in the same
// face hash the same, whatever baseline the family they came with put them on.
func inkFace(t *testing.T, chosen, text string) string {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) {
		a := &App{font: chosen}
		a.applyTheme(c)
		ui.Column(c).Fill().Background(ui.RGB(255, 255, 255)).Padding(4, 4, 4, 4).Children(func() {
			ui.Text(c, text).FontSize(24).TextColor(ui.RGB(0, 0, 0))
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

// Chinese is drawn in the sans face the theme names as its fallback, not in
// whatever the system picks on its own: the characters beside Geist's Latin
// must not read as a second document.
func TestChineseUsesTheNamedSansFallback(t *testing.T) {
	const chinese = "中文字体测试"
	// Choosing a sans family that has these characters draws them in that face;
	// the default must draw them the same way.
	sans := inkFace(t, "Microsoft YaHei UI", chinese)
	if got := inkFace(t, "", chinese); got != sans {
		t.Fatalf("the default draws Chinese as %s, Microsoft YaHei UI as %s", got, sans)
	}
	// A Song face draws them differently, which is what says the check above is
	// not comparing nothing to nothing.
	if inkFace(t, "SimSun", chinese) == sans {
		t.Skip("SimSun draws these characters like the sans fallback here")
	}
	// A chosen family still draws the Latin, and the Chinese stays the fallback's.
	if inkFace(t, "", "Handgloves") == inkFace(t, "Georgia", "Handgloves") {
		t.Fatal("choosing a family did not change the Latin text")
	}
	if inkFace(t, "Georgia", chinese) != sans {
		t.Fatal("choosing a Latin family changed the Chinese")
	}
}
