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

const (
	thumbnailWidth  = 320
	maxCachedThumbs = 60
	maxThumbWorkers = 4
)

// thumbSem bounds concurrent poster/image decoding so opening a large library
// does not spike memory with dozens of full-resolution images in flight.
var thumbSem = make(chan struct{}, maxThumbWorkers)

// pruneThumbnails drops cached bitmaps for deleted items and caps the cache at
// maxCachedThumbs (keeping the newest items in a.media) so memory stays bounded.
func (a *App) pruneThumbnails() {
	if len(a.thumbs) == 0 {
		return
	}
	keep := make(map[int64]struct{}, min(len(a.media), maxCachedThumbs))
	for _, m := range a.media {
		if len(keep) >= maxCachedThumbs {
			break
		}
		if m.Source == "screenshot" || m.HasVideo {
			keep[m.ID] = struct{}{}
		}
	}
	for id := range a.thumbs {
		if _, ok := keep[id]; !ok {
			delete(a.thumbs, id)
		}
	}
}

// ensureThumbnails decodes each visible item once, in the background. Video
// uses its first frame; screenshots use the image itself.
func (a *App) ensureThumbnails() {
	if a.thumbs == nil {
		a.thumbs = make(map[int64]*ui.Bitmap)
	}
	if a.thumbLoading == nil {
		a.thumbLoading = make(map[int64]bool)
	}
	a.pruneThumbnails()
	queued := 0
	for _, m := range a.media {
		if m.Source != "screenshot" && !m.HasVideo {
			continue
		}
		queued++
		if queued > maxCachedThumbs {
			break
		}
		if _, done := a.thumbs[m.ID]; done || a.thumbLoading[m.ID] {
			continue
		}
		a.thumbLoading[m.ID] = true
		go func(m library.Media) {
			thumbSem <- struct{}{}
			img := stillOf(m)
			var scaled image.Image
			if img != nil {
				scaled = scaleToWidth(img, thumbnailWidth)
			}
			<-thumbSem
			a.queueVisualUpdate(func() {
				delete(a.thumbLoading, m.ID)
				if scaled != nil {
					a.thumbs[m.ID] = ui.NewBitmap(scaled)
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
