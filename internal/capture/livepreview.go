package capture

import (
	"context"
	"errors"
	"image"
	"math"
	"sync"
	"time"
)

// previewFPS is how often the preview refreshes its picture. 960 pixels fits
// the desktop preview pane crisply while cutting per-frame pixel work and
// buffer memory by ~2.8x compared to 1600.
const (
	previewFPS   = 5
	previewWidth = 960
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
	defer pv.close()
	stream, err := p.backend.Open(ctx, StreamConfig{SourceID: sourceID, FPS: previewFPS, Cursor: false})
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

// tap is one source pixel of a destination pixel and its share of it.
type tap struct {
	at    int
	share float32
}

// taps lists, for each of m destination pixels, the n source pixels it covers
// and how much of each, a partly covered one at either end included.
func taps(n, m int) [][]tap {
	out := make([][]tap, m)
	scale := float64(n) / float64(m)
	for d := range out {
		s0, s1 := float64(d)*scale, float64(d+1)*scale
		for i := int(s0); i < n && float64(i) < s1; i++ {
			if w := math.Min(s1, float64(i+1)) - math.Max(s0, float64(i)); w > 0 {
				out[d] = append(out[d], tap{i, float32(w / scale)})
			}
		}
	}
	return out
}

// shrinkBGRA averages the BGRA frame into dst, smaller, as RGBA, a row of dst
// at a time.
func shrinkBGRA(dst *image.RGBA, f Frame) {
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	// Fast zero-alloc integer box-filter path when source is an exact multiple
	// of dst (e.g. 4K 3840x2160 -> 960x540 is 4x4; 1080p -> 960x540 is 2x2).
	if dw > 0 && dh > 0 && f.Width%dw == 0 && f.Height%dh == 0 {
		sx, sy := f.Width/dw, f.Height/dh
		area := uint32(sx * sy)
		half := area / 2
		srcStride := f.Width * 4
		for y := 0; y < dh; y++ {
			out := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
			y0 := y * sy
			for x := 0; x < dw; x++ {
				var b, g, r, a uint32
				x0 := x * sx * 4
				for dy := 0; dy < sy; dy++ {
					row := f.Data[(y0+dy)*srcStride+x0:]
					for dx := 0; dx < sx; dx++ {
						p := row[dx*4:]
						b += uint32(p[0])
						g += uint32(p[1])
						r += uint32(p[2])
						a += uint32(p[3])
					}
				}
				k := x * 4
				out[k] = uint8((r + half) / area)
				out[k+1] = uint8((g + half) / area)
				out[k+2] = uint8((b + half) / area)
				out[k+3] = uint8((a + half) / area)
			}
		}
		return
	}
	xs, ys := taps(f.Width, dw), taps(f.Height, dh)
	acc := make([]float32, dw*4)
	for y, rows := range ys {
		clear(acc)
		for _, ty := range rows {
			src := f.Data[ty.at*f.Width*4:]
			for x, cols := range xs {
				var b, g, r, a float32
				for _, tx := range cols {
					p := src[tx.at*4 : tx.at*4+4]
					b += float32(p[0]) * tx.share
					g += float32(p[1]) * tx.share
					r += float32(p[2]) * tx.share
					a += float32(p[3]) * tx.share
				}
				k := x * 4
				acc[k] += r * ty.share
				acc[k+1] += g * ty.share
				acc[k+2] += b * ty.share
				acc[k+3] += a * ty.share
			}
		}
		out := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
		for k, v := range acc {
			out[k] = uint8(min(255, v+0.5))
		}
	}
}
