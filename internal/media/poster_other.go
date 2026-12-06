//go:build (!windows && !darwin) || !cgo

package media

import "image"

// Poster reports that this build has no decoder for a still picture: only the
// Windows (Media Foundation) and macOS (AVFoundation) cgo builds decode one.
func Poster(path string) (image.Image, error) { return nil, ErrUnsupported }
