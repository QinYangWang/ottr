//go:build !windows || !cgo

package media

import "image"

// Poster reports that this build has no decoder for a still picture: only the
// Windows build with cgo carries the Media Foundation bridge.
func Poster(path string) (image.Image, error) { return nil, ErrUnsupported }
