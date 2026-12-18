//go:build darwin && cgo

package media

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AVFoundation -framework CoreMedia -framework CoreGraphics -framework Foundation
#include <stdlib.h>
#include <stdint.h>

int ottr_poster_darwin(const char *path, uint8_t **out, int *width, int *height,
	char *err, int errlen);
void ottr_poster_darwin_free(uint8_t *pixels);
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"unsafe"

	_ "ottr/internal/media/objclink"
)

// Poster decodes the first picture of a media file with AVFoundation's
// AVAssetImageGenerator: the Library's card for an import, with no program run.
func Poster(path string) (image.Image, error) {
	if path == "" {
		return nil, errors.New("media: no path")
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	var out *C.uint8_t
	var width, height C.int
	var errbuf [512]C.char
	ok := C.ottr_poster_darwin(cpath, &out, &width, &height, &errbuf[0], C.int(len(errbuf)))
	if ok == 0 || out == nil {
		msg := C.GoString(&errbuf[0])
		if msg == "" {
			msg = "no picture"
		}
		return nil, fmt.Errorf("media: %s", msg)
	}
	defer C.ottr_poster_darwin_free(out)

	w, h := int(width), int(height)
	raw := C.GoBytes(unsafe.Pointer(out), C.int(w*h*4))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, raw)
	// Ensure opaque alpha for JPEG/UI rendering.
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xff
	}
	return img, nil
}
