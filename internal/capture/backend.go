package capture

import (
	"context"
	"errors"
	"image"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	mygonative "github.com/egoist/mygo/native"
	"github.com/egoist/mygo/plugins/permissionflow"
	"golang.org/x/image/draw"
)

// Source is a recordable screen, display or window. ID is the platform's own
// identity — a monitor or window handle — never a title or an index, so that
// the source a user chose is the one captured.
type Source struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // screen | display | window
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"` // size, when the platform knows it
}

// OrderSources returns sources with displays in their native order and windows
// sorted by name and ID. The OS returns windows in Z-order, which changes every
// time the user clicks a window: without this the picker cards reshuffle under
// the pointer and trigger source refreshes.
func OrderSources(sources []Source) []Source {
	if len(sources) < 2 {
		return sources
	}
	out := make([]Source, 0, len(sources))
	var wins []Source
	for _, s := range sources {
		if s.Kind == "window" {
			wins = append(wins, s)
		} else {
			out = append(out, s)
		}
	}
	sort.SliceStable(wins, func(i, j int) bool {
		li, lj := strings.ToLower(wins[i].Name), strings.ToLower(wins[j].Name)
		if li != lj {
			return li < lj
		}
		if wins[i].Name != wins[j].Name {
			return wins[i].Name < wins[j].Name
		}
		return wins[i].ID < wins[j].ID
	})
	return append(out, wins...)
}

// Frame is one captured image: tightly packed BGRA8888, physical pixels, and
// the platform's monotonic timestamp.
type Frame struct {
	Data          []byte
	Width, Height int
	PTS           time.Duration
}

// StreamConfig asks for a live stream of one source.
type StreamConfig struct {
	SourceID string
	FPS      int  // the rate the caller wants; the platform may deliver on change
	Cursor   bool // draw the pointer into the frame
	// MaxWidth, when > 0, lets the capture backend downscale CPU readback
	// frames before copying them into Go memory (GPU zero-copy handoff keeps
	// full native resolution).
	MaxWidth int
	// PreviewTexture, when set, asks the stream to present its frames into
	// this MyGo GPU texture instead of a CPU picture: macOS presents the
	// ScreenCaptureKit CVPixelBuffer's IOSurface, Windows copies the frame on
	// the D3D11 device into an NT shared texture. The window draws the texture
	// as an image on the GPU with no copy through the CPU; no CPU frames are
	// queued for the preview unless a caller also reads Next.
	PreviewTexture *mygonative.Texture
}

// Stream is a live capture. Next returns io.EOF on a normal end.
type Stream interface {
	Next(context.Context) (Frame, error)
	Close() error // idempotent; no callback runs once it returns
}

// Backend is the platform's capture API: what can be captured and the live
// streams of it. One instance serves every product of the process.
type Backend interface {
	Sources(context.Context) ([]Source, error)
	Open(context.Context, StreamConfig) (Stream, error)
	Close() error
}

// Snapshotter is an optional Backend capability that grabs a single scaled
// thumbnail of a display or window using lightweight OS snapshot APIs (GDI /
// SCScreenshotManager) without creating a video capture stream or GPU device.
type Snapshotter interface {
	Snapshot(sourceID string, maxWidth int) (*image.RGBA, error)
}

// The ways capture fails, for the window to explain. Errors keep their cause
// and wrap one of these.
var (
	ErrPermission  = errors.New("screen recording is not permitted")
	ErrCancelled   = errors.New("the source selection was cancelled")
	ErrSourceGone  = errors.New("the source is gone")
	ErrUnsupported = errors.New("this system cannot be captured")
	ErrEncoder     = errors.New("no encoder is available")
	ErrNoFrame     = errors.New("the source sent no frame")
)

// queueFrames is what one stream hands its consumer: at most two frames, the
// oldest dropped when the consumer is behind, so a slow reader never grows
// memory and never blocks the native callback thread.
const queueFrames = 2

// frameQueue is the bounded handoff between the platform's callback thread and
// the consumer. The newest frames win.
type frameQueue struct {
	mu     sync.Mutex
	frames []Frame
	err    error
	notify chan struct{} // one wake-up, coalesced
	done   chan struct{}
	once   sync.Once
}

func newFrameQueue() *frameQueue {
	return &frameQueue{notify: make(chan struct{}, 1), done: make(chan struct{})}
}

// push offers a frame and never waits.
func (q *frameQueue) push(f Frame) {
	q.mu.Lock()
	if q.err != nil {
		q.mu.Unlock()
		return
	}
	if len(q.frames) == queueFrames {
		q.frames = q.frames[1:]
	}
	q.frames = append(q.frames, f)
	q.mu.Unlock()
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// Next returns the oldest queued frame, waiting for one while none is there.
func (q *frameQueue) Next(ctx context.Context) (Frame, error) {
	for {
		q.mu.Lock()
		if len(q.frames) > 0 {
			f := q.frames[0]
			q.frames = q.frames[1:]
			q.mu.Unlock()
			return f, nil
		}
		err := q.err
		q.mu.Unlock()
		if err != nil {
			return Frame{}, err
		}
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case <-q.notify:
		case <-q.done:
		}
	}
}

// close ends the queue with err, io.EOF for a normal end.
func (q *frameQueue) close(err error) {
	if err == nil {
		err = io.EOF
	}
	q.once.Do(func() {
		q.mu.Lock()
		q.err = err
		q.mu.Unlock()
		close(q.done)
	})
}

// rgbaOf turns a tightly packed BGRA frame into the RGBA image Go draws and
// encodes. Alpha stays as the source delivered it.
func rgbaOf(f Frame) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
	for y := 0; y < f.Height; y++ {
		src := f.Data[y*f.Width*4:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < f.Width; x++ {
			dst[4*x+0] = src[4*x+2]
			dst[4*x+1] = src[4*x+1]
			dst[4*x+2] = src[4*x+0]
			dst[4*x+3] = src[4*x+3]
		}
	}
	return img
}

// evenSize is width and height as H.264 accepts them: the canvas the encoder
// gets never has an odd side, and a resized source is fitted into it rather
// than changing the codec's configuration mid-file.
func evenSize(width, height int) (int, int) {
	if width < 2 || height < 2 {
		return 2, 2
	}
	return width &^ 1, height &^ 1
}

// canvas fits captured frames into the size a recording was started at, reusing
// two buffers: one may still be in the pump while the next frame is written, and
// a 4K frame copied twice per frame is what made a recording's memory look like
// a leak. src, when set, is where the letterboxed image is drawn.
type canvas struct {
	width, height int
	ring          [2][]byte
	at            int
	src           *image.RGBA
}

func newCanvas(width, height int) *canvas {
	return &canvas{width: width, height: height}
}

// fit is the frame in the canvas: copied when it already matches, else scaled to
// fit and letterboxed, so that its aspect never changes.
func (c *canvas) fit(f Frame) []byte {
	if f.Width == c.width && f.Height == c.height {
		return f.Data
	}
	out := c.ring[c.at]
	size := c.width * c.height * 4
	if cap(out) < size {
		out = make([]byte, size)
		c.ring[c.at] = out
	}
	out = out[:size]
	c.at = (c.at + 1) % len(c.ring)

	if c.src == nil {
		c.src = image.NewRGBA(image.Rect(0, 0, c.width, c.height))
	}
	src := rgbaOf(f)
	w, h := c.width, c.height
	if f.Width*c.height > c.width*f.Height {
		h = f.Height * c.width / f.Width
	} else {
		w = f.Width * c.height / f.Height
	}
	dst := image.Rect((c.width-w)/2, (c.height-h)/2, (c.width+w)/2, (c.height+h)/2)
	draw.ApproxBiLinear.Scale(c.src, dst, src, src.Bounds(), draw.Src, nil)
	for y := 0; y < c.height; y++ {
		row := c.src.Pix[y*c.src.Stride:]
		for x := 0; x < c.width; x++ {
			out[4*(y*c.width+x)+0] = row[4*x+2]
			out[4*(y*c.width+x)+1] = row[4*x+1]
			out[4*(y*c.width+x)+2] = row[4*x+0]
			out[4*(y*c.width+x)+3] = 0xff
		}
	}
	return out
}

// NewBackend returns the backend of the platform this binary runs on.
func NewBackend() Backend { return newBackend() }

// ScreenAccessor is an optional Backend capability for platforms that gate
// capture behind a user permission (macOS Screen Recording / TCC).
type ScreenAccessor interface {
	// ScreenAccess reports whether capture is allowed, without prompting.
	ScreenAccess() bool
	// RequestScreenAccess shows the system prompt the first time and lists
	// the app in System Settings; a grant there applies after a relaunch.
	RequestScreenAccess() bool
}

type DeviceAccessor interface {
	DeviceAccess(permissionflow.Permission) permissionflow.Status
	RequestDeviceAccess(permissionflow.Permission) error
}
