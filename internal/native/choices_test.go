package native

import (
	"strings"
	"testing"
)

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
	for _, want := range []string{"System (default)", "Georgia", "Microsoft YaHei"} {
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

// With no choice the window is set in the system's own display font, not in
// Geist: Geist has no Chinese, and a Chinese interface is mostly Chinese.
func TestDefaultFontIsTheSystems(t *testing.T) {
	got := fontFamily("")
	if !strings.HasPrefix(got, "system-ui") {
		t.Fatalf("the default family list is %q, want it to start with system-ui", got)
	}
	if strings.Contains(got, "Geist") {
		t.Fatalf("the default family list still names Geist: %q", got)
	}
	// A choice replaces the system family and keeps the CJK fallbacks.
	if got := fontFamily("Georgia"); !strings.HasPrefix(got, "Georgia, ") {
		t.Fatalf("fontFamily(Georgia) = %q", got)
	}
	// A family that is also a fallback is not named twice.
	once := fontFamily("Microsoft YaHei UI")
	if strings.Count(once, "Microsoft YaHei UI") != 1 {
		t.Fatalf("the chosen family is repeated: %q", once)
	}
}
