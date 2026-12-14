package kit

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

var hovers sync.Map // hoverKey → bool

// hoverKey is an element's key in the window it is in.
type hoverKey struct {
	c   *ui.Context
	key string
}

// Hovered is whether the pointer rests on el, kept under key across the
// view's remakes: the pointer coming or going remakes the windows of the
// app, for a view built differently while hovered. A change of color alone
// is s.Hover's.
func Hovered(el ui.Element, key string) bool {
	k := hoverKey{ui.Current(), key}
	el.OnHover(func(in bool) {
		if was, _ := hovers.Load(k); was != in {
			hovers.Store(k, in)
			Changed()
		}
	})
	on, _ := hovers.Load(k)
	return on == true
}
