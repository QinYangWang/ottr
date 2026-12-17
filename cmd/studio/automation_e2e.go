//go:build e2e

package main

// Links the MyGo automation plugin into an e2e build, so scripts/e2e-macos.sh
// can drive the real window through MYGO_AUTOMATION. Release builds never set
// the tag and do not carry it.
import _ "github.com/egoist/mygo/plugins/automation"
