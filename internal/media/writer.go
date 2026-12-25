package media

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// WriterConfig fixes one recording's shape. Its canvas never changes while it
// is written: a source that resizes is letterboxed into it by the caller.
type WriterConfig struct {
	Width, Height int
	FPS           int  // pictures a second, also the interval timestamps take
	Bitrate       int  // bits a second for the picture
	Audio         bool // a 48 kHz stereo AAC track
	AudioBitrate  int  // bits a second for the sound
}

// Writer records one file without FFmpeg: it encodes pictures and sound with
// the system's encoders and muxes them with this package's MP4 writer.
// Pictures, sound and Close/Abort may be called from different goroutines.
type Writer struct {
	// submitMu serializes public encoder calls and Close/Abort. It is never
	// held by sample callbacks, because an encoder may invoke its sample
	// callback synchronously inside submit/encode.
	submitMu  sync.Mutex
	closed    bool
	closeOnce sync.Once
	// smu serializes the encoders' sample callbacks and short reads/writes of
	// failed, videoDur, pending, keySeen and mp4. Never hold smu while calling
	// into an encoder (submit, encode, frame or drain), which can call back.
	smu sync.Mutex

	path string
	cfg  WriterConfig

	video videoEncoder
	audio audioEncoder
	mp4   *MP4

	pcm          []int16 // sound not yet sent to the encoder, a block at most
	pcmPts       time.Duration
	pending      []encodedSample // AAC frames that arrived before the file could open
	videoDur     time.Duration   // fallback duration for the final video frame
	hasPrevVideo bool
	prevVideo    encodedVideoSample // held one frame so duration comes from consecutive output PTS
	failed       error
	keySeen      bool
}

// encodedSample is one encoded sample waiting for the muxer to exist.
type encodedSample struct {
	data []byte
	pts  time.Duration
}

type encodedVideoSample struct {
	data []byte
	pts  time.Duration
	dur  time.Duration
	key  bool
}

// NewWriter starts a recording at path. It fails when the system has no
// encoder, before anything is captured.
func NewWriter(path string, cfg WriterConfig) (*Writer, error) {
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.FPS <= 0 || cfg.Bitrate <= 0 {
		return nil, errors.New("media: bad width, height, rate or bitrate")
	}
	video, err := newVideoEncoder(cfg)
	if err != nil {
		return nil, err
	}
	w := &Writer{path: path, cfg: cfg, video: video}
	if cfg.Audio {
		if cfg.AudioBitrate <= 0 {
			cfg.AudioBitrate = 160000
			w.cfg.AudioBitrate = cfg.AudioBitrate
		}
		audio, err := newAudioEncoder(cfg.AudioBitrate)
		if err != nil {
			video.close()
			return nil, err
		}
		w.audio = audio
		w.pcm = make([]int16, 0, audio.blockSize()*2)
	}
	return w, nil
}

// GPUDevice returns the native GPU device pointer (ID3D11Device* on Windows)
// when hardware GPU-resident encoding is active, or 0 otherwise.
func (w *Writer) GPUDevice() uintptr {
	if g, ok := w.video.(gpuTextureEncoder); ok {
		return g.gpuDevice()
	}
	return 0
}

// WriteVideoTexture encodes a GPU texture (e.g. WGC ID3D11Texture2D* on the
// same D3D11 device) directly on the GPU without any CPU staging readback.
func (w *Writer) WriteVideoTexture(tex uintptr, width, height int, pts, dur time.Duration) error {
	w.submitMu.Lock()
	defer w.submitMu.Unlock()
	if err := w.getFailed(); err != nil {
		return err
	}
	if w.closed {
		return errors.New("media: the writer is closed")
	}
	g, ok := w.video.(gpuTextureEncoder)
	if !ok || g.gpuDevice() == 0 {
		return errors.New("media: GPU texture path is not active")
	}
	if dur <= 0 {
		dur = time.Second / time.Duration(w.cfg.FPS)
	}
	w.smu.Lock()
	w.videoDur = dur
	w.smu.Unlock()
	if err := g.submitGPUTexture(tex, width, height, pts, w.videoSample); err != nil {
		return w.setFailed(err)
	}
	return w.getFailed()
}

// WriteVideo encodes one BGRA picture shown at pts for dur, counting from the
// start of the recording. A picture that stays on screen is not encoded again:
// the caller passes how long it was shown instead, which is how a still desktop
// costs almost nothing to record.
func (w *Writer) WriteVideo(bgra []byte, pts, dur time.Duration) error {
	w.submitMu.Lock()
	defer w.submitMu.Unlock()
	if err := w.getFailed(); err != nil {
		return err
	}
	if w.closed {
		return errors.New("media: the writer is closed")
	}
	need := w.cfg.Width * w.cfg.Height * 4
	if len(bgra) < need {
		return fmt.Errorf("media: a picture needs %d bytes, got %d", need, len(bgra))
	}
	if dur <= 0 {
		dur = time.Second / time.Duration(w.cfg.FPS)
	}
	w.smu.Lock()
	w.videoDur = dur
	w.smu.Unlock()
	// Hardware D3D11 encoders (ADR-0004) accept BGRA directly and perform
	// BGRA->NV12 conversion on the GPU via ID3D11VideoProcessor.
	if hw, ok := w.video.(bgraVideoEncoder); ok && hw.hardware() {
		if err := hw.submitBGRA(bgra, w.cfg.Width*4, pts, w.videoSample); err != nil {
			return w.setFailed(err)
		}
		return w.getFailed()
	}
	// Software fallback: the encoder hands over its own NV12 input picture so
	// converting straight into it keeps a frame at one copy and allocates nothing.
	nv12, err := w.video.frame()
	if err != nil {
		return w.setFailed(err)
	}
	bgraToNV12(nv12, bgra, w.cfg.Width, w.cfg.Height)
	if err := w.video.submit(pts, w.videoSample); err != nil {
		return w.setFailed(err)
	}
	return w.getFailed()
}

// WritePCM takes 48 kHz stereo float samples in [-1, 1], interleaved, as WASAPI
// hands them over, and keeps them until a whole AAC block is ready.
func (w *Writer) WritePCM(pcm []float32, pts time.Duration) error {
	w.submitMu.Lock()
	defer w.submitMu.Unlock()
	if err := w.getFailed(); err != nil {
		return err
	}
	if w.audio == nil {
		return errors.New("media: this file has no audio track")
	}
	block := w.audio.blockSize() * 2 // interleaved
	for i := 0; i < len(pcm); i++ {
		if len(w.pcm) == 0 {
			w.pcmPts = pts + time.Duration(int64(i)/2*int64(time.Second)/48000)
		}
		w.pcm = append(w.pcm, int16(clamp(pcm[i])*32767))
		if len(w.pcm) == block {
			if err := w.audio.encode(w.pcm, w.pcmPts, w.audioSample); err != nil {
				return w.setFailed(err)
			}
			w.pcm = w.pcm[:0]
		}
	}
	return w.getFailed()
}

func (w *Writer) getFailed() error {
	w.smu.Lock()
	defer w.smu.Unlock()
	return w.failed
}

func (w *Writer) setFailed(err error) error {
	w.smu.Lock()
	defer w.smu.Unlock()
	if w.failed == nil && err != nil {
		w.failed = err
	}
	return w.failed
}

func clamp(v float32) float32 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}

func (w *Writer) videoSample(data []byte, pts time.Duration, key bool) {
	w.smu.Lock()
	defer w.smu.Unlock()
	if w.failed != nil {
		return
	}
	if key {
		w.keySeen = true
	}
	w.failed = w.ensureMP4()
	if w.failed != nil {
		return
	}
	// An encoder that starts on a non-key picture would write a file nothing can
	// open, so the first samples wait for the first keyframe.
	if !w.keySeen {
		return
	}
	fallbackDur := w.videoDur
	if fallbackDur <= 0 && w.cfg.FPS > 0 {
		fallbackDur = time.Second / time.Duration(w.cfg.FPS)
	}
	if !w.hasPrevVideo {
		w.prevVideo = encodedVideoSample{data: data, pts: pts, dur: fallbackDur, key: key}
		w.hasPrevVideo = true
		return
	}
	dur := pts - w.prevVideo.pts
	if dur <= 0 {
		dur = w.prevVideo.dur
	}
	if err := w.writeVideoToMP4(w.prevVideo.data, dur, w.prevVideo.key); err != nil {
		w.failed = err
		return
	}
	w.prevVideo = encodedVideoSample{data: data, pts: pts, dur: fallbackDur, key: key}
}

func (w *Writer) writeVideoToMP4(data []byte, dur time.Duration, key bool) error {
	if err := w.mp4.Video(data, dur, key); err != nil {
		return err
	}
	// Sound can reach the encoder before the first picture does; it belongs to
	// this fragment all the same.
	for _, pending := range w.pending {
		if err := w.mp4.Audio(pending.data, time.Duration(int64(time.Second)*1024/48000)); err != nil {
			return err
		}
	}
	w.pending = nil
	return nil
}

func (w *Writer) flushPrevVideo() error {
	w.smu.Lock()
	defer w.smu.Unlock()
	if w.failed != nil {
		return w.failed
	}
	if !w.hasPrevVideo {
		return nil
	}
	w.hasPrevVideo = false
	if err := w.writeVideoToMP4(w.prevVideo.data, w.prevVideo.dur, w.prevVideo.key); err != nil {
		w.failed = err
		return err
	}
	w.prevVideo = encodedVideoSample{}
	return nil
}

func (w *Writer) audioSample(data []byte, pts time.Duration, key bool) {
	w.smu.Lock()
	defer w.smu.Unlock()
	if w.failed != nil {
		return
	}
	if w.mp4 == nil {
		// shortcut: held until the picture track opens, and dropped past two
		// seconds. A recording always has pictures, so this is a start-up case.
		if len(w.pending) < 100 {
			w.pending = append(w.pending, encodedSample{data: data, pts: pts})
		}
		return
	}
	w.failed = w.mp4.Audio(data, time.Duration(int64(time.Second)*1024/48000))
}

// ensureMP4 creates the file once the encoder has settled on parameter sets,
// which it only does after the first picture.
func (w *Writer) ensureMP4() error {
	if w.mp4 != nil {
		return nil
	}
	sps, pps, ok := w.video.parameterSets()
	if !ok {
		return errors.New("media: the encoder has no parameter sets yet")
	}
	m, err := NewMP4(w.path, Config{SPS: [][]byte{sps}, PPS: [][]byte{pps}, Audio: w.audio != nil})
	if err != nil {
		return err
	}
	w.mp4 = m
	return nil
}

// Close finishes the file and reports what it holds, without probing it.
func (w *Writer) Close() (Info, error) {
	w.submitMu.Lock()
	defer w.submitMu.Unlock()
	if w.closed {
		return Info{}, errors.New("media: the writer is already closed")
	}
	w.closed = true
	if err := w.getFailed(); err != nil {
		_ = w.abortFiles()
		return Info{}, err
	}
	if err := w.video.drain(w.videoSample); err != nil {
		w.setFailed(err)
		w.abortFiles()
		return Info{}, err
	}
	if err := w.flushPrevVideo(); err != nil {
		w.abortFiles()
		return Info{}, err
	}
	// shortcut: a last partial AAC block (under 21 ms) is dropped rather than
	// padded; pad it when a transcript needs the very last millisecond.
	if w.audio != nil {
		if err := w.audio.drain(w.audioSample); err != nil {
			w.setFailed(err)
			w.abortFiles()
			return Info{}, err
		}
	}
	return w.finish()
}

func (w *Writer) finish() (Info, error) {
	w.smu.Lock()
	m := w.mp4
	w.smu.Unlock()
	if m == nil {
		_ = w.abortFiles()
		return Info{}, errors.New("media: nothing was encoded")
	}
	info, err := m.Close()
	w.closeEncoders()
	if err != nil {
		return Info{}, err
	}
	return info, nil
}

// Abort stops the recording and removes what was written: nothing happened.
func (w *Writer) Abort() error {
	w.submitMu.Lock()
	defer w.submitMu.Unlock()
	w.closed = true
	return w.abortFiles()
}

func (w *Writer) abortFiles() error {
	w.closeEncoders()
	w.smu.Lock()
	m := w.mp4
	w.smu.Unlock()
	if m != nil {
		return m.Abort()
	}
	return nil
}

func (w *Writer) closeEncoders() {
	w.closeOnce.Do(func() {
		if w.video != nil {
			w.video.close()
		}
		if w.audio != nil {
			w.audio.close()
		}
	})
}
