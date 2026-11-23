//go:build !windows

package media

import "unsafe"

// gpuConvertAvailable reports that this build has no GPU conversion.
func gpuConvertAvailable() error { return ErrUnsupported }

func gpuConvertInto(bgra []byte, width, height int) error { return ErrUnsupported }

func gpuConvertReadback(dst, bgra []byte, width, height int) error { return ErrUnsupported }

func gpuConvertTexture() unsafe.Pointer { return nil }

func gpuConvertClose() {}
