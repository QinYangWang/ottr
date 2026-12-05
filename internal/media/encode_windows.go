//go:build windows && cgo

package media

/*
#cgo LDFLAGS: -lmfplat -lmfuuid -ld3d11 -ldxgi -lole32 -luuid -loleaut32
#include <stdlib.h>
#include <stdint.h>
#include "encode.h"

extern int goEncodeSample(uintptr_t ctx, void *data, int len, long long pts, int key);
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"runtime/cgo"
	"time"
	"unsafe"
)

//export goEncodeSample
func goEncodeSample(ctx C.uintptr_t, data unsafe.Pointer, length C.int, pts C.longlong, key C.int) C.int {
	sink, ok := cgo.Handle(ctx).Value().(sampleSink)
	if !ok || sink == nil {
		return 1
	}
	sink(C.GoBytes(data, length), time.Duration(pts)*100, key != 0)
	return 0
}

// h264 is Media Foundation's H.264 encoder: hardware D3D11 async MFT with GPU
// BGRA->NV12 conversion when available, falling back automatically to the
// synchronous software MFT (ADR-0004).
type h264 struct {
	ptr           unsafe.Pointer
	width, height int
	hw            bool
}

func newVideoEncoder(cfg WriterConfig) (videoEncoder, error) {
	return newH264(cfg.Width, cfg.Height, cfg.FPS, cfg.Bitrate)
}

func newH264(width, height, fps, bitrate int) (*h264, error) {
	var errbuf [512]C.char
	ptr := C.ottr_h264_open(C.int(width), C.int(height), C.int(fps), C.int(bitrate),
		&errbuf[0], C.int(len(errbuf)))
	if ptr == nil {
		return nil, fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	enc := &h264{
		ptr:    ptr,
		width:  width,
		height: height,
		hw:     C.ottr_h264_is_hardware(ptr) != 0,
	}
	log.Printf("media: h264 encoder %dx%d@%dfps using %s", width, height, fps, C.GoString(C.ottr_h264_backend_info(ptr)))
	return enc, nil
}

func (e *h264) hardware() bool { return e.hw }

func (e *h264) gpuDevice() uintptr {
	if !e.hw || e.ptr == nil {
		return 0
	}
	return uintptr(C.ottr_h264_d3d_device(e.ptr))
}

func (e *h264) submitGPUTexture(tex uintptr, width, height int, pts time.Duration, sink sampleSink) error {
	return e.call(func(cb C.ot_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_h264_submit_d3d11_texture(e.ptr, C.uintptr_t(tex),
			C.int(width), C.int(height), C.int64_t(pts/100), cb, ctx, err, n)
	}, sink)
}

func (e *h264) submitBGRA(bgra []byte, stride int, pts time.Duration, sink sampleSink) error {
	return e.call(func(cb C.ot_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_h264_submit_bgra(e.ptr, (*C.uint8_t)(unsafe.Pointer(&bgra[0])),
			C.int(stride), C.int64_t(pts/100), cb, ctx, err, n)
	}, sink)
}

func (e *h264) parameterSets() ([]byte, []byte, bool) {
	var sps, pps [256]C.uint8_t
	var spsLen, ppsLen C.int
	if C.ottr_h264_parameter_sets(e.ptr, &sps[0], &spsLen, &pps[0], &ppsLen) == 0 {
		return nil, nil, false
	}
	return C.GoBytes(unsafe.Pointer(&sps[0]), spsLen), C.GoBytes(unsafe.Pointer(&pps[0]), ppsLen), true
}

// frame locks the encoder's input picture, which it reuses frame to frame.
func (e *h264) frame() ([]byte, error) {
	var out *C.uint8_t
	if C.ottr_h264_frame_buffer_locked(e.ptr, &out) != 0 || out == nil {
		return nil, errors.New("media: the encoder has no input picture free")
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(out)), e.width*e.height*3/2), nil
}

func (e *h264) submit(pts time.Duration, sink sampleSink) error {
	return e.call(func(cb C.ot_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_h264_submit_frame(e.ptr, C.int64_t(pts/100), cb, ctx, err, n)
	}, sink)
}

func (e *h264) drain(sink sampleSink) error {
	return e.call(func(cb C.ot_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_h264_drain(e.ptr, cb, ctx, err, n)
	}, sink)
}

// call runs one bridge function with the sink attached to this call only.
func (e *h264) call(fn func(C.ot_sample_cb, C.uintptr_t, *C.char, C.int) C.int, sink sampleSink) error {
	handle := cgo.NewHandle(sink)
	defer handle.Delete()
	var errbuf [512]C.char
	if fn(C.ot_sample_cb(C.goEncodeSample), C.uintptr_t(handle), &errbuf[0], C.int(len(errbuf))) != 0 {
		msg := C.GoString(&errbuf[0])
		if msg == "" {
			msg = "the encoder failed"
		}
		return fmt.Errorf("media: %s", msg)
	}
	return nil
}

func (e *h264) close() {
	if e.ptr != nil {
		C.ottr_h264_close(e.ptr)
		e.ptr = nil
	}
}

// aac is Media Foundation's AAC-LC encoder, 48 kHz stereo.
type aacEncoder struct {
	ptr unsafe.Pointer
}

func newAAC(bitrate int) (*aacEncoder, error) {
	var errbuf [512]C.char
	ptr := C.ottr_aac_open(C.int(bitrate), &errbuf[0], C.int(len(errbuf)))
	if ptr == nil {
		return nil, fmt.Errorf("media: %s", C.GoString(&errbuf[0]))
	}
	return &aacEncoder{ptr: ptr}, nil
}

func (e *aacEncoder) blockSize() int { return int(C.ottr_aac_block_size(e.ptr)) }

func (e *aacEncoder) encode(pcm []int16, pts time.Duration, sink sampleSink) error {
	return e.call(func(cb C.ot_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_aac_pcm(e.ptr, (*C.int16_t)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)/2),
			C.int64_t(pts/100), cb, ctx, err, n)
	}, sink)
}

func (e *aacEncoder) drain(sink sampleSink) error {
	return e.call(func(cb C.ot_sample_cb, ctx C.uintptr_t, err *C.char, n C.int) C.int {
		return C.ottr_aac_drain(e.ptr, cb, ctx, err, n)
	}, sink)
}

func (e *aacEncoder) call(fn func(C.ot_sample_cb, C.uintptr_t, *C.char, C.int) C.int, sink sampleSink) error {
	handle := cgo.NewHandle(sink)
	defer handle.Delete()
	var errbuf [512]C.char
	if fn(C.ot_sample_cb(C.goEncodeSample), C.uintptr_t(handle), &errbuf[0], C.int(len(errbuf))) != 0 {
		msg := C.GoString(&errbuf[0])
		if msg == "" {
			msg = "the encoder failed"
		}
		return fmt.Errorf("media: %s", msg)
	}
	return nil
}

func (e *aacEncoder) close() {
	if e.ptr != nil {
		C.ottr_aac_close(e.ptr)
		e.ptr = nil
	}
}

func newAudioEncoder(bitrate int) (audioEncoder, error) { return newAAC(bitrate) }
