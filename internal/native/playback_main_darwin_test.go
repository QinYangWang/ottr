//go:build darwin

package native

import (
	"os"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
)

// The main goroutine stays on the main thread, for TestMain to run its run
// loop there, as MyGo's mediatest does.
func init() { runtime.LockOSThread() }

// TestMain runs the tests while the main thread runs the CoreFoundation run
// loop, as a Mac app's does: AVFoundation loads and plays video through the
// main queue, so a playback test without the loop never becomes ready.
func TestMain(m *testing.M) {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		panic(err)
	}
	var runLoop func()
	purego.RegisterLibFunc(&runLoop, cf, "CFRunLoopRun")
	go func() { os.Exit(m.Run()) }()
	runLoop()
}
