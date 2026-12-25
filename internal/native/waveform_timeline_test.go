package native

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
)

func TestWaveSegmentRectsProportionalAndNonOverlapping(t *testing.T) {
	const innerW = float32(800)
	cases := []struct {
		name string
		segs []asr.Segment
		w    float32
		dur  int64
	}{
		{
			name: "sparse start on long media",
			segs: []asr.Segment{{ID: 1, StartMs: 0, EndMs: 2000}, {ID: 2, StartMs: 2000, EndMs: 4000}},
			w:    innerW, dur: 61000,
		},
		{
			name: "overlapping and zero length segments",
			segs: []asr.Segment{
				{ID: 1, StartMs: 1000, EndMs: 9000},
				{ID: 2, StartMs: 2000, EndMs: 3000},
				{ID: 3, StartMs: 2100, EndMs: 2100},
				{ID: 4, StartMs: 60000, EndMs: 61000},
			},
			w: innerW, dur: 61000,
		},
		{
			name: "many short segments in narrow track",
			segs: func() []asr.Segment {
				out := make([]asr.Segment, 80)
				for i := range out {
					out[i] = asr.Segment{ID: int64(i + 1), StartMs: int64(i * 700), EndMs: int64(i*700 + 650)}
				}
				return out
			}(),
			w: 300, dur: 60000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rects := waveSegmentRects(tc.segs, tc.w, tc.dur)
			if len(rects) != len(tc.segs) {
				t.Fatalf("got %d rects for %d segments", len(rects), len(tc.segs))
			}
			prevRight := float32(0)
			for i, r := range rects {
				left, w := r[0], r[1]
				if w <= 0 || left < 0 || left+w > tc.w+0.05 {
					t.Fatalf("rect %d out of track bounds: %+v (track %v)", i, r, tc.w)
				}
				if i > 0 && left < prevRight-0.001 {
					t.Fatalf("rect %d overlaps previous: left=%v prevRight=%v", i, left, prevRight)
				}
				prevRight = left + w
			}
			if len(tc.segs) == 2 {
				// Segment 2 starts at 0:02 of 1:01, so its clip must sit near the
				// left edge (plus at most one 3px separation gap), never halfway
				// across the timeline.
				wantLeft := float32(2000) / float32(tc.dur) * tc.w
				if d := rects[1][0] - wantLeft; d < -0.5 || d > 3.5 {
					t.Fatalf("segment 2 left=%v, want ~%v", rects[1][0], wantLeft)
				}
			}
		})
	}
}

func TestVoiceNoteRecordingKeepsExpandedSidebar(t *testing.T) {
	a, _ := newTestApp(t)
	a.closeDetail()
	a.audioNotesOpen = true
	a.audioRecording = true
	a.recording = true
	if got := a.railSize(1600); got != 188 {
		t.Fatalf("railSize(1600) while recording voice note = %v, want 188", got)
	}
	tt := ui.NewTester(a.view, 1600, 900)
	tt.Frame()
	r, ok := tt.Find("Voice Note")
	if !ok {
		t.Fatalf("Voice Note rail destination not found: %q", tt.Texts())
	}
	if r.X > 30 || r.W < 100 {
		t.Errorf("Voice Note rail row is not in the expanded labeled sidebar: %+v", r)
	}
}
