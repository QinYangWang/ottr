// Package ocr reads text from a captured screen image with the operating
// system's on-device OCR engine. It never uploads images or calls a network.
package ocr

import (
	"errors"
	"image"
)

// ErrUnsupported reports a platform whose on-device OCR is not available.
var ErrUnsupported = errors.New("ocr: on-device text recognition is not available on this platform")

// Recognize extracts text lines from img in the preferred BCP-47 languages.
// It runs entirely on this machine using the system OCR engine.
func Recognize(img image.Image, languages []string) (string, error) {
	return recognize(img, languages)
}
