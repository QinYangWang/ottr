package orb

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/practice"
)

func TestOrbViewDrawsAndAnimates(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Hex("#ffffff"))).Children(func() {
			View(practice.StateListening, 0.42, 150)
		})
	}, 200, 200)
	tt.Frame()
	first := tt.Image()
	r, g, b, _ := first.At(100, 100).RGBA()
	if r == g && g == b {
		t.Fatalf("orb center has no color: %v", first.At(100, 100))
	}
	before := bytes.Clone(first.Pix)
	tt.Advance(240 * time.Millisecond)
	if bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("orb did not move between frames")
	}
}

func TestOrbIconDrawsWithoutAnimating(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Hex("#ffffff"))).Children(func() { Icon(24) })
	}, 50, 50)
	tt.Frame()
	first := tt.Image()
	r, g, b, _ := first.At(25, 25).RGBA()
	if r == g && g == b {
		t.Fatalf("icon center has no color: %v", first.At(25, 25))
	}
	before := bytes.Clone(first.Pix)
	tt.Advance(time.Second)
	if !bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("the rail icon changed over time")
	}
}
