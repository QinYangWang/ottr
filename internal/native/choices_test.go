package native

import "testing"

// Only families the platform has are offered: a name that is not installed
// resolves to the system's fallback, so choosing it would change nothing.
func TestFontChoicesAreInstalled(t *testing.T) {
	a := &App{font: "Microsoft YaHei"}
	a.fontsLoaded = false
	before := a.fontChoices()
	for _, name := range before {
		if name == "Inter" || name == "Noto Sans" {
			t.Fatalf("%q is offered before the families are read", name)
		}
	}
	if len(before) != 2 {
		t.Fatalf("before loading: %q, want the default and the saved family", before)
	}

	a.fontFamilies = []string{"Georgia", "Microsoft YaHei"}
	after := a.fontChoices()
	seen := map[string]bool{}
	for _, name := range after {
		seen[name] = true
	}
	for _, want := range []string{"Geist (default)", "Georgia", "Microsoft YaHei"} {
		if !seen[want] {
			t.Fatalf("%q is missing from %q", want, after)
		}
	}
	if seen["Inter"] || seen["SimSun"] {
		t.Fatalf("a family that is not installed is offered: %q", after)
	}
	// The saved family is kept even when it is no longer installed, so the row
	// shows what is stored.
	a.font, a.fontFamilies = "Gone Font", []string{"Georgia"}
	if got := a.fontChoices(); got[len(got)-1] != "Gone Font" {
		t.Fatalf("the saved family was dropped: %q", got)
	}
}
