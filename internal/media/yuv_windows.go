//go:build windows && cgo

package media

/*
#cgo LDFLAGS:
#include <stdint.h>
#include "yuv.h"
*/
import "C"

import "unsafe"

// bgraToNV12 converts a picture on the frame path. Windows does it in C, where
// the loop vectorises; bgraToNV12Go is the same arithmetic, kept as the
// reference the fast one is checked against.
func bgraToNV12(dst, src []byte, width, height int) {
	if width <= 0 || height <= 0 || len(dst) < width*height*3/2 || len(src) < width*height*4 {
		return
	}
	C.ottr_bgra_to_nv12((*C.uint8_t)(unsafe.Pointer(&dst[0])), (*C.uint8_t)(unsafe.Pointer(&src[0])),
		C.int(width), C.int(height))
}
