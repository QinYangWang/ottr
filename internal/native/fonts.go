package native

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// loadFontFamilies reads the families text can be set in, once, off the frame:
// MyGo lists its registered faces and then the system's, which is exactly what
// Font() resolves — a family from anywhere else would be accepted and then
// silently fall back.
func (a *App) loadFontFamilies() {
	if a.fontsLoaded || a.fontsLoading {
		return
	}
	a.fontsLoading = true
	go func() {
		var families []string
		for _, family := range ui.FontFamilies() {
			families = append(families, family.Name)
		}
		a.update(func() {
			a.fontFamilies, a.fontsLoaded, a.fontsLoading = families, true, false
		})
	}()
}

// fontChoices is the display-font list: the default first, the installed
// families after it, and whatever is selected even when it is no longer
// installed — dropping it would silently change the font.
//
// Only families the platform has are offered. Before they are read the list is
// the default and the saved choice alone, which the row already covers with its
// spinner: a family that is not installed resolves to the system's own fallback,
// so choosing one would change nothing and look broken.
func (a *App) fontChoices() []string {
	out := []string{a.tr("System (default)")}
	seen := map[string]bool{}
	add := func(family string) {
		key := strings.ToLower(family)
		if family == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, family)
	}
	for _, family := range a.fontFamilies {
		add(family)
	}
	// The saved family stays in the list even when it is not installed, so that
	// the row shows what is stored instead of pretending it is the default.
	add(a.font)
	return out
}
