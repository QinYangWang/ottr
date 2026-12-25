package native

import (
	"context"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

const (
	waveformBuckets  = 200
	waveWellPadX     = 14
	waveScrubHeight  = 52
	waveLaneHeight   = 20
	waveCompactScrub = 44
	waveCompactLane  = 18
)

// ensureWaveform decodes the open media's audio amplitude envelope once in the
// background so the playback timeline displays real audio peaks.
func (a *App) ensureWaveform(m library.Media) {
	if m.ID == 0 || m.Path == "" || !m.HasAudio {
		return
	}
	if a.waveID == m.ID && (len(a.wavePeaks) > 0 || a.waveLoading) {
		return
	}
	a.waveID, a.wavePeaks, a.waveLoading = m.ID, nil, true
	id, path := m.ID, m.Path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		peaks, err := asr.ExtractWaveform(ctx, path, waveformBuckets)
		a.update(func() {
			if a.sel != id || a.waveID != id {
				return
			}
			a.waveLoading = false
			if err == nil && len(peaks) > 0 {
				a.wavePeaks = peaks
			}
		})
	}()
}

// fallbackWaveform synthesizes a clean rhythmic amplitude envelope from the
// transcript's speech intervals while audio peaks are loading (or when no media
// file exists on disk under test/preview).
func fallbackWaveform(m library.Media, segs []asr.Segment, buckets int) []float32 {
	out := make([]float32, buckets)
	dur := float64(max(m.DurationMs, 1))
	for i := range out {
		t := float64(i) / float64(max(buckets-1, 1))
		ms := int64(t * dur)
		speaking := len(segs) == 0
		for _, s := range segs {
			if ms >= s.StartMs && ms <= max(s.EndMs, s.StartMs+500) {
				speaking = true
				break
			}
		}
		phrase := 0.62 + 0.22*math.Sin(float64(i)*0.11+1.3) + 0.16*math.Sin(float64(i)*0.27)
		syll := 0.62 + 0.24*math.Abs(math.Sin(float64(i)*1.31)) + 0.14*math.Cos(float64(i)*2.17)
		v := phrase * syll
		if speaking {
			out[i] = float32(min(0.96, max(0.16, v)))
		} else {
			out[i] = float32(0.08 + 0.08*math.Abs(math.Sin(float64(i)*0.7)))
		}
	}
	return out
}

// waveSegmentRects places each transcript segment at its true position on the
// shared time scale. Overlapping or very short segments are nudged apart with a
// small gap so no two clip targets ever overlap, and everything stays inside
// innerW. Returns {left, width} pairs relative to the track's left edge.
func waveSegmentRects(segs []asr.Segment, innerW float32, durationMs int64) [][2]float32 {
	out := make([][2]float32, len(segs))
	if innerW <= 0 || len(segs) == 0 || durationMs <= 0 {
		return out
	}
	n := float32(len(segs))
	minW, gap := float32(6), float32(3)
	if innerW < n*(minW+gap) {
		unit := innerW / n
		minW = unit * 0.6
		gap = unit * 0.2
	}
	unit := minW + gap
	x := float32(0)
	dur := float32(durationMs)
	for i, seg := range segs {
		reserve := float32(len(segs)-1-i) * unit
		maxLeft := innerW - reserve - minW
		startFrac := min(max(float32(seg.StartMs)/dur, 0), 1)
		endFrac := min(max(float32(max(seg.EndMs, seg.StartMs))/dur, 0), 1)
		left := min(max(x, startFrac*innerW), maxLeft)
		upperW := max(minW, innerW-left-reserve)
		w := min(max(minW, (endFrac-startFrac)*innerW), upperW)
		out[i] = [2]float32{left, w}
		x = left + w + gap
	}
	return out
}

// waveTickStepMs picks a round interval that yields roughly four to six labels
// across the timeline without crowding them.
func waveTickStepMs(durationMs int64) int64 {
	steps := []int64{1000, 2000, 5000, 10000, 15000, 30000, 60000, 120000, 300000, 600000, 900000, 1800000}
	target := durationMs / 5
	for _, step := range steps {
		if step >= target {
			return step
		}
	}
	return 3600000
}

// waveformTimeline renders one continuous playback strip under the player: a
// compact transport and time header, then the waveform, time-proportional
// transcript clip lane and time ruler sharing the exact same horizontal scale.
func (a *App) waveformTimeline(t *ui.Theme, m library.Media) {
	if m.DurationMs <= 0 || m.Source == "screenshot" {
		return
	}
	a.ensureWaveform(m)
	p := pal(t)
	peaks := a.wavePeaks
	if len(peaks) == 0 {
		peaks = fallbackWaveform(m, a.segs, waveformBuckets)
	}

	posMs := a.playbackPosition(m).Milliseconds()
	progress := float32(min(max(float64(posMs)/float64(m.DurationMs), 0), 1))
	activeID := a.activeSegment(m)

	width, height := winSize()
	compact := width < stackPlayerBelow && height < 680
	scrubH := float32(waveScrubHeight)
	laneH := float32(waveLaneHeight)
	padTop, padBottom := float32(12), float32(10)
	if compact {
		scrubH, laneH = waveCompactScrub, waveCompactLane
		padTop, padBottom = 8, 8
	}

	barIdle := p.Label.Alpha(0.24)
	barPlayed := p.Accent
	playhead := p.Accent

	root := ui.Column().Label(a.tr("Timeline")).Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(8))
	root.Children(func() {
		if !compact {
			ui.Row().Style(style.Width(style.Fill), style.Height(28), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				label, icon := a.tr("Play"), iconPlay
				if a.playback.id == m.ID && a.playbackPlaying() {
					label, icon = a.tr("Pause"), iconPause
				}
				playBtn := ui.ButtonBase().Key("wave-play").Label(label).Tooltip(label).Style(style.Width(28), style.Height(28), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.Background(p.Fill), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Margin(0, 8, 0, 0))
				playBtn.Group().Style(style.Hover(style.Background(p.Hover)))
				playBtn.Children(func() {
					ui.Icon(icon).Style(style.FontSize(14), style.TextColor(p.Label))
				})
				playBtn.OnClick(func() {
					defer kit.Changed()
					a.togglePlayback(m)
				})
				ui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
					ui.Text(fmtDuration(posMs)).Style(style.FontSize(12), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.Label))
					ui.Text("/").Style(style.FontSize(12), style.TextColor(p.Label3))
					ui.Text(fmtDuration(m.DurationMs)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.Label3))
				})
				ui.Spacer()
				chapterTitle := ""
				for _, ch := range a.sum.Chapters {
					if ch.StartMs <= posMs && ch.Title != "" {
						chapterTitle = ch.Title
					}
				}
				if chapterTitle != "" {
					ui.Text(chapterTitle).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.Label2), style.SingleLine(true), style.MaxWidth(320), style.MinWidth(0), style.Shrink(1))
				}
			})
		}

		ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Background(p.Grouped), style.Radius(kit.RadiusCard), style.Padding(padTop, waveWellPadX, padBottom, waveWellPadX)).Children(func() {
			scrub := ui.ButtonBase().Key("wave-scrub").Label(a.tr("Scrub waveform")).Tooltip(a.tr("Select a subtitle or scrub the waveform")).Style(style.Width(style.Fill), style.Height(scrubH), style.NoShrink(true), style.Cursor(style.CursorPointer))
			hovered := kit.Hovered(scrub, "wave-scrub")
			scrub.Draw(func(pt *ui.Painter, r ui.Rect) {
				innerW := r.W
				if innerW <= 0 || len(peaks) == 0 {
					return
				}
				midY := r.Y + r.H/2
				maxHalf := (r.H - 4) / 2
				playX := r.X + innerW*progress

				// Faint chapter hairlines sit behind the audio bars on the same scale.
				chapCol := p.Label.Alpha(0.14)
				for _, ch := range a.sum.Chapters {
					if ch.StartMs > 0 && ch.StartMs < m.DurationMs {
						x := r.X + innerW*float32(ch.StartMs)/float32(m.DurationMs)
						pt.Fill(ui.Rect{X: x - 0.5, Y: r.Y + 2, W: 1, H: r.H - 4}, chapCol, 0)
					}
				}

				// Stride dense peak envelopes so narrow widths keep crisp separation
				// between bars instead of merging into a solid block.
				n := len(peaks)
				maxBars := max(1, int(innerW/3.2))
				stride := 1
				if n > maxBars {
					stride = int(math.Ceil(float64(n) / float64(maxBars)))
				}
				slots := (n + stride - 1) / stride
				step := innerW / float32(slots)
				barW := max(1.5, min(3.2, step*0.66))
				for slot, i := 0, 0; i < n; slot, i = slot+1, i+stride {
					amp := float32(0)
					for j := i; j < min(i+stride, n); j++ {
						if peaks[j] > amp {
							amp = peaks[j]
						}
					}
					cx := r.X + (float32(slot)+0.5)*step
					h := max(3, amp*maxHalf*2)
					col := barIdle
					if cx <= playX {
						col = barPlayed
					}
					pt.Fill(ui.Rect{X: cx - barW/2, Y: midY - h/2, W: barW, H: h}, col, barW/2)
				}

				// Crisp playhead with a rounded handle cap at the top edge.
				pt.Fill(ui.Rect{X: playX - 1, Y: r.Y + 3, W: 2, H: r.H - 3}, playhead, 1)
				capW, capH := float32(10), float32(8)
				if hovered {
					capW, capH = 12, 9
				}
				pt.Fill(ui.Rect{X: playX - capW/2, Y: r.Y, W: capW, H: capH}, playhead, capH/2)
			})
			seekAt := func(lx float32) {
				b := scrub.Bounds()
				if b.W <= 0 {
					return
				}
				frac := min(max(float64(lx)/float64(b.W), 0), 1)
				ms := int64(frac * float64(m.DurationMs))
				a.seekPlayback(m, time.Duration(ms)*time.Millisecond)
				if segID := a.segmentAtMs(ms); segID != 0 {
					a.scrollToSegID = segID
				}
			}
			held := false
			scrub.OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					held = true
				case ui.PointerMove:
					if !held {
						return
					}
				case ui.PointerRelease, ui.PointerCancel:
					held = false
					return
				}
				seekAt(ev.X)
				kit.Changed()
			})

			if len(a.segs) > 0 {
				a.waveformSegmentLane(t, m, activeID, laneH)
			}
			if !compact {
				stepMs := waveTickStepMs(m.DurationMs)
				ui.Box().Style(style.Width(style.Fill), style.Height(16), style.Margin(4, 0, 0, 0), style.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
					for t := int64(0); t < m.DurationMs; t += stepMs {
						x := r.X + r.W*float32(t)/float32(m.DurationMs)
						if t > 0 {
							pt.Fill(ui.Rect{X: x - 0.5, Y: r.Y, W: 1, H: 4}, p.Label3.Alpha(0.5), 0)
						}
						lbl := fmtDuration(t)
						layout := pt.ShapeText(lbl, style.Of(style.FontSize(10), style.FontFeatures("tnum")), 0)
						lw := layout.Width
						tx := x - lw/2
						if t == 0 {
							tx = x
						}
						tx = min(max(r.X, tx), r.X+r.W-lw)
						pt.Text(layout, tx, r.Y+5, p.Label3)
					}
				})
			}
		})
	})
}

// waveformSegmentLane draws the transcript segments as clickable clip blocks on
// the exact time scale of the waveform above them, without numbered buttons.
func (a *App) waveformSegmentLane(t *ui.Theme, m library.Media, activeID int64, laneH float32) {
	p := pal(t)
	laneW := max(float32(0), a.playerStageW-2*waveWellPadX)
	rects := waveSegmentRects(a.segs, laneW, m.DurationMs)

	ui.Row().Style(style.Width(style.Fill), style.Height(laneH), style.Margin(4, 0, 0, 0), style.Padding(2, 0, 2, 0), style.Radius(5), style.Background(p.Label.Alpha(0.05)), style.NoShrink(true)).Children(func() {
		cursor := float32(0)
		for i, seg := range a.segs {
			left, w := rects[i][0], rects[i][1]
			if delta := left - cursor; delta > 0 {
				ui.Box().Style(style.Width(delta), style.NoShrink(true))
			}
			cursor = left + w

			isActive := seg.ID == activeID
			tip := fmtDuration(seg.StartMs)
			if seg.Text != "" {
				tip += " · " + seg.Text
			}
			radius := float32(3)
			if w < 6 {
				radius = 1.5
			}
			blk := ui.ButtonBase().Key(seg.ID).Label(a.tr("Seek to ")+fmtDuration(seg.StartMs)).Tooltip(tip).
				Style(style.Width(w), style.Height(laneH-4), style.Radius(radius), style.NoShrink(true), style.Cursor(style.CursorPointer))
			switch {
			case isActive:
				blk.Style(style.Background(p.Accent))
			default:
				blk.Style(style.Background(p.Label.Alpha(0.20)), style.Hover(style.Background(p.Label.Alpha(0.28))))
			}
			blk.OnClick(func() {
				defer kit.Changed()
				a.tab = tabTranscript
				a.scrollToSegID = seg.ID
				a.seekPlayback(m, time.Duration(seg.StartMs)*time.Millisecond)
			})
		}
		ui.Spacer()
	})
}

// segmentAtMs returns the segment containing ms, or the closest preceding one.
func (a *App) segmentAtMs(ms int64) int64 {
	var best int64
	for _, seg := range a.segs {
		if ms >= seg.StartMs && ms < max(seg.EndMs, seg.StartMs+1) {
			return seg.ID
		}
		if seg.StartMs <= ms {
			best = seg.ID
		}
	}
	return best
}
