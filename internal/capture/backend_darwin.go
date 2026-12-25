//go:build darwin && cgo

package capture

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework ScreenCaptureKit -framework CoreGraphics -framework CoreMedia -framework CoreVideo -framework Foundation
#include <stdlib.h>
#include "sck_darwin.h"

extern void goSCKFrame(uintptr_t handle, void *data, int width, int height, int stride, long long pts);
extern void goSCKPixelBuffer(uintptr_t handle, void *pb, int width, int height, long long pts);
extern void goSCKEnd(uintptr_t handle, char *msg, int code);
extern void goSCKList(uintptr_t handle, char *id, char *kind, char *name, int width, int height);
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime/cgo"
	"strings"
	"sync"
	"time"
	"unsafe"

	mygonative "github.com/egoist/mygo/native"
	"github.com/egoist/mygo/plugins/permissionflow"

	_ "ottr/internal/media/objclink"
)

type darwinBackend struct{}

func newBackend() Backend { return &darwinBackend{} }

func (b *darwinBackend) Sources(ctx context.Context) ([]Source, error) {
	var sources []Source
	handle := cgo.NewHandle(func(s Source) { sources = append(sources, s) })
	defer handle.Delete()

	errBuf := (*C.char)(C.malloc(256))
	defer C.free(unsafe.Pointer(errBuf))
	if rc := C.ottr_sck_list((C.ottr_sck_source_cb)(C.goSCKList), C.uintptr_t(handle), errBuf, 256); rc != 0 {
		return nil, classifyDarwinCode(C.GoString(errBuf), int(rc))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("%w: no display is attached", ErrSourceGone)
	}
	return OrderSources(sources), nil
}

func (b *darwinBackend) Open(ctx context.Context, cfg StreamConfig) (Stream, error) {
	return b.openShared(ctx, cfg, nil)
}

// Snapshot grabs a single scaled thumbnail via SCScreenshotManager (macOS 14+)
// without opening an SCStream.
func (b *darwinBackend) Snapshot(sourceID string, maxWidth int) (*image.RGBA, error) {
	id := C.CString(sourceID)
	defer C.free(unsafe.Pointer(id))
	var ptr *C.uint8_t
	var w, h C.int
	if rc := C.ottr_sck_snapshot(id, C.int(maxWidth), &ptr, &w, &h); rc != 0 || ptr == nil || w <= 0 || h <= 0 {
		return nil, ErrNoFrame
	}
	defer C.free(unsafe.Pointer(ptr))
	iw, ih := int(w), int(h)
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	copy(img.Pix, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), iw*ih*4))
	return img, nil
}

// OpenWithGPUDevice opens ScreenCaptureKit in zero-copy CVPixelBufferRef mode
// so IOSurface frames flow directly into VideoToolbox without CPU copies (ADR-0004).
func (b *darwinBackend) OpenWithGPUDevice(ctx context.Context, cfg StreamConfig, _ uintptr, onTex func(tex uintptr, width, height int, pts time.Duration)) (Stream, error) {
	return b.openShared(ctx, cfg, onTex)
}

// OpenTextureStream opens a stream that presents its frames into
// cfg.PreviewTexture's IOSurface with no CPU copy; Next only waits for the
// stream to end.
func (b *darwinBackend) OpenTextureStream(ctx context.Context, cfg StreamConfig) (Stream, error) {
	return b.openShared(ctx, cfg, nil)
}

func (b *darwinBackend) openShared(_ context.Context, cfg StreamConfig, onTex func(tex uintptr, width, height int, pts time.Duration)) (Stream, error) {
	id := C.CString(cfg.SourceID)
	defer C.free(unsafe.Pointer(id))

	st := &sckStream{queue: newFrameQueue(), onTex: onTex}
	st.handle = cgo.NewHandle(st)

	var width, height, code C.int
	errBuf := (*C.char)(C.malloc(256))
	defer C.free(unsafe.Pointer(errBuf))

	st.previewTex = cfg.PreviewTexture
	if cfg.PreviewTexture != nil && cfg.FPS > previewFPS {
		st.previewGap = int64(time.Second/previewFPS) - int64(25*time.Millisecond)
	}
	var pbcb C.ottr_sck_pb_cb
	if onTex != nil || cfg.PreviewTexture != nil {
		pbcb = (C.ottr_sck_pb_cb)(C.goSCKPixelBuffer)
	}
	var fcb C.ottr_sck_frame_cb
	if cfg.PreviewTexture == nil {
		fcb = (C.ottr_sck_frame_cb)(C.goSCKFrame)
	}
	cursor := C.int(0)
	if cfg.Cursor {
		cursor = 1
	}
	stream := C.ottr_sck_open(id, cursor, C.int(cfg.FPS), pbcb,
		fcb, (C.ottr_sck_end_cb)(C.goSCKEnd),
		C.uintptr_t(st.handle), &width, &height, &code, errBuf, 256)
	if stream == nil {
		st.handle.Delete()
		return nil, classifyDarwinCode(C.GoString(errBuf), int(code))
	}
	st.stream = stream
	return st, nil
}

func (b *darwinBackend) Close() error { return nil }

type sckStream struct {
	queue  *frameQueue
	handle cgo.Handle
	onTex  func(tex uintptr, width, height int, pts time.Duration)
	presentedTracker

	previewTex     *mygonative.Texture // GPU preview frames, nil for CPU only
	previewGap     int64               // ns between preview presents, 0 every frame
	lastPreviewPts int64

	mu     sync.Mutex
	stream unsafe.Pointer
	closed bool

	ring   [3][]byte
	ringAt int
}

func (s *sckStream) frameBuffer(width, height int) []byte {
	size := width * height * 4
	buf := s.ring[s.ringAt]
	if cap(buf) < size {
		buf = make([]byte, size)
	} else {
		buf = buf[:size]
	}
	s.ring[s.ringAt] = buf
	s.ringAt = (s.ringAt + 1) % len(s.ring)
	return buf
}

func (s *sckStream) Next(ctx context.Context) (Frame, error) {
	return s.queue.Next(ctx)
}

func (s *sckStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ptr := s.stream
	s.stream = nil
	s.mu.Unlock()

	if ptr != nil {
		C.ottr_sck_close(ptr)
	}
	s.queue.close(nil)
	s.handle.Delete()
	return nil
}

//export goSCKPixelBuffer
func goSCKPixelBuffer(handle C.uintptr_t, pb unsafe.Pointer, width, height C.int, pts C.longlong) {
	st, ok := cgo.Handle(handle).Value().(*sckStream)
	if !ok || pb == nil {
		return
	}
	if st.previewTex != nil {
		if st.previewGap <= 0 || st.lastPreviewPts == 0 || int64(pts)-st.lastPreviewPts >= st.previewGap {
			if surface := C.ottr_sck_iosurface_from_pixel_buffer(pb); surface != nil {
				st.lastPreviewPts = int64(pts)
				st.markPresented()
				st.previewTex.Present(uintptr(surface))
			}
		}
	}
	if st.onTex == nil {
		return
	}
	w, h := int(width), int(height)
	if w <= 0 || h <= 0 {
		return
	}
	st.onTex(uintptr(pb), w, h, time.Duration(pts))
}

//export goSCKFrame
func goSCKFrame(handle C.uintptr_t, data unsafe.Pointer, width, height, stride C.int, pts C.longlong) {
	st, ok := cgo.Handle(handle).Value().(*sckStream)
	if !ok || data == nil {
		return
	}
	w, h, row := int(width), int(height), int(stride)
	if w <= 0 || h <= 0 {
		return
	}
	dst := st.frameBuffer(w, h)
	src := unsafe.Slice((*byte)(data), row*h)
	if row == w*4 {
		copy(dst, src)
	} else {
		for y := 0; y < h; y++ {
			copy(dst[y*w*4:(y+1)*w*4], src[y*row:y*row+w*4])
		}
	}
	st.queue.push(Frame{
		Data:   dst,
		Width:  w,
		Height: h,
		PTS:    time.Duration(pts),
	})
}

// sckEndError turns a stream the system stopped on its own into the error the
// recorder reads as a source that is gone. Closing the recorded window stops
// the ScreenCaptureKit stream with error -3815 and no further frames; without
// this the stream stays open forever and the recording never ends.
func sckEndError(msg string, code int) error {
	detail := strings.TrimSpace(msg)
	switch {
	case detail == "":
		detail = "the captured window or display went away"
	case code != 0:
		detail = fmt.Sprintf("%s (SCStream error %d)", detail, code)
	}
	return fmt.Errorf("%w: %s", ErrSourceGone, detail)
}

//export goSCKEnd
func goSCKEnd(handle C.uintptr_t, msg *C.char, code C.int) {
	st, ok := cgo.Handle(handle).Value().(*sckStream)
	if !ok {
		return
	}
	text := ""
	if msg != nil {
		text = C.GoString(msg)
	}
	st.queue.close(sckEndError(text, int(code)))
}

//export goSCKList
func goSCKList(handle C.uintptr_t, id, kind, name *C.char, width, height C.int) {
	fn, ok := cgo.Handle(handle).Value().(func(Source))
	if !ok {
		return
	}
	src := Source{ID: C.GoString(id), Kind: C.GoString(kind), Name: C.GoString(name)}
	if width > 0 && height > 0 {
		src.Detail = fmt.Sprintf("%dx%d", int(width), int(height))
	}
	fn(src)
}

func (b *darwinBackend) ScreenAccess() bool {
	return permissionflow.Allowed(permissionflow.ScreenRecording)
}

func (b *darwinBackend) RequestScreenAccess() bool {
	st, _ := permissionflow.Request(context.Background(), permissionflow.ScreenRecording)
	return st == permissionflow.Granted
}

func (*darwinBackend) DeviceAccess(p permissionflow.Permission) permissionflow.Status {
	st, _ := permissionflow.Check(p)
	return st
}

func (*darwinBackend) RequestDeviceAccess(p permissionflow.Permission) error {
	_, err := permissionflow.Request(context.Background(), p)
	return err
}

func classifyDarwinCode(msg string, code int) error {
	err := errors.New(msg)
	switch code {
	case 1:
		return fmt.Errorf("%w: %s", ErrPermission, msg)
	case 2:
		return fmt.Errorf("%w: %s", ErrSourceGone, msg)
	default:
		return err
	}
}
