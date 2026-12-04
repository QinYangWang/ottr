package media

import (
	"errors"
	"time"
)

// ErrUnsupported reports a system whose encoders this build cannot reach: only
// Windows has the Media Foundation bridge, and a build without cgo has none.
var ErrUnsupported = errors.New("media: no encoder on this system")

// sampleSink receives one encoded sample: a picture as length-prefixed NAL
// units, or one raw AAC frame. pts is the encoder's, in 100 ns units.
type sampleSink func(data []byte, pts time.Duration, key bool)

// videoEncoder is the platform's H.264 encoder: Media Foundation on Windows
// (hardware D3D11 async MFT first with GPU BGRA->NV12 conversion, automatic
// software MFT fallback), or stubs elsewhere.
type videoEncoder interface {
	// parameterSets returns the SPS and PPS once the encoder is configured.
	parameterSets() (sps, pps []byte, ok bool)
	// frame returns the input picture to fill with NV12, so that a frame costs
	// no allocation and no extra copy.
	frame() ([]byte, error)
	// submit encodes the picture frame returned.
	submit(pts time.Duration, sink sampleSink) error
	drain(sink sampleSink) error
	close()
}

// bgraVideoEncoder is an optional fast path implemented by GPU hardware
// encoders (ADR-0004): it accepts tightly packed BGRA directly and performs
// BGRA->NV12 color conversion on the GPU, avoiding CPU color conversion.
type bgraVideoEncoder interface {
	hardware() bool
	submitBGRA(bgra []byte, stride int, pts time.Duration, sink sampleSink) error
}

// gpuTextureEncoder is an optional OBS-style zero-copy fast path (ADR-0004):
// it exposes the encoder's native GPU device (ID3D11Device* on Windows) so the
// capture backend can hand off GPU textures without any CPU staging readback.
type gpuTextureEncoder interface {
	gpuDevice() uintptr
	submitGPUTexture(tex uintptr, width, height int, pts time.Duration, sink sampleSink) error
}

// audioEncoder is the platform's AAC encoder.
type audioEncoder interface {
	// blockSize is how many frames one call takes.
	blockSize() int
	encode(pcm []int16, pts time.Duration, sink sampleSink) error
	drain(sink sampleSink) error
	close()
}
