package capture

import (
	"context"
	"image"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

func solidRGBA(w, h int, r, g, b, a byte) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+0] = r
		img.Pix[i+1] = g
		img.Pix[i+2] = b
		img.Pix[i+3] = a
	}
	return img
}

func bgraFrame(w, h int, b, g, r byte) Frame {
	data := make([]byte, w*h*4)
	for i := 0; i < len(data); i += 4 {
		data[i+0], data[i+1], data[i+2], data[i+3] = b, g, r, 255
	}
	return Frame{Data: data, Width: w, Height: h}
}

func TestIsUsableSnapshot(t *testing.T) {
	cases := []struct {
		name string
		img  *image.RGBA
		want bool
	}{
		{"nil", nil, false},
		{"empty", image.NewRGBA(image.Rect(0, 0, 0, 10)), false},
		{"fully transparent", solidRGBA(64, 40, 0, 0, 0, 0), false},
		{"opaque pure black", solidRGBA(64, 40, 0, 0, 0, 255), false},
		{"near pure black", solidRGBA(64, 40, 2, 1, 3, 255), false},
		{"dark theme window", solidRGBA(64, 40, 30, 30, 30, 255), true},
		{"bright window", solidRGBA(64, 40, 250, 250, 250, 255), true},
	}
	// Half transparent (rounded window shadow) with real dark content inside.
	halfTrans := solidRGBA(64, 40, 30, 30, 30, 255)
	for i := 0; i < len(halfTrans.Pix); i += 8 {
		halfTrans.Pix[i+3] = 0
	}
	cases = append(cases, struct {
		name string
		img  *image.RGBA
		want bool
	}{"window with transparent margin", halfTrans, true})

	for _, tc := range cases {
		if got := isUsableSnapshot(tc.img); got != tc.want {
			t.Errorf("%s: isUsableSnapshot = %v, want %v", tc.name, got, tc.want)
		}
	}
}

type snapTestBackend struct {
	snap     func(id string, maxW int) (*image.RGBA, error)
	frames   []Frame
	openErr  error
	opened   int
	snapCall int
}

func (b *snapTestBackend) Sources(context.Context) ([]Source, error) { return nil, nil }
func (b *snapTestBackend) Close() error                              { return nil }
func (b *snapTestBackend) Snapshot(id string, maxW int) (*image.RGBA, error) {
	b.snapCall++
	if b.snap == nil {
		return nil, ErrNoFrame
	}
	return b.snap(id, maxW)
}
func (b *snapTestBackend) Open(ctx context.Context, _ StreamConfig) (Stream, error) {
	b.opened++
	if b.openErr != nil {
		return nil, b.openErr
	}
	return &snapTestStream{ctx: ctx, frames: b.frames}, nil
}

type snapTestStream struct {
	ctx    context.Context
	frames []Frame
	idx    int
}

func (s *snapTestStream) Next(ctx context.Context) (Frame, error) {
	if len(s.frames) == 0 {
		<-ctx.Done()
		return Frame{}, ctx.Err()
	}
	f := s.frames[s.idx%len(s.frames)]
	s.idx++
	select {
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	case <-time.After(2 * time.Millisecond):
		return f, nil
	}
}
func (s *snapTestStream) Close() error { return nil }

func TestCaptureSnapshotPrefersUsableOneShot(t *testing.T) {
	b := &snapTestBackend{snap: func(string, int) (*image.RGBA, error) {
		return solidRGBA(64, 40, 200, 30, 30, 255), nil
	}}
	pv := NewPreviewer(b)
	img, err := pv.CaptureSnapshot(context.Background(), "window:1", 320)
	if err != nil || !isUsableSnapshot(img) {
		t.Fatalf("got img=%v err=%v", img, err)
	}
	if b.opened != 0 {
		t.Fatalf("stream opened %d times when one-shot snapshot was usable", b.opened)
	}
}

func TestCaptureSnapshotFallsBackWhenSnapshotBlackOrErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		snap func(string, int) (*image.RGBA, error)
	}{
		{"snapshot returns black", func(string, int) (*image.RGBA, error) { return solidRGBA(64, 40, 0, 0, 0, 255), nil }},
		{"snapshot returns transparent", func(string, int) (*image.RGBA, error) { return solidRGBA(64, 40, 0, 0, 0, 0), nil }},
		{"snapshot errors", func(string, int) (*image.RGBA, error) { return nil, ErrNoFrame }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &snapTestBackend{
				snap: tc.snap,
				// Two initial black frames (normal on WGC/SCK warm-up), then real pixels.
				frames: []Frame{bgraFrame(64, 48, 0, 0, 0), bgraFrame(64, 48, 0, 0, 0), bgraFrame(64, 48, 220, 120, 40)},
			}
			pv := NewPreviewer(b)
			img, err := pv.CaptureSnapshot(context.Background(), "window:1", 64)
			if err != nil {
				t.Fatalf("stream fallback failed: %v", err)
			}
			if !isUsableSnapshot(img) || b.opened != 1 {
				t.Fatalf("expected usable image from 1 stream, opened=%d usable=%v", b.opened, isUsableSnapshot(img))
			}
		})
	}
}

func TestCaptureSnapshotTimesOutStuckSnapshotterAndBlackStream(t *testing.T) {
	oldCall, oldBudget := snapshotCallTimeout, snapshotStreamBudget
	snapshotCallTimeout, snapshotStreamBudget = 80*time.Millisecond, 250*time.Millisecond
	defer func() { snapshotCallTimeout, snapshotStreamBudget = oldCall, oldBudget }()

	// Stuck Snapshotter must not block forever: falls back to stream after timeout.
	b := &snapTestBackend{
		snap: func(string, int) (*image.RGBA, error) {
			time.Sleep(5 * time.Second)
			return nil, ErrNoFrame
		},
		frames: []Frame{bgraFrame(64, 48, 210, 30, 40)},
	}
	pv := NewPreviewer(b)
	start := time.Now()
	img, err := pv.CaptureSnapshot(context.Background(), "window:1", 64)
	if err != nil || img == nil || time.Since(start) > 1*time.Second {
		t.Fatalf("stuck snapshotter fallback took %v img=%v err=%v", time.Since(start), img, err)
	}

	// Stream that only ever emits black frames must fail rather than returning a black image.
	b2 := &snapTestBackend{
		snap:   func(string, int) (*image.RGBA, error) { return nil, ErrNoFrame },
		frames: []Frame{bgraFrame(64, 48, 0, 0, 0)},
	}
	pv2 := NewPreviewer(b2)
	start = time.Now()
	img2, err2 := pv2.CaptureSnapshot(context.Background(), "window:1", 64)
	if err2 == nil || img2 != nil {
		t.Fatalf("all-black stream returned img=%v err=%v, want error", img2, err2)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("all-black stream took too long: %v", time.Since(start))
	}
}

func TestOrderSourcesStableAcrossZOrder(t *testing.T) {
	a := []Source{
		{ID: "window:2", Kind: "window", Name: "zsh"},
		{ID: "display:2", Kind: "display", Name: "Display 2"},
		{ID: "window:3", Kind: "window", Name: "alpha"},
		{ID: "display:1", Kind: "display", Name: "Display 1"},
		{ID: "window:1", Kind: "window", Name: "Alpha"},
	}
	got := OrderSources(a)
	wantIDs := []string{"display:2", "display:1", "window:1", "window:3", "window:2"}
	for i, id := range wantIDs {
		if got[i].ID != id {
			t.Fatalf("got[%d]=%s, want %s (order: %+v)", i, got[i].ID, id, got)
		}
	}
	// Reordering input windows in Z-order must yield the exact same output.
	b := []Source{a[0], a[1], a[2], a[4], a[3]}
	got2 := OrderSources(b)
	for i := range got {
		if got[i] != got2[i] {
			t.Fatalf("Z-order reordering changed OrderSources at %d: %+v vs %+v", i, got, got2)
		}
	}
}

type gatedTextureStream struct {
	ctx       context.Context
	presentAt time.Duration // 0 = never present
	start     time.Time
	presented atomic.Bool
	closeOnce atomic.Bool
	closed    chan struct{}
}

func newGatedTextureStream(ctx context.Context, presentAt time.Duration) *gatedTextureStream {
	s := &gatedTextureStream{ctx: ctx, presentAt: presentAt, start: time.Now(), closed: make(chan struct{})}
	if presentAt > 0 {
		go func() {
			t := time.NewTimer(presentAt)
			defer t.Stop()
			select {
			case <-ctx.Done():
			case <-t.C:
				s.presented.Store(true)
			}
		}()
	}
	return s
}

func (s *gatedTextureStream) Next(ctx context.Context) (Frame, error) {
	select {
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	case <-s.closed:
		return Frame{}, io.EOF
	}
}
func (s *gatedTextureStream) Close() error {
	if s.closeOnce.CompareAndSwap(false, true) {
		close(s.closed)
	}
	return nil
}
func (s *gatedTextureStream) PresentedFrame() bool { return s.presented.Load() }

type gatedTextureBackend struct {
	*fakeBackend
	lastStream *gatedTextureStream
}

func (b *gatedTextureBackend) OpenTextureStream(ctx context.Context, _ StreamConfig) (Stream, error) {
	presentAt := b.lastStream.presentAt
	s := newGatedTextureStream(ctx, presentAt)
	b.lastStream = s
	return s, nil
}

func TestPreviewerWaitsForFirstTextureFrameAndFallsBackOnStall(t *testing.T) {
	oldTimeout := textureFirstFrameTimeout
	textureFirstFrameTimeout = 120 * time.Millisecond
	defer func() { textureFirstFrameTimeout = oldTimeout }()

	// 1. A texture stream that never presents must never show its blank texture,
	// and must fall back to CPU frames after the timeout.
	fb := &fakeBackend{frames: -1, width: 64, height: 48}
	b := &gatedTextureBackend{fakeBackend: fb, lastStream: &gatedTextureStream{presentAt: 0}}
	pv := NewPreviewer(b)
	t.Cleanup(pv.Stop)
	pv.Show("window:1")
	time.Sleep(50 * time.Millisecond)
	if pv.Texture() != nil {
		t.Fatal("exposed an uninitialized texture before its first frame")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && pv.Frame() == nil {
		time.Sleep(5 * time.Millisecond)
	}
	if pv.Frame() == nil {
		t.Fatal("stalled texture stream never fell back to CPU frames")
	}
	if pv.Texture() != nil {
		t.Fatal("texture stayed set after falling back to CPU frames")
	}

	// 2. A texture stream that presents within budget becomes visible once
	// the first frame lands.
	fb2 := &fakeBackend{frames: -1, width: 64, height: 48}
	b2 := &gatedTextureBackend{fakeBackend: fb2, lastStream: &gatedTextureStream{presentAt: 80 * time.Millisecond}}
	pv2 := NewPreviewer(b2)
	t.Cleanup(pv2.Stop)
	pv2.Show("window:1")
	time.Sleep(30 * time.Millisecond)
	if pv2.Texture() != nil {
		t.Fatal("texture exposed before first frame presented")
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && pv2.Texture() == nil {
		time.Sleep(5 * time.Millisecond)
	}
	if pv2.Texture() == nil {
		t.Fatal("texture never exposed after first frame presented")
	}
	if fb2.opened != 0 {
		t.Errorf("CPU stream opened (%d) despite working texture stream", fb2.opened)
	}
}
