package native

import (
	"image"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// asciiMode selects which Ottr-themed generative ASCII mosaic to draw.
type asciiMode int

const (
	asciiModeOnboarding asciiMode = iota // vertical showcase card on the left of onboarding
	asciiModeSubtitles                   // widescreen ambient backdrop behind the live subtitle preview
)

// asciiArtState holds the cached offscreen RGBA bitmap for one animated ASCII
// mosaic surface so we reuse the allocation across frames at ~20 fps.
type asciiArtState struct {
	bmp      *ui.Bitmap
	pix      []byte
	cols     int
	rows     int
	lastTick int64
	mode     asciiMode
}

const (
	asciiGlyphW = 5
	asciiGlyphH = 7
	asciiCellW  = 7  // 5px glyph + 2px horizontal kerning
	asciiCellH  = 10 // 7px glyph + 3px vertical leading
)

// asciiRamp maps normalized field intensity [0,1] to crisp monospace glyphs.
var asciiRamp = []byte{' ', '.', ':', '-', '~', '=', '+', '*', 'o', 'x', '#', '%', '@'}

// asciiGlyphs stores crisp 5x7 pixel bitmaps (5 bits per row, MSB on the left)
// for every character in asciiRamp so the mosaic renders identically on macOS
// and Windows without font-metric drift or per-cell text draw overhead.
var asciiGlyphs = map[byte][asciiGlyphH]uint8{
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	':': {0x00, 0x0C, 0x0C, 0x00, 0x0C, 0x0C, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	'~': {0x00, 0x00, 0x0D, 0x16, 0x00, 0x00, 0x00},
	'=': {0x00, 0x00, 0x1F, 0x00, 0x1F, 0x00, 0x00},
	'+': {0x00, 0x04, 0x04, 0x1F, 0x04, 0x04, 0x00},
	'*': {0x00, 0x15, 0x0E, 0x1F, 0x0E, 0x15, 0x00},
	'o': {0x00, 0x00, 0x0E, 0x11, 0x11, 0x11, 0x0E},
	'x': {0x00, 0x00, 0x11, 0x0A, 0x04, 0x0A, 0x11},
	'#': {0x0A, 0x0A, 0x1F, 0x0A, 0x1F, 0x0A, 0x0A},
	'%': {0x19, 0x1A, 0x04, 0x04, 0x0B, 0x13, 0x00},
	'@': {0x0E, 0x11, 0x17, 0x15, 0x17, 0x10, 0x0E},
}

// drawOttrASCII paints an animated Ottr-themed acoustic mosaic ASCII artwork
// inside r and requests smooth 20 fps animation frames.
func (s *asciiArtState) drawOttrASCII(p *ui.Painter, r ui.Rect, radius float32, mode asciiMode, dark bool) {
	if r.W < 16 || r.H < 16 {
		return
	}
	p.AnimationFrameRate(20)

	// Target crisp cell size in DIPs.
	dipCellW := float32(9.0)
	dipCellH := float32(13.0)
	if mode == asciiModeSubtitles {
		dipCellW = 8.5
		dipCellH = 12.0
	}
	cols := clampInt(int(r.W/dipCellW), 16, 96)
	rows := clampInt(int(r.H/dipCellH), 10, 64)

	now := p.Now()
	if now.IsZero() {
		now = time.Unix(0, 0)
	}
	// Quantize to 50ms ticks (20 fps) to avoid redundant redraws within the same tick.
	tick := now.UnixNano() / int64(50*time.Millisecond)
	phase := float64(tick%12000) * 0.05

	if s.bmp == nil || s.cols != cols || s.rows != rows || s.lastTick != tick || s.mode != mode {
		s.render(cols, rows, phase, mode, dark)
		s.lastTick = tick
		s.mode = mode
	}

	p.Clip(r, radius, func() {
		src := ui.Rect{W: float32(cols * asciiCellW), H: float32(rows * asciiCellH)}
		p.ImageRegion(s.bmp, src, r, ui.ImageOptions{})
	})
}

func (s *asciiArtState) render(cols, rows int, t float64, mode asciiMode, dark bool) {
	w := cols * asciiCellW
	h := rows * asciiCellH
	need := w * h * 4
	if cap(s.pix) < need {
		s.pix = make([]byte, need)
	} else {
		s.pix = s.pix[:need]
	}

	// Background canvas: deep ink-slate so the colorful ASCII mosaic pops cleanly
	// in both light and dark themes.
	bgR, bgG, bgB := uint8(12), uint8(15), uint8(23)
	if mode == asciiModeSubtitles {
		bgR, bgG, bgB = 11, 14, 22
	} else if !dark {
		bgR, bgG, bgB = 15, 18, 28
	}
	for i := 0; i < len(s.pix); i += 4 {
		s.pix[i] = bgR
		s.pix[i+1] = bgG
		s.pix[i+2] = bgB
		s.pix[i+3] = 255
	}

	// Two drifting ripple centers (acoustic wave + water-ripple motif for Ottr).
	cx1 := 0.34 + 0.14*math.Sin(t*0.42)
	cy1 := 0.36 + 0.12*math.Cos(t*0.35)
	cx2 := 0.68 + 0.13*math.Cos(t*0.31+1.3)
	cy2 := 0.64 + 0.11*math.Sin(t*0.47+0.7)

	aspect := float64(cols*asciiCellW) / math.Max(float64(rows*asciiCellH), 1)

	for row := 0; row < rows; row++ {
		ny := (float64(row) + 0.5) / float64(rows)
		for col := 0; col < cols; col++ {
			nx := (float64(col) + 0.5) / float64(cols)

			// Mosaic tile coordinate adds subtle sculptural block rhythm inspired by
			// generative ASCII mosaic shaders without losing organic wave flow.
			mx := math.Floor(nx*14.0) / 14.0
			my := math.Floor(ny*14.0) / 14.0
			mosaicShift := 0.12 * math.Sin(mx*9.0+my*7.0+t*0.65)

			// 1) Flowing acoustic sound-river ribbon sweeping across the frame.
			riverY := 0.50 + 0.16*math.Sin(nx*4.8-t*0.85) + 0.08*math.Cos(nx*9.2+t*0.55)
			distRiver := math.Abs(ny - riverY)
			river := math.Exp(-distRiver * distRiver * 16.0)

			// 2) Harmonic voice-band interference waves.
			waveA := 0.5 + 0.5*math.Sin(nx*7.5+ny*3.2-t*0.95+mosaicShift)
			waveB := 0.5 + 0.5*math.Cos(nx*4.2-ny*6.4+t*0.72)

			// 3) Concentric water/sound ripples around two drifting focal points.
			dx1, dy1 := (nx-cx1)*aspect, ny-cy1
			d1 := math.Sqrt(dx1*dx1 + dy1*dy1)
			rip1 := (0.5 + 0.5*math.Sin(d1*17.0-t*1.65)) * math.Exp(-d1*1.45)

			dx2, dy2 := (nx-cx2)*aspect, ny-cy2
			d2 := math.Sqrt(dx2*dx2 + dy2*dy2)
			rip2 := (0.5 + 0.5*math.Sin(d2*15.0-t*1.35+1.1)) * math.Exp(-d2*1.55)

			energy := 0.36*river + 0.24*waveA + 0.16*waveB + 0.34*rip1 + 0.28*rip2
			if mode == asciiModeSubtitles {
				// Keep the lower third calmer & darker so live subtitle overlay text
				// remains effortlessly readable.
				fade := 1.0 - 0.52*smoothstep(0.48, 0.96, ny)
				energy = energy * 0.84 * fade
			}
			// Soft edge vignette so the ASCII mosaic feels framed inside the card.
			ex := (nx - 0.5) * 2.0
			ey := (ny - 0.5) * 2.0
			vig := 1.0 - 0.28*(ex*ex+ey*ey)
			energy = clamp01(energy * math.Max(vig, 0.35))

			idx := int(math.Round(energy * float64(len(asciiRamp)-1)))
			if idx <= 0 {
				continue
			}
			if idx >= len(asciiRamp) {
				idx = len(asciiRamp) - 1
			}
			glyph := asciiGlyphs[asciiRamp[idx]]

			// Color mapping: deep indigo -> ocean teal -> luminous cyan -> warm amber/coral crests.
			tone := clamp01(0.55*energy + 0.30*river + 0.15*math.Sin(nx*3.5+ny*2.2+t*0.4))
			cr, cg, cb := ottrASCIIPalette(tone, energy, mode)

			baseX := col * asciiCellW
			baseY := row * asciiCellH
			for gy := 0; gy < asciiGlyphH; gy++ {
				bits := glyph[gy]
				if bits == 0 {
					continue
				}
				py := baseY + gy + 1
				rowOff := py * w * 4
				for gx := 0; gx < asciiGlyphW; gx++ {
					if bits&(1<<(asciiGlyphW-1-gx)) == 0 {
						continue
					}
					off := rowOff + (baseX+gx+1)*4
					s.pix[off] = cr
					s.pix[off+1] = cg
					s.pix[off+2] = cb
					s.pix[off+3] = 255
				}
			}
		}
	}

	s.cols = cols
	s.rows = rows
	s.bmp = ui.NewBitmap(&image.RGBA{Pix: s.pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
}

func ottrASCIIPalette(tone, energy float64, mode asciiMode) (uint8, uint8, uint8) {
	// 5-stop Ottr acoustic spectrum:
	// 0.00: deep slate-indigo (#28385E)
	// 0.32: ocean teal        (#14919B)
	// 0.62: electric cyan     (#38BDF8)
	// 0.84: warm amber-coral  (#F59E0B)
	// 1.00: crisp mist white  (#F8FAFC)
	type rgb struct{ r, g, b float64 }
	stops := [5]rgb{
		{42, 58, 96},
		{20, 148, 158},
		{56, 189, 248},
		{245, 166, 35},
		{244, 248, 255},
	}
	if mode == asciiModeSubtitles {
		// Calmer twilight spectrum for subtitle overlay legibility.
		stops = [5]rgb{
			{36, 48, 82},
			{45, 118, 152},
			{96, 165, 250},
			{167, 139, 250},
			{226, 232, 240},
		}
	}
	pos := tone * float64(len(stops)-1)
	i := int(pos)
	if i >= len(stops)-1 {
		i = len(stops) - 2
	}
	f := pos - float64(i)
	a, b := stops[i], stops[i+1]
	// Modulate brightness slightly by energy so sparse dots recede naturally.
	lum := 0.45 + 0.55*energy
	r := clampByte((a.r + (b.r-a.r)*f) * lum)
	g := clampByte((a.g + (b.g-a.g)*f) * lum)
	bl := clampByte((a.b + (b.b-a.b)*f) * lum)
	return r, g, bl
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
