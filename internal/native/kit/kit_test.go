package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSelectBoxChoosesAnOption(t *testing.T) {
	chosen := "A"
	options := []SelectOption[string]{{Value: "A", Label: "Alpha"}, {Value: "B", Label: "Beta"}}
	tt := ui.NewTester(func(c *ui.Context) {
		Select(c, ui.LightTheme(), &chosen, options, SelectStyle{Name: "Pick a value", Width: 200}, func(string) {})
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
func accentNear(tt *ui.Tester, r ui.Rect, accent ui.Color) bool {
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
	tt := ui.NewTester(func(c *ui.Context) {
		btn := ui.ButtonBase(c).Label("Open").Size(80, 30)
		MenuButton(btn, theme, func(m *ui.Menu) {
			for _, label := range []string{"Alpha", "Beta"} {
				if MenuChoice(m, theme, label, label == chosen).Chosen() {
					chosen = label
				}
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
	if err := tt.ChooseMenuItem("Beta"); err != nil {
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
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Children(func() {
			Select(c, theme, &chosen, options, SelectStyle{Name: "Pick a value", Width: 220}, func(string) {})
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
	tt.Move(alpha.X+alpha.W/2, alpha.Y+alpha.H/2) // hover the one above the chosen
	tt.Frame()
	img := tt.Image()
	x := int(alpha.X - 4) // inside the row, left of its text
	ya := int(alpha.Y + alpha.H/2)
	at := func(y int) ui.Color {
		cr, cg, cb, _ := img.At(x, y).RGBA()
		return ui.RGB(uint8(cr>>8), uint8(cg>>8), uint8(cb>>8))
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
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Children(func() {
				ui.Spacer(c)
				Select(c, theme, &short, options, SelectStyle{Name: "Short", Width: 400}, func(string) {})
			})
			ui.Row(c).FillWidth().Children(func() {
				ui.Spacer(c)
				Select(c, theme, &long, options, SelectStyle{Name: "Long", Width: 400}, func(string) {})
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
func colorAt(tt *ui.Tester, x, y float32) ui.Color {
	cr, cg, cb, _ := tt.Image().At(int(x), int(y)).RGBA()
	return ui.RGB(uint8(cr>>8), uint8(cg>>8), uint8(cb>>8))
}

// A Secondary button and a select's trigger are painted in the top bar's
// color, Chrome, in both looks, so the theme sets all three at once.
func TestOutlineButtonsTakeTheTopBarColor(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		chosen := "A"
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Padding(20).Gap(20).Background(P(theme).Cell).Children(func() {
				Button(c, theme, Secondary, nil, "Use it", false)
				Select(c, theme, &chosen, []SelectOption[string]{{Value: "A", Label: "Alpha"}}, SelectStyle{Name: "Pick", Width: 200}, func(string) {})
			})
		}, 320, 200)
		tt.Frame()
		want := Chrome(theme)
		for _, name := range []string{"Use it", "Pick"} {
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no %q", name)
			}
			if got := colorAt(tt, r.X+4, r.Y+r.H/2); got != want {
				t.Errorf("dark %v: %q is filled %v, not the top bar's %v", theme.Dark, name, got, want)
			}
		}
	}
}

// A delete button's icon is red, at rest and hovered.
func TestDeleteButtonIsRed(t *testing.T) {
	theme := ui.LightTheme()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Children(func() {
			DeleteButton(c, theme, testTrash, "Delete it", nil)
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
				if rd, gn, bl := cr>>8, cg>>8, cb>>8; rd > 150 && rd > 3*gn && rd > 3*bl {
					return true
				}
			}
		}
		return false
	}
	if !red() {
		t.Error("the icon is not red")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if !red() {
		t.Error("hovered, the icon is not red")
	}
}

// testTrash is a filled square, enough to see the icon's color.
var testTrash = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect x="4" y="4" width="16" height="16"/></svg>`))
