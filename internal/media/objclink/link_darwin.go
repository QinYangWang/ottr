//go:build darwin && cgo

// Package objclink links the Objective-C runtime once for every binary that
// includes Ottr's macOS cgo packages. Go adds -lobjc automatically for each
// package with .m files; two such packages made the linker warn about a
// duplicate library, so the macOS C/Objective-C sources use .c with
// -x objective-c and this package supplies the one -lobjc.
package objclink

/*
#cgo LDFLAGS: -lobjc
*/
import "C"
