//go:build (!windows && !darwin) || !cgo

package media

// newVideoEncoder reports that this build has no H.264 encoder: Windows uses
// Media Foundation and macOS uses VideoToolbox.
func newVideoEncoder(cfg WriterConfig) (videoEncoder, error) { return nil, ErrUnsupported }

// newAudioEncoder reports the same for AAC.
func newAudioEncoder(bitrate int) (audioEncoder, error) { return nil, ErrUnsupported }
