package native

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/jobs"
	"ottr/internal/models"
	"ottr/internal/native/kit"
	"ottr/internal/providers"
)

// TestLibraryCardClickSelectsInspector covers the bug where clicking a media
// card in the thumbnail grid did nothing: the grid consumed the click report
// once for "open" and again for "click", so a single click never reached the
// inspector, and the highlight and right-hand sidebar stayed on the old item.
func TestLibraryCardClickSelectsInspector(t *testing.T) {
	a, id, db := newTestAppDB(t)
	now := a.media[0].CreatedAt
	// A second, newer recording becomes the initially inspected item.
	second := now.AddDate(0, 0, 1).UTC().Format("2006-01-02T15:04:05Z")
	if _, err := db.Exec(`INSERT INTO media (name, source, path, duration_ms, width, height, size, has_audio, has_video, created_at, transcript_status)
		VALUES ('retro', 'import', '/tmp/retro.wav', 42000, 640, 360, 2048, 1, 0, ?, 'none')`, second); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE media SET width = 1920, height = 1080, size = 4096 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	a.libraryGridView = true
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()

	if a.inspectID == id {
		t.Fatalf("fixture: inspected %d, want the newer retro item first", a.inspectID)
	}
	if !tt.HasText("640×360") {
		t.Fatalf("inspector does not show the initially inspected item: %q", tt.Texts())
	}
	// A single click on the standup card must move the inspector and highlight
	// to standup, without opening the full detail page.
	r, ok := tt.Find("standup")
	if !ok {
		t.Fatalf("no standup card: %q", tt.Texts())
	}
	tt.ClickAt(r.Center())
	tt.Frame()
	if a.inspectID != id {
		t.Fatalf("single click selected %d, want %d", a.inspectID, id)
	}
	if a.sel != 0 {
		t.Fatalf("single click opened detail %d", a.sel)
	}
	if !tt.HasText("1920×1080") || tt.HasText("640×360") {
		t.Fatalf("inspector did not switch to standup: %q", tt.Texts())
	}

}

// TestLibraryCardDoubleClickOpensDetail keeps the grid's double click: open
// full playback for the card, even though the first click remade the view.
func TestLibraryCardDoubleClickOpensDetail(t *testing.T) {
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`INSERT INTO media (name, source, path, duration_ms, has_audio, has_video, created_at, transcript_status)
		VALUES ('retro', 'import', '/tmp/retro.wav', 42000, 1, 0, ?, 'none')`, a.media[0].CreatedAt.AddDate(0, 0, 1).UTC().Format("2006-01-02T15:04:05Z")); err != nil {
		t.Fatal(err)
	}
	a.reload()
	a.libraryGridView = true
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	r, ok := tt.Find("standup")
	if !ok {
		t.Fatalf("no standup card: %q", tt.Texts())
	}
	tt.ClickAt(r.Center())
	tt.ClickAt(r.Center())
	tt.Frame()
	if a.sel != id {
		t.Fatalf("double click opened %d, want %d", a.sel, id)
	}
	waitProductionText(t, a, tt, "first line")
}

// TestLibraryListRowClickOpensDetail keeps the list view working: one click
// on a row opens the media detail page.
func TestLibraryListRowClickOpensDetail(t *testing.T) {
	a, id := newTestApp(t)
	a.libraryGridView = false
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	if err := tt.Click("standup"); err != nil {
		t.Fatalf("no standup row: %v %q", err, tt.Texts())
	}
	tt.Frame()
	if a.sel != id {
		t.Fatalf("row click opened %d, want %d", a.sel, id)
	}
	waitProductionText(t, a, tt, "first line")
}

// TestLibraryNarrowCardClickOpensDetail keeps the narrow layout working,
// where there is no inspector beside the grid and a tap opens the detail.
func TestLibraryNarrowCardClickOpensDetail(t *testing.T) {
	a, id := newTestApp(t)
	a.libraryGridView = true
	tt := productionTester(a, 520, 780)
	tt.Frame()
	r, ok := tt.Find("standup")
	if !ok {
		t.Fatalf("no standup card: %q", tt.Texts())
	}
	tt.ClickAt(r.Center())
	tt.Frame()
	if a.sel != id {
		t.Fatalf("narrow card click opened %d, want %d", a.sel, id)
	}
}

// ---- Every visible control: interaction sweep ----

func controlRoleName(r ui.AccessRole) string {
	switch r {
	case ui.RoleButton:
		return "button"
	case ui.RoleMenuButton:
		return "menuButton"
	case ui.RolePopUpButton:
		return "popUpButton"
	case ui.RoleTab:
		return "tab"
	case ui.RoleSwitch:
		return "switch"
	case ui.RoleRadio:
		return "radio"
	case ui.RoleCheckBox:
		return "checkBox"
	case ui.RoleSlider:
		return "slider"
	case ui.RoleTextField:
		return "textField"
	case ui.RoleComboBox:
		return "comboBox"
	case ui.RoleDisclosure:
		return "disclosure"
	case ui.RoleToggleButton:
		return "toggleButton"
	case ui.RoleStepper:
		return "stepper"
	case ui.RoleColorWell:
		return "colorWell"
	case ui.RoleLink:
		return "link"
	case ui.RoleMenuItem:
		return "menuItem"
	case ui.RoleMenuItemCheckBox:
		return "menuItemCheckBox"
	case ui.RoleMenuItemRadio:
		return "menuItemRadio"
	}
	return ""
}

type controlRef struct {
	role ui.AccessRole
	name string
	occ  int
}

func (r controlRef) key() string { return controlRoleName(r.role) + "|" + r.name }

func visibleControls(tt *ui.Tester) []controlRef {
	counts := map[string]int{}
	var out []controlRef
	for _, n := range tt.AccessAll() {
		if controlRoleName(n.Role) == "" || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		k := controlRoleName(n.Role) + "|" + n.Name
		occ := counts[k]
		counts[k]++
		out = append(out, controlRef{role: n.Role, name: n.Name, occ: occ})
	}
	return out
}

func findControl(tt *ui.Tester, ref controlRef) (ui.AccessInfo, bool) {
	occ := 0
	for _, n := range tt.AccessAll() {
		if controlRoleName(n.Role) == "" || n.Role != ref.role || n.Name != ref.name {
			continue
		}
		if n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		if occ == ref.occ {
			return n, true
		}
		occ++
	}
	return ui.AccessInfo{}, false
}

func uiSignature(tt *ui.Tester) string {
	var b strings.Builder
	for _, txt := range tt.Texts() {
		b.WriteString("t:")
		b.WriteString(txt)
		b.WriteByte('\n')
	}
	var ctrls []string
	for _, n := range tt.AccessAll() {
		r := controlRoleName(n.Role)
		if r == "" || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		ctrls = append(ctrls, fmt.Sprintf("%s|%s|chk=%t|sel=%t|dis=%t|val=%q|now=%g|desc=%q|ph=%q", r, n.Name, n.Checked, n.Selected, n.Disabled, n.Value, n.Now, n.Description, n.Placeholder))
	}
	sort.Strings(ctrls)
	for _, c := range ctrls {
		b.WriteString("c:")
		b.WriteString(c)
		b.WriteByte('\n')
	}
	return b.String()
}

func clickCenter(tt *ui.Tester, n ui.AccessInfo) {
	tt.ClickAt(n.Bounds.Center())
	tt.Frame()
}

type fixture struct {
	name        string
	setup       func(t *testing.T) (*App, *ui.Tester)
	skip        map[string]string
	disabled    map[string]string
	quiet       map[string]string
	confirm     map[string]string // switches that open a confirmation dialog
	afterSelect func(t *testing.T, a *App, key, picked string) bool
}

func libraryGridFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.libraryGridView = true
	return a, productionTester(a, 1100, 900)
}

func libraryListFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.libraryGridView = false
	return a, productionTester(a, 1100, 900)
}

func recordFixture(t *testing.T) (*App, *ui.Tester) {
	a := recorderBarApp(t)
	return a, productionTester(a, 1100, 900)
}

func subtitlesFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.speakers = []capture.AudioDevice{{ID: "speaker-1", Name: "Speakers 1"}}
	a.speaker = a.speakers[0]
	a.microphones = []capture.AudioDevice{{ID: "mic-1", Name: "Microphone 1"}}
	a.microphone = a.microphones[0]
	a.Listen = func(string, func(asr.LiveSubtitle)) (func(), error) { return func() {}, nil }
	a.showSubtitles()
	t.Cleanup(func() { a.stopSubtitles() })
	return a, productionTester(a, 1100, 1200)
}

func voiceNoteFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.speakers = []capture.AudioDevice{{ID: "speaker-1", Name: "Speakers 1"}}
	a.speaker = a.speakers[0]
	a.microphones = []capture.AudioDevice{{ID: "mic-1", Name: "Microphone 1"}}
	a.microphone = a.microphones[0]
	a.showAudioNotes()
	return a, productionTester(a, 1100, 1200)
}

func practiceFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	t.Cleanup(a.cancelPractice)
	a.showVoiceMode(modePractice)
	return a, productionTester(a, 1100, 1200)
}

func virtualMicFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.OutputDevices = func() []capture.OutputDevice {
		return []capture.OutputDevice{{ID: "physical", Name: "Speakers", Default: true}}
	}
	a.showVoiceMode(modeVirtualMic)
	return a, productionTester(a, 1100, 1200)
}

func detailFixture(tab int) func(t *testing.T) (*App, *ui.Tester) {
	return func(t *testing.T) (*App, *ui.Tester) {
		a, id := newTestApp(t)
		a.selectMedia(id)
		a.tab = tab
		tt := productionTester(a, 1100, 1400)
		if tab == 0 {
			waitProduction(t, a, tt, "transcript did not load", func() bool {
				return a.trLoaded && tt.HasText("first line")
			})
		} else {
			waitProductionText(t, a, tt, "Choose an AI provider")
		}
		return a, tt
	}
}

func deleteDialogFixture(t *testing.T) (*App, *ui.Tester) {
	a, id := newTestApp(t)
	a.askDelete(id)
	return a, productionTester(a, 1100, 900)
}

func exportDialogFixture(t *testing.T) (*App, *ui.Tester) {
	a, id := newTestApp(t)
	a.selectMedia(id)
	tt := productionTester(a, 1100, 1000)
	waitProduction(t, a, tt, "transcript did not load", func() bool { return a.trLoaded })
	if err := tt.Click("Export"); err != nil {
		t.Fatalf("no Export button in the detail page: %v %q", err, tt.Texts())
	}
	tt.Frame()
	return a, tt
}

func onboardingFixture(step int) func(t *testing.T) (*App, *ui.Tester) {
	return func(t *testing.T) (*App, *ui.Tester) {
		a, _ := newTestApp(t)
		a.modelLoaded, a.loadedTrans, a.localTransLoaded = true, true, true
		a.onboarding, a.onboardStep = true, step
		tt := productionTester(a, 1100, 1000)
		tt.Frame()
		return a, tt
	}
}

// waitProduction pumps a production-root tester: background work queues
// updates that the window drains and shows, as the real window's Update does.
func waitProduction(t *testing.T, a *App, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		kit.ChangedIn(a)
		tt.Frame()
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %q", what, tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitProductionText(t *testing.T, a *App, tt *ui.Tester, text string) {
	t.Helper()
	waitProduction(t, a, tt, "waiting for "+text, func() bool {
		_, ok := tt.Find(text)
		return ok
	})
}

func speechConfigureFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, tabSpeech
	tt := productionTester(a, 1100, 1500)
	tt.Frame()
	waitProductionText(t, a, tt, "Configure")
	if err := tt.Click("Configure"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func providerFormFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, tabTranslate
	tt := productionTester(a, 1100, 1500)
	tt.Frame()
	waitProductionText(t, a, tt, "Connect OpenAI")
	if err := tt.Click("Connect OpenAI"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func ttsAddFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, tabTTS
	tt := productionTester(a, 1100, 1500)
	tt.Frame()
	waitProductionText(t, a, tt, "Add TTS provider")
	if err := tt.Click("Add TTS provider"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func configuredProviderFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	if _, err := a.Trans.AI().Save(providers.Provider{Name: "Local tutor", BaseURL: "http://127.0.0.1:1", Model: "tutor"}); err != nil {
		t.Fatal(err)
	}
	a.settingsOpen, a.settingsTab = true, tabTranslate
	tt := productionTester(a, 1100, 1800)
	tt.Frame()
	waitProductionText(t, a, tt, "Remove Local tutor")
	return a, tt
}

func customProviderFormFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, tabTranslate
	tt := productionTester(a, 1100, 1500)
	tt.Frame()
	waitProductionText(t, a, tt, "Connect Custom provider")
	if err := tt.Click("Connect Custom provider"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func ollamaProviderFormFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, tabTranslate
	tt := productionTester(a, 1100, 1500)
	tt.Frame()
	waitProductionText(t, a, tt, "Connect Ollama")
	if err := tt.Click("Connect Ollama"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func installedSpeechFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.modelLoaded = true
	a.modelInUse = "/m/sensevoice"
	a.modelList = []models.Offer{
		{ID: "sensevoice", Name: "SenseVoice", Detail: "Fast", Installed: true, Path: "/m/sensevoice"},
		{ID: "haas-ja", Name: "Haas-ja", Detail: "Japanese", Installed: false},
	}
	a.settingsOpen, a.settingsTab = true, tabSpeech
	tt := productionTester(a, 1100, 1500)
	tt.Frame()
	return a, tt
}

func emptyLibraryFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.media = nil
	return a, productionTester(a, 1100, 900)
}

func orphansDialogFixture(t *testing.T) (*App, *ui.Tester) {
	a, _ := newTestApp(t)
	a.orphans = []string{"/tmp/ottr-orphan.mp4"}
	a.confirmOrphans = true
	return a, productionTester(a, 1100, 900)
}

func promptEditorFixture(t *testing.T) (*App, *ui.Tester) {
	a, tt := configuredProviderFixture(t)
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func sourcePickerFixture(t *testing.T) (*App, *ui.Tester) {
	a := recorderBarApp(t)
	tt := productionTester(a, 1100, 900)
	tt.Frame()
	if err := tt.Click("Window"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt
}

func failedDialogFixture(t *testing.T) (*App, *ui.Tester) {
	a, id := newTestApp(t)
	a.failedJob, a.failedOpen = jobs.Job{ID: 1, MediaID: id, Kind: jobs.KindTranscribe, Error: "boom"}, true
	return a, productionTester(a, 1100, 900)
}

func settingsFixture(tab int) func(t *testing.T) (*App, *ui.Tester) {
	return func(t *testing.T) (*App, *ui.Tester) {
		a, _ := newTestApp(t)
		if tab == tabSpeech {
			a.modelList = a.MM.Available()
			a.modelLoaded, a.modelLoading = true, false
		}
		a.settingsOpen, a.settingsTab = true, tab
		h := float32(1500)
		if tab == tabTranslate {
			h = 2600
		}
		tt := productionTester(a, 1100, h)
		tt.Frame()
		switch tab {
		case tabTTS:
			waitProductionText(t, a, tt, "Add TTS provider")
		case tabTranslate:
			waitProductionText(t, a, tt, "Connect OpenAI")
		}
		return a, tt
	}
}

func sweepFixtures() []fixture {
	return []fixture{
		{
			name: "library-grid", setup: libraryGridFixture,
			skip: map[string]string{
				"button|Add a media file to the library": "opens the native file picker",
				"button|Show the file in its folder":     "reveals the file in Finder",
				"button|Transcribe":                      "starts an ASR job on a placeholder file",
			},
			quiet: map[string]string{
				"button|All Media": "already on the library page",
				"button|Grid view": "already in grid view",
				"button|standup":   "the only item, already inspected",
			},
		},
		{
			name: "library-list", setup: libraryListFixture,
			skip: map[string]string{
				"button|Add a media file to the library": "opens the native file picker",
				"button|Show the file in its folder":     "reveals the file in Finder",
				"button|Transcribe":                      "starts an ASR job on a placeholder file",
			},
			quiet: map[string]string{
				"button|All Media": "already on the library page",
				"button|List view": "already in list view",
			},
		},
		{
			name: "library-empty", setup: emptyLibraryFixture,
			skip: map[string]string{
				"button|Import media": "opens the native file picker",
			},
			quiet: map[string]string{
				"button|All Media": "already on the library page",
			},
		},
		{
			name: "orphans-dialog", setup: orphansDialogFixture,
			skip: map[string]string{
				"button|Delete": "deletes the orphan files on disk",
			},
		},
		{
			name: "source-picker", setup: sourcePickerFixture,
			quiet: map[string]string{
				"button|Window":  "already in the Window view of the picker",
				"button|Refresh": "the window list is already current",
			},
		},
		{
			name: "prompt-editor", setup: promptEditorFixture,
			confirm: map[string]string{
				"switch|Use on-screen OCR context": "opens the privacy warning dialog",
			},
			skip: map[string]string{
				"button|Download":           "starts a model download",
				"button|Remove Local tutor": "removes the configured provider",
			},
			quiet: map[string]string{
				"button|Settings":         "already on the settings page",
				"button|Reset to default": "the prompt is already its default",
			},
		},
		{
			name: "detail-transcript", setup: detailFixture(0),
			afterSelect: func(t *testing.T, a *App, key, picked string) bool {
				t.Helper()
				if key != "menuButton|Transcription" {
					return false
				}
				leaf := picked
				if i := strings.LastIndex(picked, " → "); i >= 0 {
					leaf = picked[i+len(" → "):]
				}
				want := map[string]string{
					"Auto": asr.DefaultLanguage, "English": "en", "中文": "zh", "日本語": "ja",
				}[leaf]
				if want == "" {
					return false
				}
				if a.lang != want {
					t.Fatalf("picking %s in the Transcription menu set language %q, want %q", leaf, a.lang, want)
				}
				return true
			},
			skip: map[string]string{
				"button|Show the file in its folder": "reveals the file in Finder",
				"button|Play":                        "opens the system playback engine",
				"button|Transcribe again":            "starts an ASR job on a placeholder file",
			},
			quiet: map[string]string{
				"button|All Media":    "already on the library detail page",
				"button|Seek to 0:00": "seeks the player; position is not shown in this fixture",
				"button|Seek to 0:02": "seeks the player; position is not shown in this fixture",
			},
		},
		{
			name: "detail-summary", setup: detailFixture(1),
			skip: map[string]string{
				"button|Show the file in its folder": "reveals the file in Finder",
				"button|Play":                        "opens the system playback engine",
			},
			disabled: map[string]string{
				"button|Search the subtitles": "the summary tab has no subtitle search",
				"button|Export the summary":   "there is no summary yet",
			},
			quiet: map[string]string{
				"button|All Media": "already on the library detail page",
			},
		},
		{
			name: "export-dialog", setup: exportDialogFixture,
			skip: map[string]string{
				"button|Export .srt": "opens the native save dialog",
			},
			disabled: map[string]string{
				"switch|Include translation": "this recording has no translation",
				"switch|Timestamps":          "SRT always carries timestamps",
			},
		},
		{
			name: "delete-dialog", setup: deleteDialogFixture,
			skip: map[string]string{
				"button|Delete recording": "deletes the media from the library",
			},
		},
		{
			name: "failed-dialog", setup: failedDialogFixture,
			skip: map[string]string{
				"button|Try again": "retries the failed transcription job",
			},
		},
		{
			name: "record", setup: recordFixture,
			skip: map[string]string{
				"button|Start Recording": "starts capture through the platform backend",
			},
			afterSelect: func(t *testing.T, a *App, key, picked string) bool {
				t.Helper()
				switch key {
				case "menuButton|System audio device":
					if picked == "Disabled" {
						if a.speaker.ID != "" {
							t.Fatalf("picking Disabled left the speaker at %q", a.speaker.ID)
						}
					} else if a.speaker.Name != picked {
						t.Fatalf("picking %q left the speaker at %q", picked, a.speaker.Name)
					}
					return true
				case "menuButton|Microphone device":
					if picked == "Disabled" {
						if a.microphone.ID != "" {
							t.Fatalf("picking Disabled left the microphone at %q", a.microphone.ID)
						}
					} else if a.microphone.Name != picked {
						t.Fatalf("picking %q left the microphone at %q", picked, a.microphone.Name)
					}
					return true
				}
				return false
			},
			disabled: map[string]string{
				"button|Camera": "no camera device in this fixture",
			},
			quiet: map[string]string{
				"button|Record": "already on the record page",
			},
		},
		{
			name: "subtitles", setup: subtitlesFixture,
			disabled: map[string]string{
				"button|Reset the subtitles' position": "the overlay has not been moved",
			},
			quiet: map[string]string{
				"button|Live Subtitles": "already on the Live Subtitles page",
			},
		},
		{
			name: "voice-note", setup: voiceNoteFixture,
			skip: map[string]string{
				"button|Start audio recording": "starts capture through the platform backend",
			},
			disabled: map[string]string{
				"button|Stop recording": "not recording",
			},
			quiet: map[string]string{
				"button|Voice Note": "already on the Voice Note page",
			},
		},
		{
			name: "practice", setup: practiceFixture,
			quiet: map[string]string{
				"button|Practice":           "already on the Practice page",
				"button|Clear conversation": "the conversation is already empty",
			},
		},
		{
			name: "virtual-mic", setup: virtualMicFixture,
			skip: map[string]string{
				"button|Start": "starts the TTS engine and audio device",
			},
			disabled: map[string]string{
				"button|Clear": "no live captions or history yet",
			},
			quiet: map[string]string{
				"button|Virtual Mic": "already on the Virtual Mic page",
			},
		},
		{
			name: "settings-general", setup: settingsFixture(tabGeneral),
			skip: map[string]string{
				"button|Change the recordings folder": "opens the native folder picker",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
			},
		},
		{
			name: "settings-speech", setup: settingsFixture(tabSpeech),
			skip: map[string]string{
				"button|Download":                 "starts a model download",
				"button|Open folder":              "reveals the models folder in Finder",
				"button|Change the models folder": "opens the native folder picker",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
				"button|Rescan":   "rescans models without changing this fixture",
			},
		},
		{
			name: "settings-tts", setup: settingsFixture(tabTTS),
			skip: map[string]string{
				"button|Test Built-in CrispASR": "starts a TTS server process",
				"button|Test":                   "starts a TTS server process",
			},
			disabled: map[string]string{
				"textField|Reference audio": "disabled until Voice Clone is on",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
			},
		},
		{
			name: "settings-translation", setup: settingsFixture(tabTranslate),
			confirm: map[string]string{
				"switch|Use on-screen OCR context": "opens the privacy warning dialog",
			},
			skip: map[string]string{
				"button|Download": "starts a model download",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
			},
		},
		{
			name: "settings-logs", setup: settingsFixture(tabLogs),
			skip: map[string]string{
				"button|Report issue": "opens a browser",
			},
			disabled: map[string]string{
				"button|Export logs": "no log file this session",
				"button|Clear logs":  "no log file this session",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
			},
		},
		{
			name: "settings-about", setup: settingsFixture(tabAbout),
			skip: map[string]string{
				"link|MyGo website":       "opens a browser",
				"link|CrispASR website":   "opens a browser",
				"link|Hugeicons website":  "opens a browser",
				"link|Geist Mono website": "opens a browser",
				"link|Lobe Icons website": "opens a browser",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
			},
		},
		{
			name: "settings-speech-installed", setup: installedSpeechFixture,
			skip: map[string]string{
				"button|Delete SenseVoice":        "deletes the installed model",
				"button|Download":                 "starts a model download",
				"button|Open folder":              "reveals the models folder in Finder",
				"button|Change the models folder": "opens the native folder picker",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
				"button|Rescan":   "rescans models without changing this fixture",
			},
		},
		{
			name: "settings-translation-configured", setup: configuredProviderFixture,
			confirm: map[string]string{
				"switch|Use on-screen OCR context": "opens the privacy warning dialog",
			},
			skip: map[string]string{
				"button|Download":           "starts a model download",
				"button|Remove Local tutor": "removes the configured provider",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
			},
		},
		{
			name: "provider-form", setup: providerFormFixture,
			skip: map[string]string{
				"link|Get a OpenAI API key": "opens a browser",
			},
			disabled: map[string]string{
				"button|Fetch models": "no API key entered",
				"button|Connect":      "no API key entered",
			},
		},
		{
			name: "provider-form-custom", setup: customProviderFormFixture,
			disabled: map[string]string{
				"button|Fetch models": "the form is empty",
				"button|Connect":      "the form is empty",
			},
		},
		{
			name: "provider-form-ollama", setup: ollamaProviderFormFixture,
			skip: map[string]string{
				"button|Fetch models": "queries the local Ollama server",
			},
			disabled: map[string]string{
				"button|Connect": "no model selected",
			},
		},
		{
			name: "tts-add", setup: ttsAddFixture,
			skip: map[string]string{
				"button|Test Built-in CrispASR": "starts a TTS server process",
				"button|Test":                   "starts a TTS server process",
			},
			disabled: map[string]string{
				"textField|Reference audio": "disabled until Voice Clone is on",
			},
			quiet: map[string]string{
				"button|Settings":         "already on the settings page",
				"button|Add TTS provider": "the add form is already open",
			},
		},
		{
			name: "settings-speech-configure", setup: speechConfigureFixture,
			skip: map[string]string{
				"button|Download":                 "starts a model download",
				"button|Open folder":              "reveals the models folder in Finder",
				"button|Change the models folder": "opens the native folder picker",
			},
			disabled: map[string]string{
				"button|Save preset": "the preset name is empty",
			},
			quiet: map[string]string{
				"button|Settings": "already on the settings page",
				"button|Rescan":   "rescans models without changing this fixture",
				"button|Reset":    "the preset is already at its defaults",
			},
		},
		{
			name: "onboarding-0", setup: onboardingFixture(0),
			skip: func() map[string]string {
				if runtime.GOOS == "darwin" {
					return map[string]string{
						"button|Open Settings": "opens macOS System Settings",
					}
				}
				return nil
			}(),
		},
		{
			name: "onboarding-1", setup: onboardingFixture(1),
			skip: map[string]string{
				"button|Change the recordings folder": "opens the native folder picker",
				"button|Change the models folder":     "opens the native folder picker",
			},
		},
		{
			name: "onboarding-2", setup: onboardingFixture(2),
			skip: map[string]string{
				"button|Open folder": "reveals the models folder in Finder",
			},
		},
		{
			name: "onboarding-3", setup: onboardingFixture(3),
			quiet: map[string]string{
				"button|Online": "online translation is already the mode",
			},
		},
		{
			name: "onboarding-4", setup: onboardingFixture(4),
		},
	}
}

func TestEveryVisibleControlResponds(t *testing.T) {
	for _, fx := range sweepFixtures() {
		fx := fx
		t.Run(fx.name, func(t *testing.T) {
			_, tt := fx.setup(t)
			tt.Frame()
			refs := visibleControls(tt)
			seen := map[string]bool{}
			for _, ref := range refs {
				label := fmt.Sprintf("%s[%d]", ref.key(), ref.occ)
				if seen[label] {
					continue
				}
				seen[label] = true
				t.Run(label, func(t *testing.T) {
					a, tt := fx.setup(t)
					tt.Frame()
					n, ok := findControl(tt, ref)
					if !ok {
						t.Fatalf("control disappeared in a fresh fixture: %q", ref.name)
					}
					key := ref.key()
					if n.Disabled {
						if why, ok := fx.disabled[key]; ok {
							t.Logf("disabled as expected: %s", why)
							return
						}
						t.Fatalf("disabled control %s has no documented reason", key)
					}
					if why, ok := fx.skip[key]; ok {
						t.Logf("not clicked here: %s", why)
						tt.CloseMenu()
						return
					}
					switch ref.role {
					case ui.RolePopUpButton, ui.RoleMenuButton, ui.RoleComboBox:
						before := uiSignature(tt)
						clickCenter(tt, n)
						items := shownMenu(tt)
						if len(items) == 0 {
							t.Fatalf("%s opened no menu", key)
						}
						picked, ok := exerciseMenuChoice(t, tt, ref, before, a, fx, key)
						if !ok {
							t.Fatalf("%s offered %q but none changed anything", key, items)
						}
						t.Logf("picked %q from %q", picked, items)
					case ui.RoleSwitch:
						if why, ok := fx.confirm[key]; ok {
							clickCenter(tt, n)
							if !tt.HasText("Enable on-screen OCR?") {
								t.Fatalf("switch %s did not open its confirmation: %q", key, tt.Texts())
							}
							tt.Key(0, ui.KeyEscape)
							tt.Frame()
							if _, still := tt.Find("Enable on-screen OCR?"); still {
								t.Fatalf("switch %s confirmation did not close on Escape", key)
							}
							t.Logf("confirmed by dialog: %s", why)
							return
						}
						before := n.Checked
						clickCenter(tt, n)
						after, ok := findControl(tt, ref)
						if !ok || after.Checked == before {
							t.Fatalf("switch %s did not toggle (checked %v → %v)", key, before, after.Checked)
						}
					case ui.RoleRadio:
						clickCenter(tt, n)
						after, ok := findControl(tt, ref)
						if !ok || !after.Checked {
							t.Fatalf("radio %s is not checked after clicking", key)
						}
					case ui.RoleTab:
						before := uiSignature(tt)
						clickCenter(tt, n)
						after, ok := findControl(tt, ref)
						if !ok {
							t.Fatalf("tab %s disappeared after clicking", key)
						}
						if !after.Checked && !after.Selected && uiSignature(tt) == before {
							t.Fatalf("tab %s did not select or change the page", key)
						}
					case ui.RoleSlider:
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
							t.Fatalf("slider %s did not change value (%g → %g)", key, before, after.Now)
						}
					case ui.RoleTextField:
						clickCenter(tt, n)
						after, ok := findControl(tt, ref)
						if !ok || !after.Focused {
							if !tt.Focused(ref.name) {
								t.Fatalf("text field %s did not take focus", key)
							}
						}
					default:
						before := uiSignature(tt)
						clickCenter(tt, n)
						if uiSignature(tt) == before {
							if why, ok := fx.quiet[key]; ok {
								t.Logf("no visible change as expected: %s", why)
								return
							}
							t.Fatalf("%s did nothing visible", key)
						}
					}
				})
			}
			for _, m := range []struct {
				what string
				keys map[string]string
			}{{"skip", fx.skip}, {"disabled", fx.disabled}, {"quiet", fx.quiet}, {"confirm", fx.confirm}} {
				for key := range m.keys {
					found := false
					for _, ref := range refs {
						if ref.key() == key {
							found = true
							break
						}
					}
					if !found {
						t.Errorf("%s entry %q matches no visible control (stale)", m.what, key)
					}
				}
			}
		})
	}
}

type menuChoice struct {
	name       string
	expandable bool
}

func menuChoices(tt *ui.Tester) []menuChoice {
	present := map[string]bool{}
	for _, name := range shownMenu(tt) {
		present[name] = true
	}
	if len(present) == 0 {
		return nil
	}
	seen := map[string]bool{}
	expand := map[string]bool{}
	var order []string
	for _, n := range tt.AccessAll() {
		if !menuRoles[n.Role] || n.Name == "" || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
			continue
		}
		if !present[n.Name] || n.Disabled || n.Checked || seen[n.Name] {
			continue
		}
		seen[n.Name] = true
		order = append(order, n.Name)
		expand[n.Name] = n.Expandable
	}
	// Preserve the menu's own order where we can.
	var out []menuChoice
	added := map[string]bool{}
	for _, name := range shownMenu(tt) {
		if seen[name] && !added[name] {
			added[name] = true
			out = append(out, menuChoice{name: name, expandable: expand[name]})
		}
	}
	for _, name := range order {
		if !added[name] {
			added[name] = true
			out = append(out, menuChoice{name: name, expandable: expand[name]})
		}
	}
	return out
}

func selectMenuItem(tt *ui.Tester, name string) error {
	if tt.Menu() != nil {
		return tt.ChooseMenuItem(name)
	}
	if err := chooseMenu(tt, name); err == nil {
		return nil
	}
	for _, n := range tt.AccessAll() {
		if n.Name != name || n.Bounds.W <= 0 || n.Bounds.H <= 0 || n.Disabled {
			continue
		}
		r := controlRoleName(n.Role)
		if r != "menuItem" && r != "menuItemCheckBox" && r != "menuItemRadio" {
			continue
		}
		tt.ClickAt(n.Bounds.Center())
		return nil
	}
	return fmt.Errorf("no visible menu item %q", name)
}

// exerciseMenuChoice opens the select, tries each selectable option (following
// one submenu level) until choosing one commits and changes the page or, when
// the change is only in app state, afterSelect confirms it.
func exerciseMenuChoice(t *testing.T, tt *ui.Tester, ref controlRef, before string, a *App, fx fixture, key string) (string, bool) {
	t.Helper()
	top := menuChoices(tt)
	topNames := map[string]bool{}
	for _, c := range top {
		topNames[c.name] = true
	}
	if len(top) == 0 {
		items := shownMenu(tt)
		tt.CloseMenu()
		t.Logf("%s offers only the current choice: %q", key, items)
		return items[0], true
	}
	reopen := func() {
		if len(shownMenu(tt)) != 0 {
			return
		}
		cur, ok := findControl(tt, ref)
		if !ok {
			t.Fatalf("%s disappeared while reopening its menu", key)
		}
		clickCenter(tt, cur)
	}
	committed := func(picked string) bool {
		if len(shownMenu(tt)) != 0 {
			return false
		}
		if uiSignature(tt) != before {
			return true
		}
		if fx.afterSelect != nil && fx.afterSelect(t, a, key, picked) {
			return true
		}
		return false
	}
	sawSubmenuChoice := false
	for _, choice := range top {
		reopen()
		if err := selectMenuItem(tt, choice.name); err != nil {
			tt.CloseMenu()
			tt.Frame()
			continue
		}
		tt.Frame()
		if !choice.expandable {
			if committed(choice.name) {
				return choice.name, true
			}
			tt.CloseMenu()
			tt.Frame()
			if len(top) == 1 {
				t.Logf("%s offers only one selectable choice %q", key, top[0].name)
				return top[0].name, true
			}
			continue
		}
		var leaves []menuChoice
		for _, sub := range menuChoices(tt) {
			if topNames[sub.name] || sub.expandable {
				continue
			}
			leaves = append(leaves, sub)
		}
		if len(leaves) == 0 {
			// The submenu only has disabled items in this fixture, e.g.
			// "No model installed"; the submenu opened correctly.
			tt.CloseMenu()
			tt.Frame()
			continue
		}
		sawSubmenuChoice = true
		submenuOpen := true
		for _, leaf := range leaves {
			if !submenuOpen {
				reopen()
				if err := selectMenuItem(tt, choice.name); err != nil {
					tt.CloseMenu()
					tt.Frame()
					break
				}
				tt.Frame()
			}
			if err := selectMenuItem(tt, leaf.name); err != nil {
				tt.CloseMenu()
				tt.Frame()
				submenuOpen = false
				continue
			}
			tt.Frame()
			picked := choice.name + " → " + leaf.name
			if committed(picked) {
				return picked, true
			}
			tt.CloseMenu()
			tt.Frame()
			submenuOpen = false
		}
		if len(leaves) == 1 {
			t.Logf("%s offers only one submenu choice %q", key, choice.name+" → "+leaves[0].name)
			return choice.name + " → " + leaves[0].name, true
		}
	}
	if !sawSubmenuChoice {
		for _, choice := range top {
			if choice.expandable {
				t.Logf("%s opens %q submenus; none have a selectable model in this fixture", key, choice.name)
				return choice.name, true
			}
		}
	}
	return "", false
}
