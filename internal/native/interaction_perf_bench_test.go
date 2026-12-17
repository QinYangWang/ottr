package native

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
)

// Benchmarks for the wall time of interactions on the machine that runs them.
// They are not CI gates: a shared runner's speed says more about the runner
// than about the code. Track them with benchstat on a fixed machine against
// the reference table in docs/performance.md; the deterministic counted-work
// gates are in interaction_perf_test.go.

// BenchmarkRecordPagePointerMove moves the pointer across the record page,
// one move and its frame per iteration.
func BenchmarkRecordPagePointerMove(b *testing.B) {
	a := recorderBarApp(b)
	a.sourceID = "display-1"
	a.preview = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1440, 810)))
	a.previewW, a.previewH = 1440, 810
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	points := []ui.Point{
		{X: 500, Y: 60}, {X: 700, Y: 300}, {X: 900, Y: 500}, {X: 1100, Y: 300},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.MoveTo(points[i%len(points)])
	}
}

// BenchmarkLiveCaptionFrame200Rows renders one rebuilt live caption frame at
// the render cap, as a partial revision does.
func BenchmarkLiveCaptionFrame200Rows(b *testing.B) {
	a := recorderBarApp(b)
	a.recording = true
	a.startedAt = time.Now()
	a.captionsOpen = true
	for i := 1; i <= liveRenderMax; i++ {
		a.late = append(a.late, liveLine{
			at:        int64(i * 1000),
			utterance: int64(i),
			text:      "line of live captions to fill the scroll view",
			final:     true,
		})
	}
	tt := ui.NewTester(rooted(func() { a.liveTranscript(a.applyTheme()) }), 340, 320)
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.reviseLive(asr.LiveSubtitle{
			Utterance: int64(liveRenderMax + 1),
			Text:      "a new partial line",
		})
		tt.Frame()
	}
}
