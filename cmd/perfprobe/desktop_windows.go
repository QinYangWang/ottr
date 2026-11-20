//go:build windows

package main

import "syscall"

var user32 = syscall.NewLazyDLL("user32.dll")

// desktop reports the whole virtual desktop in physical pixels: what a "Full
// screen" recording uses as its canvas, monitors side by side included.
func desktop() (int, int) {
	x := user32.NewProc("GetSystemMetrics")
	width, _, _ := x.Call(78)  // SM_CXVIRTUALSCREEN
	height, _, _ := x.Call(79) // SM_CYVIRTUALSCREEN
	return int(width), int(height)
}
