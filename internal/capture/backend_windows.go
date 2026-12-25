//go:build windows && cgo

package capture

/*
#cgo LDFLAGS: -ld3d11 -ldxgi -lruntimeobject -lole32 -luuid -ldwmapi -lgdi32
#include <stdlib.h>
#include "wgc.h"

extern void goWGCFrame(uintptr_t handle, void *data, int width, int height, int stride, long long pts);
extern void goWGCTexture(uintptr_t handle, void *tex, int width, int height, long long pts);
extern void goWGCList(uintptr_t handle, char *id, char *kind, char *name, int width, int height);

*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime/cgo"
	"sync"
	"time"
	"unsafe"

	mygonative "github.com/egoist/mygo/native"
)

// windowsBackend captures through Windows Graphics Capture: displays as whole
// monitors and windows as themselves, so a covered or resized window is still
// the window, not a crop of whatever happened to cover it.
type windowsBackend struct {
	once sync.Once

	mu     sync.Mutex
	opened bool
}

func newBackend() Backend { return &windowsBackend{} }

func (b *windowsBackend) Sources(ctx context.Context) ([]Source, error) {
	var sources []Source
	handle := cgo.NewHandle(func(s Source) { sources = append(sources, s) })
	defer handle.Delete()

	errBuf := (*C.char)(C.malloc(256))
	defer C.free(unsafe.Pointer(errBuf))
	// The Go exports are declared above, in this same preamble, so their
	// addresses are the callbacks native code gets.
	if rc := C.ottr_wgc_list((C.ottr_source_cb)(C.goWGCList), C.uintptr_t(handle),
		errBuf, 256); rc != 0 {
		return nil, fmt.Errorf("%w: %s", ErrSourceGone, C.GoString(errBuf))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("%w: no display is attached", ErrSourceGone)
	}
	return OrderSources(sources), nil
}

func (b *windowsBackend) Open(ctx context.Context, cfg StreamConfig) (Stream, error) {
	return b.openShared(ctx, cfg, 0, nil)
}

// Snapshot grabs a single scaled thumbnail via lightweight Win32 GDI without
// spinning up a D3D11 device or WGC capture session.
func (b *windowsBackend) Snapshot(sourceID string, maxWidth int) (*image.RGBA, error) {
	id := C.CString(sourceID)
	defer C.free(unsafe.Pointer(id))
	var ptr *C.uint8_t
	var w, h C.int
	if rc := C.ottr_wgc_snapshot(id, C.int(maxWidth), &ptr, &w, &h); rc != 0 || ptr == nil || w <= 0 || h <= 0 {
		return nil, ErrNoFrame
	}
	defer C.free(unsafe.Pointer(ptr))
	iw, ih := int(w), int(h)
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	copy(img.Pix, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), iw*ih*4))
	return img, nil
}

// OpenWithGPUDevice opens WGC on the hardware H.264 encoder's ID3D11Device so
// frames hand off directly on the GPU without CPU staging readback (ADR-0004).
func (b *windowsBackend) OpenWithGPUDevice(ctx context.Context, cfg StreamConfig, d3dDevice uintptr, onTex func(tex uintptr, width, height int, pts time.Duration)) (Stream, error) {
	return b.openShared(ctx, cfg, d3dDevice, onTex)
}

// OpenTextureStream opens a stream that copies each frame on the GPU into an
// NT shared texture presented to cfg.PreviewTexture, with no CPU readback;
// Next only waits for the stream to end.
func (b *windowsBackend) OpenTextureStream(ctx context.Context, cfg StreamConfig) (Stream, error) {
	return b.openShared(ctx, cfg, 0, nil)
}

func (b *windowsBackend) openShared(ctx context.Context, cfg StreamConfig, d3dDevice uintptr, onTex func(tex uintptr, width, height int, pts time.Duration)) (Stream, error) {
	id := C.CString(cfg.SourceID)
	defer C.free(unsafe.Pointer(id))

	st := &wgcStream{queue: newFrameQueue(), sourceID: cfg.SourceID, onTex: onTex, maxWidth: cfg.MaxWidth, previewTex: cfg.PreviewTexture}
	if cfg.PreviewTexture != nil && cfg.FPS > previewFPS {
		st.previewGap = int64(time.Second/previewFPS) - int64(25*time.Millisecond)
	}
	st.handle = cgo.NewHandle(st)

	// The bridge reports the size it opened and why it failed, if it did.
	var width, height, code C.int
	errBuf := (*C.char)(C.malloc(256))
	defer C.free(unsafe.Pointer(errBuf))
	var stream unsafe.Pointer
	if onTex != nil || cfg.PreviewTexture != nil {
		var fcb C.ottr_frame_cb
		if cfg.PreviewTexture == nil {
			fcb = (C.ottr_frame_cb)(C.goWGCFrame)
		}
		stream = C.ottr_wgc_open_shared(id, boolInt(cfg.Cursor), C.int(cfg.FPS),
			C.uintptr_t(d3dDevice), (C.ottr_tex_cb)(C.goWGCTexture), fcb,
			C.uintptr_t(st.handle), &width, &height, &code, errBuf, 256)
	} else {
		stream = C.ottr_wgc_open(id, boolInt(cfg.Cursor), C.int(cfg.FPS), (C.ottr_frame_cb)(C.goWGCFrame),
			C.uintptr_t(st.handle), &width, &height, &code, errBuf, 256)
	}
	if stream == nil {
		st.handle.Delete()
		return nil, classifyWithCode(C.GoString(errBuf), int(code))
	}
	st.mu.Lock()
	st.stream = stream
	st.mu.Unlock()
	st.startWatch()
	return st, nil
}

func (b *windowsBackend) Close() error { return nil }

// wgcStream is one open WGC stream. The native callback only enqueues.
type wgcStream struct {
	queue *frameQueue
	presentedTracker
	sourceID string
	handle   cgo.Handle
	onTex    func(tex uintptr, width, height int, pts time.Duration)
	maxWidth int

	previewTex     *mygonative.Texture // GPU preview frames, nil for CPU only
	previewShared  *mygonative.SharedTexture
	previewHandle  uintptr
	previewGap     int64 // ns between preview presents, 0 every frame
	lastPreviewPts int64

	mu     sync.Mutex
	stream unsafe.Pointer
	width  int
	height int
	closed bool

	// ring is the BGRA memory a frame is read back into: reused, so that a
	// frame costs no allocation. Three, because the queue holds two while the
	// pump reads the next, and a slot is only written again after three.
	ring   [ringFrames][]byte
	ringAt int

	stopWatch chan struct{}
}

// ringFrames is how many readback buffers a stream keeps in flight: the queue
// holds two, the pump keeps the newest while it is being written, and one is
// being filled.
const ringFrames = queueFrames + 1

// frameBuffer returns the next readback buffer, sized tightly for now, and a
// later call may return the same memory again.
func (s *wgcStream) frameBuffer(width, height, stride int) []byte {
	row := width * 4
	size := row * height
	buf := s.ring[s.ringAt]
	if cap(buf) < size {
		buf = make([]byte, size)
	} else {
		buf = buf[:size]
	}
	s.ring[s.ringAt] = buf
	s.ringAt = (s.ringAt + 1) % ringFrames
	return buf
}

func (s *wgcStream) Next(ctx context.Context) (Frame, error) { return s.queue.Next(ctx) }

func (s *wgcStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	stream := s.stream
	s.mu.Unlock()

	close(s.stopWatch)
	// Closing the native stream waits for a callback already in flight, so
	// the handle can go only after it returns.
	C.ottr_wgc_close(stream)
	s.handle.Delete()
	s.queue.close(nil)
	s.ring = [ringFrames][]byte{}
	return nil
}

// startWatch ends the stream when its source disappears: a closed window never
// signals that on its own, and the recorder must not hang on a dead source.
func (s *wgcStream) startWatch() {
	s.stopWatch = make(chan struct{})
	source := C.CString(s.sourceID)
	go func() {
		defer C.free(unsafe.Pointer(source))
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopWatch:
				return
			case <-ticker.C:
				if C.ottr_wgc_alive(source) == 0 {
					s.queue.close(fmt.Errorf("%w: %s", ErrSourceGone, s.sourceID))
					return
				}
			}
		}
	}()
}

//export goWGCTexture
func goWGCTexture(handle C.uintptr_t, tex unsafe.Pointer, width, height C.int, pts C.longlong) {
	st, ok := cgo.Handle(handle).Value().(*wgcStream)
	if !ok || tex == nil {
		return
	}
	w, h := int(width), int(height)
	if w <= 0 || h <= 0 {
		return
	}
	if st.previewTex != nil {
		if st.previewGap <= 0 || st.lastPreviewPts == 0 || int64(pts)-st.lastPreviewPts >= st.previewGap {
			st.mu.Lock()
			streamPtr := st.stream
			st.mu.Unlock()
			var sharedHandle C.uintptr_t
			var ow, oh C.int
			if streamPtr != nil && C.ottr_wgc_share_preview(streamPtr, tex, C.int(w), C.int(h), &sharedHandle, &ow, &oh) == 0 && sharedHandle != 0 {
				if uintptr(sharedHandle) != st.previewHandle {
					st.previewHandle = uintptr(sharedHandle)
					st.previewShared = mygonative.ShareTexture(uintptr(sharedHandle))
				}
				if st.previewShared != nil {
					st.markPresented()
					st.previewTex.PresentDXGI(st.previewShared, int(ow), int(oh), nil)
					st.lastPreviewPts = int64(pts)
				}
			}
		}
	}
	if st.onTex == nil {
		return
	}
	st.onTex(uintptr(tex), w, h, time.Duration(pts))
}

//export goWGCFrame
func goWGCFrame(handle C.uintptr_t, data unsafe.Pointer, width, height, stride C.int, pts C.longlong) {
	st, ok := cgo.Handle(handle).Value().(*wgcStream)
	if !ok {
		return
	}
	w, h, row := int(width), int(height), int(stride)
	if w <= 0 || h <= 0 {
		return
	}
	// Read straight into reused memory: what used to be two allocations per
	// frame (C.GoBytes, then a tight copy) is now one copy into a ring slot.
	// Preview-capped streams downscale directly out of the mapped staging
	// buffer so 3K/4K displays hold ~7 MB instead of ~78 MB on the Go heap.
	src := unsafe.Slice((*byte)(data), row*h)
	if st.maxWidth > 0 && w > st.maxWidth {
		dw := st.maxWidth
		dh := max(1, h*dw/w)
		dst := st.frameBuffer(dw, dh, dw*4)
		shrinkBGRAToBGRA(dst, dw, dh, src, w, h, row)
		st.queue.push(Frame{
			Data:   dst,
			Width:  dw,
			Height: dh,
			PTS:    time.Duration(pts),
		})
		return
	}
	dst := st.frameBuffer(w, h, row)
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

//export goWGCList
func goWGCList(handle C.uintptr_t, id, kind, name *C.char, width, height C.int) {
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

// classifyWithCode turns the bridge's error code into the shared error kind.
func classifyWithCode(msg string, code int) error {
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

func boolInt(v bool) C.int {
	if v {
		return 1
	}
	return 0
}
