package native

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// Tests set the app's state between frames, as the earlier UI let them.
func init() { remakeEveryFrame = true }

// rooted shows view as a window of the app does, made anew every frame.
func rooted(view func()) func() {
	return func() { kit.Root(nil, true, view) }
}

// menuRoles are the roles of the items of a menu or a select's options.
var menuRoles = map[ui.AccessRole]bool{ui.RoleMenuItem: true, ui.RoleMenuItemCheckBox: true, ui.RoleMenuItemRadio: true, ui.RoleListItem: true}

// shownMenu is the labels of the menu showing: the system's, or the one
// drawn in the window.
func shownMenu(tt *ui.Tester) []string {
	if m := tt.Menu(); m != nil {
		return m
	}
	var out []string
	for _, n := range tt.AccessAll() {
		if menuRoles[n.Role] && n.Bounds.W > 0 {
			out = append(out, n.Name)
		}
	}
	return out
}

// chooseMenu chooses the item at path of the menu showing, as
// ChooseMenuItem does of the system's.
func chooseMenu(tt *ui.Tester, path ...string) error {
	if tt.Menu() != nil {
		return tt.ChooseMenuItem(path...)
	}
	for _, label := range path {
		var hit *ui.AccessInfo
		for _, n := range tt.AccessAll() {
			if menuRoles[n.Role] && n.Name == label && n.Bounds.W > 0 {
				n := n
				hit = &n
			}
		}
		if hit == nil {
			return fmt.Errorf("ui: no menu item %q among %q", label, shownMenu(tt))
		}
		b := hit.Bounds
		tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		tt.Frame()
	}
	return nil
}

// closeMenu closes the menu showing, drawn or the system's.
func closeMenu(tt *ui.Tester) {
	if tt.Menu() != nil {
		tt.CloseMenu()
		return
	}
	tt.Key(0, ui.KeyEscape)
}
