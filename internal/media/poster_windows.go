//go:build windows && cgo

package media

/*
#cgo LDFLAGS: -lmfplat -lmfreadwrite -lmfuuid -lole32 -luuid -loleaut32
#include <stdlib.h>
#include <stdint.h>
#include "poster.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"unsafe"
)

// Poster decodes the first picture of a media file with Media Foundation's own
// source reader: the Library's card for an import, with no program run.
func Poster(path string) (image.Image, error) {
	wide, err := windowsPath(path)
	if err != nil {
		return nil, err
	}
	var out *C.uint8_t
	var width, height C.int
	var errbuf [512]C.char
	ok := C.ottr_poster((*C.uint16_t)(unsafe.Pointer(&wide[0])), &out,
		&width, &height, &errbuf[0], C.int(len(errbuf)))
	if ok == 0 || out == nil {
		msg := C.GoString(&errbuf[0])
		if msg == "" {
			msg = "no picture"
		}
		return nil, fmt.Errorf("media: %s", msg)
	}
	defer C.ottr_poster_free(out)
	w, h := int(width), int(height)
	raw := C.GoBytes(unsafe.Pointer(out), C.int(w*h*4))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Media Foundation's RGB32 is BGRA in memory.
	for i := 0; i+3 < len(raw); i += 4 {
		img.Pix[i+0] = raw[i+2]
		img.Pix[i+1] = raw[i+1]
		img.Pix[i+2] = raw[i+0]
		img.Pix[i+3] = 0xff
	}
	return img, nil
}

// windowsPath converts the path to the UTF-16 a Windows API takes.
func windowsPath(path string) ([]uint16, error) {
	if path == "" {
		return nil, errors.New("media: no path")
	}
	return toUTF16(path), nil
}
