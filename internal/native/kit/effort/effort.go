// Package effort is the thinking-level slider: a track that steps from its
// first level to its last with a brain for a thumb, the level named on its
// right, and at the last level Galaxy, where the brain bursts, the track
// shakes and fills with twinkling pixels and dotted rays stream out of the
// brain.
//
// It is ported from MyGo's examples/effort-slider (github.com/egoist/mygo,
// MIT License, Copyright (c) 2026 MyGo contributors), which redraws ozzy's
// "galaxy brain effort slider" demo. The demo's track sits on a card with a
// title and captions; this one is the track alone, as wide as it is given,
// its levels and their names the caller's.
package effort

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// The slider's parts, in DIPs from its top left corner. The track is the
// demo's, 20 DIPs high; the box is as high as the brain grows in Galaxy.
const (
	boxH = 36

	trackX, trackH, trackRadius = 4, 20, 5
	trackY                      = (boxH - trackH) / 2

	// The ticks of the levels span the track 11 DIPs in from its ends; the
	// recommended one is a bar.
	tickInset, tickSize = 11, 3.0
	barH                = 10

	// The thumb's center goes from 8 DIPs in from the track's start to as
	// far from its end.
	stopInset    = 8
	brainSize    = 24
	galaxyBrain  = 32.0 // the brain's size in Galaxy
	brainY       = trackY + trackH/2 + 0.5
	galaxyBrainY = trackY + trackH/2 + 0.1

	// The fill ends under the brain, short of its center.
	fillInset = 10

	// The level's name is this far right of the track.
	labelGap = 16

	// Galaxy's rays and glow reach past the track, but only this far, and
	// stop short of the level's name on the right: the slider sits in a
	// dialog.
	spill = 12
)

// palette is the slider's colors: the track is a control's fill, like the
// fields beside it, and the rest the demo's on a dark theme, the app's on a
// light one.
type palette struct {
	track, value, dot, bar, galaxy style.Color
}

func colorsOf(t *ui.Theme) palette {
	p := kit.P(t)
	if t.Dark {
		return palette{track: p.Fill, value: style.Hex("#e5e5e5"), dot: style.Hex("#525252"), bar: style.Hex("#5f5f5f"), galaxy: galaxyLabel}
	}
	return palette{track: p.Fill, value: p.Label, dot: p.Label4, bar: p.Label3, galaxy: p.Sky}
}

var (
	brainFill   = style.Hex("#fd92ba")
	brainStroke = style.Hex("#611836")

	// The fill shows a gradient across the whole track, pink to blue
	// violet, more opaque toward the thumb.
	fillFrom, fillTo         = style.Hex("#9f5a7a"), style.Hex("#6958a7")
	fillAlpha        float32 = 0.071
)

// The thumb eases to a level as CSS's cubic-bezier(0.19, 1, 0.22, 1)
// does, in half a second.
const moveTime = 500 * time.Millisecond

var moveEase = cubicBezier(0.19, 1, 0.22, 1)

// The label's letters come in one after another, rising, sharpening and
// fading in, as CSS's ease eases them; the old label goes up, blurs and
// fades out at once.
const (
	inStagger = 14500 * time.Microsecond
	inTime    = 320 * time.Millisecond
	outDelay  = 25 * time.Millisecond
	outTime   = 355 * time.Millisecond

	inY, inBlur   = 3.0, 1.8
	outY, outBlur = 3.4, 1.87
)

var labelEase = cubicBezier(0.25, 0.1, 0.25, 1)

// labelFont is the level's name: the body size of the system, medium.
var labelFont = ui.Font{Family: kit.SystemFont, Size: kit.TextBase, Weight: 500, Antialiased: true}

// sheet holds the level names' letters rasterized for blurring, from
// Prepare. Without it the letters come and go sharp.
var sheet *letterSheet

// Prepare rasterizes the letters of the level names the slider will show,
// in every language, so that they blur as they change. It draws a frame of
// its own, so it runs before the window opens, never within a frame.
func Prepare(names ...string) { sheet = newLetterSheet(labelFont, names...) }

// Labels is what the slider says, in the language the app shows.
type Labels struct {
	Name      string   // the slider's accessible name
	Help      string   // its tooltip
	Levels    []string // the levels' names, from the first; the last is Galaxy
	Recommend int      // the recommended level, drawn as a bar
}

// Slider is the slider's state: the level chosen, and the moves and changes
// still animating. The zero Slider is at the first level.
type Slider struct {
	value float64 // the level SliderBase sets

	level   int       // the level the thumb goes to
	from    float64   // where the thumb was when it set off
	movedAt time.Time // when it set off

	prev      int       // the level the label showed before
	changedAt time.Time // when the label changed

	galaxyAt, galaxyLeft time.Time // when the slider went Galaxy, and left it

	// settled is a level Set put the slider at, without moving there: in
	// Galaxy, its effects are already in.
	settled bool

	// While the pointer holds the thumb, it stays under the pointer, at
	// held levels, and the level is the nearest; let go, it eases there.
	holding bool
	held    float64

	repaint func() // paints the slider View shows anew
}

// Level is the level chosen.
func (s *Slider) Level() int { return s.level }

// Set puts the slider at level at once, as a dialog opening on a saved
// choice does.
func (s *Slider) Set(level int) {
	repaint := s.repaint
	*s = Slider{value: float64(level), level: level, prev: level, settled: true, repaint: repaint}
	if repaint != nil {
		repaint()
	}
}

// thumb returns where the thumb is at t, in levels, and whether it is
// still moving.
func (s *Slider) thumb(t time.Time) (float64, bool) {
	if s.holding {
		return s.held, false
	}
	k := float64(t.Sub(s.movedAt)) / float64(moveTime)
	if s.movedAt.IsZero() || k >= 1 {
		return float64(s.level), false
	}
	return s.from + (float64(s.level)-s.from)*moveEase(max(k, 0)), true
}

// setLevel sends the thumb to level l at t, top being Galaxy, and reports
// whether the level changed.
func (s *Slider) setLevel(l, top int, t time.Time) bool {
	if l == s.level {
		return false
	}
	s.from, _ = s.thumb(t)
	s.prev, s.changedAt = s.level, t
	switch {
	case l == top:
		s.galaxyAt, s.galaxyLeft = t, time.Time{}
	case s.level == top:
		s.galaxyLeft = t
	}
	s.level, s.movedAt = l, t
	s.value = float64(l)
	return true
}

// hold puts the thumb under the pointer, at pos levels, at t, and reports
// whether the level changed.
func (s *Slider) hold(pos float64, top int, t time.Time) bool {
	s.holding, s.held = true, min(max(pos, 0), float64(top))
	return s.setLevel(int(math.Round(s.held)), top, t)
}

// release lets the thumb go at t, to ease from where it was held to its
// level.
func (s *Slider) release(t time.Time) {
	if s.holding {
		s.holding = false
		s.from, s.movedAt = s.held, t
	}
}

// labelWidth is the room the widest of the level names takes.
func labelWidth(l Labels) float32 {
	var w float32
	for _, name := range l.Levels {
		w = max(w, shapeWord(name, labelFont).width)
	}
	return w
}

// trackWidth is how wide the track is in a slider w DIPs wide.
func trackWidth(w float32, l Labels) float32 {
	return max(w-2*trackX-labelGap-labelWidth(l), 4*stopInset)
}

// stops returns where the thumb's center is at level 0, from the slider's
// left, and how far it goes a level, in a slider w DIPs wide.
func stops(w float32, l Labels) (float32, float32) {
	return trackX + stopInset, (trackWidth(w, l) - 2*stopInset) / float32(len(l.Levels)-1)
}

// View draws the slider across the width of its parent and runs onChange
// with the level when it changes: dragged, clicked on the track, or stepped
// with the arrow keys, Home and End.
func (s *Slider) View(t *ui.Theme, l Labels, onChange func(level int)) {
	c := ui.Current()
	top := len(l.Levels) - 1
	if top < 1 {
		return
	}
	s.level = min(max(s.level, 0), top)
	col := colorsOf(t)
	level := ui.NewSignal(s.level)
	var box ui.Element
	s.repaint = func() { box.Repaint() }
	ui.OnCleanup(func() { s.repaint = nil })
	set := func(changed bool) {
		box.Repaint()
		if changed {
			level.Set(s.level)
			if onChange != nil {
				onChange(s.level)
			}
		}
	}
	box = ui.Box().Style(style.Width(style.Fill), style.Height(boxH), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if s.settled {
			s.settled = false
			if s.level == top {
				s.galaxyAt = p.Now().Add(-time.Minute) // in, without the burst
			}
		}
		// On whole DIPs, so that the track's edges are crisp.
		ox, oy := float32(math.Round(float64(r.X))), float32(math.Round(float64(r.Y)))
		if s.draw(p, ox, oy, r.W, p.Now(), l, col) {
			p.AnimationFrame()
		}
	})
	box.Children(func() {
		// The slider takes the keys, as assistive technology sees it, and
		// the pointer across the track; its content box spans the thumb's
		// travel. A drag moves the thumb with the pointer rather than from
		// level to level.
		sb := ui.Box().Style(style.Position(style.Absolute), style.Left(trackX), style.Right(trackX+labelGap+labelWidth(l)), style.Top(0), style.Height(boxH), style.Padding(0, stopInset, 0, stopInset), style.Cursor(style.CursorPointer)).
			Focusable().Role(ui.RoleSlider).Label(l.Name).
			Range(0, float64(top), func() float64 { return float64(level.Get()) }).
			Value(func() string { return l.Levels[level.Get()] })
		if l.Help != "" {
			sb.Tooltip(l.Help)
		}
		kit.KeepFocus(sb, "effort:"+l.Name)
		sb.OnKey(func(ev ui.KeyEvent) bool {
			to := s.level
			switch ev.Key {
			case ui.KeyLeft, ui.KeyDown:
				to--
			case ui.KeyRight, ui.KeyUp:
				to++
			case ui.KeyHome:
				to = 0
			case ui.KeyEnd:
				to = top
			default:
				return false
			}
			set(s.setLevel(max(0, min(to, top)), top, c.Now()))
			return true
		})
		sb.OnPointer(func(ev ui.PointerEvent) {
			now := c.Now()
			switch ev.Kind {
			case ui.PointerPress, ui.PointerMove:
				if gap := (sb.LayoutBounds().W - 2*stopInset) / float32(top); gap > 0 {
					set(s.hold(float64((ev.X-stopInset)/gap), top, now))
				}
			case ui.PointerRelease, ui.PointerCancel:
				s.release(now)
				set(false)
			}
		})
	})
}

// draw draws the slider w DIPs wide with its top left corner at (ox, oy),
// as it is at t, and reports whether it is still animating.
func (s *Slider) draw(p *ui.Painter, ox, oy, w float32, t time.Time, l Labels, col palette) bool {
	top := len(l.Levels) - 1
	pos, moving := s.thumb(t)
	g := s.galaxyLevel(t)
	secs := t.Sub(s.galaxyAt).Seconds()
	if g > 0 {
		moving = true
	}
	trackW := trackWidth(w, l)

	// The level's name, right of the track, its middle on the track's.
	m := labelFont.Metrics()
	if s.drawLabel(p, ox+trackX+trackW+labelGap, oy+trackY+trackH/2+(m.Ascent-m.Descent)/2, t, l, col) {
		moving = true
	}

	// The track shakes in the frames after Galaxy starts.
	dx, dy := s.shakeAt(t)
	ox, oy = ox+dx, oy+dy

	// The track, and the fill up to the thumb.
	var path ui.Path
	roundRect(&path, ox+trackX, oy+trackY, trackW, trackH, trackRadius)
	p.FillPath(&path, col.track)
	first, gap := stops(w, l)
	thumbX := first + gap*float32(pos)
	if end := thumbX - fillInset; end > trackX {
		fw := end - trackX
		path = ui.Path{}
		roundRect(&path, ox+trackX, oy+trackY, fw, trackH, min(trackRadius, fw/2))
		p.FillPathGradient(&path, ui.LinearGradient{From: fillFrom, To: fillTo, Angle: 90, End: trackW / fw, Oklab: true})
		p.FillPathGradient(&path, ui.LinearGradient{From: col.track.Alpha(1 - fillAlpha), To: col.track.Alpha(0), Angle: 90})
	}
	gt := g
	if s.galaxyLeft.IsZero() && !s.galaxyAt.IsZero() {
		gt = min(float32(t.Sub(s.galaxyAt))/float32(trackIn), 1)
	}
	drawGalaxyTrack(p, ox, oy, thumbX, gt, secs)

	// The ticks.
	tickGap := (trackW - 2*tickInset) / float32(top)
	for i := range top + 1 {
		x := ox + trackX + tickInset + tickGap*float32(i)
		if i == l.Recommend {
			var bar ui.Path
			roundRect(&bar, x-tickSize/2, oy+trackY+trackH/2-barH/2, tickSize, barH, tickSize/2)
			p.FillPath(&bar, col.bar.Mix(style.Hex("#c8c4dc"), g))
			continue
		}
		var dot ui.Path
		dot.Circle(x, oy+trackY+trackH/2, tickSize/2)
		p.FillPath(&dot, col.dot.Alpha(1-g))
	}

	// The brain, and in Galaxy its rays and glow behind it, the burst
	// and the flash over it. In Galaxy the brain grows by a third, a
	// little past it at first.
	grow := float32(1 + (galaxyBrain/brainSize-1)*backOut(float64(g)))
	bx, by := ox+thumbX, oy+brainY+(galaxyBrainY-brainY)*g
	spilled := ui.Rect{X: ox - spill, Y: oy - spill, W: trackX + trackW + spill + labelGap - 4, H: boxH + 2*spill}
	if g > 0 {
		p.Clip(spilled, spill, func() {
			drawRays(p, bx, by, g, secs)
			drawGlow(p, bx, by, 34, style.Hex("#7c74ff"), 0.4*g)
		})
	}
	if g < 1 {
		drawBrain(p, bx, by, brainSize*grow, brainFill, brainStroke)
	}
	drawGalaxyBrain(p, bx, by, brainSize*grow, g)
	if g > 0 {
		drawSparkles(p, bx, by, g, secs)
	}
	if s.galaxyLeft.IsZero() && !s.galaxyAt.IsZero() {
		since := t.Sub(s.galaxyAt)
		drawBurst(p, bx, by, float32(since)/float32(burstTime))
		if k := float32(since) / float32(flashTime); k < 1 {
			p.Clip(spilled, spill, func() {
				drawGlow(p, bx, by, 44, style.Hex("#f4f2ff"), 0.6*float32(math.Pow(float64(1-k), 1.6)))
			})
		}
	}
	return moving
}

// drawLabel draws the level's name, and the last one while it goes, with
// the pen at x on the baseline at y, and reports whether they move.
func (s *Slider) drawLabel(p *ui.Painter, x, y float32, t time.Time, l Labels, col palette) bool {
	top := len(l.Levels) - 1
	colorOf := func(level int) style.Color {
		if level == top {
			return col.galaxy
		}
		return col.value
	}
	label := l.Levels[s.level]
	since := t.Sub(s.changedAt)
	if s.changedAt.IsZero() || s.prev > top || since >= outDelay+outTime && since >= inStagger*time.Duration(len([]rune(label))-1)+inTime {
		drawWord(p, shapeWord(label, labelFont), x, y, colorOf(s.level))
		return false
	}
	// text draws str with its pen at x in color c, k opaque, as glyphs or
	// blurred.
	text := func(str string, glyphs []ui.Glyph, x float32, c style.Color, k, dy, blur float32) {
		if k <= 0 {
			return
		}
		c = c.Alpha(k)
		if sheet == nil || blur*p.Scale() < 0.05 {
			p.Glyphs(glyphs, x, y+dy, c)
			return
		}
		bmp, bx, by := sheet.blurred(str, p.Scale(), blur, c)
		if bmp == nil {
			p.Glyphs(glyphs, x, y+dy, c)
			return
		}
		bw, bh := bmp.Size()
		p.Image(bmp, ui.Rect{X: x + bx, Y: y + dy + by, W: float32(bw) / p.Scale(), H: float32(bh) / p.Scale()}, ui.FillBox)
	}
	// The old name goes as a whole, kerned, as a text of its own.
	old := l.Levels[s.prev]
	k := float32(labelEase(float64(since-outDelay) / float64(outTime)))
	text(old, ui.Shape(old, labelFont), x, colorOf(s.prev), 1-k, -outY*k, outBlur*k)
	// The new one comes letter by letter.
	cur := shapeWord(label, labelFont)
	c := colorOf(s.level)
	for i, r := range []rune(label) {
		k := float32(labelEase(float64(since-inStagger*time.Duration(i)) / float64(inTime)))
		text(string(r), cur.letters[i], x+cur.x[i], c, k, inY*(1-k), inBlur*(1-k))
	}
	return true
}

// backOut eases to 1 a little past it, as CSS's cubic-bezier(0.34, 1.56,
// 0.64, 1) does.
var backOut = cubicBezier(0.34, 1.56, 0.64, 1)

// roundRect adds a rectangle with corners rounded by circles of radius r,
// as CSS's border-radius rounds them (the painter's rounded rectangles
// curve continuously on macOS, as AppKit's do).
func roundRect(p *ui.Path, x, y, w, h, r float32) {
	const k = 1 - 0.5522847498
	p.MoveTo(x+r, y)
	p.LineTo(x+w-r, y)
	p.CubeTo(x+w-r*k, y, x+w, y+r*k, x+w, y+r)
	p.LineTo(x+w, y+h-r)
	p.CubeTo(x+w, y+h-r*k, x+w-r*k, y+h, x+w-r, y+h)
	p.LineTo(x+r, y+h)
	p.CubeTo(x+r*k, y+h, x, y+h-r*k, x, y+h-r)
	p.LineTo(x, y+r)
	p.CubeTo(x, y+r*k, x+r*k, y, x+r, y)
	p.Close()
}

// cubicBezier returns CSS's cubic-bezier(x1, y1, x2, y2) timing function.
func cubicBezier(x1, y1, x2, y2 float64) func(float64) float64 {
	curve := func(a, b, s float64) float64 { return 3*a*s*(1-s)*(1-s) + 3*b*s*s*(1-s) + s*s*s }
	return func(t float64) float64 {
		if t <= 0 || t >= 1 {
			return min(max(t, 0), 1)
		}
		// Newton's method for the s at which the curve is at t, then
		// bisection where it stalls.
		s := t
		for range 8 {
			x := curve(x1, x2, s) - t
			d := 3*x1*(1-s)*(1-s) + 6*(x2-x1)*s*(1-s) + 3*(1-x2)*s*s
			if math.Abs(x) < 1e-7 || math.Abs(d) < 1e-6 {
				break
			}
			s -= x / d
		}
		lo, hi := 0.0, 1.0
		for range 40 {
			if x := curve(x1, x2, s); math.Abs(x-t) < 1e-7 {
				break
			} else if x < t {
				lo = s
			} else {
				hi = s
			}
			s = (lo + hi) / 2
		}
		return curve(y1, y2, s)
	}
}
