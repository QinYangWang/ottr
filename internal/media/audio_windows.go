//go:build windows && cgo

package media

/*
#include <stdlib.h>
#include <stdint.h>
#include "audio.h"
*/
import "C"

import (
	"context"
	"fmt"
	"runtime"
	"unsafe"
)

// DecodeAudio decodes the first audio stream of the file at path with Media
// Foundation, the system's own decoders: HE-AAC, which the Go decoders refuse,
// and whatever else Windows can play. It hands fn interleaved float samples
// with the stream's rate and channels, a buffer at a time; fn must not keep
// samples, which the next call reuses.
func DecodeAudio(ctx context.Context, path string, fn func(samples []float32, rate, channels int) error) error {
	wide, err := windowsPath(path)
	if err != nil {
		return err
	}
	// The reader belongs to the thread that joined COM to open it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var rate, channels C.int
	var errbuf [512]C.char
	a := C.ottr_audio_open((*C.uint16_t)(unsafe.Pointer(&wide[0])), &rate, &channels, &errbuf[0], C.int(len(errbuf)))
	if a == nil {
		return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	defer C.ottr_audio_close(a)
	var samples []float32
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var out *C.float
		frames := int(C.ottr_audio_read(a, &out, &errbuf[0], C.int(len(errbuf))))
		switch {
		case frames < 0:
			return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
		case frames == 0:
			return nil
		}
		n := frames * int(channels)
		samples = append(samples[:0], unsafe.Slice((*float32)(unsafe.Pointer(out)), n)...)
		if err := fn(samples, int(rate), int(channels)); err != nil {
			return err
		}
	}
}
