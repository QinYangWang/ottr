package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"ottr/internal/capture"
	"ottr/internal/media"
)

// Options controls one self-capture recording run.
type Options struct {
	OutPath     string
	WindowMatch string
	SourceID    string
	Display     bool
	FPS         int
	Cursor      bool
	WaitTimeout time.Duration
	MaxDuration time.Duration
	StopFile    string
	ReadyFile   string
	PollEvery   time.Duration
}

// Summary describes the finished MP4 recording.
type Summary struct {
	OutPath     string         `json:"out_path"`
	Source      capture.Source `json:"source"`
	Width       int            `json:"width"`
	Height      int            `json:"height"`
	FPS         int            `json:"fps"`
	Frames      int            `json:"frames"`
	DurationSec float64        `json:"duration_sec"`
	Bytes       int64          `json:"bytes"`
	StopReason  string         `json:"stop_reason"`
}

// VideoWriter is the subset of *media.Writer needed to encode BGRA frames to MP4.
type VideoWriter interface {
	WriteVideo(bgra []byte, pts, dur time.Duration) error
	Close() (media.Info, error)
	Abort() error
}

// WriterFactory constructs a VideoWriter for an output path and config.
type WriterFactory func(path string, cfg media.WriterConfig) (VideoWriter, error)

func defaultWriterFactory(path string, cfg media.WriterConfig) (VideoWriter, error) {
	return media.NewWriter(path, cfg)
}

// SelectSource picks the requested display, source ID, or window substring.
func SelectSource(sources []capture.Source, opts Options) (capture.Source, bool) {
	if opts.SourceID != "" {
		for _, s := range sources {
			if s.ID == opts.SourceID {
				return s, true
			}
		}
		return capture.Source{}, false
	}
	if opts.Display || opts.WindowMatch == "" {
		for _, s := range sources {
			if s.Kind == "display" || s.Kind == "screen" {
				return s, true
			}
		}
		if len(sources) > 0 {
			return sources[0], true
		}
		return capture.Source{}, false
	}
	needle := strings.ToLower(strings.TrimSpace(opts.WindowMatch))
	// Prefer the largest matching window (by parsed WxH in Detail) so helper or
	// off-screen utility windows do not shadow the main application window.
	var best capture.Source
	bestArea := -1
	found := false
	for _, s := range sources {
		if s.Kind != "window" {
			continue
		}
		if strings.Contains(strings.ToLower(s.Name), needle) ||
			strings.Contains(strings.ToLower(s.Detail), needle) {
			area := parseDetailArea(s.Detail)
			if !found || area > bestArea {
				best = s
				bestArea = area
				found = true
			}
		}
	}
	if found {
		return best, true
	}
	for _, s := range sources {
		if strings.Contains(strings.ToLower(s.Name), needle) ||
			strings.Contains(strings.ToLower(s.Detail), needle) {
			return s, true
		}
	}
	return capture.Source{}, false
}

func parseDetailArea(detail string) int {
	var w, h int
	if _, err := fmt.Sscanf(strings.TrimSpace(detail), "%dx%d", &w, &h); err == nil && w > 0 && h > 0 {
		return w * h
	}
	return 0
}

// WaitForSource polls backend.Sources until the desired source appears or
// WaitTimeout / ctx expires.
func WaitForSource(ctx context.Context, backend capture.Backend, opts Options) (capture.Source, error) {
	poll := opts.PollEvery
	if poll <= 0 {
		poll = 200 * time.Millisecond
	}
	timeout := opts.WaitTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	var lastErr error
	var lastCount int
	for {
		sources, err := backend.Sources(ctx)
		if err != nil {
			lastErr = err
		} else {
			lastErr = nil
			lastCount = len(sources)
			if src, ok := SelectSource(sources, opts); ok {
				return src, nil
			}
		}
		select {
		case <-ctx.Done():
			return capture.Source{}, ctx.Err()
		case <-deadline.C:
			if lastErr != nil {
				return capture.Source{}, fmt.Errorf("source lookup failed: %w", lastErr)
			}
			return capture.Source{}, fmt.Errorf("no capture source matched (window=%q source-id=%q display=%v; %d sources available)",
				opts.WindowMatch, opts.SourceID, opts.Display, lastCount)
		case <-ticker.C:
		}
	}
}

// Record captures frames from backend and writes an H.264 MP4 via newWriter.
func Record(ctx context.Context, backend capture.Backend, newWriter WriterFactory, opts Options) (Summary, error) {
	if opts.OutPath == "" {
		return Summary{}, errors.New("out path is required")
	}
	if opts.FPS <= 0 {
		opts.FPS = 30
	}
	if opts.MaxDuration <= 0 {
		opts.MaxDuration = 10 * time.Minute
	}
	if newWriter == nil {
		newWriter = defaultWriterFactory
	}

	src, err := WaitForSource(ctx, backend, opts)
	if err != nil {
		return Summary{}, err
	}
	fmt.Fprintf(os.Stderr, "ottr-capture: selected %s (%s) %q %s\n", src.ID, src.Kind, src.Name, src.Detail)

	recCtx, cancel := context.WithTimeout(ctx, opts.MaxDuration)
	defer cancel()

	stream, err := backend.Open(recCtx, capture.StreamConfig{
		SourceID: src.ID,
		FPS:      opts.FPS,
		Cursor:   opts.Cursor,
	})
	if err != nil {
		return Summary{}, fmt.Errorf("open capture stream %q (%s): %w", src.Name, src.ID, err)
	}
	var closeStreamOnce sync.Once
	closeStream := func() {
		closeStreamOnce.Do(func() {
			_ = stream.Close()
		})
	}
	defer closeStream()

	first, err := stream.Next(recCtx)
	if err != nil {
		return Summary{}, fmt.Errorf("read first frame from %q: %w", src.Name, err)
	}
	width, height := evenSize(first.Width, first.Height)

	if err := os.MkdirAll(filepath.Dir(opts.OutPath), 0o755); err != nil {
		return Summary{}, err
	}
	writer, err := newWriter(opts.OutPath, media.WriterConfig{
		Width:   width,
		Height:  height,
		FPS:     opts.FPS,
		Bitrate: pickBitrate(width, height),
	})
	if err != nil {
		return Summary{}, fmt.Errorf("create mp4 writer: %w", err)
	}

	fitter := newFrameFitter(width, height)
	frameDur := time.Second / time.Duration(opts.FPS)
	startWall := time.Now()

	lastBuf := append([]byte(nil), fitter.fit(first)...)
	if err := writer.WriteVideo(lastBuf, 0, frameDur); err != nil {
		_ = writer.Abort()
		return Summary{}, fmt.Errorf("write first frame: %w", err)
	}
	frames := 1
	lastPTS := time.Duration(0)

	if opts.ReadyFile != "" {
		_ = os.MkdirAll(filepath.Dir(opts.ReadyFile), 0o755)
		readyMeta, _ := json.Marshal(map[string]any{
			"started_at": startWall.UTC().Format(time.RFC3339Nano),
			"source":     src,
			"width":      width,
			"height":     height,
		})
		_ = os.WriteFile(opts.ReadyFile, readyMeta, 0o644)
	}

	type frameResult struct {
		frame capture.Frame
		err   error
	}
	ch := make(chan frameResult, 2)
	go func() {
		defer close(ch)
		for {
			f, ferr := stream.Next(recCtx)
			select {
			case ch <- frameResult{frame: f, err: ferr}:
			case <-recCtx.Done():
				return
			}
			if ferr != nil {
				return
			}
		}
	}()

	poll := opts.PollEvery
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}
	stopTicker := time.NewTicker(poll)
	defer stopTicker.Stop()

	keepalive := time.NewTicker(500 * time.Millisecond)
	defer keepalive.Stop()

	stopReason := "eof"
	var writeErr error

loop:
	for {
		select {
		case res, ok := <-ch:
			if !ok {
				stopReason = "eof"
				break loop
			}
			if res.err != nil {
				if errors.Is(res.err, io.EOF) || errors.Is(res.err, context.Canceled) || errors.Is(res.err, context.DeadlineExceeded) {
					if errors.Is(res.err, context.DeadlineExceeded) {
						stopReason = "max_duration"
					} else if errors.Is(res.err, io.EOF) {
						stopReason = "source_closed"
					} else {
						stopReason = "canceled"
					}
					break loop
				}
				writeErr = res.err
				break loop
			}
			pts := nextPTS(startWall, lastPTS)
			fitted := fitter.fit(res.frame)
			if len(lastBuf) != len(fitted) {
				lastBuf = make([]byte, len(fitted))
			}
			copy(lastBuf, fitted)
			if err := writer.WriteVideo(lastBuf, pts, frameDur); err != nil {
				writeErr = err
				break loop
			}
			lastPTS = pts
			frames++

		case <-keepalive.C:
			pts := nextPTS(startWall, lastPTS)
			if err := writer.WriteVideo(lastBuf, pts, frameDur); err != nil {
				writeErr = err
				break loop
			}
			lastPTS = pts
			frames++

		case <-stopTicker.C:
			if opts.StopFile != "" {
				if _, err := os.Stat(opts.StopFile); err == nil {
					stopReason = "stop_file"
					break loop
				}
			}

		case <-recCtx.Done():
			if errors.Is(recCtx.Err(), context.DeadlineExceeded) {
				stopReason = "max_duration"
			} else {
				stopReason = "signal"
			}
			break loop
		}
	}

	cancel()
	closeStream()

	if writeErr != nil {
		_ = writer.Abort()
		return Summary{}, writeErr
	}

	// Emit one final trailing frame at current wall time so the closing state
	// is visible at the tail of the MP4.
	if endPTS := nextPTS(startWall, lastPTS); endPTS > lastPTS {
		if err := writer.WriteVideo(lastBuf, endPTS, frameDur); err == nil {
			lastPTS = endPTS
			frames++
		}
	}

	if _, err := writer.Close(); err != nil {
		return Summary{}, fmt.Errorf("finalize mp4: %w", err)
	}

	var size int64
	if info, err := os.Stat(opts.OutPath); err == nil {
		size = info.Size()
	}

	return Summary{
		OutPath:     opts.OutPath,
		Source:      src,
		Width:       width,
		Height:      height,
		FPS:         opts.FPS,
		Frames:      frames,
		DurationSec: time.Since(startWall).Seconds(),
		Bytes:       size,
		StopReason:  stopReason,
	}, nil
}

func nextPTS(start time.Time, prev time.Duration) time.Duration {
	pts := time.Since(start)
	if pts <= prev {
		pts = prev + time.Millisecond
	}
	return pts
}

func evenSize(w, h int) (int, int) {
	if w < 2 {
		w = 2
	}
	if h < 2 {
		h = 2
	}
	return w &^ 1, h &^ 1
}

func pickBitrate(w, h int) int {
	br := w * h * 3
	if br < 2_000_000 {
		return 2_000_000
	}
	if br > 12_000_000 {
		return 12_000_000
	}
	return br
}

type frameFitter struct {
	width, height int
	out           []byte
	dstRGBA       *image.RGBA
}

func newFrameFitter(w, h int) *frameFitter {
	return &frameFitter{width: w, height: h}
}

func (f *frameFitter) fit(frame capture.Frame) []byte {
	need := f.width * f.height * 4
	if frame.Width == f.width && frame.Height == f.height && len(frame.Data) >= need {
		return frame.Data[:need]
	}
	if cap(f.out) < need {
		f.out = make([]byte, need)
	}
	f.out = f.out[:need]
	clear(f.out)

	if frame.Width <= 0 || frame.Height <= 0 || len(frame.Data) < frame.Width*frame.Height*4 {
		return f.out
	}

	if f.dstRGBA == nil {
		f.dstRGBA = image.NewRGBA(image.Rect(0, 0, f.width, f.height))
	}
	clear(f.dstRGBA.Pix)

	src := image.NewRGBA(image.Rect(0, 0, frame.Width, frame.Height))
	for y := 0; y < frame.Height; y++ {
		srow := frame.Data[y*frame.Width*4:]
		drow := src.Pix[y*src.Stride:]
		for x := 0; x < frame.Width; x++ {
			drow[4*x+0] = srow[4*x+2]
			drow[4*x+1] = srow[4*x+1]
			drow[4*x+2] = srow[4*x+0]
			drow[4*x+3] = 0xff
		}
	}

	tw, th := f.width, f.height
	if frame.Width*f.height > f.width*frame.Height {
		th = frame.Height * f.width / frame.Width
	} else {
		tw = frame.Width * f.height / frame.Height
	}
	if tw < 1 {
		tw = 1
	}
	if th < 1 {
		th = 1
	}
	dstRect := image.Rect((f.width-tw)/2, (f.height-th)/2, (f.width+tw)/2, (f.height+th)/2)
	draw.ApproxBiLinear.Scale(f.dstRGBA, dstRect, src, src.Bounds(), draw.Src, nil)

	for y := 0; y < f.height; y++ {
		srow := f.dstRGBA.Pix[y*f.dstRGBA.Stride:]
		drow := f.out[y*f.width*4:]
		for x := 0; x < f.width; x++ {
			drow[4*x+0] = srow[4*x+2]
			drow[4*x+1] = srow[4*x+1]
			drow[4*x+2] = srow[4*x+0]
			drow[4*x+3] = 0xff
		}
	}
	return f.out
}
