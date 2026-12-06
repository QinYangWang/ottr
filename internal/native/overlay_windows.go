package native

import (
	"syscall"

	"github.com/egoist/mygo"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	getWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	setWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	setWindowPos     = user32.NewProc("SetWindowPos")
)

// toolWindow makes the overlay a tool window (WS_EX_TOOLWINDOW). Chromium
// marks its pages hidden, and stops drawing their video, when an opaque window
// covers them; while the pointer is on the lines the overlay takes the mouse
// and so counts as opaque, and a click on them makes it the foreground window,
// which has Chromium look again: the video under it went white. Chromium
// leaves tool windows out of that count.
func toolWindow(w *mygo.Window) {
	const gwlExStyle, wsExToolWindow = ^uintptr(19), 0x80 // GWL_EXSTYLE is -20
	const swpNoSize, swpNoMove, swpNoZOrder, swpNoActivate, swpFrameChanged = 0x1, 0x2, 0x4, 0x10, 0x20
	hwnd := w.NativeHandle()
	if hwnd == 0 {
		return
	}
	ex, _, _ := getWindowLongPtr.Call(hwnd, gwlExStyle)
	setWindowLongPtr.Call(hwnd, gwlExStyle, ex|wsExToolWindow)
	setWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChanged)
}
