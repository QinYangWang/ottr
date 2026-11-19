package capture

import (
	"bytes"
	"image/jpeg"
)

// posterWidth is the card's picture: the Library scales it down further, and
// text stays readable on the largest card.
const posterWidth = 480

// encodePoster makes the still image a finished recording shows in the Library
// from the frame it started on, so that no decoder has to open the file again.
func encodePoster(f Frame) ([]byte, error) {
	img := scaleFrame(f, posterWidth)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
