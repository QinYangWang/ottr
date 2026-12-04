package native

import (
	"context"
	"image"
	"testing"

	"ottr/internal/capture"
)

type stubBackend struct{}

func (stubBackend) Sources(context.Context) ([]capture.Source, error) {
	return []capture.Source{{ID: "display-1", Kind: "screen", Name: "Display 1"}}, nil
}

func (stubBackend) Open(ctx context.Context, _ capture.StreamConfig) (capture.Stream, error) {
	return stubStream{ctx: ctx}, nil
}

func (stubBackend) Close() error { return nil }

type stubStream struct{ ctx context.Context }

func (s stubStream) Next(ctx context.Context) (capture.Frame, error) {
	<-ctx.Done()
	return capture.Frame{}, ctx.Err()
}

func (stubStream) Close() error { return nil }

func TestSyncPreviewOnlyRunsOnNewRecording(t *testing.T) {
	pv := capture.NewPreviewer(stubBackend{})
	t.Cleanup(pv.Stop)

	a := &App{
		Preview:  pv,
		sourceID: "display-1",
	}

	// Default landing page is All Media (recorderOpen == false): preview must stay off.
	a.syncPreview()
	if pv.Active() {
		t.Fatal("preview should not start while on All Media")
	}

	// Opening New Recording starts preview.
	a.recorderOpen = true
	a.syncPreview()
	if !pv.Active() {
		t.Fatal("preview should start when New Recording is visible")
	}

	// Opening Settings stops preview and clears cached preview frame.
	a.previewImg = image.NewRGBA(image.Rect(0, 0, 16, 16))
	a.settingsOpen = true
	a.syncPreview()
	if pv.Active() {
		t.Fatal("preview should stop when Settings opens")
	}
	if a.previewImg != nil {
		t.Fatal("cached previewImg should be cleared when preview stops")
	}

	// Returning to New Recording resumes preview.
	a.settingsOpen = false
	a.syncPreview()
	if !pv.Active() {
		t.Fatal("preview should resume when returning to New Recording")
	}

	// Returning to All Media stops preview again.
	a.recorderOpen = false
	a.syncPreview()
	if pv.Active() {
		t.Fatal("preview should stop when returning to All Media")
	}
}
