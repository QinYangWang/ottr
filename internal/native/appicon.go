package native

import (
	"bytes"
	_ "embed"
	"image/png"

	"github.com/egoist/mygo/ui"
)

// AppIcon is the app's icon as a PNG. mygo.json names the same file for the
// built executable's icon; embedding it lets a `go run` window set its own.
//
//go:embed icon.png
var AppIcon []byte

// appIconBitmap is the decoded PNG icon, which the About page draws.
var appIconBitmap = func() *ui.Bitmap {
	img, err := png.Decode(bytes.NewReader(AppIcon))
	if err != nil {
		return nil
	}
	return ui.NewBitmap(img)
}()

// appIconSVG is kept for legacy vector tooling.
//
//go:embed icon.svg
var appIconSVG []byte
