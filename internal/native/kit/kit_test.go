package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSelectBoxChoosesAnOption(t *testing.T) {
	chosen := "A"
	options := []SelectOption[string]{{Value: "A", Label: "Alpha"}, {Value: "B", Label: "Beta"}}
	tt := ui.NewTester(func() {
		Select(ui.LightTheme(), &chosen, options, SelectStyle{Name: "Pick a value", Width: 200}, func(string) {})
	}, 320, 240)
	tt.Frame()
	if !tt.HasText("Alpha") {
		t.Fatalf("the trigger does not show the value: %q", tt.Texts())
	}
	if err := tt.Click("Pick a value"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if chosen != "B" {
		t.Fatalf("selected %q", chosen)
	}
}

// accentNear reports whether the right end of r, where a chosen option's
// circle-check goes, has a pixel of the accent's hue.
func accentNear(tt *ui.Tester, r ui.Rect, accent style.Color) bool {
	img := tt.Image()
	s := accent.SRGB()
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X + r.W - 36); x < int(r.X+r.W); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			dr, dg, db := float32(cr>>8)-float32(s.R), float32(cg>>8)-float32(s.G), float32(cb>>8)-float32(s.B)
			if dr*dr+dg*dg+db*db < 40*40 {
				return true
			}
		}
	}
	return false
}

// A dropdown menu's chosen item shows the circle-check on its right; the
// others show nothing there.
func TestMenuChoiceMarksTheChosenOnTheRight(t *testing.T) {
	theme := ui.LightTheme()
	chosen := "Alpha"
	tt := ui.NewTester(func() {
		btn := ui.ButtonBase().Label("Open").Style(style.Width(80), style.Height(30))
		MenuButton(btn, theme, func(m *ui.Menu) {
			for _, label := range []string{"Alpha", "Beta"} {
				MenuChoice(m, theme, label, label == chosen).OnClick(func() { chosen = label })
			}
		})
	}, 400, 300)
	tt.Frame()
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	alpha, okA := tt.Find("Alpha")
	beta, okB := tt.Find("Beta")
	if !okA || !okB {
		t.Fatalf("the menu does not show its items: %q", tt.Menu())
	}
	accent := P(theme).Accent
	if !accentNear(tt, alpha, accent) {
		t.Errorf("the chosen item has no circle-check on its right: %+v", alpha)
	}
	if accentNear(tt, beta, accent) {
		t.Errorf("an item not chosen shows a mark on its right: %+v", beta)
	}
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if chosen != "Beta" {
		t.Fatalf("choosing Beta left %q", chosen)
	}
}

// The select's options stand apart, and the chosen one's fill is the accent
// tint, not the grey of a hovered neighbour.
func TestSelectSpacesItsOptions(t *testing.T) {
	theme := ui.LightTheme()
	chosen := "B"
	options := []SelectOption[string]{{Value: "A", Label: "Alpha"}, {Value: "B", Label: "Beta"}, {Value: "C", Label: "Gamma"}}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20)).Children(func() {
			Select(theme, &chosen, options, SelectStyle{Name: "Pick a value", Width: 220}, func(string) {})
		})
	}, 320, 300)
	tt.Frame()
	if err := tt.Click("Pick a value"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	// The trigger also shows Beta, so the rows are measured from Alpha: 34px
	// options, 2px apart.
	alpha, ok := tt.Find("Alpha")
	if !ok {
		t.Fatalf("the options do not show: %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: alpha.X + alpha.W/2, Y: alpha.Y + alpha.H/2}) // hover the one above the chosen
	tt.Frame()
	img := tt.Image()
	x := int(alpha.X - 4) // inside the row, left of its text
	ya := int(alpha.Y + alpha.H/2)
	at := func(y int) style.Color {
		cr, cg, cb, _ := img.At(x, y).RGBA()
		return style.RGB(uint8(cr>>8), uint8(cg>>8), uint8(cb>>8))
	}
	p := P(theme)
	if got := at(ya); got != p.Hover {
		t.Errorf("the hovered option is filled %v, not the hover grey %v", got, p.Hover)
	}
	if got := at(ya + 36); got != p.AccentSoft {
		t.Errorf("the chosen option is filled %v, not the accent tint %v", got, p.AccentSoft)
	}
	gap := false
	for y := ya + 15; y <= ya+21; y++ {
		if at(y) == p.Menu {
			gap = true
		}
	}
	if !gap {
		t.Error("the hovered and the chosen options touch: no panel between them")
	}
}

// A select with a Width fits its text up to it: at the end of a row a longer
// value makes it wider to the left, its right edge staying put.
func TestSelectFitsItsText(t *testing.T) {
	theme := ui.LightTheme()
	short, long := "A", "B"
	options := []SelectOption[string]{{Value: "A", Label: "Auto"}, {Value: "B", Label: "Speakers (Realtek High Definition Audio)"}}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Width(style.Fill)).Children(func() {
				ui.Spacer()
				Select(theme, &short, options, SelectStyle{Name: "Short", Width: 400}, func(string) {})
			})
			ui.Row().Style(style.Width(style.Fill)).Children(func() {
				ui.Spacer()
				Select(theme, &long, options, SelectStyle{Name: "Long", Width: 400}, func(string) {})
			})
		})
	}, 600, 200)
	tt.Frame()
	a, okA := tt.Find("Short")
	b, okB := tt.Find("Long")
	if !okA || !okB {
		t.Fatalf("the selects do not show: %q", tt.Texts())
	}
	if !(a.W < b.W && b.W <= 400) {
		t.Errorf("the select does not fit its text: short %v wide, long %v", a.W, b.W)
	}
	if d := (a.X + a.W) - (b.X + b.W); d < -1 || d > 1 {
		t.Errorf("the right edges differ: %v and %v", a.X+a.W, b.X+b.W)
	}
}

// colorAt is the pixel at x, y as a Color.
func colorAt(tt *ui.Tester, x, y float32) style.Color {
	cr, cg, cb, _ := tt.Image().At(int(x), int(y)).RGBA()
	return style.RGB(uint8(cr>>8), uint8(cg>>8), uint8(cb>>8))
}

// A Secondary button and a select's trigger are painted in the control
// ground, in both themes, so that the quiet controls of a row agree.
func TestSecondaryControlsShareTheirGround(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		chosen := "A"
		tt := ui.NewTester(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20), style.Gap(20), style.Background(P(theme).Cell)).Children(func() {
				Button(theme, Secondary, nil, "Use it", false)
				Select(theme, &chosen, []SelectOption[string]{{Value: "A", Label: "Alpha"}}, SelectStyle{Name: "Pick", Width: 200}, func(string) {})
			})
		}, 320, 200)
		tt.Frame()
		want, _ := controlGround(theme)
		for _, name := range []string{"Use it", "Pick"} {
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no %q", name)
			}
			if got := colorAt(tt, r.X+4, r.Y+r.H/2); got != want {
				t.Errorf("dark %v: %q is filled %v, not the control ground %v", theme.Dark, name, got, want)
			}
		}
	}
}

// A delete button's icon is red, at rest and hovered.
func TestDeleteButtonIsRed(t *testing.T) {
	theme := ui.LightTheme()
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(20)).Children(func() {
			DeleteButton(theme, testTrash, "Delete it", nil)
		})
	}, 200, 100)
	tt.Frame()
	r, ok := tt.Find("Delete it")
	if !ok {
		t.Fatal("no delete button")
	}
	red := func() bool {
		img := tt.Image()
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				cr, cg, cb, _ := img.At(x, y).RGBA()
				if isRed(cr>>8, cg>>8, cb>>8) {
					return true
				}
			}
		}
		return false
	}
	if !red() {
		t.Error("the icon is not red")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if !red() {
		t.Error("hovered, the icon is not red")
	}
}

// testTrash is a filled square, enough to see the icon's color.
var testTrash = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect x="4" y="4" width="16" height="16"/></svg>`))

// isRed tells the danger red (#E54D2E) and its anti-aliased edge from the
// greys and blues around it.
func isRed(r, g, b uint32) bool { return r > 150 && 10*r > 22*g && 10*r > 25*b }

// A path row gives way at its path: in a narrow row with a long path, the
// title and the button stay whole and inside the row.
func TestGroupPathRowKeepsTitleAndButtonWhole(t *testing.T) {
	theme := ui.DarkTheme()
	long := "/Users/someone/Library/Application Support/a very long folder name/Ottr/Recordings"
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Group(theme, func() {
				GroupPathRow(theme, true, "Recordings", "", func() {
					ui.Text(long).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
				}, func() { Button(theme, Secondary, nil, "Change…", false) })
			})
		})
	}, 300, 100)
	tt.Frame()
	title, ok := tt.Find("Recordings")
	button, ok2 := tt.Find("Change…")
	path, ok3 := tt.Find(long)
	if !ok || !ok2 || !ok3 {
		t.Fatalf("missing parts: %q", tt.Texts())
	}
	if want := ui.Shape("Recordings", ui.Font{Size: TextBase, Weight: 500}); title.W < advance(want)-1 {
		t.Errorf("the title is cut to %.0f DIPs, %.0f wide whole", title.W, advance(want))
	}
	if button.X+button.W > 300 || path.X+path.W > button.X {
		t.Errorf("the button %v overflows or the path %v runs under it", button, path)
	}
}

func advance(glyphs []ui.Glyph) float32 {
	var w float32
	for _, g := range glyphs {
		w = max(w, g.X+g.Advance)
	}
	return w
}
