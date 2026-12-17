package native

import mygonative "github.com/egoist/mygo/native"

// previewTexture returns the GPU texture the preview is presenting frames
// into, or nil when the preview uses the CPU bitmap (a.preview) instead: the
// idle preview from its Previewer, the recording preview from its Recorder.
func (a *App) previewTexture() *mygonative.Texture {
	if a.recording {
		if a.Rec != nil {
			return a.Rec.PreviewTexture()
		}
		return nil
	}
	if a.Preview != nil {
		return a.Preview.Texture()
	}
	return nil
}

// previewDimensions is the size of the preview picture: the texture's frames
// while it shows, else the CPU bitmap's.
func (a *App) previewDimensions() (int, int) {
	if tex := a.previewTexture(); tex != nil {
		if w, h := tex.Size(); w > 0 && h > 0 {
			return int(w), int(h)
		}
	}
	return a.previewW, a.previewH
}
