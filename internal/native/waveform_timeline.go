package native

import (
	"context"
	"math"
	"strconv"
	"time"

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
func (a *App) waveformTimeline(c *ui.Context, t *ui.Theme, m library.Media) {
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

	// Warm gold playhead & active subtitle highlight (matching reference style)
	// in dark mode, with crisp high-contrast inks in both light and dark modes.
	highlightFill := ui.Hex("#F2D04B")
	highlightInk := ui.Hex("#111111")
	trackBG := p.Grouped
	barIdle := p.Label.Alpha(0.28)
	barPlayed := p.Label.Alpha(0.55)
	if t.Dark {
		trackBG = ui.Hex("#101216")
		barIdle = ui.RGBA(255, 255, 255, 0.28)
		barPlayed = ui.RGBA(255, 255, 255, 0.56)
	}

	ui.Column(c).Label(a.tr("Timeline")).FillWidth().Shrink(0).Gap(8).Children(func() {
		// Header row: "Timeline" on left, scrub hint on right.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Timeline")).FontSize(12).FontWeight(500).TextColor(p.Label2)
			ui.Spacer(c)
			ui.Text(c, a.tr("Select a subtitle or scrub the waveform")).FontSize(11).TextColor(p.Label3)
		})

		// Waveform scrub box.
		scrub := ui.ButtonBase(c.Key("wave-scrub")).Label(a.tr("Scrub waveform")).FillWidth().
			Height(waveformBarHeight).Radius(kit.RadiusCard).Border(1, p.Separator).
			Background(trackBG).Cursor(ui.CursorPointer)
		scrub.Draw(func(pt *ui.Painter, r ui.Rect) {
			padX := float32(8)
			innerW := r.W - padX*2
			if innerW <= 0 || len(peaks) == 0 {
				return
			}
			n := len(peaks)
			step := innerW / float32(n)
			barW := max(1.5, min(3.0, step*0.58))
			midY := r.Y + r.H/2
			maxHalf := (r.H - 12) / 2
			playX := r.X + padX + innerW*progress

			for i, amp := range peaks {
				cx := r.X + padX + (float32(i)+0.5)*step
				h := max(4, amp*maxHalf*2)
				col := barIdle
				if cx <= playX {
					col = barPlayed
				}
				pt.Fill(ui.Rect{X: cx - barW/2, Y: midY - h/2, W: barW, H: h}, col, barW/2)
			}
			// Playhead vertical line.
			pt.Fill(ui.Rect{X: playX - 1, Y: r.Y + 3, W: 2, H: r.H - 6}, highlightFill, 1)
		})
		seekAt := func() {
			lx, _, ok := scrub.PointerPosition()
			b := scrub.Bounds()
			if !ok || b.W <= 16 {
				return
			}
			frac := min(max(float64(lx-8)/float64(b.W-16), 0), 1)
			ms := int64(frac * float64(m.DurationMs))
			a.seekPlayback(m, time.Duration(ms)*time.Millisecond)
			if segID := a.segmentAtMs(ms); segID != 0 {
				a.scrollToSegID = segID
			}
		}
		if _, _, dragging := scrub.Dragged(); dragging {
			seekAt()
		} else if scrub.Clicked() {
			seekAt()
		}

		// Subtitle segment blocks aligned proportionally under the waveform.
		if len(a.segs) == 0 {
			return
		}
		a.waveformSegmentStrip(c, t, m, activeID, highlightFill, highlightInk)
	})
}

func (a *App) waveformSegmentStrip(c *ui.Context, t *ui.Theme, m library.Media, activeID int64, activeFill, activeInk ui.Color) {
	p := pal(t)
	segBorder := p.Separator2
	segBG := p.Cell
	if t.Dark {
		segBG = ui.Hex("#16181D")
	}

	const (
		gap      = float32(4)
		minBlock = float32(34)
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
		row := ui.Row(c).Height(28).Gap(gap).AlignItems(ui.Center)
		if fillWidth {
			row.FillWidth()
		}
		row.Children(func() {
			for i, seg := range a.segs {
				isActive := seg.ID == activeID
				num := strconv.Itoa(i + 1)
				tip := fmtDuration(seg.StartMs)
				if seg.Text != "" {
					tip += " · " + seg.Text
				}
				blk := ui.ButtonBase(c.Key(seg.ID)).Height(28).MinWidth(minBlock).
					Label(a.tr("Seek to ") + fmtDuration(seg.StartMs)).Tooltip(tip).
					Radius(kit.RadiusSM).Center().Cursor(ui.CursorPointer)
				if fillWidth {
					blk.Grow(max(weights[i]/max(totalWeight, 1)*float32(len(a.segs)), 0.4)).Basis(0)
				} else {
					avg := totalWeight / float32(max(len(a.segs), 1))
					ratio := min(max(weights[i]/max(avg, 1), 0.7), 2.5)
					blk.Width(max(minBlock, 46*ratio)).Shrink(0)
				}
				ink := p.Label2
				switch {
				case isActive:
					blk.Background(activeFill).Border(1, activeFill)
					ink = activeInk
				case blk.Hovered():
					blk.Background(p.Hover).Border(1, p.Label3)
					ink = p.Label
				default:
					blk.Background(segBG).Border(1, segBorder)
				}
				if isActive && !fillWidth && activeID != a.lastWaveActiveSeg {
					blk.ScrollIntoView()
				}
				blk.Children(func() {
					mono(ui.Text(c, num)).FontSize(11).FontWeight(600).TextColor(ink).SingleLine()
				})
				if blk.Clicked() {
					a.tab = tabTranscript
					a.scrollToSegID = seg.ID
					a.seekPlayback(m, time.Duration(seg.StartMs)*time.Millisecond)
				}
			}
		})
	}

	if len(a.segs) <= 18 {
		renderBlocks(true)
		a.lastWaveActiveSeg = activeID
		return
	}
	ui.ScrollHorizontal(c.Key("wave-segs-scroll")).FillWidth().Height(34).Children(func() {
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
