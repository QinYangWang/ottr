//go:build !windows

package media

import (
	"errors"
	"image"
)

// Poster reports that this build has no decoder for a still picture: only the
// Windows build carries the Media Foundation bridge.
func Poster(path string) (image.Image, error) { return nil, ErrUnsupported }
