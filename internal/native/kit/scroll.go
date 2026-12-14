package kit

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

var scrolls sync.Map // scrollKey → *ui.ScrollState

// Scroll is the scroll state kept under key in the window whose view is
// made: a ScrollView bound to it
// starts where the last one bound to it was left, as the view is made anew.
func Scroll(key string) *ui.ScrollState { return ScrollFor(ui.Current(), key) }

// ScrollView is a ui.ScrollView that keeps where it was scrolled under key.
func ScrollView(key string) ui.Element { return ui.ScrollView().TrackScroll(Scroll(key)) }

type scrollKey struct {
	owner any
	key   string
}

// ScrollFor is the scroll state kept under key for owner, as a field of it
// would be.
func ScrollFor(owner any, key string) *ui.ScrollState {
	k := scrollKey{owner, key}
	if st, ok := scrolls.Load(k); ok {
		return st.(*ui.ScrollState)
	}
	st, _ := scrolls.LoadOrStore(k, ui.NewScrollState())
	return st.(*ui.ScrollState)
}
