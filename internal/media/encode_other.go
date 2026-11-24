//go:build !windows || !cgo

package media

// newVideoEncoder reports that this build has no H.264 encoder: only the
// Windows build carries the Media Foundation bridge.
func newVideoEncoder(cfg WriterConfig) (videoEncoder, error) { return nil, ErrUnsupported }

// newAudioEncoder reports the same for AAC.
func newAudioEncoder(bitrate int) (audioEncoder, error) { return nil, ErrUnsupported }
