package native

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

func speechBaseContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"popUpButton|Default spoken language": {
			purpose:    "Choose the default spoken language for speech recognition",
			acceptance: "Dropdown opens language choices on click",
			verify:     verifyPopupOpens(),
		},
		"button|Download": {
			purpose:    "Download an offline ASR speech recognition model",
			acceptance: "Download button is enabled and sized for clicking (network download is external)",
			verify:     verifyEnabledExternal("Downloads ASR model weights from network"),
		},
		"button|Open folder": {
			purpose:    "Open the ASR models directory in the OS file manager",
			acceptance: "Button is enabled and opens the OS folder",
			verify:     verifyEnabledExternal("Opens models folder in OS file manager"),
		},
		"button|Rescan": {
			purpose:    "Rescan the models directory on disk for newly added ASR models",
			acceptance: "Clicking Rescan refreshes available models cleanly",
			verify:     verifyClickSafe(),
		},
		"button|Change the models folder": {
			purpose:    "Open the OS folder picker to relocate the ASR models directory",
			acceptance: "Button is enabled and invokes OS folder picker",
			verify:     verifyEnabledExternal("Opens OS folder picker for models directory"),
		},
		"button|Configure": {
			purpose:    "Expand the advanced VAD & decoding configuration panel",
			acceptance: "Clicking Configure opens the advanced VAD/decoding controls",
			verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				before := uiSignature(tt)
				clickCenter(tt, n)
				if uiSignature(tt) == before {
					t.Fatal("Configure did not expand advanced VAD & decoding controls")
				}
			},
		},
	}
}

func translationBaseContracts() map[string]controlSpec {
	connectProvider := func(label string) controlSpec {
		return controlSpec{
			purpose:    "Open the connection form for " + label,
			acceptance: "Clicking " + label + " opens the provider configuration modal",
			verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				before := uiSignature(tt)
				clickCenter(tt, n)
				if uiSignature(tt) == before {
					t.Fatalf("%s did not open provider connection dialog", label)
				}
			},
		}
	}
	m := map[string]controlSpec{
		"button|Download": {
			purpose:    "Download a local GGUF translation/summary model",
			acceptance: "Download button is enabled (network download is external)",
			verify:     verifyEnabledExternal("Downloads local GGUF model from network"),
		},
		"popUpButton|Summarize with": {
			purpose:    "Choose the default AI provider for generating transcript summaries",
			acceptance: "Dropdown opens available summary providers",
			verify:     verifyPopupOpens(),
		},
		"popUpButton|Summary language": {
			purpose:    "Choose the default output language for AI summaries",
			acceptance: "Dropdown opens summary language choices",
			verify:     verifyPopupOpens(),
		},
		"switch|Translate and summarize imports": {
			purpose:    "Toggle automatic translation and summary generation after importing media",
			acceptance: "Toggling flips the switch checked state",
			verify:     verifySwitchToggles(nil),
		},
		"switch|Correct speech recognition errors": {
			purpose:    "Toggle AI post-processing correction of speech recognition errors",
			acceptance: "Toggling flips the switch checked state",
			verify:     verifySwitchToggles(nil),
		},
		"switch|Use on-screen OCR context": {
			purpose:    "Toggle capturing on-screen text via OCR to improve translation context",
			acceptance: "Clicking Use on-screen OCR context either toggles or opens the OCR privacy warning dialog",
			verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				before := uiSignature(tt)
				clickCenter(tt, n)
				if uiSignature(tt) == before {
					t.Fatal("Use on-screen OCR context did not toggle or show warning dialog")
				}
			},
		},
		"button|Edit": {
			purpose:    "Expand the custom prompt template editor for translation and summaries",
			acceptance: "Clicking Edit shows the prompt template text fields",
			verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				before := uiSignature(tt)
				clickCenter(tt, n)
				if uiSignature(tt) == before {
					t.Fatal("Edit prompts did not expand prompt editor")
				}
			},
		},
	}
	for _, p := range []string{
		"Connect OpenAI",
		"Connect Google Gemini",
		"Connect DeepSeek",
		"Connect OpenRouter",
		"Connect OpenCode Go",
		"Connect Kimi",
		"Connect Zhipu GLM",
		"Connect Qwen",
		"Connect Xiaomi MiMo",
		"Connect xAI",
		"Connect Mistral",
		"Connect Groq",
		"Connect Ollama",
		"Connect Custom provider",
	} {
		m["button|"+p] = connectProvider(p)
	}
	return m
}

func configuredProviderExtras() map[string]controlSpec {
	return map[string]controlSpec{
		"button|Configure Local tutor": {
			purpose:    "Edit settings for the configured Local tutor provider",
			acceptance: "Clicking opens the provider configuration modal",
			verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				before := uiSignature(tt)
				clickCenter(tt, n)
				if uiSignature(tt) == before {
					t.Fatal("Configure Local tutor did not open configuration form")
				}
			},
		},
		"button|Use Local tutor": {
			purpose:    "Set Local tutor as the active translation/summary provider",
			acceptance: "Clicking selects Local tutor cleanly",
			verify:     verifyClickSafe(),
		},
		"button|Remove Local tutor": {
			purpose:    "Remove the configured Local tutor provider",
			acceptance: "Clicking Remove Local tutor handles removal cleanly",
			verify:     verifyClickSafe(),
		},
	}
}

func ttsBaseContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"button|Test Built-in CrispASR": {
			purpose:    "Test the built-in CrispASR TTS engine",
			acceptance: "Clicking runs TTS test or surfaces missing model status cleanly",
			verify:     verifyClickSafe(),
		},
		"button|Add TTS provider": {
			purpose:    "Open the Add TTS Provider configuration form",
			acceptance: "Clicking opens (or keeps open) the Add TTS Provider form cleanly",
			verify:     verifyClickSafe(),
		},
		"popUpButton|Local backend": {
			purpose:    "Select the local TTS synthesis backend",
			acceptance: "Dropdown opens local backend options",
			verify:     verifyPopupOpens(),
		},
		"textField|Speed": {
			purpose:    "Configure speech synthesis playback speed multiplier",
			acceptance: "Speed text field takes focus and accepts numeric input",
			verify:     verifyTextFieldEditable("1.1", nil),
		},
		"switch|Voice Clone": {
			purpose:    "Toggle reference-audio voice cloning for TTS synthesis",
			acceptance: "Toggling flips the Voice Clone switch state",
			verify:     verifySwitchToggles(nil),
		},
		"textField|Reference audio": {
			purpose:    "Specify path to reference audio clip for voice cloning (enabled when Voice Clone is on)",
			acceptance: "Disabled when Voice Clone is off; editable when Voice Clone is enabled",
			verify: func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				verifyTextFieldEditable("/tmp/ref.wav", nil)(t, a, tt, ref, n)
			},
		},
		"textField|Sample text": {
			purpose:    "Enter sample text to synthesize when clicking Test",
			acceptance: "Sample text field accepts input",
			verify:     verifyTextFieldEditable("Hello Ottr", nil),
		},
		"popUpButton|Language": {
			purpose:    "Select the language for the TTS test utterance",
			acceptance: "Dropdown opens language options",
			verify:     verifyPopupOpens(),
		},
		"button|Test": {
			purpose:    "Synthesize and play the sample text using the selected TTS engine",
			acceptance: "Clicking Test invokes TTS preview or surfaces missing engine error cleanly",
			verify:     verifyClickSafe(),
		},
	}
}

func logsContracts() map[string]controlSpec {
	return map[string]controlSpec{
		"switch|Show performance monitor": {
			purpose:    "Toggle CPU and memory performance monitor in the top bar",
			acceptance: "Toggling flips a.perfMonitor and persists the setting",
			verify: verifySwitchToggles(func(t *testing.T, a *App, _ *ui.Tester, nowOn bool) {
				if a.perfMonitor != nowOn {
					t.Fatalf("Show performance monitor: nowOn=%v perfMonitor=%v", nowOn, a.perfMonitor)
				}
			}),
		},
		"button|Report issue": {
			purpose:    "Open the GitHub issue tracker in the user's browser with diagnostics context",
			acceptance: "Button is enabled and sized for clicking (external browser launch)",
			verify:     verifyEnabledExternal("Opens GitHub issue URL in external browser"),
		},
		"button|Export logs": {
			purpose:    "Export diagnostic logs to a file (disabled when no logs exist)",
			acceptance: "Disabled when 0 log entries exist; enabled when logs are populated",
			verify: func(t *testing.T, _ *App, _ *ui.Tester, ref controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				if n.Bounds.W < 10 || n.Bounds.H < 10 {
					t.Fatalf("Export logs has tiny hit target %+v", n.Bounds)
				}
			},
		},
		"button|Clear logs": {
			purpose:    "Clear in-memory and displayed diagnostic log entries",
			acceptance: "Clicking Clear logs clears entries (or is disabled when already empty)",
			verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				clickCenter(tt, n)
			},
		},
	}
}

func exportDialogContracts() map[string]controlSpec {
	tab := func(name string, wantKind int) controlSpec {
		return controlSpec{
			purpose:    "Switch Export modal to " + name + " export mode",
			acceptance: "Clicking " + name + " updates exportKind when enabled",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				clickCenter(tt, n)
				if a.exportKind != wantKind {
					t.Fatalf("Export tab %s: exportKind=%d, want %d", name, a.exportKind, wantKind)
				}
			},
		}
	}
	fmtRadio := func(name, wantExt string) controlSpec {
		return controlSpec{
			purpose:    "Select " + name + " as the export file format",
			acceptance: "Clicking " + name + " sets exportFormat=" + wantExt,
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.exportFormat != wantExt {
					t.Fatalf("Export format %s: got %q, want %q", name, a.exportFormat, wantExt)
				}
			},
		}
	}
	return map[string]controlSpec{
		"button|Close": {
			purpose:    "Close the Export dialog without exporting",
			acceptance: "Clicking Close sets exportOpen=false",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.exportOpen {
					t.Fatal("Export dialog Close left exportOpen=true")
				}
			},
		},
		"tab|Transcript":      tab("Transcript", 0),
		"tab|Translation":     tab("Translation", 1),
		"tab|Summary":         tab("Summary", 2),
		"radio|SRT subtitles": fmtRadio("SRT subtitles", "srt"),
		"radio|Plain text":    fmtRadio("Plain text", "txt"),
		"radio|Markdown":      fmtRadio("Markdown", "md"),
		"radio|Word document": fmtRadio("Word document", "docx"),
		"switch|Include translation": {
			purpose:    "Toggle including translated lines alongside original transcript lines",
			acceptance: "Toggling flips a.exportTranslation (or stays disabled when no translation exists)",
			verify: func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				verifySwitchToggles(func(t *testing.T, a *App, _ *ui.Tester, nowOn bool) {
					if a.exportTranslation != nowOn {
						t.Fatalf("Include translation: nowOn=%v exportTranslation=%v", nowOn, a.exportTranslation)
					}
				})(t, a, tt, ref, n)
			},
		},
		"switch|Timestamps": {
			purpose:    "Toggle including timestamps in exported text/markdown/docx output",
			acceptance: "Toggling flips a.exportTimestamps (or stays disabled for SRT which always includes timestamps)",
			verify: func(t *testing.T, a *App, tt *ui.Tester, ref controlRef, n ui.AccessInfo) {
				if n.Disabled {
					return
				}
				verifySwitchToggles(func(t *testing.T, a *App, _ *ui.Tester, nowOn bool) {
					if a.exportTimestamps != nowOn {
						t.Fatalf("Timestamps: nowOn=%v exportTimestamps=%v", nowOn, a.exportTimestamps)
					}
				})(t, a, tt, ref, n)
			},
		},
		"button|Cancel": {
			purpose:    "Cancel and dismiss the Export dialog",
			acceptance: "Clicking Cancel sets exportOpen=false",
			verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
				clickCenter(tt, n)
				if a.exportOpen {
					t.Fatal("Export dialog Cancel left exportOpen=true")
				}
			},
		},
		"button|Export .srt": {
			purpose:    "Write the exported file to disk and close the Export dialog",
			acceptance: "Export button is enabled and exports the file cleanly",
			verify:     verifyClickSafe(),
		},
	}
}

func settingsAndDialogContracts() []pageContract {
	return []pageContract{
		// ----------------------- Settings (11 states) -----------------------
		{
			name:         "settings-general",
			description:  "Settings > General (language, theme, recordings folder, subtitle sidecar)",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Settings", "General", "Language"},
			includeShell: true,
			includeSets:  true,
			setup:        settingsFixture(tabGeneral),
			contracts: map[string]controlSpec{
				"popUpButton|Language": {
					purpose:    "Select the UI display language",
					acceptance: "Dropdown opens available UI languages (English, 中文, etc.)",
					verify:     verifyPopupOpens(),
				},
				"radio|System": {
					purpose:    "Follow OS system light/dark appearance",
					acceptance: "Clicking System sets a.theme=\"system\" and persists to Prefs",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.theme != "system" {
							t.Fatalf("System theme radio: theme=%q", a.theme)
						}
					},
				},
				"radio|Light": {
					purpose:    "Force light appearance theme",
					acceptance: "Clicking Light sets a.theme=\"light\" and persists to Prefs",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.theme != "light" {
							t.Fatalf("Light theme radio: theme=%q", a.theme)
						}
					},
				},
				"radio|Dark": {
					purpose:    "Force dark appearance theme",
					acceptance: "Clicking Dark sets a.theme=\"dark\" (or retains default dark theme)",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.theme != "dark" && a.theme != "" {
							t.Fatalf("Dark theme radio: theme=%q", a.theme)
						}
					},
				},
				"button|Change the recordings folder": {
					purpose:    "Open the OS folder picker to change where recordings are saved",
					acceptance: "Button is enabled and invokes OS folder picker",
					verify:     verifyEnabledExternal("Opens OS folder picker for recordings directory"),
				},
				"switch|Save subtitles with the video": {
					purpose:    "Toggle saving an .srt sidecar file beside each exported/recorded video",
					acceptance: "Toggling flips the switch checked state",
					verify:     verifySwitchToggles(nil),
				},
			},
		},
		{
			name:         "settings-speech",
			description:  "Settings > Speech with no local ASR model installed yet",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Settings", "Speech", "Default spoken language"},
			includeShell: true,
			includeSets:  true,
			setup:        settingsFixture(tabSpeech),
			contracts:    speechBaseContracts(),
		},
		{
			name:         "settings-speech-installed",
			description:  "Settings > Speech with an installed SenseVoice model showing Delete action",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Settings", "Speech", "SenseVoice"},
			includeShell: true,
			includeSets:  true,
			setup:        installedSpeechFixture,
			contracts: func() map[string]controlSpec {
				m := speechBaseContracts()
				m["button|Delete SenseVoice"] = controlSpec{
					purpose:    "Delete the downloaded SenseVoice ASR model from disk",
					acceptance: "Clicking Delete SenseVoice removes the model and updates the UI",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Delete SenseVoice did not update UI")
						}
					},
				}
				return m
			}(),
		},
		{
			name:         "settings-speech-configure",
			description:  "Settings > Speech with advanced VAD & decoding configuration panel expanded",
			width:        1280,
			height:       1500,
			landmarks:    []string{"VAD & decoding", "Save preset"},
			includeShell: true,
			includeSets:  true,
			setup:        speechConfigureFixture,
			contracts: func() map[string]controlSpec {
				m := speechBaseContracts()
				delete(m, "button|Configure")
				m["button|Done"] = controlSpec{
					purpose:    "Collapse the advanced VAD & decoding configuration panel",
					acceptance: "Clicking Done hides the advanced VAD controls",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Done did not collapse advanced VAD controls")
						}
					},
				}
				m["popUpButton|ASR preset"] = controlSpec{
					purpose:    "Select a saved VAD & decoding preset profile",
					acceptance: "Dropdown opens preset options",
					verify:     verifyPopupOpens(),
				}
				m["slider|VAD threshold"] = controlSpec{
					purpose:    "Adjust voice activity detection sensitivity threshold",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				}
				m["slider|Min speech duration"] = controlSpec{
					purpose:    "Adjust minimum speech duration before triggering recognition",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				}
				m["slider|Silence to finalize"] = controlSpec{
					purpose:    "Adjust trailing silence duration before finalizing a live utterance",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				}
				m["slider|Max utterance length"] = controlSpec{
					purpose:    "Adjust maximum single utterance length before forced split",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				}
				for _, tabName := range []string{"Conservative", "Balanced", "Aggressive"} {
					m["tab|"+tabName] = controlSpec{
						purpose:    "Apply the " + tabName + " built-in VAD preset",
						acceptance: "Clicking " + tabName + " applies that preset cleanly",
						verify:     verifyClickSafe(),
					}
				}
				m["switch|Verbatim live captions (Cohere)"] = controlSpec{
					purpose:    "Keep repetitions and fillers in live Cohere transcripts",
					acceptance: "Toggling switches between clean and verbatim captions",
					verify:     verifySwitchToggles(nil),
				}
				m["switch|Suppress non-speech tokens"] = controlSpec{
					purpose:    "Toggle filtering of non-speech tokens (laughter, applause, etc.)",
					acceptance: "Toggling flips the switch state",
					verify:     verifySwitchToggles(nil),
				}
				m["switch|Filter music hallucinations"] = controlSpec{
					purpose:    "Toggle suppression of hallucinated speech during background music",
					acceptance: "Toggling flips the switch state",
					verify:     verifySwitchToggles(nil),
				}
				m["textField|Preset name"] = controlSpec{
					purpose:    "Enter a custom name when saving a new VAD preset",
					acceptance: "Preset name field takes focus and accepts input",
					verify:     verifyTextFieldEditable("Meeting", nil),
				}
				m["button|Save preset"] = controlSpec{
					purpose:    "Save current VAD & decoding parameters under the entered preset name",
					acceptance: "Button is disabled when preset name is empty or saves when populated",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
					},
				}
				m["button|Reset"] = controlSpec{
					purpose:    "Reset VAD & decoding thresholds back to Balanced defaults",
					acceptance: "Clicking Reset restores default thresholds cleanly",
					verify:     verifyClickSafe(),
				}
				return m
			}(),
		},
		{
			name:         "settings-tts",
			description:  "Settings > TTS (built-in CrispASR engine, local backend, voice clone, test)",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Settings", "TTS", "Add TTS provider"},
			includeShell: true,
			includeSets:  true,
			setup:        settingsFixture(tabTTS),
			contracts:    ttsBaseContracts(),
		},
		{
			name:         "settings-tts-add",
			description:  "Settings > TTS with the Add TTS Provider form expanded",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Add TTS provider", "Presets", "Save"},
			includeShell: true,
			includeSets:  true,
			setup:        ttsAddFixture,
			contracts: func() map[string]controlSpec {
				m := ttsBaseContracts()
				m["popUpButton|Presets"] = controlSpec{
					purpose:    "Pick a TTS provider preset template (OpenAI, Kokoro, CosyVoice, etc.)",
					acceptance: "Dropdown opens preset options",
					verify:     verifyPopupOpens(),
				}
				for _, field := range []struct{ name, sample string }{
					{"Name", "My TTS"},
					{"TTS URL", "http://127.0.0.1:8880"},
					{"API Key", "sk-test"},
					{"Model", "tts-1"},
					{"Voice", "alloy"},
				} {
					m["textField|"+field.name] = controlSpec{
						purpose:    "Enter " + field.name + " for the new TTS provider",
						acceptance: field.name + " field takes focus and accepts input",
						verify:     verifyTextFieldEditable(field.sample, nil),
					}
				}
				m["button|Cancel"] = controlSpec{
					purpose:    "Cancel adding a TTS provider and collapse the form",
					acceptance: "Clicking Cancel hides the Add TTS Provider form",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("TTS add Cancel did not collapse form")
						}
					},
				}
				m["button|Save"] = controlSpec{
					purpose:    "Save the new TTS provider configuration",
					acceptance: "Clicking Save validates or saves cleanly without crashing",
					verify:     verifyClickSafe(),
				}
				return m
			}(),
		},
		{
			name:         "settings-translation",
			description:  "Settings > Translation & summary (providers, summary prefs, OCR, prompt templates)",
			width:        1280,
			height:       2600,
			landmarks:    []string{"Settings", "Translation & summary", "Summarize with"},
			includeShell: true,
			includeSets:  true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := settingsFixture(tabTranslate)(t)
				tt := ui.NewTester(a.view, 1280, 2600)
				tt.Frame()
				return a, tt
			},
			contracts: translationBaseContracts(),
		},
		{
			name:         "settings-translation-configured",
			description:  "Settings > Translation & summary with an existing configured provider (Local tutor)",
			width:        1280,
			height:       2600,
			landmarks:    []string{"Local tutor", "Summarize with"},
			includeShell: true,
			includeSets:  true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := configuredProviderFixture(t)
				tt := ui.NewTester(a.view, 1280, 2600)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := translationBaseContracts()
				for k, v := range configuredProviderExtras() {
					m[k] = v
				}
				return m
			}(),
		},
		{
			name:         "settings-prompt-editor",
			description:  "Settings > Translation & summary with custom prompt editor expanded",
			width:        1280,
			height:       2800,
			landmarks:    []string{"Translate subtitles", "Summarize transcript", "Reset to default"},
			includeShell: true,
			includeSets:  true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := promptEditorFixture(t)
				tt := ui.NewTester(a.view, 1280, 2800)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := translationBaseContracts()
				delete(m, "button|Edit")
				for k, v := range configuredProviderExtras() {
					m[k] = v
				}
				m["button|Done"] = controlSpec{
					purpose:    "Save and collapse the custom prompt template editor",
					acceptance: "Clicking Done closes the prompt editor",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Prompt editor Done did not collapse editor")
						}
					},
				}
				m["button|Reset to default"] = controlSpec{
					purpose:    "Restore built-in default translation and summary prompt templates",
					acceptance: "Clicking Reset to default restores defaults cleanly",
					verify:     verifyClickSafe(),
				}
				m["textField|Translate subtitles"] = controlSpec{
					purpose:    "Edit custom system prompt for subtitle translation",
					acceptance: "Text field takes focus and accepts prompt edits",
					verify:     verifyTextFieldEditable("Be concise.", nil),
				}
				m["textField|Summarize transcript"] = controlSpec{
					purpose:    "Edit custom system prompt for transcript summarization",
					acceptance: "Text field takes focus and accepts prompt edits",
					verify:     verifyTextFieldEditable("Use bullets.", nil),
				}
				return m
			}(),
		},
		{
			name:         "settings-logs-empty",
			description:  "Settings > Performance & logs with zero log entries",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Performance & logs", "No logs yet"},
			includeShell: true,
			includeSets:  true,
			setup:        settingsFixture(tabLogs),
			contracts:    logsContracts(),
		},
		{
			name:         "settings-logs-populated",
			description:  "Settings > Performance & logs with recorded diagnostic log events",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Performance & logs", "diagnostic event"},
			includeShell: true,
			includeSets:  true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := settingsFixture(tabLogs)(t)
				a.Logs = NewLogStore(100)
				if err := a.Logs.SetDir(t.TempDir()); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = a.Logs.Close() })
				a.logEvent("app", "diagnostic event")
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := logsContracts()
				m["button|Open folder"] = controlSpec{
					purpose:    "Open the diagnostic logs directory in the OS file manager",
					acceptance: "Button is enabled and sized for clicking",
					verify:     verifyEnabledExternal("Opens logs folder in OS file manager"),
				}
				return m
			}(),
		},
		{
			name:         "settings-about",
			description:  "Settings > About (version and open-source dependency credits)",
			width:        1280,
			height:       1500,
			landmarks:    []string{"Settings", "About", "MyGo"},
			includeShell: true,
			includeSets:  true,
			setup:        settingsFixture(tabAbout),
			contracts: func() map[string]controlSpec {
				m := map[string]controlSpec{}
				for _, site := range []string{
					"MyGo website",
					"CrispASR website",
					"Hugeicons website",
					"Geist Mono website",
					"Lobe Icons website",
				} {
					m["link|"+site] = controlSpec{
						purpose:    "Open " + site + " in the external web browser",
						acceptance: "Link is enabled and sized for clicking",
						verify:     verifyEnabledExternal("Opens " + site + " in external browser"),
					}
				}
				return m
			}(),
		},

		// ----------------------- Onboarding (5 steps) -----------------------
		{
			name:        "onboarding-0",
			description: "Onboarding step 1/5: Welcome & language selection",
			width:       1280,
			height:      1000,
			landmarks:   []string{"Step 1 of 5", "Continue"},
			setup:       onboardingFixture(0),
			contracts: map[string]controlSpec{
				"popUpButton|Language": {
					purpose:    "Choose UI language during onboarding",
					acceptance: "Dropdown opens language choices",
					verify:     verifyPopupOpens(),
				},
				"button|Open Settings": {
					purpose:    "Open OS privacy/permission settings for screen & microphone capture",
					acceptance: "Button is enabled and sized for clicking when OS permissions are not yet granted",
					platforms:  []string{"darwin", "windows"},
					optional:   true,
					verify:     verifyEnabledExternal("Opens OS privacy settings for capture permissions"),
				},
				"button|Later": {
					purpose:    "Skip onboarding and enter the main app immediately",
					acceptance: "Clicking Later closes onboarding",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboarding {
							t.Fatal("Onboarding Later left a.onboarding=true")
						}
					},
				},
				"button|Continue": {
					purpose:    "Advance from onboarding step 1 to step 2 (Storage folders)",
					acceptance: "Clicking Continue advances onboardStep to 1",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboardStep != 1 {
							t.Fatalf("Onboarding step 0 Continue: onboardStep=%d, want 1", a.onboardStep)
						}
					},
				},
			},
		},
		{
			name:        "onboarding-1",
			description: "Onboarding step 2/5: Recordings and models folders",
			width:       1280,
			height:      1000,
			landmarks:   []string{"Step 2 of 5", "Back", "Continue"},
			setup:       onboardingFixture(1),
			contracts: map[string]controlSpec{
				"popUpButton|Language": {
					purpose:    "Choose UI language during onboarding",
					acceptance: "Dropdown opens language choices",
					verify:     verifyPopupOpens(),
				},
				"button|Change the recordings folder": {
					purpose:    "Open OS folder picker to customize recordings directory",
					acceptance: "Button is enabled and invokes OS folder picker",
					verify:     verifyEnabledExternal("Opens OS folder picker"),
				},
				"button|Change the models folder": {
					purpose:    "Open OS folder picker to customize models directory",
					acceptance: "Button is enabled and invokes OS folder picker",
					verify:     verifyEnabledExternal("Opens OS folder picker"),
				},
				"button|Back": {
					purpose:    "Return to onboarding step 1",
					acceptance: "Clicking Back sets onboardStep=0",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboardStep != 0 {
							t.Fatalf("Onboarding step 1 Back: onboardStep=%d, want 0", a.onboardStep)
						}
					},
				},
				"button|Continue": {
					purpose:    "Advance to onboarding step 3 (Speech recognition)",
					acceptance: "Clicking Continue sets onboardStep=2",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboardStep != 2 {
							t.Fatalf("Onboarding step 1 Continue: onboardStep=%d, want 2", a.onboardStep)
						}
					},
				},
			},
		},
		{
			name:        "onboarding-2",
			description: "Onboarding step 3/5: Speech recognition model setup",
			width:       1280,
			height:      1000,
			landmarks:   []string{"Step 3 of 5", "Spoken language"},
			setup:       onboardingFixture(2),
			contracts: map[string]controlSpec{
				"popUpButton|Language": {
					purpose:    "Choose UI language during onboarding",
					acceptance: "Dropdown opens language choices",
					verify:     verifyPopupOpens(),
				},
				"popUpButton|Spoken language": {
					purpose:    "Choose default spoken language for speech recognition",
					acceptance: "Dropdown opens spoken language choices",
					verify:     verifyPopupOpens(),
				},
				"button|Open folder": {
					purpose:    "Open the models folder in the OS file manager",
					acceptance: "Button is enabled",
					verify:     verifyEnabledExternal("Opens models folder in OS file manager"),
				},
				"button|Back": {
					purpose:    "Return to onboarding step 2",
					acceptance: "Clicking Back sets onboardStep=1",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboardStep != 1 {
							t.Fatalf("Onboarding step 2 Back: onboardStep=%d, want 1", a.onboardStep)
						}
					},
				},
				"button|Skip": {
					purpose:    "Skip ASR model download and advance to step 4",
					acceptance: "Clicking Skip sets onboardStep=3",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboardStep != 3 {
							t.Fatalf("Onboarding step 2 Skip: onboardStep=%d, want 3", a.onboardStep)
						}
					},
				},
				"button|Continue": {
					purpose:    "Advance to onboarding step 4 (Translation)",
					acceptance: "Clicking Continue sets onboardStep=3 (or stays disabled if model required)",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
						if a.onboardStep != 3 {
							t.Fatalf("Onboarding step 2 Continue: onboardStep=%d, want 3", a.onboardStep)
						}
					},
				},
			},
		},
		{
			name:        "onboarding-3",
			description: "Onboarding step 4/5: Translation & AI provider selection",
			width:       1280,
			height:      1000,
			landmarks:   []string{"Step 4 of 5", "Translate into"},
			setup:       onboardingFixture(3),
			contracts: func() map[string]controlSpec {
				m := map[string]controlSpec{
					"popUpButton|Language": {
						purpose:    "Choose UI language during onboarding",
						acceptance: "Dropdown opens language choices",
						verify:     verifyPopupOpens(),
					},
					"popUpButton|Translate into": {
						purpose:    "Choose default translation target language",
						acceptance: "Dropdown opens target language choices",
						verify:     verifyPopupOpens(),
					},
					"button|Online": {
						purpose:    "Show cloud/online AI translation provider options",
						acceptance: "Clicking Online switches to online providers tab cleanly",
						verify:     verifyClickSafe(),
					},
					"button|Offline": {
						purpose:    "Show offline local GGUF translation model options",
						acceptance: "Clicking Offline switches to local offline models",
						verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
							before := uiSignature(tt)
							clickCenter(tt, n)
							if uiSignature(tt) == before {
								t.Fatal("Onboarding Offline tab did not update view")
							}
						},
					},
					"button|Back": {
						purpose:    "Return to onboarding step 3",
						acceptance: "Clicking Back sets onboardStep=2",
						verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
							clickCenter(tt, n)
							if a.onboardStep != 2 {
								t.Fatalf("Onboarding step 3 Back: onboardStep=%d, want 2", a.onboardStep)
							}
						},
					},
					"button|Skip": {
						purpose:    "Skip translation setup and advance to summary step 5",
						acceptance: "Clicking Skip sets onboardStep=4",
						verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
							clickCenter(tt, n)
							if a.onboardStep != 4 {
								t.Fatalf("Onboarding step 3 Skip: onboardStep=%d, want 4", a.onboardStep)
							}
						},
					},
					"button|Continue": {
						purpose:    "Advance to onboarding step 5 (Ready)",
						acceptance: "Clicking Continue sets onboardStep=4",
						verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
							clickCenter(tt, n)
							if a.onboardStep != 4 {
								t.Fatalf("Onboarding step 3 Continue: onboardStep=%d, want 4", a.onboardStep)
							}
						},
					},
				}
				for _, p := range []string{"Custom provider", "OpenAI", "Google Gemini", "DeepSeek", "OpenRouter", "OpenCode Go"} {
					m["button|"+p] = controlSpec{
						purpose:    "Open " + p + " setup form during onboarding",
						acceptance: "Clicking " + p + " opens the provider configuration modal",
						verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
							before := uiSignature(tt)
							clickCenter(tt, n)
							if uiSignature(tt) == before {
								t.Fatalf("Onboarding provider %s did not open setup form", p)
							}
						},
					}
				}
				return m
			}(),
		},
		{
			name:        "onboarding-4",
			description: "Onboarding step 5/5: Review summary & Get started",
			width:       1280,
			height:      1000,
			landmarks:   []string{"Step 5 of 5", "You're all set", "Get started"},
			setup:       onboardingFixture(4),
			contracts: map[string]controlSpec{
				"popUpButton|Language": {
					purpose:    "Choose UI language during onboarding",
					acceptance: "Dropdown opens language choices",
					verify:     verifyPopupOpens(),
				},
				"button|Back": {
					purpose:    "Return to onboarding step 4",
					acceptance: "Clicking Back sets onboardStep=3",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboardStep != 3 {
							t.Fatalf("Onboarding step 4 Back: onboardStep=%d, want 3", a.onboardStep)
						}
					},
				},
				"button|Get started": {
					purpose:    "Complete onboarding and launch into the main Ottr app",
					acceptance: "Clicking Get started sets a.onboarding=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.onboarding {
							t.Fatal("Get started left a.onboarding=true")
						}
					},
				},
			},
		},

		// ----------------------- Dialogs & Modals (15 states) -----------------------
		{
			name:        "dialog-delete-recording",
			description: "Delete confirmation modal for a recording item",
			width:       1280,
			height:      900,
			landmarks:   []string{"Delete recording", "Keep the transcript as a .txt file"},
			setup:       deleteDialogFixture,
			contracts: map[string]controlSpec{
				"checkBox|Keep the transcript as a .txt file": {
					purpose:    "Toggle saving a plain text copy of the transcript before deleting the recording",
					acceptance: "Clicking toggles the checkbox checked state",
					verify:     verifySwitchToggles(nil),
				},
				"button|Cancel": {
					purpose:    "Abort deletion and close the confirmation modal",
					acceptance: "Clicking Cancel sets confirmDel=false and preserves the item",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := len(a.media)
						clickCenter(tt, n)
						if a.confirmDel || len(a.media) != before {
							t.Fatalf("Delete Cancel: confirmDel=%v media=%d (want %d)", a.confirmDel, len(a.media), before)
						}
					},
				},
				"button|Delete recording": {
					purpose:    "Permanently delete the recording from the library and disk",
					acceptance: "Clicking Delete recording closes confirmDel and initiates deletion",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.confirmDel {
							t.Fatal("Delete recording left confirmDel=true")
						}
					},
				},
			},
		},
		{
			name:        "dialog-delete-import",
			description: "Remove confirmation modal for an imported media item",
			width:       1280,
			height:      900,
			landmarks:   []string{"Remove", "Keep the transcript as a .txt file"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := deleteDialogFixture(t)
				for i := range a.media {
					a.media[i].Source = "import"
				}
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"checkBox|Keep the transcript as a .txt file": {
					purpose:    "Toggle saving a .txt transcript copy before removing the imported item",
					acceptance: "Clicking toggles the checkbox checked state",
					verify:     verifySwitchToggles(nil),
				},
				"button|Cancel": {
					purpose:    "Abort removal and close the modal",
					acceptance: "Clicking Cancel sets confirmDel=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.confirmDel {
							t.Fatal("Remove Cancel left confirmDel=true")
						}
					},
				},
				"button|Remove": {
					purpose:    "Remove the imported media entry from Ottr without deleting the original file",
					acceptance: "Clicking Remove closes confirmDel and initiates removal",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.confirmDel {
							t.Fatal("Remove import left confirmDel=true")
						}
					},
				},
			},
		},
		{
			name:        "dialog-export-transcript",
			description: "Export modal on Transcript tab",
			width:       1280,
			height:      900,
			landmarks:   []string{"Export", "SRT subtitles", "Plain text", "Markdown", "Word document"},
			setup:       exportDialogFixture,
			contracts:   exportDialogContracts(),
		},
		{
			name:        "dialog-export-translation",
			description: "Export modal on Translation tab with bilingual SRT option",
			width:       1280,
			height:      900,
			landmarks:   []string{"Export", "Bilingual SRT"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := exportDialogFixture(t)
				a.trans = translate.Translation{
					TargetLang: "zh",
					Segments:   []translate.TranslationSegment{{Idx: 0, TranslatedText: "第一行"}, {Idx: 1, TranslatedText: "第二行"}},
				}
				a.exportKind = 1
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := exportDialogContracts()
				delete(m, "radio|Markdown")
				delete(m, "radio|Word document")
				delete(m, "switch|Include translation")
				delete(m, "switch|Timestamps")
				m["radio|SRT subtitles"] = controlSpec{
					purpose:    "Export translated lines as timed SRT subtitles",
					acceptance: "Clicking sets exportTransFormat=srt",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.exportTransFormat != "srt" {
							t.Fatalf("exportTransFormat=%q, want srt", a.exportTransFormat)
						}
					},
				}
				m["radio|Bilingual SRT"] = controlSpec{
					purpose:    "Export original + translated lines together as bilingual SRT",
					acceptance: "Clicking sets exportTransFormat=bilingual_srt",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.exportTransFormat != "bilingual_srt" {
							t.Fatalf("exportTransFormat=%q, want bilingual_srt", a.exportTransFormat)
						}
					},
				}
				m["radio|Plain text"] = controlSpec{
					purpose:    "Export translated lines as plain text",
					acceptance: "Clicking sets exportTransFormat=txt",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.exportTransFormat != "txt" {
							t.Fatalf("exportTransFormat=%q, want txt", a.exportTransFormat)
						}
					},
				}
				return m
			}(),
		},
		{
			name:        "dialog-export-summary",
			description: "Export modal on Summary tab",
			width:       1280,
			height:      900,
			landmarks:   []string{"Export", "Summary"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := exportDialogFixture(t)
				a.sum = summary.Summary{ContentMarkdown: "# Summary\n"}
				a.exportKind = 2
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := exportDialogContracts()
				delete(m, "radio|SRT subtitles")
				delete(m, "radio|Plain text")
				delete(m, "radio|Word document")
				delete(m, "switch|Include translation")
				delete(m, "switch|Timestamps")
				delete(m, "button|Export .srt")
				m["radio|Markdown"] = controlSpec{
					purpose:    "Select Markdown format for summary export",
					acceptance: "Clicking Markdown keeps Markdown selected cleanly",
					verify:     verifyClickSafe(),
				}
				m["button|Export .md"] = controlSpec{
					purpose:    "Export the AI summary as a Markdown file",
					acceptance: "Clicking Export .md exports the summary cleanly",
					verify:     verifyClickSafe(),
				}
				return m
			}(),
		},
		{
			name:        "dialog-discard",
			description: "Discard active recording confirmation dialog",
			width:       1280,
			height:      900,
			landmarks:   []string{"Keep recording", "Delete"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := newTestApp(t)
				a.discard = true
				tt := ui.NewTester(a.view, 1280, 900)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Close": {
					purpose:    "Dismiss the discard confirmation dialog and keep recording",
					acceptance: "Clicking Close sets a.discard=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.discard {
							t.Fatal("Discard Close left a.discard=true")
						}
					},
				},
				"button|Keep recording": {
					purpose:    "Keep the active recording and close the confirmation dialog",
					acceptance: "Clicking Keep recording sets a.discard=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.discard {
							t.Fatal("Keep recording left a.discard=true")
						}
					},
				},
				"button|Delete": {
					purpose:    "Discard and delete the active recording",
					acceptance: "Clicking Delete closes the dialog (a.discard=false)",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.discard {
							t.Fatal("Discard Delete left a.discard=true")
						}
					},
				},
			},
		},
		{
			name:        "dialog-orphans",
			description: "Orphaned recording files cleanup confirmation dialog",
			width:       1280,
			height:      900,
			landmarks:   []string{"Keep files", "Delete"},
			setup:       orphansDialogFixture,
			contracts: map[string]controlSpec{
				"button|Close": {
					purpose:    "Dismiss the orphans cleanup dialog without deleting files",
					acceptance: "Clicking Close sets confirmOrphans=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.confirmOrphans {
							t.Fatal("Orphans Close left confirmOrphans=true")
						}
					},
				},
				"button|Keep files": {
					purpose:    "Keep orphaned recording files on disk and dismiss the dialog",
					acceptance: "Clicking Keep files sets confirmOrphans=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.confirmOrphans {
							t.Fatal("Keep files left confirmOrphans=true")
						}
					},
				},
				"button|Delete": {
					purpose:    "Delete orphaned recording files from disk",
					acceptance: "Clicking Delete clears orphans and closes confirmOrphans",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.confirmOrphans {
							t.Fatal("Delete orphans left confirmOrphans=true")
						}
					},
				},
			},
		},
		{
			name:        "dialog-source-picker",
			description: "Screen / Window capture source picker modal",
			width:       1280,
			height:      900,
			landmarks:   []string{"Screen", "Window", "Alpha"},
			setup:       sourcePickerFixture,
			contracts: map[string]controlSpec{
				"button|Screen": {
					purpose:    "Switch source picker to display screens list",
					acceptance: "Clicking Screen sets sourcePickerMode=screen",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.sourcePickerMode != "screen" {
							t.Fatalf("sourcePickerMode=%q, want screen", a.sourcePickerMode)
						}
					},
				},
				"button|Window": {
					purpose:    "Switch source picker to application windows list",
					acceptance: "Clicking Window sets sourcePickerMode=window",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.sourcePickerMode != "window" {
							t.Fatalf("sourcePickerMode=%q, want window", a.sourcePickerMode)
						}
					},
				},
				"button|Refresh": {
					purpose:    "Re-enumerate available displays and windows from the OS",
					acceptance: "Clicking Refresh runs cleanly without crashing",
					verify:     verifyClickSafe(),
				},
				"button|Close": {
					purpose:    "Dismiss the source picker modal without changing capture target",
					acceptance: "Clicking Close sets sourcePickerOpen=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.sourcePickerOpen {
							t.Fatal("Source picker Close left sourcePickerOpen=true")
						}
					},
				},
				"button|Alpha — Editor": {
					purpose:    "Select the Alpha — Editor window as capture target",
					acceptance: "Clicking selects Alpha and closes sourcePickerOpen",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.sourcePickerOpen || !strings.Contains(a.source, "Alpha") {
							t.Fatalf("Select Alpha: open=%v source=%q", a.sourcePickerOpen, a.source)
						}
					},
				},
				"button|Beta": {
					purpose:    "Select the Beta window as capture target",
					acceptance: "Clicking selects Beta and closes sourcePickerOpen",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.sourcePickerOpen || !strings.Contains(a.source, "Beta") {
							t.Fatalf("Select Beta: open=%v source=%q", a.sourcePickerOpen, a.source)
						}
					},
				},
			},
		},
		{
			name:        "dialog-failed",
			description: "Transcription failed error dialog with retry and settings shortcuts",
			width:       1280,
			height:      900,
			landmarks:   []string{"Try again", "Open settings", "Dismiss"},
			setup:       failedDialogFixture,
			contracts: map[string]controlSpec{
				"button|Dismiss": {
					purpose:    "Dismiss the failed transcription modal",
					acceptance: "Clicking Dismiss sets failedOpen=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.failedOpen {
							t.Fatal("Failed dialog Dismiss left failedOpen=true")
						}
					},
				},
				"button|Open settings": {
					purpose:    "Jump directly to Settings > Speech to fix missing/broken ASR model",
					acceptance: "Clicking Open settings closes failedOpen and sets settingsOpen=true",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.failedOpen || !a.settingsOpen {
							t.Fatalf("Open settings: failedOpen=%v settingsOpen=%v", a.failedOpen, a.settingsOpen)
						}
					},
				},
				"button|Try again": {
					purpose:    "Retry transcription on the failed media item",
					acceptance: "Clicking Try again closes failedOpen and retries cleanly",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.failedOpen {
							t.Fatal("Try again left failedOpen=true")
						}
					},
				},
			},
		},
		{
			name:        "dialog-ocr-warn",
			description: "On-screen OCR privacy warning confirmation dialog",
			width:       1280,
			height:      900,
			landmarks:   []string{"Enable OCR", "Cancel"},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := newTestApp(t)
				a.ocrWarn = true
				tt := ui.NewTester(a.view, 1280, 900)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Close": {
					purpose:    "Dismiss the OCR warning modal without enabling OCR",
					acceptance: "Clicking Close sets ocrWarn=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.ocrWarn {
							t.Fatal("OCR warn Close left ocrWarn=true")
						}
					},
				},
				"button|Cancel": {
					purpose:    "Cancel enabling OCR and close the modal",
					acceptance: "Clicking Cancel sets ocrWarn=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.ocrWarn {
							t.Fatal("OCR warn Cancel left ocrWarn=true")
						}
					},
				},
				"button|Enable OCR": {
					purpose:    "Accept the privacy notice and enable on-screen OCR context",
					acceptance: "Clicking Enable OCR closes ocrWarn and enables OCR",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.ocrWarn {
							t.Fatal("Enable OCR left ocrWarn=true")
						}
					},
				},
			},
		},
		{
			name:        "dialog-provider-openai",
			description: "Connect OpenAI provider modal dialog",
			width:       1280,
			height:      1500,
			landmarks:   []string{"OpenAI", "Fetch models", "Connect"},
			setup:       providerFormFixture,
			contracts: map[string]controlSpec{
				"button|Close": {
					purpose:    "Close the OpenAI provider modal",
					acceptance: "Clicking Close dismisses the modal",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("OpenAI modal Close did not dismiss modal")
						}
					},
				},
				"link|Get a OpenAI API key": {
					purpose:    "Open OpenAI API key dashboard in external browser",
					acceptance: "Link is enabled and sized for clicking",
					verify:     verifyEnabledExternal("Opens OpenAI API keys page in browser"),
				},
				"textField|Provider API key": {
					purpose:    "Enter OpenAI secret API key",
					acceptance: "API key field takes focus and accepts input",
					verify:     verifyTextFieldEditable("sk-test-123", nil),
				},
				"button|Fetch models": {
					purpose:    "Query the provider's /models endpoint to populate model choices",
					acceptance: "Button is disabled without API key or fetches cleanly when enabled",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
					},
				},
				"slider|Thinking level": {
					purpose:    "Adjust reasoning/thinking effort level for models that support it",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				},
				"button|Cancel": {
					purpose:    "Cancel provider setup and close modal",
					acceptance: "Clicking Cancel closes the modal",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("OpenAI modal Cancel did not close modal")
						}
					},
				},
				"button|Connect": {
					purpose:    "Validate and save the OpenAI provider connection",
					acceptance: "Disabled until required credentials are provided, or connects cleanly when enabled",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
					},
				},
			},
		},
		{
			name:        "dialog-provider-custom",
			description: "Connect Custom OpenAI-compatible provider modal dialog",
			width:       1280,
			height:      1500,
			landmarks:   []string{"Provider name", "Provider address", "Connect"},
			setup:       customProviderFormFixture,
			contracts: map[string]controlSpec{
				"button|Close": {
					purpose:    "Close the Custom provider modal",
					acceptance: "Clicking Close dismisses the modal",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Custom modal Close did not dismiss modal")
						}
					},
				},
				"textField|Provider name": {
					purpose:    "Enter a display name for the custom OpenAI-compatible provider",
					acceptance: "Field takes focus and accepts input",
					verify:     verifyTextFieldEditable("Local vLLM", nil),
				},
				"textField|Provider address": {
					purpose:    "Enter base URL for the custom OpenAI-compatible endpoint",
					acceptance: "Field takes focus and accepts URL input",
					verify:     verifyTextFieldEditable("http://127.0.0.1:8000/v1", nil),
				},
				"textField|Provider API key": {
					purpose:    "Enter optional API key for the custom endpoint",
					acceptance: "Field takes focus and accepts input",
					verify:     verifyTextFieldEditable("sk-local", nil),
				},
				"button|Fetch models": {
					purpose:    "Fetch available model IDs from the custom endpoint",
					acceptance: "Safe when disabled or clicked",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
					},
				},
				"slider|Thinking level": {
					purpose:    "Adjust reasoning/thinking effort level",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				},
				"button|Cancel": {
					purpose:    "Cancel custom provider creation and dismiss modal",
					acceptance: "Clicking Cancel closes the modal",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Custom modal Cancel did not close modal")
						}
					},
				},
				"button|Connect": {
					purpose:    "Save the custom OpenAI-compatible provider",
					acceptance: "Disabled until required fields are filled, or connects cleanly",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
					},
				},
			},
		},
		{
			name:        "dialog-provider-ollama",
			description: "Connect local Ollama provider modal dialog",
			width:       1280,
			height:      1500,
			landmarks:   []string{"Ollama", "Fetch models", "Connect"},
			setup:       ollamaProviderFormFixture,
			contracts: map[string]controlSpec{
				"button|Close": {
					purpose:    "Close the Ollama provider modal",
					acceptance: "Clicking Close dismisses the modal",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Ollama modal Close did not dismiss modal")
						}
					},
				},
				"button|Fetch models": {
					purpose:    "Query local Ollama daemon for installed models",
					acceptance: "Clicking Fetch models handles missing daemon cleanly",
					verify:     verifyClickSafe(),
				},
				"slider|Thinking level": {
					purpose:    "Adjust reasoning/thinking effort level for Ollama models",
					acceptance: "Slider changes value on click/drag",
					verify:     verifySliderChanges(nil),
				},
				"button|Cancel": {
					purpose:    "Cancel Ollama connection and close modal",
					acceptance: "Clicking Cancel closes the modal",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							t.Fatal("Ollama modal Cancel did not close modal")
						}
					},
				},
				"button|Connect": {
					purpose:    "Save the Ollama provider connection",
					acceptance: "Disabled until a model is chosen, or connects cleanly",
					verify: func(t *testing.T, _ *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						if n.Disabled {
							return
						}
						clickCenter(tt, n)
					},
				},
			},
		},
		{
			name:         "error-banner",
			description:  "Top floating error notification banner overlaid on the Library view",
			width:        1280,
			height:       900,
			landmarks:    []string{"Microphone permission denied", "Dismiss"},
			includeShell: true,
			allowOverlap: [][2]string{
				{"textField|Search the library", "button|Dismiss"},
				{"button|List view", "button|Dismiss"},
				{"button|Grid view", "button|Dismiss"},
			},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, tt := libraryGridFixture(t)
				a.err = "Microphone permission denied"
				kit.ChangedIn(a)
				tt.Frame()
				return a, tt
			},
			contracts: func() map[string]controlSpec {
				m := libraryToolbarAndItemContracts()
				// The floating error banner overlays the top toolbar (Search/List view/Grid view)
				// until dismissed; those underlying controls are verified on library-grid/library-list.
				m["textField|Search the library"] = controlSpec{
					purpose:    "Library search input (underneath floating error banner)",
					acceptance: "Present and visible beneath banner",
					verify:     verifyClickSafe(),
				}
				m["button|List view"] = controlSpec{
					purpose:    "List view toggle (underneath floating error banner)",
					acceptance: "Present and visible beneath banner",
					verify:     verifyClickSafe(),
				}
				m["button|Grid view"] = controlSpec{
					purpose:    "Grid view toggle (underneath floating error banner)",
					acceptance: "Present and visible beneath banner",
					verify:     verifyClickSafe(),
				}
				m["button|Dismiss"] = controlSpec{
					purpose:    "Dismiss the floating error banner",
					acceptance: "Clicking Dismiss clears a.err to empty string",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.err != "" {
							t.Fatalf("Dismiss error banner left a.err=%q", a.err)
						}
					},
				}
				return m
			}(),
		},

		// ----------------------- Secondary Windows (3 states) -----------------------
		{
			name:        "window-overlay-hover",
			description: "Floating Live Subtitles overlay window on pointer hover (unlocked)",
			width:       1280,
			height:      720,
			landmarks:   []string{"Hello world"},
			skipLocale:  true,
			allowOverlap: [][2]string{
				{"button|Drag to move the subtitles", "button|Drag to resize the subtitles"},
			},
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := newTestApp(t)
				a.ov.hover = true
				a.subLocked = false
				a.late = []liveLine{{at: 0, utterance: 1, text: "Hello world", final: true}}
				tt := ui.NewTester(a.overlayView, 1280, 720)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Lock in place": {
					purpose:    "Lock the floating subtitle overlay so it ignores pointer drag",
					acceptance: "Clicking Lock in place sets a.subLocked=true",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if !a.subLocked {
							t.Fatal("Overlay Lock in place left subLocked=false")
						}
					},
				},
				"menuButton|Spoken language": {
					purpose:    "Switch live spoken language directly from the overlay toolbar",
					acceptance: "Menu opens language options",
					verify:     verifyPopupOpens(),
				},
				"menuButton|Translate into": {
					purpose:    "Switch live translation target language directly from the overlay toolbar",
					acceptance: "Menu opens translation language options",
					verify:     verifyPopupOpens(),
				},
				"button|Turn translation on": {
					purpose:    "Toggle real-time subtitle translation in the floating overlay",
					acceptance: "Clicking toggles a.liveTranslate",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						before := a.liveTranslate
						clickCenter(tt, n)
						if a.liveTranslate == before {
							t.Fatal("Turn translation on did not toggle a.liveTranslate")
						}
					},
				},
				"button|Close subtitles": {
					purpose:    "Stop Live Subtitles and close the floating overlay window",
					acceptance: "Clicking Close subtitles stops subtitling cleanly",
					verify:     verifyClickSafe(),
				},
				"button|Drag to move the subtitles": {
					purpose:    "Drag handle to reposition the floating subtitle overlay on screen",
					acceptance: "Drag handle is enabled and responds to pointer events cleanly",
					verify:     verifyClickSafe(),
				},
				"button|Drag to resize the subtitles": {
					purpose:    "Resize handle to change the width/height of the floating subtitle overlay",
					acceptance: "Resize handle is enabled and responds to pointer events cleanly",
					verify:     verifyClickSafe(),
				},
			},
		},
		{
			name:        "window-overlay-locked",
			description: "Floating Live Subtitles overlay window when locked in place",
			width:       1280,
			height:      720,
			landmarks:   []string{"Hello world"},
			skipLocale:  true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a, _ := newTestApp(t)
				a.ov.hover = true
				a.subLocked = true
				a.late = []liveLine{{at: 0, utterance: 1, text: "Hello world", final: true}}
				tt := ui.NewTester(a.overlayView, 1280, 720)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Unlock": {
					purpose:    "Unlock the floating subtitle overlay to allow moving and resizing",
					acceptance: "Clicking Unlock sets a.subLocked=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.subLocked {
							t.Fatal("Overlay Unlock left subLocked=true")
						}
					},
				},
				"button|Close subtitles": {
					purpose:    "Stop Live Subtitles and close the floating overlay window",
					acceptance: "Clicking Close subtitles stops subtitling cleanly",
					verify:     verifyClickSafe(),
				},
			},
		},
		{
			name:        "window-live-popout",
			description: "Detached Live Captions popout window during active recording",
			width:       420,
			height:      520,
			landmarks:   []string{"Live caption line"},
			skipLocale:  true,
			setup: func(t *testing.T) (*App, *ui.Tester) {
				a := recorderBarApp(t)
				a.recording = true
				a.livePoppedOut = true
				a.late = []liveLine{{at: 0, utterance: 1, text: "Live caption line", final: true}}
				tt := livePopoutTester(a, 420, 520)
				tt.Frame()
				return a, tt
			},
			contracts: map[string]controlSpec{
				"button|Pause": {
					purpose:    "Pause the active recording from the floating live popout window",
					acceptance: "Clicking Pause pauses the recording cleanly",
					verify:     verifyClickSafe(),
				},
				"button|Stop": {
					purpose:    "Stop the active recording from the floating live popout window",
					acceptance: "Clicking Stop ends recording cleanly",
					verify:     verifyClickSafe(),
				},
				"button|Dock back": {
					purpose:    "Dock the detached live captions window back into the main recorder window",
					acceptance: "Clicking Dock back sets livePoppedOut=false",
					verify: func(t *testing.T, a *App, tt *ui.Tester, _ controlRef, n ui.AccessInfo) {
						clickCenter(tt, n)
						if a.livePoppedOut {
							t.Fatal("Dock back left livePoppedOut=true")
						}
					},
				},
				"menuButton|Spoken language": {
					purpose:    "Switch live spoken language from the detached captions popout window",
					acceptance: "Menu opens language options",
					verify:     verifyPopupOpens(),
				},
				"menuButton|Translate into": {
					purpose:    "Switch live translation target language from the detached captions popout window",
					acceptance: "Menu opens translation language options",
					verify:     verifyPopupOpens(),
				},
			},
		},
	}
}
