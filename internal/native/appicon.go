package native

import _ "embed"

// AppIcon is the app's icon as a PNG. mygo.json names the same file for the
// built executable's icon; embedding it lets a `go run` window set its own.
//
//go:embed icon.png
var AppIcon []byte
