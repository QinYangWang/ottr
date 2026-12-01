package native

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// AppIcon is the app's icon as a PNG. mygo.json names the same file for the
// built executable's icon; embedding it lets a `go run` window set its own.
//
//go:embed icon.png
var AppIcon []byte

// appIconSVG is the icon's source, which the About page draws at its size.
//
//go:embed icon.svg
var appIconSVG []byte

// appIconMark is the icon as an SVG, parsed once.
var appIconMark = ui.MustParseSVG(appIconSVG)
