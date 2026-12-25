package media

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fillBGRA paints simple colour bars that move with the frame number, so the
// encoder has something to work on and each picture differs.
func fillBGRA(dst []byte, width, height, frame int) {
	for y := 0; y < height; y++ {
		row := dst[y*width*4:]
		for x := 0; x < width; x++ {
			bar := (x*8/width + frame) % 8
			row[x*4+0] = byte(32 * bar)
			row[x*4+1] = byte(32 * (7 - bar))
			row[x*4+2] = byte(16 * ((y * 8 / height) + bar%3))
			row[x*4+3] = 255
		}
	}
}

// record writes a short clip through the system's encoder and this package's
// muxer, and returns the file it made.
func record(t *testing.T, cfg WriterConfig, frames int) (string, Info) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mp4")
	w, err := NewWriter(path, cfg)
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, cfg.Width*cfg.Height*4)
	for i := 0; i < frames; i++ {
		fillBGRA(bgra, cfg.Width, cfg.Height, i)
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/time.Duration(cfg.FPS), time.Second/time.Duration(cfg.FPS)); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	return path, info
}

// One second of pictures goes in without FFmpeg and comes out as a fragmented
// file that a parser can read back: one fragment, pictures in order, a length.
func TestWriterEncodesAndMuxes(t *testing.T) {
	path, info := record(t, WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 1000000}, 30)
	if info.Width != 320 || info.Height != 240 {
		t.Fatalf("info size = %dx%d", info.Width, info.Height)
	}
	if !info.HasVideo || info.HasAudio {
		t.Fatalf("tracks = video %v audio %v", info.HasVideo, info.HasAudio)
	}
	if info.DurationMs < 900 || info.DurationMs > 1100 {
		t.Fatalf("duration = %dms, want about 1000", info.DurationMs)
	}
	if st, err := os.Stat(path); err != nil || st.Size() < 4096 {
		t.Fatalf("the file is %v bytes (%v)", st, err)
	}

	f := decode(t, path)
	var pictures int
	var keyframes int
	for _, segment := range fragmentsOf(f) {
		trun := segment.Moof.Trafs[0].Trun
		pictures += int(trun.SampleCount())
		for _, sample := range trun.GetSamples() {
			if sample.IsSync() {
				keyframes++
			}
		}
	}
	if pictures < 30 {
		t.Fatalf("the file holds %d pictures, want at least 30", pictures)
	}
	if keyframes == 0 {
		t.Fatal("no picture in the file can start playback")
	}
	if f.Init.Moov.Traks[0].Mdia.Minf.Stbl.Stsd.AvcX == nil {
		t.Fatal("the picture track has no avcC: nothing can decode it")
	}
}

// Sound encoded from real PCM lands in the same file, as its own track.
func TestWriterEncodesSound(t *testing.T) {
	cfg := WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 1000000, Audio: true, AudioBitrate: 128000}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	w, err := NewWriter(path, cfg)
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, cfg.Width*cfg.Height*4)
	pcm := make([]float32, 960*2) // 20 ms of 48 kHz stereo
	for i := 0; i < 50; i++ {     // one second of sound and pictures
		fillBGRA(bgra, cfg.Width, cfg.Height, i)
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/30, time.Second/30); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < len(pcm)/2; j++ {
			pcm[2*j] = float32(0.2 * math.Sin(2*math.Pi*440*float64(i*len(pcm)/2+j)/48000))
			pcm[2*j+1] = pcm[2*j]
		}
		if err := w.WritePCM(pcm, time.Duration(i)*20*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasAudio || !info.HasVideo {
		t.Fatalf("tracks = video %v audio %v", info.HasVideo, info.HasAudio)
	}
	f := decode(t, path)
	if len(f.Init.Moov.Traks) != 2 {
		t.Fatalf("the file has %d tracks, want 2", len(f.Init.Moov.Traks))
	}
	if f.Init.Moov.Traks[1].Mdia.Minf.Stbl.Stsd.Mp4a == nil {
		t.Fatal("the sound track has no AAC sample entry")
	}
	var aacFrames int
	for _, segment := range fragmentsOf(f) {
		if len(segment.Moof.Trafs) < 2 {
			t.Fatal("a fragment holds only one track")
		}
		aacFrames += int(segment.Moof.Trafs[1].Trun.SampleCount())
	}
	if aacFrames < 40 {
		t.Fatalf("the file holds %d AAC frames for a second, want about 47", aacFrames)
	}
}

// BenchmarkWriter1080p measures what a recording costs: conversion and the
// system's software H.264 encoder, on frames that barely change. Measured on an
// i5-12500: about 10 ms a frame at 1080p and 35 ms at 4K, which is why 4K wants
// the GPU encoder path and 1080p does not.
func BenchmarkWriter1080p(b *testing.B) {
	benchmarkWriter(b, 1920, 1080)
}

func BenchmarkWriter4K(b *testing.B) {
	benchmarkWriter(b, 3840, 2160)
}

func benchmarkWriter(b *testing.B, width, height int) {
	path := filepath.Join(b.TempDir(), "bench.mp4")
	w, err := NewWriter(path, WriterConfig{Width: width, Height: height, FPS: 30, Bitrate: 8000000})
	if err != nil {
		b.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, width*height*4)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for p := 0; p < len(bgra); p += 4 * 4096 {
			bgra[p] = byte(i * 4)
		}
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/30, time.Second/30); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if _, err := w.Close(); err != nil {
		b.Fatal(err)
	}
}

type fakeBGRAPathEncoder struct {
	hw         bool
	bgraCalls  int
	nv12Calls  int
	lastStride int
	nv12Buf    []byte
}

func (f *fakeBGRAPathEncoder) parameterSets() ([]byte, []byte, bool) { return nil, nil, false }
func (f *fakeBGRAPathEncoder) frame() ([]byte, error)                { return f.nv12Buf, nil }
func (f *fakeBGRAPathEncoder) submit(time.Duration, sampleSink) error {
	f.nv12Calls++
	return nil
}
func (f *fakeBGRAPathEncoder) hardware() bool { return f.hw }
func (f *fakeBGRAPathEncoder) submitBGRA(_ []byte, stride int, _ time.Duration, _ sampleSink) error {
	f.bgraCalls++
	f.lastStride = stride
	return nil
}
func (f *fakeBGRAPathEncoder) drain(sampleSink) error { return nil }
func (f *fakeBGRAPathEncoder) close()                 {}

func TestWriterPrefersHardwareBGRAPath(t *testing.T) {
	bgra := make([]byte, 16*16*4)

	hwEnc := &fakeBGRAPathEncoder{hw: true, nv12Buf: make([]byte, 16*16*3/2)}
	hwWriter := &Writer{cfg: WriterConfig{Width: 16, Height: 16, FPS: 30}, video: hwEnc}
	if err := hwWriter.WriteVideo(bgra, 0, time.Second/30); err != nil {
		t.Fatal(err)
	}
	if hwEnc.bgraCalls != 1 || hwEnc.nv12Calls != 0 || hwEnc.lastStride != 16*4 {
		t.Fatalf("hw path: bgraCalls=%d nv12Calls=%d stride=%d, want 1/0/64",
			hwEnc.bgraCalls, hwEnc.nv12Calls, hwEnc.lastStride)
	}

	swEnc := &fakeBGRAPathEncoder{hw: false, nv12Buf: make([]byte, 16*16*3/2)}
	swWriter := &Writer{cfg: WriterConfig{Width: 16, Height: 16, FPS: 30}, video: swEnc}
	if err := swWriter.WriteVideo(bgra, 0, time.Second/30); err != nil {
		t.Fatal(err)
	}
	if swEnc.bgraCalls != 0 || swEnc.nv12Calls != 1 {
		t.Fatalf("sw path: bgraCalls=%d nv12Calls=%d, want 0/1",
			swEnc.bgraCalls, swEnc.nv12Calls)
	}
}

type fakeGPUTextureEncoder struct {
	fakeBGRAPathEncoder
	dev      uintptr
	texCalls int
	lastTex  uintptr
	lastW    int
	lastH    int
}

func (f *fakeGPUTextureEncoder) gpuDevice() uintptr { return f.dev }
func (f *fakeGPUTextureEncoder) submitGPUTexture(tex uintptr, w, h int, _ time.Duration, _ sampleSink) error {
	f.texCalls++
	f.lastTex = tex
	f.lastW = w
	f.lastH = h
	return nil
}

func TestWriterHardwareTextureZeroCopyPath(t *testing.T) {
	enc := &fakeGPUTextureEncoder{dev: 0x1234}
	w := &Writer{cfg: WriterConfig{Width: 1920, Height: 1080, FPS: 30}, video: enc}
	if got := w.GPUDevice(); got != 0x1234 {
		t.Fatalf("GPUDevice() = %#x, want 0x1234", got)
	}
	if err := w.WriteVideoTexture(0x5678, 1920, 1080, 0, time.Second/30); err != nil {
		t.Fatal(err)
	}
	if enc.texCalls != 1 || enc.lastTex != 0x5678 || enc.lastW != 1920 || enc.lastH != 1080 {
		t.Fatalf("got texCalls=%d tex=%#x %dx%d", enc.texCalls, enc.lastTex, enc.lastW, enc.lastH)
	}
}

type fakeAsyncBufferedEncoder struct {
	fakeBGRAPathEncoder
	sps, pps []byte
	queued   []encodedSample
}

func (f *fakeAsyncBufferedEncoder) parameterSets() ([]byte, []byte, bool) {
	return f.sps, f.pps, true
}

func (f *fakeAsyncBufferedEncoder) submitBGRA(_ []byte, _ int, pts time.Duration, sink sampleSink) error {
	f.queued = append(f.queued, encodedSample{data: []byte{0x00, 0x00, 0x00, 0x02, 0x65, 0x88}, pts: pts})
	// Simulate 2-frame async MFT lookahead before releasing earlier samples.
	if len(f.queued) >= 3 {
		for _, q := range f.queued[:2] {
			sink(q.data, q.pts, true)
		}
		f.queued = f.queued[2:]
	}
	return nil
}

func (f *fakeAsyncBufferedEncoder) drain(sink sampleSink) error {
	for _, q := range f.queued {
		sink(q.data, q.pts, true)
	}
	f.queued = nil
	return nil
}

// An async hardware encoder that buffers frames across a long still desktop
// stretch must stamp each MP4 sample from consecutive output PTS, not apply
// the latest still duration to every buffered frame.
func TestWriterDerivesVideoDurationFromOutputPTS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "async.mp4")
	sps, pps := paramSets(t)
	enc := &fakeAsyncBufferedEncoder{
		fakeBGRAPathEncoder: fakeBGRAPathEncoder{hw: true},
		sps:                 sps[0],
		pps:                 pps[0],
	}
	w := &Writer{path: path, cfg: WriterConfig{Width: 16, Height: 16, FPS: 30}, video: enc}
	bgra := make([]byte, 16*16*4)

	// Frames at 0 ms, 33 ms, 2033 ms (2 s still), 2066 ms.
	frames := []struct{ pts, dur time.Duration }{
		{0, 33 * time.Millisecond},
		{33 * time.Millisecond, 33 * time.Millisecond},
		{2033 * time.Millisecond, 2000 * time.Millisecond},
		{2066 * time.Millisecond, 33 * time.Millisecond},
	}
	for _, fr := range frames {
		if err := w.WriteVideo(bgra, fr.pts, fr.dur); err != nil {
			t.Fatal(err)
		}
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	// True duration is 2066 ms + 33 ms = ~2100 ms (previously ~6000 ms).
	if info.DurationMs < 2050 || info.DurationMs > 2150 {
		t.Fatalf("async video duration = %d ms, want ~2100 ms", info.DurationMs)
	}
}

// Video pump and audio mixer run on separate goroutines in the recorder.
// Drive the real encoders concurrently from both paths, then close once.
func TestWriterConcurrentVideoAndAudio(t *testing.T) {
	cfg := WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 1000000, Audio: true, AudioBitrate: 128000}
	path := filepath.Join(t.TempDir(), "concurrent.mp4")
	w, err := NewWriter(path, cfg)
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}

	errs := make(chan error, 2)
	go func() {
		bgra := make([]byte, cfg.Width*cfg.Height*4)
		for i := 0; i < 30; i++ {
			fillBGRA(bgra, cfg.Width, cfg.Height, i)
			if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/30, time.Second/30); err != nil {
				errs <- err
				return
			}
		}
		errs <- nil
	}()
	go func() {
		pcm := make([]float32, 960*2)
		for i := range pcm {
			pcm[i] = 0.2
		}
		for i := 0; i < 50; i++ {
			if err := w.WritePCM(pcm, time.Duration(i)*20*time.Millisecond); err != nil {
				errs <- err
				return
			}
		}
		errs <- nil
	}()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}

	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo || !info.HasAudio {
		t.Fatalf("tracks = video %v audio %v, want both", info.HasVideo, info.HasAudio)
	}
}
