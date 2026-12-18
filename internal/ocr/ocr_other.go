//go:build !darwin && !(windows && (amd64 || arm64))

package ocr

import "image"

func recognize(image.Image, []string) (string, error) {
	return "", ErrUnsupported
}
