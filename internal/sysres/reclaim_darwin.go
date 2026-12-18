//go:build darwin

package sysres

import (
	"sync"

	"github.com/ebitengine/purego"
)

var (
	mallocReliefOnce sync.Once
	mallocRelief     uintptr
)

// trimOSMemory asks malloc to release any free pages back to the OS, which
// matters for AppKit/CoreText and Core Graphics allocations outside Go's heap.
func trimOSMemory() {
	mallocReliefOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if fn, err := purego.Dlsym(lib, "malloc_zone_pressure_relief"); err == nil {
			mallocRelief = fn
		}
	})
	if mallocRelief != 0 {
		purego.SyscallN(mallocRelief, 0, 0)
	}
}
