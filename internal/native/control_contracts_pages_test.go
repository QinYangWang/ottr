package native

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/jobs"
	"ottr/internal/native/kit"
	"ottr/internal/practice"
	"ottr/internal/summary"
)

func libraryFilterTabContracts() map[string]controlSpec {
	tab := func(name, wantFilter string) controlSpec {
		return controlSpec{
			purpose:    "Filter the media library to " + name,
			acceptance: "Clicking " + name + " sets a.filter=" + wantFilter + " and updates the library list",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.filter != wantFilter {
					t.Fatalf("library tab %s: filter=%q, want %q", name, a.filter, wantFilter)
				}
			},
		}
	}
	return map[string]controlSpec{
		"tab|All":        tab("All", ""),
		"tab|Recordings": tab("Recordings", "recording"),
		"tab|Imports":    tab("Imports", "import"),
		"tab|Summaries":  tab("Summaries", "summary"),
	}
}

func libraryToolbarAndItemContracts() map[string]controlSpec {
	m := map[string]controlSpec{
		"textField|Search the library": {
			purpose:    "Filter library items by title or transcript text",
			acceptance: "Typing a query updates a.query and filters rendered library entries",
			verify: verifyTextFieldEditable("standup", func(t *testing.T, a *App, _ *ui.Tester) {
				if !strings.Contains(a.query, "standup") {
					t.Fatalf("Search the library: a.query=%q, want standup", a.query)
				}
			}),
		},
		"button|List view": {
			purpose:    "Switch the library presentation to the compact list view",
			acceptance: "Clicking List view sets libraryGridView=false",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.libraryGridView {
					t.Fatal("List view left libraryGridView=true")
				}
			},
		},
		"button|Grid view": {
			purpose:    "Switch the library presentation to the thumbnail grid view",
			acceptance: "Clicking Grid view sets libraryGridView=true",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.libraryGridView {
					t.Fatal("Grid view left libraryGridView=false")
				}
			},
		},
		"button|Add a media file to the library": {
			purpose:    "Open the OS file picker to import an audio or video file",
			acceptance: "Button is enabled and sized for reliable clicking",
			verify:     verifyEnabledExternal("Import invokes OS file picker"),
		},
		"button|standup": {
			purpose:    "Open the standup media item in the Detail view (or inspect it)",
			acceptance: "Clicking standup selects or inspects the standup item",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.sel == 0 && a.inspectID == 0 {
					t.Fatal("clicking library item standup neither selected nor inspected it")
				}
			},
		},
		"button|Open": {
			purpose:    "Open the media item in the Detail view",
			acceptance: "Clicking Open sets a.sel to the item's ID",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.sel == 0 {
					t.Fatal("Open button did not open the media item")
				}
			},
		},
		"button|Show the file in its folder": {
			purpose:    "Reveal the media file in the OS file manager",
			acceptance: "Button is enabled when the media file exists on disk",
			verify:     verifyEnabledExternal("Reveals media file in OS file manager"),
		},
		"button|Transcribe": {
			purpose:    "Start transcription on the media item (or report missing ASR model)",
			acceptance: "Clicking Transcribe enqueues a job or surfaces an actionable error when no ASR model is installed",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.err == "" && a.Jobs == nil {
					t.Fatal("Transcribe neither reported an error nor had a job runner")
				}
			},
		},
		"button|Export": {
			purpose:    "Open the Export modal dialog for this media item when transcribed (inert when untranscribed)",
			acceptance: "When the item has TranscriptStatus==done, clicking Export opens exportOpen=true; otherwise it stays closed",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				var done bool
				for _, m := range a.media {
					if m.ID == a.inspectID || len(a.media) == 1 {
						done = m.TranscriptStatus == "done"
					}
				}
				clickCenter(tt, n)
				if done && !a.exportOpen {
					t.Fatal("Export button did not open the Export dialog for a transcribed item")
				}
				if !done && a.exportOpen {
					t.Fatal("Export button opened Export dialog for an untranscribed item")
				}
			},
		},
		"button|Delete": {
			purpose:    "Open the delete confirmation dialog for this media item",
			acceptance: "Clicking Delete sets confirmDel=true",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.confirmDel {
					t.Fatal("Delete button did not open delete confirmation dialog")
				}
			},
		},
		"button|Open transcript": {
			purpose:    "Open the item directly to its transcript in the Detail view",
			acceptance: "Clicking Open transcript opens the item with a.tab=0",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.sel == 0 || a.tab != 0 {
					t.Fatalf("Open transcript: sel=%d tab=%d", a.sel, a.tab)
				}
			},
		},
	}
	for k, v := range libraryFilterTabContracts() {
		m[k] = v
	}
	return m
}

func detailBaseContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"button|Rename": {
			purpose:    "Enter inline rename mode for the selected media item",
			acceptance: "Clicking Rename sets a.editKey to a non-empty key",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.editKey == "" {
					t.Fatal("Rename button did not enter inline edit mode")
				}
			},
		},
		"button|Show the file in its folder": {
			purpose:    "Reveal the selected media file in the OS file manager",
			acceptance: "Control is enabled and triggers OS file reveal",
			verify:     verifyEnabledExternal("Reveals media file in OS file manager"),
		},
		"button|Export": {
			purpose:    "Open the Export modal dialog from the detail header",
			acceptance: "Clicking Export sets exportOpen=true",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.exportOpen {
					t.Fatal("Detail header Export did not open export dialog")
				}
			},
		},
		"button|Delete this media from the library": {
			purpose:    "Open the delete confirmation dialog for the selected item",
			acceptance: "Clicking Delete sets confirmDel=true",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if !a.confirmDel {
					t.Fatal("Delete button did not open delete confirmation")
				}
			},
		},
		"button|Close": {
			purpose:    "Close the Detail view and return to the Library",
			acceptance: "Clicking Close clears a.sel to 0",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.sel != 0 {
					t.Fatalf("Close detail left sel=%d", a.sel)
				}
			},
		},
		"button|Play": {
			purpose:    "Start or toggle media playback in the embedded player",
			acceptance: "Clicking Play toggles playback without crashing in headless test mode",
			verify:     verifyClickSafe(),
		},
		"button|Scrub waveform": {
			purpose:    "Scrub the playback position along the audio waveform timeline",
			acceptance: "Waveform scrubber is interactive and handles clicks cleanly",
			verify:     verifyClickSafe(),
		},
		"tab|Transcript": {
			purpose:    "Switch the right detail panel to the Transcript tab",
			acceptance: "Clicking Transcript sets a.tab=0",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.tab != 0 {
					t.Fatalf("Transcript tab: tab=%d, want 0", a.tab)
				}
			},
		},
		"tab|Summary": {
			purpose:    "Switch the right detail panel to the AI Summary tab",
			acceptance: "Clicking Summary sets a.tab=1",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.tab != 1 {
					t.Fatalf("Summary tab: tab=%d, want 1", a.tab)
				}
			},
		},
		"button|Search the subtitles": {
			purpose:    "Toggle the inline subtitle search bar in the detail panel",
			acceptance: "Clicking Search toggles a.segSearchOpen when enabled, or stays disabled on Summary tab",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				before := a.segSearchOpen
				clickCenter(tt, n)
				if a.segSearchOpen == before {
					t.Fatal("Search the subtitles did not toggle a.segSearchOpen")
				}
			},
		},
	}
}

func subtitlesSharedContracts() map[string]controlSpec {
	colorSpec := func(kind, name, hex string) controlSpec {
		return controlSpec{
			purpose:    "Select " + name + " preset for " + kind + " subtitle color",
			acceptance: "Clicking " + name + " updates the " + kind + " subtitle color setting",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if kind == "original" && !strings.EqualFold(a.subOriginalColor, hex) {
					t.Fatalf("original color %s: subOriginalColor=%q, want %q", name, a.subOriginalColor, hex)
				}
				if kind == "translation" && !strings.EqualFold(a.subTranslationColor, hex) {
					t.Fatalf("translation color %s: subTranslationColor=%q, want %q", name, a.subTranslationColor, hex)
				}
			},
		}
	}
	return map[string]controlSpec{
		"popUpButton|System audio device": {
			purpose:    "Choose the system audio loopback device for Live Subtitles",
			acceptance: "Dropdown opens its device options menu on click",
			verify:     verifyPopupOpens(),
		},
		"popUpButton|Spoken language": {
			purpose:    "Choose the spoken language for live speech recognition",
			acceptance: "Dropdown opens its language menu on click",
			verify:     verifyPopupOpens(),
		},
		"popUpButton|Translation model": {
			purpose:    "Choose the translation backend for Live Subtitles",
			acceptance: "Dropdown opens its translation provider/model menu on click",
			verify:     verifyPopupOpens(),
		},
		"popUpButton|Translate into": {
			purpose:    "Choose the target language for live subtitle translation",
			acceptance: "Dropdown opens its target language menu on click",
			verify:     verifyPopupOpens(),
		},
		"switch|Show original line": {
			purpose:    "Toggle whether the original untranslated line appears in the floating overlay",
			acceptance: "Toggling Show original line flips a.subHideOriginal",
			verify: verifySwitchToggles(func(t *testing.T, a *App, _ *ui.Tester, nowOn bool) {
				if a.subHideOriginal == nowOn {
					t.Fatalf("Show original line: nowOn=%v but subHideOriginal=%v", nowOn, a.subHideOriginal)
				}
			}),
		},
		"switch|Lock in place": {
			purpose:    "Lock or unlock the floating subtitle overlay against pointer drag",
			acceptance: "Toggling Lock in place flips a.subLocked",
			verify: verifySwitchToggles(func(t *testing.T, a *App, _ *ui.Tester, nowOn bool) {
				if a.subLocked != nowOn {
					t.Fatalf("Lock in place: nowOn=%v but subLocked=%v", nowOn, a.subLocked)
				}
			}),
		},
		"button|Reset the subtitles' position": {
			purpose:    "Reset the floating subtitle overlay back to its default screen position",
			acceptance: "Clicking Reset clears saved overlay position coordinates",
			verify:     verifyClickSafe(),
		},
		"slider|Text size": {
			purpose:    "Adjust the floating subtitle overlay font size",
			acceptance: "Dragging or clicking the Text size slider changes the slider value",
			verify:     verifySliderChanges(nil),
		},
		"radio|Original color · White":  colorSpec("original", "White", "#FFFFFF"),
		"radio|Original color · Yellow": colorSpec("original", "Yellow", "#FFD60A"),
		"radio|Original color · Cyan":   colorSpec("original", "Cyan", "#64D2FF"),
		"radio|Original color · Green":  colorSpec("original", "Green", "#30D158"),
		"radio|Original color · Orange": colorSpec("original", "Orange", "#FF9F0A"),
		"radio|Original color · Pink":   colorSpec("original", "Pink", "#FF6482"),
		"textField|Original color, hex": {
			purpose:    "Enter a custom hex color for the original subtitle line",
			acceptance: "Hex text field takes focus and accepts typed hex input",
			verify:     verifyTextFieldEditable("#ffffff", nil),
		},
		"radio|Translation color · White":  colorSpec("translation", "White", "#FFFFFF"),
		"radio|Translation color · Yellow": colorSpec("translation", "Yellow", "#FFD60A"),
		"radio|Translation color · Cyan":   colorSpec("translation", "Cyan", "#64D2FF"),
		"radio|Translation color · Green":  colorSpec("translation", "Green", "#30D158"),
		"radio|Translation color · Orange": colorSpec("translation", "Orange", "#FF9F0A"),
		"radio|Translation color · Pink":   colorSpec("translation", "Pink", "#FF6482"),
		"textField|Translation color, hex": {
			purpose:    "Enter a custom hex color for the translated subtitle line",
			acceptance: "Hex text field takes focus and accepts typed hex input",
			verify:     verifyTextFieldEditable("#fde047", nil),
		},
	}
}

func practiceSharedContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"button|Clear conversation": {
			purpose:    "Clear the current language practice conversation history",
			acceptance: "Clicking Clear empties practice.session history (or is disabled when empty)",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				clickCenter(tt, n)
				if a.practice.session != nil && len(a.practice.session.Snapshot().History) != 0 {
					t.Fatalf("Clear conversation left %d turns", len(a.practice.session.Snapshot().History))
				}
			},
		},
		"popUpButton|Target language": {
			purpose:    "Select the target language to practice speaking",
			acceptance: "Dropdown opens language choices on click",
			verify:     verifyPopupOpens(),
		},
		"popUpButton|Scenario": {
			purpose:    "Select the conversation roleplay scenario",
			acceptance: "Dropdown opens scenario choices on click",
			verify:     verifyPopupOpens(),
		},
		"popUpButton|AI provider": {
			purpose:    "Select the AI conversation provider for Practice",
			acceptance: "Dropdown opens configured AI provider choices on click",
			verify:     verifyPopupOpens(),
		},
		"button|Speak": {
			purpose:    "Start or stop microphone turn recording for Practice",
			acceptance: "Clicking Speak toggles listening or surfaces an actionable error when prerequisites are missing",
			verify:     verifyClickSafe(),
		},
	}
}

func virtualMicSharedContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"button|Clear": {
			purpose:    "Clear the Virtual Mic translation session history",
			acceptance: "Clicking Clear empties a.virtualMic.history",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if len(a.virtualMic.history) != 0 {
					t.Fatalf("Clear left %d virtual mic history turns", len(a.virtualMic.history))
				}
			},
		},
		"popUpButton|Source": {
			purpose:    "Select the spoken source language for Virtual Mic",
			acceptance: "Dropdown opens source language options on click",
			verify:     verifyPopupOpens(),
		},
		"button|Swap languages": {
			purpose:    "Swap the Virtual Mic source and target languages",
			acceptance: "Clicking Swap exchanges virtualMic.sourceLang and virtualMic.targetLang",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				src, dst := a.virtualMic.sourceLang, a.virtualMic.targetLang
				clickCenter(tt, n)
				if a.virtualMic.sourceLang != dst || a.virtualMic.targetLang != src {
					t.Fatalf("Swap languages: got %q->%q, want %q->%q", a.virtualMic.sourceLang, a.virtualMic.targetLang, dst, src)
				}
			},
		},
		"popUpButton|Target": {
			purpose:    "Select the translated output language for Virtual Mic",
			acceptance: "Dropdown opens target language options on click",
			verify:     verifyPopupOpens(),
		},
		"button|Start": {
			purpose:    "Start live speech-to-speech translation to the virtual microphone",
			acceptance: "Clicking Start begins translation or reports missing audio/ASR/TTS prerequisites",
			verify:     verifyClickSafe(),
		},
		"popUpButton|Output": {
			purpose:    "Select the output audio device (e.g., virtual cable) for synthesized speech",
			acceptance: "Dropdown opens output device choices on click",
			verify:     verifyPopupOpens(),
		},
	}
}

func mainPageContracts() []pageContract {
	return []pageContract{
		{
			name:         "library-grid",
			description:  "All Media library in thumbnail grid view with populated item",
			width:        1280,
			height:       900,
			landmarks:    []string{"All Media", "standup"},
			includeShell: true,
			setup:        libraryGridFixture,
			contracts:    libraryToolbarAndItemContracts(),
		},
		{
			name:         "library-list",
			description:  "All Media library in compact list view with populated item",
			width:        1280,
			height:       900,
			landmarks:    []string{"All Media", "standup"},
			includeShell: true,
			setup:        libraryListFixture,
			contracts:    libraryToolbarAndItemContracts(),
		},
		{
			name:         "library-empty",
			description:  "All Media library empty state with zero items",
			width:        1280,
			height:       900,
			landmarks:    []string{"All Media"},
			includeShell: true,
			setup:        emptyLibraryFixture,
			contracts: map[string]controlSpec{
				"button|New recording": {
					purpose:    "Choose a recording source from the empty library",
					acceptance: "Opens the recorder without starting capture",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.recorderOpen || a.recording {
							t.Fatalf("recorder open=%v recording=%v", a.recorderOpen, a.recording)
						}
					},
				},
				"button|Import media": {
					purpose:    "Open the OS file picker from the empty library state",
					acceptance: "Import media button is enabled",
					verify:     verifyEnabledExternal("Opens OS file picker to import media"),
				},
			},
		},
		{
			name:        "library-narrow",
			description: "Compact narrow-window library layout with filter chips",
			width:       420,
			height:      700,
			landmarks:   []string{"Import"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := newTestApp(t)
				tt := ui.NewTester(a.view, 420, 700)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Import": {
					purpose:    "Open the OS file picker to import a media file in narrow mode",
					acceptance: "Import button is enabled",
					verify:     verifyEnabledExternal("Invokes OS file picker"),
				},
				"textField|Search the library": {
					purpose:    "Filter library items by text in narrow mode",
					acceptance: "Search field accepts text input",
					verify:     verifyTextFieldEditable("demo", nil),
				},
				"button|All": {
					purpose:    "Show all library items",
					acceptance: "Clicking All sets a.filter=\"\"",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.filter != "" {
							t.Fatalf("All filter: got %q", a.filter)
						}
					},
				},
				"button|Recordings": {
					purpose:    "Filter to recordings only",
					acceptance: "Clicking Recordings sets a.filter=\"recording\"",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.filter != "recording" {
							t.Fatalf("Recordings filter: got %q", a.filter)
						}
					},
				},
				"button|Imports": {
					purpose:    "Filter to imported files only",
					acceptance: "Clicking Imports sets a.filter=\"import\"",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.filter != "import" {
							t.Fatalf("Imports filter: got %q", a.filter)
						}
					},
				},
				"button|Has summary": {
					purpose:    "Filter to items that have a generated AI summary",
					acceptance: "Clicking Has summary sets a.filter=\"summary\"",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.filter != "summary" {
							t.Fatalf("Has summary filter: got %q", a.filter)
						}
					},
				},
				"button|Failed": {
					purpose:    "Filter to items needing attention / failed processing",
					acceptance: "Clicking Failed sets a.filter=\"attention\"",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.filter != "attention" {
							t.Fatalf("Failed filter: got %q", a.filter)
						}
					},
				},
				"button|standup": {
					purpose:    "Open the standup media item from the narrow library list",
					acceptance: "Clicking standup opens detail (a.sel != 0)",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.sel == 0 {
							t.Fatal("narrow library standup click did not open detail")
						}
					},
				},
				"button|Live Subtitles": desktopRailContracts()["button|Live Subtitles"],
				"button|Voice Note":     desktopRailContracts()["button|Voice Note"],
				"button|Library": {
					purpose:    "Navigate to Library via narrow bottom bar",
					acceptance: "Clicking Library keeps library active",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.settingsOpen || a.recorderOpen || a.sel != 0 {
							t.Fatalf("Library tab: settings=%v rec=%v sel=%d", a.settingsOpen, a.recorderOpen, a.sel)
						}
					},
				},
				"button|Record": {
					purpose:    "Navigate to Record via narrow bottom bar",
					acceptance: "Clicking Record sets recorderOpen=true",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.recorderOpen {
							t.Fatal("narrow Record tab did not open recorder")
						}
					},
				},
				"button|Practice": {
					purpose:    "Navigate to Practice via narrow bottom bar",
					acceptance: "Clicking Practice sets voiceMode=modePractice",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.voiceMode != modePractice {
							t.Fatalf("narrow Practice tab: voiceMode=%v", a.voiceMode)
						}
					},
				},
				"button|Virtual Mic": {
					purpose:    "Navigate to Virtual Mic via narrow bottom bar",
					acceptance: "Clicking Virtual Mic sets voiceMode=modeVirtualMic",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.voiceMode != modeVirtualMic {
							t.Fatalf("narrow Virtual Mic tab: voiceMode=%v", a.voiceMode)
						}
					},
				},
				"button|Settings": {
					purpose:    "Open Settings via narrow bottom bar",
					acceptance: "Clicking Settings sets settingsOpen=true",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.settingsOpen {
							t.Fatal("narrow Settings tab did not open Settings")
						}
					},
				},
			},
		},
		{
			name:         "record-idle",
			description:  "Screen/window recorder page in idle ready state",
			width:        1280,
			height:       900,
			landmarks:    []string{"Record"},
			includeShell: true,
			setup:        recordFixture,
			contracts: map[string]controlSpec{
				"button|Screen": {
					purpose:    "Switch capture target mode to full screen",
					acceptance: "Clicking Screen opens screen capture selection or switches to screen mode",
					verify:     verifyClickSafe(),
				},
				"button|Window": {
					purpose:    "Open the window source picker to capture a specific application window",
					acceptance: "Clicking Window opens the source picker",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.sourcePickerOpen {
							t.Fatal("Window button did not open sourcePickerOpen")
						}
					},
				},
				"menuButton|System audio device": {
					purpose:    "Choose or mute the system audio device for recording",
					acceptance: "Menu button opens the system audio device selector",
					verify:     verifyPopupOpens(),
				},
				"menuButton|Microphone device": {
					purpose:    "Choose or mute the microphone input device for recording",
					acceptance: "Menu button opens the microphone device selector",
					verify:     verifyPopupOpens(),
				},
				"button|Camera": {
					purpose:    "Toggle webcam overlay (or show unsupported status)",
					acceptance: "Clicking Camera handles safely without crashing",
					verify:     verifyClickSafe(),
				},
				"button|Captions": {
					purpose:    "Toggle live caption capture panel during screen recording",
					acceptance: "Clicking Captions toggles a.captionsOpen",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := a.captionsOpen
						clickCenter(tt, n)
						if a.captionsOpen == before {
							t.Fatal("Captions button did not toggle a.captionsOpen")
						}
					},
				},
				"button|Start Recording": {
					purpose:    "Start screen/window recording",
					acceptance: "Clicking Start Recording begins recording or surfaces an actionable capture error",
					verify:     verifyClickSafe(),
				},
			},
		},
		{
			name:         "record-active",
			description:  "Screen recorder page during an active recording with live captions",
			width:        WideWidth,
			height:       WideHeight,
			landmarks:    []string{"Stop Recording", "Live caption sample"},
			includeShell: true,
			skipLocale:   true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a := recorderBarApp(t)
				a.recording = true
				a.captionsOpen = true
				a.startedAt = time.Now().Add(-15 * time.Second)
				a.late = []liveLine{{at: 0, utterance: 1, text: "Live caption sample", final: true}}
				tt := recordingFrameTester(a, WideWidth, WideHeight)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Stop Recording": {
					purpose:    "Stop the active screen recording and save it to the library",
					acceptance: "Clicking Stop Recording invokes stopRecording without crashing",
					verify:     verifyClickSafe(),
				},
				"button|Pause": {
					purpose:    "Pause or resume the active recording",
					acceptance: "Clicking Pause handles pause state safely",
					verify:     verifyClickSafe(),
				},
				"button|Pop out": {
					purpose:    "Pop out the live transcript stream into a separate floating window",
					acceptance: "Clicking Pop out handles popout cleanly",
					verify:     verifyClickSafe(),
				},
				"menuButton|Spoken language": {
					purpose:    "Change spoken recognition language while recording",
					acceptance: "Menu opens spoken language options",
					verify:     verifyPopupOpens(),
				},
				"menuButton|Translate into": {
					purpose:    "Change live translation target language while recording",
					acceptance: "Menu opens translation language options",
					verify:     verifyPopupOpens(),
				},
				"button|Captions": {
					purpose:    "Toggle live captions panel during recording",
					acceptance: "Clicking Captions toggles a.captionsOpen",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := a.captionsOpen
						clickCenter(tt, n)
						if a.captionsOpen == before {
							t.Fatal("Captions button did not toggle a.captionsOpen")
						}
					},
				},
				"button|Screen": {
					purpose:    "Displays active capture mode during recording",
					acceptance: "Control remains safe during active recording",
					verify:     verifyClickSafe(),
				},
				"button|Window": {
					purpose:    "Displays window capture mode during recording",
					acceptance: "Control remains safe during active recording",
					verify:     verifyClickSafe(),
				},
				"button|Camera": {
					purpose:    "Camera control during active recording",
					acceptance: "Control remains safe during active recording",
					verify:     verifyClickSafe(),
				},
				"button|System audio device": {
					purpose:    "System audio indicator/button during active recording",
					acceptance: "Control remains safe during active recording",
					verify:     verifyClickSafe(),
				},
				"button|Microphone device": {
					purpose:    "Microphone indicator/button during active recording",
					acceptance: "Control remains safe during active recording",
					verify:     verifyClickSafe(),
				},
			},
		},
		{
			name:         "voice-note-idle",
			description:  "Voice Note page in idle state ready to record audio notes",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Voice Note"},
			includeShell: true,
			setup:        voiceNoteFixture,
			contracts: map[string]controlSpec{
				"popUpButton|Spoken language": {
					purpose:    "Choose spoken language for Voice Note transcription",
					acceptance: "Dropdown opens language choices on click",
					verify:     verifyPopupOpens(),
				},
				"popUpButton|Translate into": {
					purpose:    "Choose live translation target language for Voice Note",
					acceptance: "Dropdown opens target language choices on click",
					verify:     verifyPopupOpens(),
				},
				"popUpButton|Audio source": {
					purpose:    "Choose microphone or system audio source for Voice Note",
					acceptance: "Dropdown opens audio source options on click",
					verify:     verifyPopupOpens(),
				},
				"button|Start audio recording": {
					purpose:    "Start recording an audio-only voice note",
					acceptance: "Clicking Start audio recording begins recording or surfaces device/model error",
					verify:     verifyClickSafe(),
				},
				"button|Stop recording": {
					purpose:    "Stop an active voice note recording (disabled while idle)",
					acceptance: "While idle, Stop recording is disabled and does not mutate state",
					verify:     verifyDisabled("no voice note recording is active"),
				},
				"button|Connect an AI provider": {
					purpose:    "Open the custom AI provider connection modal from Voice Note",
					acceptance: "Clicking opens the provider connection modal (providerFormOpen)",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Connect an AI provider did not open provider modal")
						}
					},
				},
				"button|Download a local Qwen model": {
					purpose:    "Jump to Settings > Translation & summary to download a local Qwen model",
					acceptance: "Clicking opens Settings on tabTranslate",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.settingsOpen || a.settingsTab != tabTranslate {
							t.Fatalf("Download local Qwen: settingsOpen=%v settingsTab=%d", a.settingsOpen, a.settingsTab)
						}
					},
				},
				"textField|Jot a key point…": {
					purpose:    "Enter a timestamped manual note during a voice note session",
					acceptance: "Note input field accepts typed text",
					verify:     verifyTextFieldEditable("Action item", nil),
				},
			},
		},
		{
			name:         "voice-note-recording",
			description:  "Voice Note page during active audio-only recording",
			width:        WideWidth,
			height:       WideHeight,
			landmarks:    []string{"Voice Note"},
			includeShell: true,
			skipLocale:   true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a := recorderBarApp(t)
				a.audioNotesOpen = true
				a.recording = true
				a.audioRecording = true
				a.startedAt = time.Now().Add(-10 * time.Second)
				tt := recordingFrameTester(a, WideWidth, WideHeight)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"popUpButton|Spoken language": {
					purpose:    "Spoken language selector during voice note recording",
					acceptance: "Opens or stays disabled safely during recording",
					verify:     verifyClickSafe(),
				},
				"popUpButton|Translate into": {
					purpose:    "Translate into selector during voice note recording",
					acceptance: "Opens or stays disabled safely during recording",
					verify:     verifyClickSafe(),
				},
				"popUpButton|Audio source": {
					purpose:    "Audio source selector during voice note recording",
					acceptance: "Opens or stays disabled safely during recording",
					verify:     verifyClickSafe(),
				},
				"button|Pause": {
					purpose:    "Pause or resume the active audio-only voice note recording",
					acceptance: "Clicking Pause handles pause state cleanly",
					verify:     verifyClickSafe(),
				},
				"button|Stop recording": {
					purpose:    "Stop the active audio-only voice note recording",
					acceptance: "Clicking Stop recording is enabled and invokes stopRecording",
					verify:     verifyClickSafe(),
				},
				"button|Connect an AI provider": {
					purpose:    "Open the AI provider connection modal from Voice Note",
					acceptance: "Clicking opens the provider connection modal",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Connect an AI provider did not open provider modal")
						}
					},
				},
				"button|Download a local Qwen model": {
					purpose:    "Jump to Settings > Translation & summary to download local Qwen",
					acceptance: "Clicking opens Settings on tabTranslate",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.settingsOpen || a.settingsTab != tabTranslate {
							t.Fatalf("Download local Qwen: settingsOpen=%v settingsTab=%d", a.settingsOpen, a.settingsTab)
						}
					},
				},
				"textField|Jot a key point…": {
					purpose:    "Jot a key point while voice note recording is running",
					acceptance: "Text field accepts input during active recording",
					verify:     verifyTextFieldEditable("Follow up", nil),
				},
			},
		},
		{
			name:         "subtitles-idle",
			description:  "Live Subtitles control page in idle state",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Live Subtitles", "Start Subtitles"},
			includeShell: true,
			setup:        subtitlesFixture,
			contracts: func() map[string]controlSpec {
				m := subtitlesSharedContracts()
				m["button|Start Subtitles"] = controlSpec{
					purpose:    "Start real-time Live Subtitles capture and floating overlay",
					acceptance: "Clicking Start Subtitles starts subtitling or surfaces an actionable prerequisite error",
					verify:     verifyClickSafe(),
				}
				return m
			}(),
		},
		{
			name:         "subtitles-listening",
			description:  "Live Subtitles control page while actively listening",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Live Subtitles", "Stop Subtitles"},
			includeShell: true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := subtitlesFixture(t)
				a.subtitling = true
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := subtitlesSharedContracts()
				m["button|Stop Subtitles"] = controlSpec{
					purpose:    "Stop the active Live Subtitles session and close its overlay",
					acceptance: "Clicking Stop Subtitles sets a.subtitling=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.subtitling {
							t.Fatal("Stop Subtitles left a.subtitling=true")
						}
					},
				}
				return m
			}(),
		},
		{
			name:         "practice-idle",
			description:  "Language Practice page in idle empty conversation state",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Practice"},
			includeShell: true,
			setup:        practiceFixture,
			contracts:    practiceSharedContracts(),
		},
		{
			name:         "practice-with-history",
			description:  "Language Practice page with user/assistant conversation turns",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Practice"},
			includeShell: true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := practiceFixture(t)
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: practiceSharedContracts(),
		},
		{
			name:         "virtual-mic-idle",
			description:  "Virtual Mic live translation page in idle state",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Virtual Mic"},
			includeShell: true,
			setup:        virtualMicFixture,
			contracts:    virtualMicSharedContracts(),
		},
		{
			name:         "virtual-mic-with-history",
			description:  "Virtual Mic page with translated speech history entries",
			width:        1280,
			height:       1200,
			landmarks:    []string{"Virtual Mic", "你好"},
			includeShell: true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := virtualMicFixture(t)
				a.virtualMic.history = []practice.TranslationTurn{{
					Original:   "你好",
					Translated: "こんにちは",
				}}
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: virtualMicSharedContracts(),
		},
		{
			name:         "detail-transcript",
			description:  "Media Detail view on Transcript tab with timeline and transcript segments",
			width:        1280,
			height:       1400,
			landmarks:    []string{"standup", "first line", "second line"},
			includeShell: true,
			setup:        detailFixture(0),
			contracts: func() map[string]controlSpec {
				m := detailBaseContracts()
				m["button|Seek to 0:00"] = controlSpec{
					purpose:    "Seek the media player to the 0:00 transcript segment",
					acceptance: "Clicking Seek to 0:00 updates player position without error",
					verify:     verifyClickSafe(),
				}
				m["button|Seek to 0:02"] = controlSpec{
					purpose:    "Seek the media player to the 0:02 transcript segment",
					acceptance: "Clicking Seek to 0:02 updates player position without error",
					verify:     verifyClickSafe(),
				}
				m["button|Export the transcript"] = controlSpec{
					purpose:    "Open the Export modal directly on the Transcript tab",
					acceptance: "Clicking Export the transcript sets exportOpen=true and exportKind=0",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.exportOpen || a.exportKind != 0 {
							t.Fatalf("Export transcript: exportOpen=%v exportKind=%d", a.exportOpen, a.exportKind)
						}
					},
				}
				m["menuButton|Transcription"] = controlSpec{
					purpose:    "Select spoken language or re-transcribe options for the media item",
					acceptance: "Menu opens transcription options on click",
					verify:     verifyPopupOpens(),
				}
				m["menuButton|Translation"] = controlSpec{
					purpose:    "Select translation language or translate the transcript",
					acceptance: "Menu opens translation options on click",
					verify:     verifyPopupOpens(),
				}
				m["button|Transcribe again"] = controlSpec{
					purpose:    "Re-run speech recognition on the selected media item",
					acceptance: "Clicking Transcribe again starts a job or surfaces a missing-model error",
					verify:     verifyClickSafe(),
				}
				return m
			}(),
		},
		{
			name:         "detail-summary-empty",
			description:  "Media Detail view on Summary tab before any summary is generated",
			width:        1280,
			height:       1400,
			landmarks:    []string{"standup", "Summary"},
			includeShell: true,
			setup:        detailFixture(1),
			contracts: func() map[string]controlSpec {
				m := detailBaseContracts()
				delete(m, "button|Export")
				m["button|Export the summary"] = controlSpec{
					purpose:    "Export the summary (disabled when no summary exists yet)",
					acceptance: "Export the summary is disabled until a summary is generated",
					verify:     verifyDisabled("no summary has been generated yet"),
				}
				m["menuButton|Model"] = controlSpec{
					purpose:    "Choose the AI model for summarizing this transcript",
					acceptance: "Menu opens available summary models",
					verify:     verifyPopupOpens(),
				}
				m["menuButton|Language"] = controlSpec{
					purpose:    "Choose the output language for the generated summary",
					acceptance: "Menu opens summary language choices",
					verify:     verifyPopupOpens(),
				}
				m["button|Choose an AI provider"] = controlSpec{
					purpose:    "Jump to Settings > Translation & summary to configure an AI provider",
					acceptance: "Clicking opens Settings on tabTranslate",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.settingsOpen || a.settingsTab != tabTranslate {
							t.Fatalf("Choose an AI provider: settingsOpen=%v settingsTab=%d", a.settingsOpen, a.settingsTab)
						}
					},
				}
				return m
			}(),
		},
		{
			name:         "detail-summary-populated",
			description:  "Media Detail view on Summary tab with overview, key points, actions, and chapters",
			width:        1280,
			height:       1400,
			landmarks:    []string{"standup", "Weekly sync", "Ship PR #57"},
			includeShell: true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := detailFixture(1)(t)
				a.sumLoaded = true
				a.sum = summary.Summary{
					Overview:        "Weekly sync covering verification harness.",
					Model:           "deepseek-chat",
					ContentMarkdown: "# standup\n",
					ActionItems:     []string{"Ship PR #57"},
					Chapters:        []summary.Chapter{{StartMs: 8000, Title: "Verification Plan"}},
				}
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := detailBaseContracts()
				delete(m, "button|Export")
				m["button|Export the summary"] = controlSpec{
					purpose:    "Open the Export modal on the Summary tab (or export directly when no transcript segments exist)",
					acceptance: "Clicking Export the summary opens exportOpen=true or runs summary export cleanly",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							t.Fatal("Export the summary should be enabled when ContentMarkdown is populated")
						}
						clickCenter(tt, n)
						if len(a.segs) > 0 && (!a.exportOpen || a.exportKind != 2) {
							t.Fatalf("Export the summary: exportOpen=%v exportKind=%d", a.exportOpen, a.exportKind)
						}
					},
				}
				m["menuButton|Model"] = controlSpec{
					purpose:    "Choose the AI model for regenerating the summary",
					acceptance: "Menu opens available summary models",
					verify:     verifyPopupOpens(),
				}
				m["menuButton|Language"] = controlSpec{
					purpose:    "Choose the output language for the summary",
					acceptance: "Menu opens summary language choices",
					verify:     verifyPopupOpens(),
				}
				m["button|Seek to 0:08"] = controlSpec{
					purpose:    "Seek the player to the chapter timestamp at 0:08",
					acceptance: "Clicking Seek to 0:08 seeks playback without error",
					verify:     verifyClickSafe(),
				}
				m["button|Generate again"] = controlSpec{
					purpose:    "Regenerate the AI summary for this transcript",
					acceptance: "Clicking Generate again triggers summary generation or reports missing provider",
					verify:     verifyClickSafe(),
				}
				m["button|Copy the summary"] = controlSpec{
					purpose:    "Copy the formatted summary markdown to the system clipboard",
					acceptance: "Copy button is enabled and sized for clicking (system clipboard is external)",
					verify:     verifyEnabledExternal("Copies summary markdown to OS clipboard"),
				}
				return m
			}(),
		},
		{
			name:         "detail-transcribing",
			description:  "Media Detail view while a transcription job is actively running",
			width:        1280,
			height:       1400,
			landmarks:    []string{"standup", "Transcribing"},
			includeShell: true,
			skipLocale:   true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := detailFixture(0)(t)
				for i := range a.media {
					if a.media[i].ID == a.sel {
						a.media[i].TranscriptStatus = "pending"
					}
				}
				a.segs = nil
				a.job = jobs.Job{ID: 1, MediaID: a.sel, Kind: jobs.KindTranscribe, State: jobs.StateRunning, Progress: 0.42}
				tt := recordingFrameTester(a, 1280, 1400)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := detailBaseContracts()
				delete(m, "button|Export")
				delete(m, "button|Delete this media from the library")
				m["button|Export the transcript"] = controlSpec{
					purpose:    "Export transcript button while transcribing (disabled until segments exist)",
					acceptance: "Disabled while transcribing with zero segments",
					verify:     verifyDisabled("no transcript segments exist yet while transcribing"),
				}
				m["menuButton|Transcription"] = controlSpec{
					purpose:    "Transcription language selector",
					acceptance: "Opens transcription menu or stays disabled safely while transcribing",
					verify:     verifyClickSafe(),
				}
				m["menuButton|Translation"] = controlSpec{
					purpose:    "Translation selector",
					acceptance: "Opens translation menu or stays disabled safely while transcribing",
					verify:     verifyClickSafe(),
				}
				m["button|Stop this job"] = controlSpec{
					purpose:    "Cancel the active transcription job for this media item",
					acceptance: "Clicking Stop this job cancels the job cleanly",
					verify:     verifyClickSafe(),
				}
				return m
			}(),
		},
		{
			name:        "fullscreen-player",
			description: "Fullscreen video player mode hiding the shell chrome",
			width:       1280,
			height:      1400,
			landmarks:   []string{"Player", "Play"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := detailFixture(0)(t)
				a.videoFull = true
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Play": {
					purpose:    "Toggle playback inside the fullscreen video player",
					acceptance: "Play button is enabled and toggles playback cleanly",
					verify:     verifyClickSafe(),
				},
			},
		},
	}
}
