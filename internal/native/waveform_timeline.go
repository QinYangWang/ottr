package native

import (
	"context"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

const (
	waveformBuckets   = 150
	waveformBarHeight = 68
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
		wave := 0.5 + 0.35*math.Sin(float64(i)*0.43) + 0.15*math.Cos(float64(i)*1.17)
		if speaking {
			out[i] = float32(min(0.95, max(0.22, wave)))
		} else {
			out[i] = float32(0.08 + 0.08*math.Abs(math.Sin(float64(i)*0.7)))
		}
	}
	return out
}

// waveformTimeline renders the audio waveform scrubber and proportional
// numbered subtitle blocks directly below the video player.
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

	barIdle := p.Label.Alpha(0.22)
	barPlayed := p.Accent.Alpha(0.85)
	playhead := p.Accent

	ui.Column().Label(a.tr("Timeline")).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(120), style.Radius(kit.RadiusCard), style.BorderWidth(1), style.BorderColor(p.Separator), style.Background(p.Cell), style.Padding(12, 14, 12, 14), style.Gap(10)).Children(func() {
		// Compact header row: "Timeline" on left, scrub hint on right.
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Text(a.tr("Timeline")).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.Label2))
			ui.Spacer()
			ui.Text(a.tr("Select a subtitle or scrub the waveform")).Style(style.FontSize(11), style.TextColor(p.Label3))
		})

		// Waveform scrub track integrated inside the card, stretching to fill
		// available vertical space so the timeline bottom aligns with the
		// right-hand transcript card.
		scrub := ui.ButtonBase().Key("wave-scrub").Label(a.tr("Scrub waveform")).Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(64), style.Radius(kit.RadiusSM), style.Background(p.Fill), style.Cursor(style.CursorPointer))
		scrub.Draw(func(pt *ui.Painter, r ui.Rect) {
			padX := float32(8)
			innerW := r.W - padX*2
			if innerW <= 0 || len(peaks) == 0 {
				return
			}
			n := len(peaks)
			step := innerW / float32(n)
			barW := max(1.5, min(2.8, step*0.55))
			midY := r.Y + r.H/2
			maxHalf := (r.H - 10) / 2
			playX := r.X + padX + innerW*progress

			for i, amp := range peaks {
				cx := r.X + padX + (float32(i)+0.5)*step
				h := max(3, amp*maxHalf*2)
				col := barIdle
				if cx <= playX {
					col = barPlayed
				}
				pt.Fill(ui.Rect{X: cx - barW/2, Y: midY - h/2, W: barW, H: h}, col, barW/2)
			}
			// Crisp accent playhead line.
			pt.Fill(ui.Rect{X: playX - 1, Y: r.Y + 3, W: 2, H: r.H - 6}, playhead, 1)
		})
		seekAt := func(lx float32) {
			b := scrub.Bounds()
			if b.W <= 16 {
				return
			}
			frac := min(max(float64(lx-8)/float64(b.W-16), 0), 1)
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

		// Subtitle segment chips aligned proportionally under the waveform.
		if len(a.segs) == 0 {
			return
		}
		a.waveformSegmentStrip(t, m, activeID)
	})
}

func (a *App) waveformSegmentStrip(t *ui.Theme, m library.Media, activeID int64) {
	p := pal(t)

	const (
		gap      = float32(4)
		minBlock = float32(28)
		chipH    = float32(22)
	)
	weights := make([]float32, len(a.segs))
	var totalWeight float32
	for i, seg := range a.segs {
		d := seg.EndMs - seg.StartMs
		if d < 500 {
			d = 1000
		}
		w := float32(d)
		weights[i] = w
		totalWeight += w
	}

	renderBlocks := func(fillWidth bool) {
		row := ui.Row().Style(style.Height(chipH), style.Gap(gap), style.Align(style.Center))
		if fillWidth {
			row.Style(style.Width(style.Fill))
		}
		row.Children(func() {
			for i, seg := range a.segs {
				isActive := seg.ID == activeID
				num := strconv.Itoa(i + 1)
				tip := fmtDuration(seg.StartMs)
				if seg.Text != "" {
					tip += " · " + seg.Text
				}
				blk := ui.ButtonBase().Key(seg.ID).Style(style.Height(chipH), style.MinWidth(minBlock), style.Radius(kit.RadiusXS), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).Label(a.tr("Seek to ") + fmtDuration(seg.StartMs)).Tooltip(tip)

				if fillWidth {
					blk.Style(style.Grow(max(weights[i]/max(totalWeight, 1)*float32(len(a.segs)), 0.4)), style.Basis(0))
				} else {
					avg := totalWeight / float32(max(len(a.segs), 1))
					ratio := min(max(weights[i]/max(avg, 1), 0.7), 2.5)
					blk.Style(style.Width(max(minBlock, 42*ratio)), style.NoShrink(true))
				}
				ink := p.Label3
				hoverInk := ink
				switch {
				case isActive:
					blk.Style(style.Background(p.AccentSoft), style.BorderWidth(1), style.BorderColor(p.Accent.Alpha(0.55)))
					ink = p.Accent
				default:
					blk.Group().Style(style.Background(p.Fill), style.Hover(style.Background(p.Hover)))
					hoverInk = p.Label
				}
				if isActive && !fillWidth && activeID != a.lastWaveActiveSeg {
					blk.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
				blk.Children(func() {
					mono(ui.Text(num)).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(ink), style.GroupHover(style.TextColor(hoverInk)), style.SingleLine(true))
				})
				blk.OnClick(func() {
					defer kit.Changed()

					a.tab = tabTranscript
					a.scrollToSegID = seg.ID
					a.seekPlayback(m, time.Duration(seg.StartMs)*time.Millisecond)
				})
			}
		})
	}

	if len(a.segs) <= 18 {
		renderBlocks(true)
		a.lastWaveActiveSeg = activeID
		return
	}
	kit.ScrollView("waveform_timeline/1").Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.Height(chipH+6)).Key("wave-segs-scroll").Children(func() {
		renderBlocks(false)
	})
	a.lastWaveActiveSeg = activeID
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
