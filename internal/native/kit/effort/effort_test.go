package effort

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var testLabels = Labels{
	Name: "Thinking level", Help: "How hard it thinks",
	Levels: []string{"Default", "Low", "Medium", "High"},
}

// The slider fills the window, 300 DIPs, less the room of the widest name.
const testW = 300

func newTester(s *Slider, changes *int) (*ui.Tester, func() time.Time) {
	var c *ui.Context
	view := func() {
		c = ui.Current()
		c.Root().Style(style.Padding(0))
		s.View(ui.DarkTheme(), testLabels, func(int) { *changes++ })
	}
	tt := ui.NewTester(view, testW, 200)
	tt.Frame()
	return tt, func() time.Time { return c.Now() }
}

func at(pos float32) ui.Point {
	first, gap := stops(testW, testLabels)
	return ui.Point{X: first + gap*pos, Y: brainY}
}

// The thumb stays under the pointer while it drags, choosing the nearest
// level, and eases to that level when let go; the arrow keys step.
func TestSlider(t *testing.T) {
	Prepare(testLabels.Levels...)
	var s Slider
	changes := 0
	tt, clock := newTester(&s, &changes)
	now := clock()

	tt.Press(at(0), 0)
	tt.MoveTo(at(1.3))
	if pos, _ := s.thumb(now); math.Abs(pos-1.3) > 0.02 || s.Level() != 1 {
		t.Errorf("dragged to 1.3, the thumb is at %.2f, level %d", pos, s.Level())
	}
	tt.MoveTo(at(2.4))
	now = clock()
	tt.Release(at(2.4))
	if pos, moving := s.thumb(now); math.Abs(pos-2.4) > 0.02 || !moving || s.Level() != 2 {
		t.Errorf("let go at 2.4, the thumb is at %.2f, moving %v, level %d", pos, moving, s.Level())
	}
	if pos, moving := s.thumb(now.Add(moveTime)); pos != 2 || moving {
		t.Errorf("after easing, the thumb is at %.2f, moving %v; want level 2", pos, moving)
	}
	if changes != 2 {
		t.Errorf("two levels were crossed, %d changes reported", changes)
	}

	tt.Key(0, ui.KeyRight)
	if s.Level() != 3 {
		t.Errorf("right arrow went to level %d, want 3", s.Level())
	}
	tt.Key(0, ui.KeyHome)
	if s.Level() != 0 {
		t.Errorf("Home went to level %d, want 0", s.Level())
	}
}

// The last level goes Galaxy, whose effects come in and go when the slider
// leaves it; a slider Set there is already in, without a burst.
func TestGalaxy(t *testing.T) {
	var s Slider
	changes := 0
	tt, clock := newTester(&s, &changes)
	tt.ClickAt(at(0))
	tt.Key(0, ui.KeyEnd)
	if g := s.galaxyLevel(s.galaxyAt); s.Level() != 3 || g != 0 {
		t.Fatalf("End went to level %d, Galaxy %.2f in", s.Level(), g)
	}
	tt.Advance(time.Second)
	if g := s.galaxyLevel(clock()); g != 1 {
		t.Errorf("a second into Galaxy, it is %.2f in", g)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Advance(galaxyOut)
	if g := s.galaxyLevel(clock()); s.Level() != 2 || g != 0 {
		t.Errorf("after leaving Galaxy, level %d and Galaxy %.2f in", s.Level(), g)
	}

	s.Set(3)
	tt.Frame()
	if g := s.galaxyLevel(clock()); g != 1 || clock().Sub(s.galaxyAt) < burstTime {
		t.Errorf("Set to Galaxy, it is %.2f in, %v after it began", g, clock().Sub(s.galaxyAt))
	}
}
