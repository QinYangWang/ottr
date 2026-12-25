//go:build darwin && cgo

package media

/*
#cgo LDFLAGS: -framework VideoToolbox -framework CoreMedia -framework CoreVideo -framework CoreFoundation -framework AudioToolbox
#include <stdlib.h>
#include <stdint.h>
#include "encode_darwin.h"

extern int goDarwinEncodeSample(uintptr_t ctx, void *data, int len, long long pts, int key);
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"runtime/cgo"
	"sync"
	"time"
	"unsafe"
)

//export goDarwinEncodeSample
func goDarwinEncodeSample(ctx C.uintptr_t, data unsafe.Pointer, length C.int, pts C.longlong, key C.int) C.int {
	if ctx == 0 {
		return 1
	}
	switch v := cgo.Handle(ctx).Value().(type) {
	case *vtH264:
		v.mu.Lock()
		sink := v.sink
		v.mu.Unlock()
		if sink == nil {
			return 1
		}
		sink(C.GoBytes(data, length), time.Duration(pts)*100, key != 0)
		return 0
	case sampleSink:
		if v == nil {
			return 1
		}
		v(C.GoBytes(data, length), time.Duration(pts)*100, key != 0)
		return 0
	default:
		return 1
	}
}

type vtH264 struct {
	mu            sync.Mutex // guards sink, which VideoToolbox callbacks read
	ptr           unsafe.Pointer
	width, height int
	hw            bool
	handle        cgo.Handle
	sink          sampleSink
}

func newVideoEncoder(cfg WriterConfig) (videoEncoder, error) {
	var errbuf [512]C.char
	ptr := C.ottr_vt_h264_open(C.int(cfg.Width), C.int(cfg.Height), C.int(cfg.FPS), C.int(cfg.Bitrate),
		&errbuf[0], C.int(len(errbuf)))
	if ptr == nil {
		return nil, fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	enc := &vtH264{
		ptr:    ptr,
		width:  cfg.Width,
		height: cfg.Height,
		hw:     C.ottr_vt_h264_is_hardware(ptr) != 0,
	}
	enc.handle = cgo.NewHandle(enc)
	log.Printf("media: h264 encoder %dx%d@%dfps using %s", cfg.Width, cfg.Height, cfg.FPS, C.GoString(C.ottr_vt_h264_backend_info(ptr)))
	return enc, nil
}

// hardware returns true so Writer uses the BGRA->VideoToolbox path instead of
// CPU bgraToNV12 conversion (VideoToolbox converts BGRA in hardware).
func (e *vtH264) hardware() bool { return true }

// gpuDevice returns a non-zero sentinel handle on macOS so ScreenCaptureKit can
// hand CVPixelBufferRef directly to submitGPUTexture without any CPU copy.
func (e *vtH264) gpuDevice() uintptr {
	if e.ptr == nil {
		return 0
	}
	return uintptr(e.ptr)
}

func (e *vtH264) submitGPUTexture(tex uintptr, _, _ int, pts time.Duration, sink sampleSink) error {
	return e.call(func(cb C.ot_darwin_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_vt_h264_submit_pixelbuffer(e.ptr, C.uintptr_t(tex),
			C.int64_t(pts/100), cb, ctx, err, n)
	}, sink)
}

func (e *vtH264) submitBGRA(bgra []byte, stride int, pts time.Duration, sink sampleSink) error {
	return e.call(func(cb C.ot_darwin_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_vt_h264_submit_bgra(e.ptr, (*C.uint8_t)(unsafe.Pointer(&bgra[0])),
			C.int(stride), C.int64_t(pts/100), cb, ctx, err, n)
	}, sink)
}

func (e *vtH264) parameterSets() ([]byte, []byte, bool) {
	var sps, pps [256]C.uint8_t
	var spsLen, ppsLen C.int
	if C.ottr_vt_h264_parameter_sets(e.ptr, &sps[0], &spsLen, &pps[0], &ppsLen) == 0 {
		return nil, nil, false
	}
	return C.GoBytes(unsafe.Pointer(&sps[0]), spsLen), C.GoBytes(unsafe.Pointer(&pps[0]), ppsLen), true
}

func (e *vtH264) frame() ([]byte, error) {
	return nil, errors.New("media: VideoToolbox uses BGRA or CVPixelBuffer input")
}

func (e *vtH264) submit(time.Duration, sampleSink) error {
	return errors.New("media: VideoToolbox uses BGRA or CVPixelBuffer input")
}

func (e *vtH264) drain(sink sampleSink) error {
	return e.call(func(cb C.ot_darwin_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_vt_h264_drain(e.ptr, cb, ctx, err, n)
	}, sink)
}

func (e *vtH264) close() {
	if e.ptr != nil {
		C.ottr_vt_h264_close(e.ptr)
		e.ptr = nil
	}
	if e.handle != 0 {
		e.handle.Delete()
		e.handle = 0
	}
}

func (e *vtH264) call(fn func(C.ot_darwin_sample_cb, C.uintptr_t, *C.char, C.int) C.int, sink sampleSink) error {
	e.mu.Lock()
	e.sink = sink
	e.mu.Unlock()
	var errbuf [512]C.char
	if fn(C.ot_darwin_sample_cb(C.goDarwinEncodeSample), C.uintptr_t(e.handle), &errbuf[0], C.int(len(errbuf))) != 0 {
		msg := C.GoString(&errbuf[0])
		if msg == "" {
			msg = "VideoToolbox encoder failed"
		}
		return fmt.Errorf("media: %s", msg)
	}
	return nil
}

type atAAC struct {
	ptr   unsafe.Pointer
	block int
}

func newAudioEncoder(bitrate int) (audioEncoder, error) {
	var errbuf [512]C.char
	ptr := C.ottr_at_aac_open(C.int(bitrate), &errbuf[0], C.int(len(errbuf)))
	if ptr == nil {
		return nil, fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return &atAAC{ptr: ptr, block: int(C.ottr_at_aac_block_size(ptr))}, nil
}

func (a *atAAC) blockSize() int { return a.block }

func (a *atAAC) encode(pcm []int16, pts time.Duration, sink sampleSink) error {
	handle := cgo.NewHandle(sink)
	defer handle.Delete()
	var errbuf [512]C.char
	if C.ottr_at_aac_pcm(a.ptr, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)/2),
		C.int64_t(pts/100), C.ot_darwin_sample_cb(C.goDarwinEncodeSample), C.uintptr_t(handle),
		&errbuf[0], C.int(len(errbuf))) != 0 {
		return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return nil
}

func (a *atAAC) drain(sink sampleSink) error {
	handle := cgo.NewHandle(sink)
	defer handle.Delete()
	var errbuf [512]C.char
	if C.ottr_at_aac_drain(a.ptr, C.ot_darwin_sample_cb(C.goDarwinEncodeSample), C.uintptr_t(handle),
		&errbuf[0], C.int(len(errbuf))) != 0 {
		return fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return nil
}

func (a *atAAC) close() {
	if a.ptr != nil {
		C.ottr_at_aac_close(a.ptr)
		a.ptr = nil
	}
}
