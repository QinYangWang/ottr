package capture

import (
	"context"
	"errors"
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	mygonative "github.com/egoist/mygo/native"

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
	mu      sync.Mutex
	raw     Frame       // the newest frame, nil before the first
	img     *image.RGBA // the newest picture, scaled; never changed once set
	err     error
	closed  bool
	stop    chan struct{}
	fresh   chan struct{}      // one wake-up for the encoder, coalesced
	cancel  context.CancelFunc // ends the stream feeding it, when there is one
	onFrame func()             // called after a new picture lands, nil for none
}

func newPreview(onFrame func()) *preview {
	p := &preview{stop: make(chan struct{}), fresh: make(chan struct{}, 1), onFrame: onFrame}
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
		img := scaleFrameParallel(bufs[slot], f, previewWidth)
		bufs[slot] = img
		slot ^= 1
		p.mu.Lock()
		newImage := !p.closed
		if newImage {
			p.img = img
		}
		p.mu.Unlock()
		if newImage && p.onFrame != nil {
			p.onFrame()
		}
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

// textureStreamBackend is a capture backend that can present its frames on the
// GPU in StreamConfig.PreviewTexture instead of copying them into Go memory.
type textureStreamBackend interface {
	OpenTextureStream(ctx context.Context, cfg StreamConfig) (Stream, error)
}

// textureFirstFrameTimeout bounds how long the preview waits for a GPU texture
// stream to present its first frame before falling back to CPU frames. A stream
// on an occluded or suspended window can open without ever presenting.
var textureFirstFrameTimeout = 3 * time.Second

// presentedTracker records the first time a stream presents a frame into its
// preview texture, so the UI never swaps a blank texture into the view.
type presentedTracker struct {
	shown atomic.Bool
}

func (t *presentedTracker) markPresented() { t.shown.Store(true) }

func (t *presentedTracker) PresentedFrame() bool { return t.shown.Load() }

// previewer holds the stream behind a preview, and swaps it when the source
// changes. It is the idle picture, shown before a recording starts.
type Previewer struct {
	backend Backend

	mu       sync.Mutex
	source   string
	cancel   context.CancelFunc
	preview  *preview
	texture  *mygonative.Texture // set while a texture stream is showing
	err      error
	onChange func() // called when a new picture lands or the stream fails
}

// NewPreviewer creates a previewer over one capture backend. Nothing runs
// until Show.
func NewPreviewer(backend Backend) *Previewer {
	return &Previewer{backend: backend}
}

// SetOnChange registers fn to run, off the UI thread, whenever a new picture
// lands or the stream fails: a window showing the preview can redraw on that
// instead of polling for a frame it may not get.
func (p *Previewer) SetOnChange(fn func()) {
	p.mu.Lock()
	p.onChange = fn
	p.mu.Unlock()
}

// notify runs the change callback, if one is set.
func (p *Previewer) notify() {
	p.mu.Lock()
	fn := p.onChange
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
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
	pv := newPreview(p.notify)
	p.cancel, p.preview, p.err = cancel, pv, nil
	p.mu.Unlock()

	go p.run(ctx, sourceID, pv)
}

func (p *Previewer) run(ctx context.Context, sourceID string, pv *preview) {
	defer sysres.ScheduleReclaim(350 * time.Millisecond)
	defer pv.close()
	// Prefer the GPU texture path: frames stay on the GPU and the window draws
	// them as an image, with no CPU copy, scale or bitmap upload. Backends
	// without it, or a stream that fails to open, fall back to the CPU path
	// below.
	if tb, ok := p.backend.(textureStreamBackend); ok {
		tex := mygonative.NewTexture()
		cfg := StreamConfig{SourceID: sourceID, FPS: previewFPS, PreviewTexture: tex}
		stream, err := tb.OpenTextureStream(ctx, cfg)
		if err == nil {
			if p.runTextureStream(ctx, sourceID, tex, stream) {
				return
			}
			// The texture stream never presented a frame (or ended before one
			// arrived): release it and try the CPU path below.
		}
		if ctx.Err() != nil {
			return
		}
	}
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

// runTextureStream presents into tex and returns true when the texture preview
// handled the stream's lifetime. It returns false when the stream produced no
// frame within textureFirstFrameTimeout (or ended before any frame), so the
// caller can fall back to CPU frames instead of leaving a black rectangle on
// screen. tex is only exposed to the view after its first frame is presented.
func (p *Previewer) runTextureStream(ctx context.Context, sourceID string, tex *mygonative.Texture, stream Stream) bool {
	defer tex.Clear()
	defer p.clearTextured(sourceID, tex)
	defer stream.Close()

	texCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	pf, reportsFrames := stream.(interface{ PresentedFrame() bool })
	if !reportsFrames {
		// Streams that do not report presentation keep the legacy behavior of
		// becoming visible as soon as the stream opens.
		p.setTextured(sourceID, tex)
	}

	errCh := make(chan error, 1)
	go func() {
		for {
			if _, err := stream.Next(texCtx); err != nil {
				errCh <- err
				return
			}
		}
	}()

	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(textureFirstFrameTimeout)
	defer timer.Stop()
	shown := !reportsFrames

	for {
		select {
		case <-ctx.Done():
			return true
		case err := <-errCh:
			if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				if shown {
					p.fail(sourceID, err)
					return true
				}
				return false // failed before first frame: try CPU path
			}
			return true
		case <-timer.C:
			if !shown {
				return false // no first frame: fall back to CPU path
			}
		case <-ticker.C:
			if !shown && pf.PresentedFrame() {
				shown = true
				p.setTextured(sourceID, tex)
				timer.Stop()
			}
		}
	}
}

func (p *Previewer) fail(sourceID string, err error) {
	p.mu.Lock()
	// A newer Show may have won while this one failed: keep only the newest.
	if p.source != sourceID {
		p.mu.Unlock()
		return
	}
	p.err = err
	p.mu.Unlock()
	p.notify()
}

// Texture returns the GPU texture the preview is presenting frames into, or
// nil when the preview uses the CPU path (Frame). The window draws the texture
// as an image and needs no view rebuild per frame: presenting calls the
// image's invalidate, which repaints it.
func (p *Previewer) Texture() *mygonative.Texture {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.texture
}

// setTextured records tex as the texture stream showing sourceID and asks the
// window to rebuild once so its Image switches to the texture.
func (p *Previewer) setTextured(sourceID string, tex *mygonative.Texture) {
	p.mu.Lock()
	if p.source != sourceID {
		p.mu.Unlock()
		return
	}
	p.texture = tex
	p.mu.Unlock()
	p.notify()
}

// clearTextured drops tex from the preview if it is still the one showing.
func (p *Previewer) clearTextured(sourceID string, tex *mygonative.Texture) {
	p.mu.Lock()
	if p.source == sourceID && p.texture == tex {
		p.texture = nil
	}
	p.mu.Unlock()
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

// Snapshot and stream budgets per thumbnail: a slow or stuck one-shot snapshot
// can never block the picker queue, and a stream that only emits black frames
// gives up cleanly so the card can show a neutral placeholder.
var (
	snapshotCallTimeout  = 2500 * time.Millisecond
	snapshotStreamBudget = 4000 * time.Millisecond
)

// CaptureSnapshot grabs a single scaled RGBA frame of sourceID for visual
// source-picker thumbnails. It prefers the lightweight OS Snapshotter API, and
// falls back to a short-lived video stream whenever the one-shot snapshot
// errors, times out, or comes back fully transparent or solid black. Stream
// fallback keeps reading past initial black frames until a real picture lands
// or the budget expires.
func (p *Previewer) CaptureSnapshot(ctx context.Context, sourceID string, maxWidth int) (*image.RGBA, error) {
	if p == nil || p.backend == nil {
		return nil, errors.New("capture backend unavailable")
	}
	if maxWidth <= 0 {
		maxWidth = 320
	}
	if s, ok := p.backend.(Snapshotter); ok {
		snapCtx, cancel := context.WithTimeout(ctx, snapshotCallTimeout)
		img, err := callSnapshot(snapCtx, s, sourceID, maxWidth)
		cancel()
		if err == nil && isUsableSnapshot(img) {
			return img, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}

	snapCtx, cancel := context.WithTimeout(ctx, snapshotStreamBudget)
	defer cancel()
	stream, err := p.backend.Open(snapCtx, StreamConfig{SourceID: sourceID, FPS: 5, Cursor: false, MaxWidth: maxWidth})
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	var lastErr error
	for snapCtx.Err() == nil {
		f, err := stream.Next(snapCtx)
		if err != nil {
			if snapCtx.Err() != nil && lastErr != nil {
				return nil, lastErr
			}
			return nil, err
		}
		if f.Data == nil || f.Width <= 0 || f.Height <= 0 {
			lastErr = errors.New("empty snapshot frame")
			continue
		}
		img := scaleFrame(f, maxWidth)
		if isUsableSnapshot(img) {
			return img, nil
		}
		lastErr = errors.New("snapshot frame is blank")
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, snapCtx.Err()
}

func callSnapshot(ctx context.Context, s Snapshotter, sourceID string, maxWidth int) (*image.RGBA, error) {
	type result struct {
		img *image.RGBA
		err error
	}
	ch := make(chan result, 1)
	go func() {
		img, err := s.Snapshot(sourceID, maxWidth)
		ch <- result{img: img, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.img, r.err
	}
}

// isUsableSnapshot reports whether img has real visible content: rejects images
// that are (nearly) fully transparent or solid pure black, while allowing dark
// themed windows (#1e1e1e and above) and ordinary small dialogs.
func isUsableSnapshot(img *image.RGBA) bool {
	if img == nil || img.Rect.Dx() <= 0 || img.Rect.Dy() <= 0 {
		return false
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	// Cap the number of sampled pixels so very large images stay cheap.
	step := 1
	if w*h > 65536 {
		step = int(math.Sqrt(float64(w*h)/65536)) + 1
	}
	var total, transparent, black int
	for y := 0; y < h; y += step {
		row := y * img.Stride
		for x := 0; x < w; x += step {
			i := row + x*4
			r, g, b, a := img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]
			total++
			if a < 16 {
				transparent++
				continue
			}
			if r <= 4 && g <= 4 && b <= 4 {
				black++
			}
		}
	}
	if total == 0 {
		return false
	}
	if transparent*100 >= total*99 {
		return false
	}
	return black*1000 < total*995
}

func (p *Previewer) stopLocked() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.preview, p.source, p.texture, p.err = nil, nil, "", nil, nil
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

// scaleFrameParallel is scaleFrameInto splitting the rows across the cores:
// the preview scales a whole display frame every time one arrives, and on a
// 4K screen the box filter in one goroutine is a long slice of a core.
func scaleFrameParallel(dst *image.RGBA, f Frame, maxWidth int) *image.RGBA {
	if f.Width <= maxWidth || f.Height <= 0 {
		return scaleFrameInto(dst, f, maxWidth)
	}
	dh := max(1, f.Height*maxWidth/f.Width)
	if dst == nil || dst.Rect.Dx() != maxWidth || dst.Rect.Dy() != dh {
		dst = image.NewRGBA(image.Rect(0, 0, maxWidth, dh))
	}
	workers := min(max(runtime.GOMAXPROCS(0), 1), 8)
	if workers < 2 || dh < 64 {
		shrinkBGRA(dst, f)
		return dst
	}
	var wg sync.WaitGroup
	band := (dh + workers - 1) / workers
	for y0 := 0; y0 < dh; y0 += band {
		y1 := min(y0+band, dh)
		wg.Add(1)
		go func(y0, y1 int) {
			defer wg.Done()
			shrinkBGRARows(dst.Pix, dst.Stride, dst.Rect.Dx(), dh, y0, y1, f.Data, f.Width*4, f.Width, f.Height, true)
		}(y0, y1)
	}
	wg.Wait()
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
	shrinkBGRARows(dst, dstStride, dw, dh, 0, dh, src, srcStride, sw, sh, swapRB)
}

// shrinkBGRARows is rows [row0, row1) of shrinkBGRAKernel: the rows of a dh
// tall destination picture.
func shrinkBGRARows(dst []byte, dstStride, dw, dh, row0, row1 int, src []byte, srcStride, sw, sh int, swapRB bool) {
	for y := row0; y < row1; y++ {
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
