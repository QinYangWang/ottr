package native

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/library"
)

// A recording's card shows the frame it was saved with, read from beside the
// file: no decoder opens the recording, so no FFmpeg runs for a poster.
func TestRecordingPosterBecomesTheCard(t *testing.T) {
	a, id, db := newTestAppDB(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "clip.mp4") // never opened: only the poster is
	picture := image.NewRGBA(image.Rect(0, 0, 96, 54))
	for i := range picture.Pix {
		picture.Pix[i] = 200
	}
	picture.Set(0, 0, color.RGBA{R: 255, A: 255})
	file, err := os.Create(library.PosterPath(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(file, picture, nil); err != nil {
		t.Fatal(err)
	}
	file.Close()
	if _, err := db.Exec(`UPDATE media SET path = ?, width = 96, height = 54, has_video = 1 WHERE id = ?`,
		path, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	for i := 0; i < 100 && a.thumbLoading[id]; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	delete(a.thumbs, id) // the reload tried the old path and remembered the miss
	a.ensureThumbnails()
	deadline := time.Now().Add(5 * time.Second)
	for a.thumbs[id] == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if a.thumbs[id] == nil {
		t.Fatal("no thumbnail came from the poster beside the file")
	}
	if w, h := a.thumbs[id].Size(); w != 96 || h != 54 {
		t.Fatalf("thumbnail = %dx%d, want the poster's 96x54", w, h)
	}
}
