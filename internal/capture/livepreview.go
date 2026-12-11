package capture

import (
	"context"
	"errors"
	"image"
	"strings"
	"sync"
	"time"

	"ottr/internal/sysres"
)

// previewFPS is how often the preview refreshes its picture. 1440 pixels keeps
// text sharp in the desktop preview pane while keeping RGBA & GPU staging
// memory well below full 1080p/4K buffers.
const (
	previewFPS   = 5
	previewWidth = 1440
)

// preview keeps the newest raw frame of a capture and scales a picture from it at
// a steady rate, so that capture, the window and the encoder never wait for
// each other: a source that changes faster than the preview only makes the
// preview skip frames.
type preview struct {
	mu     sync.Mutex
	raw    Frame       // the newest frame, nil before the first
	img    *image.RGBA // the newest picture, scaled; never changed once set
	err    error
	closed bool
	stop   chan struct{}
	fresh  chan struct{}      // one wake-up for the encoder, coalesced
	cancel context.CancelFunc // ends the stream feeding it, when there is one
}

func newPreview() *preview {
	p := &preview{stop: make(chan struct{}), fresh: make(chan struct{}, 1)}
	go p.encodeLoop()
	return p
}

// offer takes a frame and wakes the encoder; a frame it replaces is dropped.
func (p *preview) offer(f Frame) {
	p.mu.Lock()
	if !p.closed {
		p.raw = f
	}
	p.mu.Unlock()
	select {
	case p.fresh <- struct{}{}:
	default:
	}
}

// encodeLoop is the only encoder of a preview. The first frame is encoded at
// once and the rest at most previewFPS times a second, so a window opens on a
// picture instead of waiting for the next tick and a busy source costs what a
// quiet one does.
func (p *preview) encodeLoop() {
	interval := time.Second / previewFPS
	var last time.Time
	// Ping-pong two RGBA buffers so the UI can read the previous frame while
	// the next one is scaled into the other slot, eliminating per-frame heap
	// churn while keeping pointer-inequality change detection in grabPreview.
	var bufs [2]*image.RGBA
	defer func() {
		bufs[0], bufs[1] = nil, nil
	}()
	slot := 0
	for {
		select {
		case <-p.stop:
			return
		case <-p.fresh:
		}
		if wait := interval - time.Since(last); wait > 0 {
			select {
			case <-p.stop:
				return
			case <-time.After(wait):
			}
		}
		p.mu.Lock()
		f := p.raw
		p.raw = Frame{}
		p.mu.Unlock()
		if f.Data == nil {
			continue
		}
		last = time.Now()
		img := scaleFrameInto(bufs[slot], f, previewWidth)
		bufs[slot] = img
		slot ^= 1
		p.mu.Lock()
		if !p.closed {
			p.img = img
		}
		p.mu.Unlock()
	}
}

// Frame returns the newest JPEG, or nil before the first one.
func (p *preview) Frame() *image.RGBA {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.img
}

func (p *preview) close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.raw = Frame{}
	p.img = nil
	cancel := p.cancel
	p.mu.Unlock()
	if cancel != nil {
		cancel() // closing the stream is what lets its goroutine return
	}
	close(p.stop)
}

// own makes the preview cancel ctx and its stream when it closes.
func (p *preview) own(cancel context.CancelFunc) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		cancel()
		return
	}
	p.cancel = cancel
	p.mu.Unlock()
}

// previewer holds the stream behind a preview, and swaps it when the source
// changes. It is the idle picture, shown before a recording starts.
type Previewer struct {
	backend Backend

	mu      sync.Mutex
	source  string
	cancel  context.CancelFunc
	preview *preview
	err     error
}

// NewPreviewer creates a previewer over one capture backend. Nothing runs
// until Show.
func NewPreviewer(backend Backend) *Previewer {
	return &Previewer{backend: backend}
}

// Show draws the source given from now on, in the background: the caller gets
// the picture from Frame once a frame arrives.
func (p *Previewer) Show(sourceID string) {
	p.mu.Lock()
	if p.source == sourceID && p.cancel != nil {
		p.mu.Unlock()
		return
	}
	p.stopLocked()
	p.source = sourceID
	ctx, cancel := context.WithCancel(context.Background())
	pv := newPreview()
	p.cancel, p.preview, p.err = cancel, pv, nil
	p.mu.Unlock()

	go p.run(ctx, sourceID, pv)
}

func (p *Previewer) run(ctx context.Context, sourceID string, pv *preview) {
	defer sysres.ScheduleReclaim(350 * time.Millisecond)
	defer pv.close()
	stream, err := p.backend.Open(ctx, StreamConfig{SourceID: sourceID, FPS: previewFPS, Cursor: false, MaxWidth: previewWidth})
	if err != nil {
		p.fail(sourceID, err)
		return
	}
	defer stream.Close()
	for {
		f, err := stream.Next(ctx)
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				p.fail(sourceID, err)
			}
			return
		}
		pv.offer(f)
	}
}

func (p *Previewer) fail(sourceID string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// A newer Show may have won while this one failed: keep only the newest.
	if p.source != sourceID {
		return
	}
	p.err = err
}

// Frame returns the latest picture, or nil before the first one. It is a new
// image each time and never changes, so the window can show it as it is.
func (p *Previewer) Frame() *image.RGBA {
	p.mu.Lock()
	pv := p.preview
	p.mu.Unlock()
	if pv == nil {
		return nil
	}
	return pv.Frame()
}

// Pending reports whether the preview is still starting: the window asks for
// frames until the first one lands.
func (p *Previewer) Pending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cancel != nil && p.err == nil
}

// Err reports why no picture comes, when it is not simply "not yet".
func (p *Previewer) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// Active reports whether a background preview capture stream is running.
func (p *Previewer) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cancel != nil
}

// Stop ends the preview.
func (p *Previewer) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

// CaptureSnapshot grabs a single scaled RGBA frame of sourceID for visual
// source-picker thumbnails. When the backend implements Snapshotter it uses
// the lightweight OS one-shot snapshot API first. A blank window snapshot
// may still have a picture through the recording backend.
func (p *Previewer) CaptureSnapshot(ctx context.Context, sourceID string, maxWidth int) (*image.RGBA, error) {
	if p == nil || p.backend == nil {
		return nil, errors.New("capture backend unavailable")
	}
	if maxWidth <= 0 {
		maxWidth = 320
	}
	window := strings.HasPrefix(sourceID, "window:")
	if s, ok := p.backend.(Snapshotter); ok {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		img, err := s.Snapshot(sourceID, maxWidth)
		if err != nil || !window || windowSnapshotVisible(img) {
			return img, err
		}
	}
	snapCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	stream, err := p.backend.Open(snapCtx, StreamConfig{SourceID: sourceID, FPS: 2, Cursor: false, MaxWidth: maxWidth})
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	f, err := stream.Next(snapCtx)
	if err != nil {
		return nil, err
	}
	if f.Data == nil || f.Width <= 0 || f.Height <= 0 {
		return nil, errors.New("empty snapshot frame")
	}
	img := scaleFrame(f, maxWidth)
	if window && !windowSnapshotVisible(img) {
		return nil, ErrNoFrame
	}
	return img, nil
}

func windowSnapshotVisible(img *image.RGBA) bool {
	if img == nil || img.Rect.Empty() {
		return false
	}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		i := img.PixOffset(img.Rect.Min.X, y)
		row := img.Pix[i : i+img.Rect.Dx()*4]
		for x := 0; x < len(row); x += 4 {
			if row[x+3] != 0 && row[x]|row[x+1]|row[x+2] != 0 {
				return true
			}
		}
	}
	return false
}

func (p *Previewer) stopLocked() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.preview, p.source, p.err = nil, nil, "", nil
}

// scaleFrame converts BGRA to RGBA and scales it to at most maxWidth,
// averaging the source pixels each one covers so text stays readable. It never
// enlarges: a small source is copied as it is.
//
// The preview used to copy the whole frame, scale it with x/image/draw's
// Catmull-Rom (whose scratch buffer was 81 MB a 1440p frame), write a JPEG and
// have the window decode it again, five times a second: that churn was most of
// the memory an idle window held.
func scaleFrame(f Frame, maxWidth int) *image.RGBA {
	return scaleFrameInto(nil, f, maxWidth)
}

func scaleFrameInto(dst *image.RGBA, f Frame, maxWidth int) *image.RGBA {
	if f.Width <= maxWidth {
		if dst == nil || dst.Rect.Dx() != f.Width || dst.Rect.Dy() != f.Height {
			return rgbaOf(f)
		}
		copyBGRAToRGBA(dst, f)
		return dst
	}
	dh := max(1, f.Height*maxWidth/f.Width)
	if dst == nil || dst.Rect.Dx() != maxWidth || dst.Rect.Dy() != dh {
		dst = image.NewRGBA(image.Rect(0, 0, maxWidth, dh))
	}
	shrinkBGRA(dst, f)
	return dst
}

func copyBGRAToRGBA(dst *image.RGBA, f Frame) {
	for i := 0; i+3 < len(f.Data) && i+3 < len(dst.Pix); i += 4 {
		dst.Pix[i] = f.Data[i+2]
		dst.Pix[i+1] = f.Data[i+1]
		dst.Pix[i+2] = f.Data[i]
		dst.Pix[i+3] = f.Data[i+3]
	}
}

// shrinkBGRA averages the BGRA frame into dst, smaller, as RGBA, using a
// zero-allocation integer box filter that works for any source resolution
// (including non-integer ratios such as 3120x2080 -> 960x640).
func shrinkBGRA(dst *image.RGBA, f Frame) {
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	if dw <= 0 || dh <= 0 || f.Width <= 0 || f.Height <= 0 {
		return
	}
	shrinkBGRAKernel(dst.Pix, dst.Stride, dw, dh, f.Data, f.Width*4, f.Width, f.Height, true)
}

// shrinkBGRAToBGRA downscales a strided BGRA source buffer directly into a
// tightly packed BGRA destination buffer with zero heap allocations.
func shrinkBGRAToBGRA(dst []byte, dw, dh int, src []byte, sw, sh, srcStride int) {
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return
	}
	shrinkBGRAKernel(dst, dw*4, dw, dh, src, srcStride, sw, sh, false)
}

func shrinkBGRAKernel(dst []byte, dstStride, dw, dh int, src []byte, srcStride, sw, sh int, swapRB bool) {
	for y := 0; y < dh; y++ {
		y0 := y * sh / dh
		y1 := (y + 1) * sh / dh
		if y1 <= y0 {
			y1 = min(sh, y0+1)
		}
		out := dst[y*dstStride : y*dstStride+dw*4]
		for x := 0; x < dw; x++ {
			x0 := x * sw / dw
			x1 := (x + 1) * sw / dw
			if x1 <= x0 {
				x1 = min(sw, x0+1)
			}
			var b, g, r, a uint32
			for sy := y0; sy < y1; sy++ {
				row := src[sy*srcStride:]
				for sx := x0; sx < x1; sx++ {
					p := row[sx*4:]
					b += uint32(p[0])
					g += uint32(p[1])
					r += uint32(p[2])
					a += uint32(p[3])
				}
			}
			area := uint32((y1 - y0) * (x1 - x0))
			half := area / 2
			k := x * 4
			if swapRB {
				out[k] = uint8((r + half) / area)
				out[k+1] = uint8((g + half) / area)
				out[k+2] = uint8((b + half) / area)
			} else {
				out[k] = uint8((b + half) / area)
				out[k+1] = uint8((g + half) / area)
				out[k+2] = uint8((r + half) / area)
			}
			out[k+3] = uint8((a + half) / area)
		}
	}
}
