package native

import (
	"image"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// asciiMode selects which Ottr-themed generative mosaic to draw.
type asciiMode int

const (
	asciiModeOnboarding asciiMode = iota // vertical block-pixel showcase card on the left of onboarding
	asciiModeSubtitles                   // widescreen ambient ASCII backdrop behind the live subtitle preview
)

// asciiArtState holds the cached offscreen RGBA bitmap for one animated mosaic
// surface so we reuse the allocation across frames at ~20 fps.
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

	pixelCell = 6 // square cell of the onboarding otter: 5px block + 1px seam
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

// artCellSize returns the bitmap size of one mosaic cell for a mode: square
// blocks for the onboarding otter, monospace tiles for the subtitle backdrop.
func artCellSize(mode asciiMode) (int, int) {
	if mode == asciiModeOnboarding {
		return pixelCell, pixelCell
	}
	return asciiCellW, asciiCellH
}

// drawOttrASCII paints an animated Ottr-themed acoustic mosaic artwork inside
// r and requests smooth 20 fps animation frames: a block-pixel otter on
// onboarding, an ASCII sound-wave backdrop behind live subtitles.
func (s *asciiArtState) drawOttrASCII(p *ui.Painter, r ui.Rect, radius float32, mode asciiMode, dark bool) {
	if r.W < 16 || r.H < 16 {
		return
	}
	p.AnimationFrameRate(20)

	// Target crisp cell size in DIPs.
	dipCellW := float32(asciiCellW)
	dipCellH := float32(asciiCellH)
	maxRows := 76
	if mode == asciiModeOnboarding {
		dipCellW, dipCellH = pixelCell, pixelCell
		maxRows = 128
	} else if mode == asciiModeSubtitles {
		dipCellW = 8.5
		dipCellH = 12.0
	}
	cols := clampInt(int(r.W/dipCellW), 24, 96)
	rows := clampInt(int(r.H/dipCellH), 16, maxRows)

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
		cw, ch := artCellSize(mode)
		src := ui.Rect{W: float32(cols * cw), H: float32(rows * ch)}
		p.ImageRegion(s.bmp, src, r, ui.ImageOptions{})
	})
}

func (s *asciiArtState) render(cols, rows int, t float64, mode asciiMode, dark bool) {
	cw, ch := artCellSize(mode)
	w := cols * cw
	h := rows * ch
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

	if mode == asciiModeOnboarding {
		s.renderOtterPixels(cols, rows, w, h, t)
		img := &image.RGBA{Pix: s.pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		if s.bmp != nil && s.cols == cols && s.rows == rows {
			s.bmp.Update(img)
		} else {
			s.bmp = ui.NewBitmap(img)
		}
		s.cols = cols
		s.rows = rows
		return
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

	img := &image.RGBA{Pix: s.pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	if s.bmp != nil && s.cols == cols && s.rows == rows {
		s.bmp.Update(img)
	} else {
		s.bmp = ui.NewBitmap(img)
	}
	s.cols = cols
	s.rows = rows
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

// renderOtterPixels draws an animated, shaded block-pixel portrait of a sea
// otter floating in rippling water while cradling a glowing cyan Ottr sound
// orb. Every lit cell is a solid square block with a 1 px dark seam, so the
// picture reads as pixel art rather than ASCII characters.
func (s *asciiArtState) renderOtterPixels(cols, rows, w, h int, t float64) {
	fw, fh := float64(w), float64(h)
	scale := math.Min(fw, fh)
	if scale <= 0 {
		return
	}

	// Gentle floating bob and occasional eye blink (~every 5.2s).
	bobY := 0.014 * math.Sin(t*1.35)
	blinkCycle := math.Mod(t, 5.2)
	eyeScaleY := 1.0
	if blinkCycle > 4.95 && blinkCycle < 5.15 {
		eyeScaleY = 0.22
	}
	orbPulse := 0.5 + 0.5*math.Sin(t*2.4)

	const block = pixelCell - 1
	for row := 0; row < rows; row++ {
		ny := (float64(row) + 0.5) / float64(rows)
		for col := 0; col < cols; col++ {
			nx := (float64(col) + 0.5) / float64(cols)

			// Aspect-corrected coordinates centered on the otter.
			px := (nx - 0.50) * (fw / scale)
			py := (ny - 0.52) * (fh / scale)
			oy := py - bobY
			ax := math.Abs(px)

			// Water surface line lapping gently around the otter's lower chest.
			waterLine := 0.26 + 0.018*math.Sin(px*6.5-t*1.4) + 0.010*math.Cos(px*11.0+t*0.9)

			// --- Otter anatomical SDFs (negative = inside) ---
			headD := ellipseDist(px, oy+0.165, 0.285, 0.248)
			earD := circleDist(ax-0.250, oy+0.285, 0.068)
			innerEarD := circleDist(ax-0.250, oy+0.285, 0.034)
			bodyD := ellipseDist(px, oy-0.20, 0.365, 0.315)
			// Blend head and body smoothly at the neck.
			torsoD := smin(headD, bodyD, 0.075)
			otterD := math.Min(torsoD, earD)

			// Cute cheeks, muzzle, and cream chest bib.
			muzzleD := ellipseDist(px, oy+0.065, 0.195, 0.115)
			cheekD := circleDist(ax-0.115, oy+0.055, 0.095)
			faceMaskD := smin(muzzleD, cheekD, 0.04)
			bellyD := ellipseDist(px, oy-0.17, 0.205, 0.195)

			// Eyes, nose, mouth, whiskers, paws, and glowing Ottr orb.
			eyeD := ellipseDist(ax-0.112, oy+0.190, 0.044, 0.046*eyeScaleY)
			eyeGlintD := circleDist(ax-0.098, oy+0.205, 0.016)
			noseD := ellipseDist(px, oy+0.095, 0.058, 0.038)
			// Cute 'w' smile below the nose.
			mouthL := math.Abs(circleDist(ax-0.042, oy+0.042, 0.038)) - 0.009
			mouthIn := oy > -0.050 && oy < -0.005 && ax < 0.082

			// Paws curled on chest holding the Ottr orb.
			pawD := ellipseDist(ax-0.148, oy-0.155, 0.082, 0.062)
			orbD := circleDist(px, oy-0.160, 0.076)

			// Whiskers: 3 subtle fanning lines on each side of the muzzle.
			whisker := false
			if ax > 0.16 && ax < 0.37 && oy > -0.11 && oy < 0.04 {
				for _, slope := range [3]float64{-0.16, 0.02, 0.20} {
					wy := -0.055 + (ax-0.16)*slope
					if math.Abs(oy-wy) < 0.011 {
						whisker = true
						break
					}
				}
			}

			drawn := false
			var cr, cg, cb uint8

			// Submerge bottom of torso smoothly under the animated waterline.
			inOtter := otterD < 0 && oy < waterLine+0.035

			switch {
			case orbD < 0:
				// Glowing cyan Ottr sound orb held between the otter's paws.
				rad := clamp01(1.0 - (orbD / -0.076))
				drawn = true
				cr = clampByte(75 + 170*(1.0-rad) + 20*orbPulse)
				cg = clampByte(205 + 50*(1.0-rad))
				cb = 255

			case pawD < 0 && oy < waterLine+0.02:
				// Cute little paws with rich espresso-brown fur contrasting the cream chest.
				shade := clamp01(0.50 - (oy-0.155)*2.4 - (ax-0.148)*1.5)
				drawn = true
				cr, cg, cb = otterFurColor(0.16 + 0.28*shade)

			case inOtter && eyeD < 0:
				// Glossy dark eyes with bright white glint.
				drawn = true
				if eyeGlintD < 0 && eyeScaleY > 0.5 {
					cr, cg, cb = 248, 250, 255
				} else {
					cr, cg, cb = 22, 20, 28
				}

			case inOtter && noseD < 0:
				// Classic rounded-triangle dark otter nose with slight sheen on top.
				drawn = true
				if oy < -0.105 && ax < 0.025 {
					cr, cg, cb = 92, 72, 64
				} else {
					cr, cg, cb = 26, 18, 18
				}

			case inOtter && mouthIn && mouthL < 0:
				drawn = true
				cr, cg, cb = 52, 34, 26

			case whisker:
				drawn = true
				cr, cg, cb = 238, 224, 200

			case inOtter:
				// Natural 3D-like fur shading with directional top-left studio light.
				light := clamp01(0.60 - px*0.42 - (oy+0.12)*0.48)
				furTex := 0.08 * math.Sin(px*34.0+oy*18.0)
				isCream := faceMaskD < 0 || (bellyD < 0 && oy > -0.02)
				isInnerEar := innerEarD < 0

				var tone float64
				if isInnerEar {
					tone = 0.16 + 0.18*light
				} else if isCream {
					tone = 0.70 + 0.26*light + furTex
				} else {
					tone = 0.34 + 0.34*light + furTex
				}
				// Soft edge darkening along the silhouette so the otter pops cleanly.
				edge := clamp01(-otterD / 0.06)
				tone = clamp01(tone * (0.68 + 0.32*edge))

				// Soft ambient cyan bounce light from the orb onto chest & chin.
				orbDist := math.Hypot(px, oy-0.165)
				orbBounce := math.Exp(-orbDist*orbDist*28.0) * (0.45 + 0.35*orbPulse)

				drawn = true
				cr, cg, cb = otterFurColor(tone)
				if orbBounce > 0.05 {
					cr = clampByte(float64(cr)*(1-orbBounce*0.4) + 56*orbBounce)
					cg = clampByte(float64(cg)*(1-orbBounce*0.2) + 210*orbBounce)
					cb = clampByte(float64(cb)*(1-orbBounce*0.1) + 255*orbBounce)
				}

			default:
				// Background: animated rippling water below & serene starry acoustic night above.
				if py >= waterLine-0.06 {
					// Concentric water ripples radiating around the floating otter.
					rd := math.Hypot(px*0.85, (py-0.25)*2.1)
					rip := 0.5 + 0.5*math.Sin(rd*18.0-t*2.1)
					flow := 0.5 + 0.5*math.Sin(px*8.0+py*5.0-t*1.2)
					depth := smoothstep(waterLine-0.06, 0.72, py)
					energy := clamp01((0.30 + 0.45*rip + 0.25*flow) * (0.55 + 0.45*depth))

					// Soft edge vignette.
					ex, ey := (nx-0.5)*2.0, (ny-0.5)*2.0
					vig := math.Max(1.0-0.30*(ex*ex+ey*ey), 0.35)
					energy *= vig

					if energy < 0.14 {
						continue
					}
					drawn = true
					// Deep ocean teal -> luminous cyan water crests.
					cr = clampByte(18 + 46*energy)
					cg = clampByte(88 + 122*energy)
					cb = clampByte(138 + 108*energy)
				} else {
					// Calm night sky with subtle acoustic halo & gentle drifting sparkles.
					haloD := math.Hypot(px, oy+0.08)
					halo := math.Exp(-haloD*haloD*3.2) * (0.45 + 0.20*math.Sin(haloD*10.0-t*1.1))
					twinkle := 0.5 + 0.5*math.Sin(float64(col)*12.9898+float64(row)*78.233+t*0.9)
					energy := clamp01(halo*0.55 + math.Pow(twinkle, 9.0)*0.45)
					if energy < 0.13 {
						continue
					}
					drawn = true
					cr = clampByte(42 + 88*energy)
					cg = clampByte(72 + 125*energy)
					cb = clampByte(132 + 110*energy)
				}
			}

			if !drawn {
				continue
			}
			baseX := col * pixelCell
			baseY := row * pixelCell
			for by := 0; by < block; by++ {
				rowOff := (baseY+by)*w*4 + baseX*4
				for bx := 0; bx < block; bx++ {
					off := rowOff + bx*4
					s.pix[off] = cr
					s.pix[off+1] = cg
					s.pix[off+2] = cb
					s.pix[off+3] = 255
				}
			}
		}
	}
}

func circleDist(x, y, r float64) float64 {
	return math.Hypot(x, y) - r
}

func ellipseDist(x, y, rx, ry float64) float64 {
	return (math.Hypot(x/rx, y/ry) - 1.0) * math.Min(rx, ry)
}

func smin(a, b, k float64) float64 {
	h := clamp01(0.5 + 0.5*(b-a)/k)
	return b*(1-h) + a*h - k*h*(1-h)
}

func pickRamp(v float64) byte {
	idx := int(math.Round(clamp01(v) * float64(len(asciiRamp)-1)))
	if idx < 0 {
		return ' '
	}
	if idx >= len(asciiRamp) {
		idx = len(asciiRamp) - 1
	}
	return asciiRamp[idx]
}

// otterFurColor maps normalized fur brightness [0,1] from deep chestnut shadow
// through warm caramel fur to soft cream cheeks & belly.
func otterFurColor(v float64) (uint8, uint8, uint8) {
	type rgb struct{ r, g, b float64 }
	stops := [4]rgb{
		{74, 48, 34},    // deep espresso brown
		{142, 94, 58},   // warm chestnut otter fur
		{204, 152, 102}, // golden honey midtone
		{245, 226, 196}, // soft cream cheeks & muzzle
	}
	pos := clamp01(v) * float64(len(stops)-1)
	i := int(pos)
	if i >= len(stops)-1 {
		i = len(stops) - 2
	}
	f := pos - float64(i)
	a, b := stops[i], stops[i+1]
	return clampByte(a.r + (b.r-a.r)*f),
		clampByte(a.g + (b.g-a.g)*f),
		clampByte(a.b + (b.b-a.b)*f)
}
