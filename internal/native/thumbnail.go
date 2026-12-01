package native

import (
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"ottr/internal/library"
	"ottr/internal/media"
)

const thumbnailWidth = 320

// ensureThumbnails decodes each visible item once, in the background. Video
// uses its first frame; screenshots use the image itself.
func (a *App) ensureThumbnails() {
	if a.thumbs == nil {
		a.thumbs = make(map[int64]*ui.Bitmap)
	}
	if a.thumbLoading == nil {
		a.thumbLoading = make(map[int64]bool)
	}
	for _, m := range a.media {
		if m.Source != "screenshot" && !m.HasVideo {
			continue
		}
		if _, done := a.thumbs[m.ID]; done || a.thumbLoading[m.ID] {
			continue
		}
		a.thumbLoading[m.ID] = true
		go func(m library.Media) {
			img := stillOf(m)
			a.update(func() {
				delete(a.thumbLoading, m.ID)
				if img != nil {
					a.thumbs[m.ID] = ui.NewBitmap(scaleToWidth(img, thumbnailWidth))
				} else {
					a.thumbs[m.ID] = nil // do not retry a missing/corrupt file every reload
				}
			})
		}(m)
	}
}

// stillOf is a media's still at its own size: a screenshot itself, the
// first frame a recording wrote beside its file, or an import's first
// picture decoded for it. Nil when there is none.
func stillOf(m library.Media) image.Image {
	if m.Source == "screenshot" {
		return decodeStill(m.Path)
	}
	if img := decodeStill(library.PosterPath(m.Path)); img != nil {
		return img
	}
	img, _ := decodeVideoPoster(m)
	return img
}

func decodeStill(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	return img
}

// decodeVideoPoster takes an import's first picture with the system's decoder:
// a card runs no program.
func decodeVideoPoster(m library.Media) (image.Image, error) {
	return media.Poster(m.Path)
}

// scaleToWidth shrinks src to width, keeping its shape; a narrower picture
// is kept as it is.
func scaleToWidth(src image.Image, width int) image.Image {
	bounds := src.Bounds()
	if bounds.Dx() <= width {
		return src
	}
	height := bounds.Dy() * width / bounds.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	return dst
}
