// Package orb draws the Practice mode's circular voice indicator.
package orb

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/practice"
)

type Config struct {
	BackgroundColors  [3]style.Color
	GlowColor         style.Color
	ParticleColor     style.Color
	CoreGlowIntensity float32
	Speed             float64
	ShowWavyBlobs     bool
	ShowParticles     bool
	ShowGlow          bool
	ShowShadow        bool
}

func Preset(state practice.State) Config {
	cfg := Config{
		BackgroundColors: [3]style.Color{style.Hex("#292165"), style.Hex("#6576e3"), style.Hex("#c877d9")},
		GlowColor:        style.Hex("#f4d4ff"), ParticleColor: style.Hex("#fff0ff"),
		CoreGlowIntensity: 0.64, Speed: 0.48,
		ShowWavyBlobs: true, ShowParticles: true, ShowGlow: true, ShowShadow: true,
	}
	switch state {
	case practice.StateListening:
		cfg.BackgroundColors = [3]style.Color{style.Hex("#144a66"), style.Hex("#198db1"), style.Hex("#76e4c7")}
		cfg.GlowColor, cfg.Speed, cfg.CoreGlowIntensity = style.Hex("#b4ffe6"), 1.1, 0.82
	case practice.StateThinking:
		cfg.BackgroundColors = [3]style.Color{style.Hex("#362271"), style.Hex("#8853d7"), style.Hex("#ec8aca")}
		cfg.GlowColor, cfg.Speed = style.Hex("#efbcff"), 1.65
	case practice.StateSpeaking:
		cfg.BackgroundColors = [3]style.Color{style.Hex("#27319f"), style.Hex("#626ce8"), style.Hex("#f994bd")}
		cfg.GlowColor, cfg.Speed, cfg.CoreGlowIntensity = style.Hex("#ffd4e2"), 1.35, 0.88
	}
	return cfg
}

func Icon(size float32) ui.Element {
	cfg := Preset(practice.StateIdle)
	cfg.ShowShadow, cfg.ShowParticles = false, false
	cfg.Speed = 0
	return cfg.View(0, size)
}

func View(state practice.State, level, size float32) ui.Element {
	return Preset(state).View(level, size)
}

func (cfg Config) View(level, size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		phase := 0.0
		if cfg.Speed != 0 && (cfg.ShowGlow || cfg.ShowWavyBlobs || cfg.ShowParticles) {
			seconds := float64(p.Now().Unix()) + float64(p.Now().Nanosecond())/1e9
			phase = seconds * cfg.Speed
			p.RepaintAfter(time.Second / 30)
		}
		cfg.draw(p, r, phase, min(1, max(0, level)))
	})
}

func (cfg Config) draw(p *ui.Painter, r ui.Rect, phase float64, level float32) {
	radius := min(r.W, r.H) * (0.415 + level*0.035)
	x, y := r.X+r.W/2, r.Y+r.H/2
	disc := ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}
	if cfg.ShowShadow {
		p.Shadow(disc, radius, 0, radius*0.13, radius*0.37, 0, cfg.BackgroundColors[0].Alpha(0.43))
		p.Shadow(disc, radius, 0, 0, radius*0.22, radius*0.035, cfg.BackgroundColors[2].Alpha(0.52))
	}
	var circle ui.Path
	circle.Circle(x, y, radius)
	p.ClipPath(&circle, func() {
		p.FillGradient(disc, ui.LinearGradient{Angle: 142, Oklab: true, Stops: []ui.GradientStop{
			{Color: cfg.BackgroundColors[0], At: 0},
			{Color: cfg.BackgroundColors[1], At: 0.52},
			{Color: cfg.BackgroundColors[2], At: 1},
		}}, 0)
		if cfg.ShowWavyBlobs {
			blob(p, x-radius*0.24, y+radius*0.18, radius*0.91, phase, cfg.BackgroundColors[2].Alpha(0.47))
			blob(p, x+radius*0.26, y+radius*0.38, radius*0.8, -phase*0.78+1.8, cfg.BackgroundColors[0].Alpha(0.47))
		}
		if cfg.ShowGlow {
			strength := min(1, max(0, cfg.CoreGlowIntensity+level*0.13))
			glow(p, disc, ui.Point{X: 0.47 + 0.22*float32(math.Cos(phase)), Y: 0.44 + 0.17*float32(math.Sin(phase))},
				radius*(0.92+level*0.25), cfg.GlowColor, strength)
			glow(p, disc, ui.Point{X: 0.28, Y: 0.2}, radius*0.66, style.Hex("#ffffff"), 0.35)
		}
		if cfg.ShowParticles {
			for i := range 20 {
				angle := float64(i)*2.39996 + phase*(0.32+0.055*float64(i%5))
				distance := radius * (0.23 + 0.66*float32((i*7)%19)/18)
				px := x + distance*float32(math.Cos(angle))
				py := y + distance*float32(math.Sin(angle+0.12*math.Sin(phase+float64(i))))
				dot := max(0.6, radius*(0.012+0.007*float32(i%3)))
				alpha := 0.34 + 0.46*float32(0.5+0.5*math.Sin(phase*1.6+float64(i)))
				p.Fill(ui.Rect{X: px - dot, Y: py - dot, W: dot * 2, H: dot * 2}, cfg.ParticleColor.Alpha(alpha), dot)
			}
		}
	})
	p.StrokePathGradient(&circle, max(0.65, radius*0.018), ui.LinearGradient{
		From: style.RGBA(255, 255, 255, 0.78), To: cfg.GlowColor.Alpha(0.3), Angle: 145,
	})
}

func glow(p *ui.Painter, r ui.Rect, center ui.Point, radius float32, color style.Color, strength float32) {
	p.FillRadialGradient(r, ui.RadialGradient{Center: center, Radius: radius, Stops: []ui.GradientStop{
		{Color: color.Alpha(strength), At: 0},
		{Color: color.Alpha(strength * 0.37), At: 0.43},
		{Color: color.Alpha(0), At: 1},
	}}, 0)
}

func blob(p *ui.Painter, x, y, radius float32, phase float64, color style.Color) {
	const points = 8
	var anchors, tangents [points]ui.Point
	for i := range points {
		theta := 2 * math.Pi * float64(i) / points
		r := radius * (0.8 + 0.2*float32(math.Sin(theta*3+phase)+0.4*math.Cos(theta*2-phase)))
		anchors[i] = ui.Point{X: x + r*float32(math.Cos(theta)), Y: y + r*float32(math.Sin(theta))}
		tangents[i] = ui.Point{X: -r * 0.27 * float32(math.Sin(theta)), Y: r * 0.27 * float32(math.Cos(theta))}
	}
	var path ui.Path
	path.MoveTo(anchors[0].X, anchors[0].Y)
	for i := range points {
		j := (i + 1) % points
		a, b := anchors[i], anchors[j]
		path.CubeTo(a.X+tangents[i].X, a.Y+tangents[i].Y, b.X-tangents[j].X, b.Y-tangents[j].Y, b.X, b.Y)
	}
	path.Close()
	p.FillPath(&path, color)
}
