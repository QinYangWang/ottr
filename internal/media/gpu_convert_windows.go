//go:build windows

package media

/*
#cgo LDFLAGS: -ld3d11 -ld3dcompiler -ldxguid
#include <stdint.h>
#include "gpu_convert.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// gpuConvertAvailable reports whether a GPU conversion works here: a D3D11
// device, two compiled shaders and an NV12 render target. A caller that hears an
// error keeps the CPU conversion.
func gpuConvertAvailable() error {
	var errbuf [512]C.char
	if C.ottr_gpu_convert_ok(&errbuf[0], C.int(len(errbuf))) == 0 {
		return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return nil
}

// gpuConvertInto leaves the NV12 picture in the texture a hardware encoder
// takes, without the CPU touching a pixel on the way.
func gpuConvertInto(bgra []byte, width, height int) error {
	var errbuf [512]C.char
	ok := C.ottr_gpu_convert_into((*C.uint8_t)(unsafe.Pointer(&bgra[0])),
		C.int(width), C.int(height), &errbuf[0], C.int(len(errbuf)))
	if ok == 0 {
		return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return nil
}

// gpuConvertReadback converts and copies the planes back, for a test that
// compares the shader against the CPU arithmetic.
func gpuConvertReadback(dst, bgra []byte, width, height int) error {
	var errbuf [512]C.char
	ok := C.ottr_gpu_convert_readback((*C.uint8_t)(unsafe.Pointer(&dst[0])),
		(*C.uint8_t)(unsafe.Pointer(&bgra[0])), C.int(width), C.int(height),
		&errbuf[0], C.int(len(errbuf)))
	if ok == 0 {
		return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return nil
}

// gpuConvertTexture returns the NV12 texture the last conversion wrote, as an
// ID3D11Texture2D pointer for the encoder to take as input.
func gpuConvertTexture() unsafe.Pointer { return C.ottr_gpu_convert_texture() }

func gpuConvertClose() { C.ottr_gpu_convert_close() }
