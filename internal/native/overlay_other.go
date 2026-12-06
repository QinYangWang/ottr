//go:build !windows

package native

import "github.com/egoist/mygo"

// toolWindow is Windows' alone (overlay_windows.go).
func toolWindow(*mygo.Window) {}
