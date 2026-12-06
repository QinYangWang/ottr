//go:build !windows || !cgo

package media

import "context"

// DecodeAudio reports that this build has no system audio decoder: only the
// Windows build with cgo carries the Media Foundation bridge.
func DecodeAudio(context.Context, string, func([]float32, int, int) error) error {
	return ErrUnsupported
}
