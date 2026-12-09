package native

import (
	"bytes"

	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestRenderAppIcon writes icon.png from icon.svg, its source, when
// OTTR_ICON=1: MyGo draws it, as the window draws everything else.
func TestRenderAppIcon(t *testing.T) {
	if os.Getenv("OTTR_ICON") == "" {
		t.Skip("set OTTR_ICON=1 to render icon.png from icon.svg")
	}
	var out bytes.Buffer
	if err := png.Encode(&out, ui.MustParseSVG(appIconSVG).Image(1024, 1024, nil)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("icon.png", out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The icon is 1024x1024 and full-bleed opaque so Windows MSIX tiles have no
// corner gaps and macOS applies its own squircle mask cleanly.
func TestAppIconIsFullBleed(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(AppIcon))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("the icon is %v, want 1024×1024", b)
	}
	if _, _, _, a := img.At(8, 8).RGBA(); a>>8 != 255 {
		t.Errorf("the icon's corner is not opaque: alpha %d", a>>8)
	}
	if _, _, _, a := img.At(512, 120).RGBA(); a>>8 != 255 {
		t.Errorf("the icon's tile is not opaque: alpha %d", a>>8)
	}
}
