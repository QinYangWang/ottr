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

// videoEncoder is the platform's H.264 encoder: Media Foundation on Windows,
// the free encoder's fallbacks elsewhere once they exist.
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

// audioEncoder is the platform's AAC encoder.
type audioEncoder interface {
	// blockSize is how many frames one call takes.
	blockSize() int
	encode(pcm []int16, pts time.Duration, sink sampleSink) error
	drain(sink sampleSink) error
	close()
}
