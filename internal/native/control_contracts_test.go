package native

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// controlSpec defines the user-visible purpose, acceptance criteria, and
// executable verification for one UI control on a page or dialog.
type controlSpec struct {
	purpose    string
	acceptance string
	platforms  []string // empty means all OSes; otherwise runtime.GOOS values where the control exists
	optional   bool     // true only for OS-permission-gated controls whose visibility depends on host permissions
	verify     func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo)
}

func (c controlSpec) appliesHere() bool {
	return len(c.platforms) == 0 || slices.Contains(c.platforms, runtime.GOOS)
}

// pageContract defines one page, sub-page, dialog, or secondary window surface,
// its required visual landmarks, and an exhaustive map of contracts for every
// visible control on that surface.
type pageContract struct {
	name         string
	description  string
	width        float32
	height       float32
	landmarks    []string
	setup        func(t *testing.T) (*App, *ui.Tester)
	includeShell bool // merge persistent desktop rail navigation contracts
	includeSets  bool // merge persistent settings sidebar tab contracts
	allowOverlap [][2]string
	skipLocale   bool // skip generic dark/zh-CN smoke when fixture requires custom root view
	contracts    map[string]controlSpec
}

// assertPageHealth verifies that a page rendered its expected landmarks and
// that every visible interactive control has sane, non-empty, in-bounds,
// non-overlapping geometry.
func assertPageHealth(t *testing.T, pc pageContract, tt *ui.Tester) {
	t.Helper()
	for _, want := range pc.landmarks {
		if !tt.HasText(want) {
			t.Errorf("page %s missing required landmark %q; visible texts: %q", pc.name, want, tt.Texts())
		}
	}
	var ctrls []ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if controlRoleName(n.Role) == "" {
			continue
		}
		if n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		if math.IsNaN(float64(n.Bounds.X)) || math.IsNaN(float64(n.Bounds.Y)) ||
			math.IsNaN(float64(n.Bounds.W)) || math.IsNaN(float64(n.Bounds.H)) ||
			math.IsInf(float64(n.Bounds.X), 0) || math.IsInf(float64(n.Bounds.Y), 0) ||
			math.IsInf(float64(n.Bounds.W), 0) || math.IsInf(float64(n.Bounds.H), 0) {
			t.Errorf("page %s control %s|%s has non-finite bounds %+v", pc.name, controlRoleName(n.Role), n.Name, n.Bounds)
			continue
		}
		if strings.TrimSpace(n.Name) == "" {
			t.Errorf("page %s has unlabeled interactive %s at %+v", pc.name, controlRoleName(n.Role), n.Bounds)
		}
		if pc.width > 0 && (n.Bounds.X+n.Bounds.W <= 0 || n.Bounds.X >= pc.width) {
			t.Errorf("page %s control %s|%s is horizontally off-screen: bounds=%+v viewport=%gx%g",
				pc.name, controlRoleName(n.Role), n.Name, n.Bounds, pc.width, pc.height)
		}
		if pc.height > 0 && (n.Bounds.Y+n.Bounds.H <= 0 || n.Bounds.Y >= pc.height) {
			t.Errorf("page %s control %s|%s is vertically off-screen: bounds=%+v viewport=%gx%g",
				pc.name, controlRoleName(n.Role), n.Name, n.Bounds, pc.width, pc.height)
		}
		ctrls = append(ctrls, n)
	}
	allowed := func(a, b string) bool {
		for _, pair := range pc.allowOverlap {
			if (pair[0] == a && pair[1] == b) || (pair[0] == b && pair[1] == a) {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(ctrls); i++ {
		for j := i + 1; j < len(ctrls); j++ {
			a, b := ctrls[i], ctrls[j]
			if overlapRatio(a.Bounds, b.Bounds) > 0.25 {
				ka := controlRoleName(a.Role) + "|" + a.Name
				kb := controlRoleName(b.Role) + "|" + b.Name
				if ka == kb || allowed(ka, kb) {
					continue
				}
				t.Errorf("page %s controls overlap: %s (%+v) and %s (%+v)", pc.name, ka, a.Bounds, kb, b.Bounds)
			}
		}
	}
}

func overlapRatio(a, b ui.Rect) float32 {
	x1 := max(a.X, b.X)
	y1 := max(a.Y, b.Y)
	x2 := min(a.X+a.W, b.X+b.W)
	y2 := min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return 0
	}
	inter := (x2 - x1) * (y2 - y1)
	minArea := min(a.W*a.H, b.W*b.H)
	if minArea <= 0 {
		return 0
	}
	return inter / minArea
}

// mergedContracts combines page-specific contracts with optional shared desktop
// rail / settings-sidebar contracts (page-specific entries take precedence).
func mergedContracts(pc pageContract) map[string]controlSpec {
	out := make(map[string]controlSpec, len(pc.contracts)+16)
	if pc.includeShell {
		for k, v := range desktopRailContracts() {
			out[k] = v
		}
	}
	if pc.includeSets {
		for k, v := range settingsSidebarContracts() {
			out[k] = v
		}
	}
	for k, v := range pc.contracts {
		out[k] = v
	}
	return out
}

// TestAllPageControlContracts enforces the executable UI control contract:
//  1. Every page/state/dialog/secondary window renders its required landmarks
//     with healthy, non-overlapping, labeled, in-bounds controls.
//  2. Every visible control on every surface MUST have an explicit functional
//     acceptance contract (zero unregistered controls).
//  3. Every declared contract MUST match a live visible control on the current
//     OS (zero stale contracts).
//  4. Every control's functional acceptance test runs in isolation and asserts
//     exact state transitions, target UI output, persistence, or disabled/error
//     invariants.
func TestAllPageControlContracts(t *testing.T) {
	pages := allPageContracts()
	if len(pages) == 0 {
		t.Fatal("no page contracts registered")
	}
	seenPages := map[string]bool{}
	for _, pc := range pages {
		if seenPages[pc.name] {
			t.Fatalf("duplicate page contract %q", pc.name)
		}
		seenPages[pc.name] = true
		pc := pc
		t.Run(pc.name, func(t *testing.T) {
			_, tt := pc.setup(t)
			tt.Frame()
			assertPageHealth(t, pc, tt)

			contracts := mergedContracts(pc)
			refs := visibleControls(tt)
			if len(refs) == 0 {
				t.Fatalf("page %s rendered zero interactive controls", pc.name)
			}

			presentKeys := map[string]bool{}
			seenOcc := map[string]bool{}
			for _, ref := range refs {
				key := ref.key()
				presentKeys[key] = true
				spec, ok := contracts[key]
				if !ok {
					t.Errorf("unregistered control %q on page %s — add a functional acceptance contract", key, pc.name)
					continue
				}
				if spec.purpose == "" || spec.acceptance == "" || spec.verify == nil {
					t.Errorf("incomplete contract for %q on page %s (purpose, acceptance, and verify are required)", key, pc.name)
					continue
				}
				sub := fmt.Sprintf("%s[%d]", key, ref.occ)
				if seenOcc[sub] {
					continue
				}
				seenOcc[sub] = true
				ref := ref
				t.Run(sub, func(t *testing.T) {
					a, tt := pc.setup(t)
					tt.Frame()
					n, found := findControl(tt, ref)
					if !found {
						t.Fatalf("control %s disappeared in fresh fixture", sub)
					}
					spec.verify(t, a, tt, ref, n)
				})
			}

			// Zero stale page-specific contracts (ignore inherited shared nav
			// contracts when a modal obscures the rail, etc.).
			var stale []string
			for key, spec := range pc.contracts {
				if !spec.appliesHere() || spec.optional {
					continue
				}
				if !presentKeys[key] {
					stale = append(stale, key)
				}
			}
			sort.Strings(stale)
			for _, key := range stale {
				t.Errorf("stale contract %q on page %s matches no visible control", key, pc.name)
			}
		})
	}
}

// TestAllPagesRenderInChineseAndDarkTheme verifies that every main-window page
// contract renders cleanly in both Dark theme and zh-CN locale with valid
// non-overlapping control geometry and no unlabeled controls.
func TestAllPagesRenderInChineseAndDarkTheme(t *testing.T) {
	for _, pc := range allPageContracts() {
		if pc.skipLocale {
			continue
		}
		pc := pc
		t.Run(pc.name, func(t *testing.T) {
			a, tt := pc.setup(t)
			a.theme = "dark"
			a.language = "zh-CN"
			tt.Frame()

			health := pc
			health.landmarks = nil // landmarks are asserted in English in TestAllPageControlContracts
			assertPageHealth(t, health, tt)
			if len(visibleControls(tt)) == 0 {
				t.Fatalf("page %s rendered zero controls in Dark/zh-CN", pc.name)
			}
		})
	}
}

// ---- Reusable contract helpers ----

func desktopRailContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"button|Record": {
			purpose:    "Navigate to the Screen Recorder page",
			acceptance: "Clicking Record opens the recorder view (recorderOpen=true, settingsOpen=false, sel=0) unless already recording audio",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.recorderOpen || a.settingsOpen || a.subtitlesOpen || a.audioNotesOpen || a.voiceMode != 0 || a.sel != 0 {
					t.Fatalf("Record nav state wrong: recorder=%v settings=%v sub=%v audio=%v voice=%v sel=%d",
						a.recorderOpen, a.settingsOpen, a.subtitlesOpen, a.audioNotesOpen, a.voiceMode, a.sel)
				}
			},
		},
		"button|Voice Note": {
			purpose:    "Navigate to the Voice Note (audio-only recording) page",
			acceptance: "Clicking Voice Note opens the audio notes view (audioNotesOpen=true, settingsOpen=false, sel=0)",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				wasRec := a.recording
				clickCenter(tt, n)
				if wasRec {
					return
				}
				if !a.audioNotesOpen || a.settingsOpen || a.subtitlesOpen || a.voiceMode != 0 || a.sel != 0 {
					t.Fatalf("Voice Note nav state wrong: audio=%v settings=%v sub=%v voice=%v sel=%d",
						a.audioNotesOpen, a.settingsOpen, a.subtitlesOpen, a.voiceMode, a.sel)
				}
			},
		},
		"button|Live Subtitles": {
			purpose:    "Navigate to the Live Subtitles page",
			acceptance: "Clicking Live Subtitles opens the live subtitles view (subtitlesOpen=true, settingsOpen=false, sel=0)",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.subtitlesOpen || a.settingsOpen || a.voiceMode != 0 || a.sel != 0 {
					t.Fatalf("Live Subtitles nav state wrong: sub=%v settings=%v voice=%v sel=%d",
						a.subtitlesOpen, a.settingsOpen, a.voiceMode, a.sel)
				}
			},
		},
		"button|Practice": {
			purpose:    "Navigate to the AI Speaking Practice page",
			acceptance: "Clicking Practice activates modePractice and closes settings/detail",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				wasRec := a.recording
				clickCenter(tt, n)
				if wasRec {
					return
				}
				if a.voiceMode != modePractice || a.settingsOpen || a.sel != 0 {
					t.Fatalf("Practice nav state wrong: voice=%v settings=%v sel=%d", a.voiceMode, a.settingsOpen, a.sel)
				}
			},
		},
		"button|Virtual Mic": {
			purpose:    "Navigate to the Virtual Mic speech translation page",
			acceptance: "Clicking Virtual Mic activates modeVirtualMic and closes settings/detail",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				wasRec := a.recording
				clickCenter(tt, n)
				if wasRec {
					return
				}
				if a.voiceMode != modeVirtualMic || a.settingsOpen || a.sel != 0 {
					t.Fatalf("Virtual Mic nav state wrong: voice=%v settings=%v sel=%d", a.voiceMode, a.settingsOpen, a.sel)
				}
			},
		},
		"button|All Media": {
			purpose:    "Navigate to the Library (All Media) view",
			acceptance: "Clicking All Media shows library with filterAll and clears detail/settings/modes",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.settingsOpen || a.recorderOpen || a.subtitlesOpen || a.audioNotesOpen || a.voiceMode != 0 || a.sel != 0 || a.filter != filterAll {
					t.Fatalf("All Media nav state wrong: settings=%v rec=%v sub=%v audio=%v voice=%v sel=%d filter=%q",
						a.settingsOpen, a.recorderOpen, a.subtitlesOpen, a.audioNotesOpen, a.voiceMode, a.sel, a.filter)
				}
			},
		},
		"button|Settings": {
			purpose:    "Open the Settings view",
			acceptance: "Clicking Settings opens settingsOpen=true and closes any open media detail",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.settingsOpen || a.sel != 0 {
					t.Fatalf("Settings nav state wrong: settings=%v sel=%d", a.settingsOpen, a.sel)
				}
			},
		},
	}
}

func settingsSidebarContracts() map[string]controlSpec {
	tabSpec := func(name string, wantTab int) controlSpec {
		return controlSpec{
			purpose:    "Switch Settings to the " + name + " section",
			acceptance: fmt.Sprintf("Clicking %s sets settingsTab=%d and keeps settingsOpen=true", name, wantTab),
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.settingsOpen || a.settingsTab != wantTab {
					t.Fatalf("Settings tab %s: settingsOpen=%v settingsTab=%d, want %d", name, a.settingsOpen, a.settingsTab, wantTab)
				}
			},
		}
	}
	return map[string]controlSpec{
		"tab|General":               tabSpec("General", tabGeneral),
		"tab|Speech":                tabSpec("Speech", tabSpeech),
		"tab|TTS":                   tabSpec("TTS", tabTTS),
		"tab|Translation & summary": tabSpec("Translation & summary", tabTranslate),
		"tab|Performance & logs":    tabSpec("Performance & logs", tabLogs),
		"tab|About":                 tabSpec("About", tabAbout),
		"button|Close": {
			purpose:    "Close Settings and return to the previous page",
			acceptance: "Clicking Close sets settingsOpen=false",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.settingsOpen {
					t.Fatal("Close settings left settingsOpen=true")
				}
			},
		},
	}
}

// recordingFrameTester renders the real App.frame while keeping simulated
// active recording state intact (without mirror resetting a.recording from an
// idle mock backend).
func recordingFrameTester(a *App, width, height float32) *ui.Tester {
	return ui.NewTester(func() {
		kit.Root(a, remakeEveryFrame, func() {
			t := a.applyTheme()
			a.drain()
			a.frame(t)
		})
	}, width, height)
}

func livePopoutTester(a *App, width, height float32) *ui.Tester {
	return ui.NewTester(func() {
		kit.Root(a, remakeEveryFrame, func() {
			t := a.applyTheme()
			a.drain()
			a.livePopoutFrame(t)
		})
	}, width, height)
}

func verifyDisabled(why string) func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, _ *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
		t.Helper()
		if !n.Disabled {
			t.Fatalf("control %s should be disabled (%s), but was enabled", ref.key(), why)
		}
		before := uiSignature(tt)
		clickCenter(tt, n)
		if uiSignature(tt) != before {
			t.Fatalf("disabled control %s (%s) still mutated UI on click", ref.key(), why)
		}
	}
}

func verifyEnabledExternal(what string) func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, _ *App, _ *ui.Tester, ref controlRef, n ui.AccessInfo) {
		t.Helper()
		if n.Disabled {
			t.Fatalf("external-action control %s (%s) is unexpectedly disabled", ref.key(), what)
		}
		if n.Bounds.W < 10 || n.Bounds.H < 10 {
			t.Fatalf("external-action control %s (%s) has tiny hit target %+v", ref.key(), what, n.Bounds)
		}
	}
}

func verifyTextFieldEditable(sample string, check func(t *testing.T, a *App, tt *ui.Tester)) func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
		t.Helper()
		if n.Disabled {
			t.Fatalf("text field %s is unexpectedly disabled", ref.key())
		}
		clickCenter(tt, n)
		after, ok := findControl(tt, ref)
		if !ok || (!after.Focused && !tt.Focused(ref.name)) {
			t.Fatalf("text field %s did not take focus on click", ref.key())
		}
		if sample != "" {
			tt.Type(sample)
			tt.Frame()
		}
		if check != nil {
			check(t, a, tt)
		}
	}
}

func verifySwitchToggles(check func(t *testing.T, a *App, tt *ui.Tester, nowOn bool)) func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
		t.Helper()
		if n.Disabled {
			t.Fatalf("switch %s is unexpectedly disabled", ref.key())
		}
		before := n.Checked
		clickCenter(tt, n)
		after, ok := findControl(tt, ref)
		if !ok || after.Checked == before {
			t.Fatalf("switch %s did not toggle (checked %v -> %v)", ref.key(), before, after.Checked)
		}
		if check != nil {
			check(t, a, tt, after.Checked)
		}
	}
}

func verifySliderChanges(check func(t *testing.T, a *App, tt *ui.Tester, before, after float64)) func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
		t.Helper()
		if n.Disabled {
			t.Fatalf("slider %s is unexpectedly disabled", ref.key())
		}
		before := n.Now
		r := n.Bounds
		x := r.X + r.W*0.2
		if n.Min != 0 || n.Max != 0 {
			if before < (n.Min+n.Max)/2 {
				x = r.X + r.W*0.8
			}
		}
		tt.ClickAt(ui.Point{X: x, Y: r.Y + r.H/2})
		tt.Frame()
		after, ok := findControl(tt, ref)
		if !ok || after.Now == before {
			t.Fatalf("slider %s did not change value (%g -> %g)", ref.key(), before, after.Now)
		}
		if check != nil {
			check(t, a, tt, before, after.Now)
		}
	}
}

func verifyMenuSelects(wantItems []string, pickItem string, check func(t *testing.T, a *App, tt *ui.Tester)) func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
		t.Helper()
		if n.Disabled {
			t.Fatalf("menu %s is unexpectedly disabled", ref.key())
		}
		clickCenter(tt, n)
		items := shownMenu(tt)
		if len(items) == 0 {
			t.Fatalf("menu %s opened no items", ref.key())
		}
		for _, want := range wantItems {
			if !slices.Contains(items, want) {
				t.Fatalf("menu %s missing expected option %q; got %q", ref.key(), want, items)
			}
		}
		if pickItem != "" {
			if err := selectMenuItem(tt, pickItem); err != nil {
				t.Fatalf("menu %s failed to pick %q: %v (shown %q)", ref.key(), pickItem, err, items)
			}
			tt.Frame()
		} else {
			tt.CloseMenu()
			tt.Frame()
		}
		if check != nil {
			check(t, a, tt)
		}
	}
}

func verifyClickSafe() func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
		t.Helper()
		clickCenter(tt, n)
	}
}

func verifyPopupOpens() func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
	return verifyMenuSelects(nil, "", nil)
}

func allPageContracts() []pageContract {
	var all []pageContract
	all = append(all, mainPageContracts()...)
	all = append(all, settingsAndDialogContracts()...)
	return all
}
