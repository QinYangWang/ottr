package native

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
)

func recorderBarApp(t *testing.T) *App {
	t.Helper()
	a, _ := newTestApp(t)
	a.sources = []capture.Source{
		{ID: "screen", Kind: "screen", Name: "Full screen"},
		{ID: "display:0", Kind: "display", Name: "Display 1"},
		{ID: "display:1", Kind: "display", Name: "Display 2"},
		{ID: "window:Alpha — Editor", Kind: "window", Name: "Alpha — Editor", Detail: "1560x992"},
		{ID: "window:Beta", Kind: "window", Name: "Beta", Detail: "800x600"},
	}
	a.pickSource()
	a.speakers = []capture.AudioDevice{{ID: "speaker-1", Name: "Speakers 1"}, {ID: "speaker-2", Name: "Speakers 2"}}
	a.speaker = a.speakers[0]
	a.microphones = []capture.AudioDevice{{ID: "mic-1", Name: "Microphone 1"}}
	a.microphone = a.microphones[0]
	a.recorderOpen = true
	return a
}

func choose(t *testing.T, tt *ui.Tester, button, item string) {
	t.Helper()
	if err := tt.Click(button); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, item); err != nil {
		t.Fatalf("%s offers %q: %v", button, shownMenu(tt), err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
}

func TestAudioNotesFloatWhenOpeningSettings(t *testing.T) {
	for _, running := range []bool{false, true} {
		a := recorderBarApp(t)
		a.showAudioNotes()
		a.recording, a.audioRecording = running, running
		tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight)
		tt.Frame()
		if err := tt.Click("Settings"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.audioNotesFloating || a.audioNotesOpen || !a.settingsOpen || a.recording != running {
			t.Fatalf("Settings did not float the audio recorder (running=%v)", running)
		}
		if !tt.HasText("System permissions") || tt.HasText("New recording") || tt.HasText("Live summary") {
			t.Fatalf("General is not the main pane: %q", tt.Texts())
		}
		float := ui.NewTester(rooted(func() { a.audioNotesFloatBar(a.applyTheme()) }), audioNotesFloatWidth, audioNotesFloatHeight)
		action := "Start audio recording"
		if running {
			action = "Stop recording"
		}
		if !float.HasText(action) {
			t.Fatalf("floating recorder offers no %q: %q", action, float.Texts())
		}
	}
}

func TestAudioNotesFloatingButtonDocksBack(t *testing.T) {
	a := recorderBarApp(t)
	a.showAudioNotes()
	a.speaker = capture.AudioDevice{}
	main := ui.NewTester(a.view, WideWidth, WideHeight)
	if err := main.Click("Floating window"); err != nil {
		t.Fatal(err)
	}
	if !a.audioNotesFloating || a.audioNotesOpen || a.settingsOpen {
		t.Fatal("the floating window button did not move the audio recorder out of the main pane")
	}
	float := ui.NewTester(rooted(func() { a.audioNotesFloatBar(a.applyTheme()) }), audioNotesFloatWidth, audioNotesFloatHeight)
	if err := float.Click("Dock back"); err != nil {
		t.Fatal(err)
	}
	if a.audioNotesFloating || !a.audioNotesOpen || a.speaker.ID != "" {
		t.Fatal("Dock back did not return to the full audio recorder with its selected sources")
	}
}

func TestAudioNotesFloatingStartRequiresAudioSource(t *testing.T) {
	for _, tc := range []struct {
		name       string
		speaker    bool
		microphone bool
	}{
		{name: "no source"},
		{name: "system audio only", speaker: true},
		{name: "microphone only", microphone: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := recorderBarApp(t)
			if !tc.speaker {
				a.speaker = capture.AudioDevice{}
			}
			if !tc.microphone {
				a.microphone = capture.AudioDevice{}
			}
			float := ui.NewTester(rooted(func() { a.audioNotesFloatBar(a.applyTheme()) }), audioNotesFloatWidth, audioNotesFloatHeight)
			float.Frame()
			start, ok := float.AccessByRole(ui.RoleButton, "Start audio recording")
			if !ok {
				t.Fatal("floating recorder is missing its start button")
			}
			if want := !tc.speaker && !tc.microphone; start.Disabled != want {
				t.Errorf("start button disabled = %v, want %v", start.Disabled, want)
			}
		})
	}
}

func TestAudioNotesShowMicrophoneChoicesAndLinkToGeneralPermissions(t *testing.T) {
	a := recorderBarApp(t)
	a.showAudioNotes()
	newMic := capture.AudioDevice{ID: "long-mic", Name: "Conference microphone (high definition USB audio device with acoustic echo cancellation)"}
	a.microphones = append(a.microphones, newMic)
	a.settingsTab = tabSpeech
	tt := ui.NewTester(a.view, CompactWidth, CompactHeight)
	tt.Frame()
	for _, name := range []string{"Manage microphone permissions in Settings › General.", "Microphone 1", newMic.Name, "Disabled"} {
		if !tt.HasExactText(name) {
			t.Fatalf("%q is not shown in the setup: %q", name, tt.Texts())
		}
	}
	if rect, ok := tt.Find(newMic.Name); !ok || rect.H < 30 {
		t.Fatalf("the microphone name does not wrap: %+v", rect)
	}
	if err := tt.Click(newMic.Name); err != nil {
		t.Fatal(err)
	}
	if a.microphone != newMic {
		t.Fatalf("the inline microphone choice selected %+v", a.microphone)
	}
	if err := tt.Click("Open General settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != tabGeneral || !a.audioNotesFloating || !tt.HasText("System permissions") {
		t.Fatalf("the permissions link did not open General and float Audio Notes: %q", tt.Texts())
	}
	if !tt.HasExactText("Microphone") {
		t.Fatalf("the permissions link did not expand the microphone permission row: %q", tt.Texts())
	}
}

func TestScreenRecorderDoesNotShowAudioSetupOrFloat(t *testing.T) {
	a := recorderBarApp(t)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if tt.HasText("System permissions") || tt.HasText("Floating window") || tt.HasText("Microphone 1") {
		t.Fatalf("screen recording shows audio setup controls: %q", tt.Texts())
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.recorderOpen || !a.settingsOpen || a.audioNotesFloating {
		t.Fatal("opening Settings changed the screen recorder navigation")
	}
}

// The recorder is laid out as a Teams call: one bar with the clock on the
// left, the icon menus and Start Recording on the right, and the picture
// filling the room under it.
func TestRecorderBarLaysOutAsTeams(t *testing.T) {
	a := recorderBarApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if !tt.HasText("00:00:00") {
		t.Fatalf("the idle clock does not read 00:00:00: %q", tt.Texts())
	}
	if tt.HasText("Ctrl + Shift + R") {
		t.Error("the start button still carries its keyboard shortcut")
	}
	if _, ok := tt.Find("Search the library"); ok {
		t.Error("the recorder still draws the media list")
	}
	clock, _ := tt.Find("00:00:00")
	var prev ui.Rect
	for i, label := range []string{"Screen", "Window", "System audio device", "Microphone device", "Camera", "Captions", "Start Recording"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("the bar has no %q: %q", label, tt.Texts())
		}
		if mid, want := r.Y+r.H/2, clock.Y+clock.H/2; mid < want-2 || mid > want+2 {
			t.Errorf("%q is not on the clock's row: %+v against %+v", label, r, clock)
		}
		if i > 0 && r.X <= prev.X {
			t.Errorf("%q is not right of the icon before it: %+v %+v", label, r, prev)
		}
		prev = r
	}
	if screen, _ := tt.Find("Screen"); screen.X <= clock.X+clock.W {
		t.Errorf("the menus are not right of the clock: %+v %+v", screen, clock)
	}
	preview, ok := tt.Find("Source preview")
	if !ok || preview.W < 700 || preview.Y < clock.Y+clock.H || preview.H < 400 {
		t.Fatalf("the picture does not fill the page under the bar: %+v", preview)
	}
	// The white section keeps the frame's 8px gutter on the right too, and the
	// page its 16px inside it.
	if start, _ := tt.Find("Start Recording"); start.X+start.W > 1100-8-16+0.5 {
		t.Errorf("the page runs past the right gutter: Start Recording ends at %v of 1100", start.X+start.W)
	}
	if preview.X+preview.W > 1100-8-16+0.5 {
		t.Errorf("the picture runs past the right gutter: it ends at %v of 1100", preview.X+preview.W)
	}
}

// Each icon of the bar opens the choices of what it stands for.
func TestRecorderBarMenusChoose(t *testing.T) {
	a := recorderBarApp(t)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()

	if err := tt.Click("Screen"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.sourcePickerOpen || a.sourcePickerMode != "screen" {
		t.Fatalf("clicking Screen did not open screen picker modal")
	}
	if !tt.HasText("Display 2") || tt.HasText("Beta") {
		t.Fatalf("the screen picker offers %q", tt.Texts())
	}
	if err := tt.Click("Display 2"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if a.sourceID != "display:1" || a.sourcePickerOpen {
		t.Errorf("the screen picker chose %q (open=%v)", a.sourceID, a.sourcePickerOpen)
	}

	if err := tt.Click("Window"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.sourcePickerOpen || a.sourcePickerMode != "window" {
		t.Fatalf("clicking Window did not open window picker modal")
	}
	if !tt.HasText("Select windows") || !tt.HasText("Alpha — Editor") || tt.HasText("Display 1") {
		t.Fatalf("the window picker offers %q", tt.Texts())
	}
	if err := tt.Click("Beta"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if a.sourceID != "window:Beta" || a.sourceMode() != "window" || a.sourcePickerOpen {
		t.Errorf("the window picker chose %q (open=%v)", a.sourceID, a.sourcePickerOpen)
	}

	choose(t, tt, "System audio device", "Speakers 2")
	if a.speaker.ID != "speaker-2" {
		t.Errorf("the system audio menu chose %q", a.speaker.ID)
	}
	choose(t, tt, "Microphone device", "Disabled")
	if a.microphone.ID != "" {
		t.Errorf("Disabled left the microphone at %q", a.microphone.ID)
	}

	_ = tt.Click("Camera")
	tt.Frame()
	if len(shownMenu(tt)) != 0 {
		t.Errorf("the camera, not built yet, opened %q", shownMenu(tt))
	}
}

// The captions button opens the live captions beside the picture, with the
// spoken language and the translation as icon menus in its header.
func TestRecorderCaptionsPanel(t *testing.T) {
	a := recorderBarApp(t)
	a.trLang = "en"
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if _, ok := tt.Find("Spoken language"); ok {
		t.Fatal("the captions panel is open before the captions button is pressed")
	}
	if err := tt.Click("Captions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	preview, _ := tt.Find("Source preview")
	language, ok := tt.Find("Spoken language")
	if !ok || language.X < preview.X+preview.W {
		t.Fatalf("the panel is not beside the picture: %+v %+v", language, preview)
	}
	// The header is the two menus alone, on its left: no title, no close.
	target, ok := tt.Find("Translate into")
	if !ok || target.X < language.X || target.X-language.X > 48 || language.X-(preview.X+preview.W) > 48 {
		t.Fatalf("the two menus are not on the panel's left: %+v %+v", language, target)
	}
	for _, gone := range []string{"Live Captions", "Draft", "Hide captions", "Captions appear here while you record.",
		"Provisional. When you stop, the full pass on this computer replaces it and adds speakers."} {
		if _, ok := tt.Find(gone); ok || tt.HasText(gone) {
			t.Errorf("the panel still shows %q", gone)
		}
	}
	// Both header buttons open playback-style Model + Language menus.
	if err := tt.Click("Spoken language"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if menu := strings.Join(shownMenu(tt), "|"); !strings.Contains(menu, "Model") || !strings.Contains(menu, "Language") {
		t.Fatalf("the spoken language menu offers %q", shownMenu(tt))
	}
	if err := tt.Click("Translate into"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if menu := strings.Join(shownMenu(tt), "|"); !strings.Contains(menu, "Model") || !strings.Contains(menu, "Language") {
		t.Fatalf("the translation menu offers %q", shownMenu(tt))
	}
	if err := chooseMenu(tt, "Language", "Español"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !a.liveTranslate || a.trLang != "es" {
		t.Errorf("the translation menu left enabled=%v target=%q", a.liveTranslate, a.trLang)
	}
	if err := tt.Click("Captions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Spoken language"); ok {
		t.Fatal("the captions button left the panel open")
	}
}

// While recording, the clock runs, the button is Stop Recording with Pause
// before it, and what the recording took cannot be changed.
func TestRecorderBarWhileRecording(t *testing.T) {
	a := recorderBarApp(t)
	a.recording = true
	a.startedAt = time.Now().Add(-23 * time.Second)
	tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight)
	tt.Frame()
	for _, want := range []string{"00:00:23", "Stop Recording", "Pause"} {
		if !tt.HasText(want) {
			t.Errorf("the recording bar has no %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Start Recording") {
		t.Error("the recording bar still offers Start Recording")
	}
	before := a.sourceID
	_ = tt.Click("Screen")
	tt.Frame()
	if len(shownMenu(tt)) != 0 || a.sourceID != before {
		t.Errorf("the source could be changed while recording: %q %q", shownMenu(tt), a.sourceID)
	}
}

// While recording, the level histories stay on the page and the recording
// feeds them; no monitor opens beside it. Once it stops, the monitors take
// the histories back.
func TestRecordingFeedsTheLevelHistories(t *testing.T) {
	a := recorderBarApp(t)
	var starts []string
	a.Monitor = func(loopback bool, id string, emit func(float32)) (func(), error) {
		starts = append(starts, id)
		return func() {}, nil
	}
	levels := a.recordingLevels()
	a.recording = true
	a.startedAt = time.Now()
	// a.view would mirror the idle test recorder; drain what a.update queued
	// and draw the frame instead.
	tt := ui.NewTester(rooted(func() {
		th := a.applyTheme()
		a.drain()
		a.frame(th)
	}), WideWidth, WideHeight)
	tt.Frame()
	if len(starts) != 0 {
		t.Fatalf("a monitor opened beside the recording: %q", starts)
	}
	mic, ok := tt.Find("Microphone")
	preview, _ := tt.Find("Recording preview")
	if !ok || mic.Y < preview.Y+preview.H || mic.H < 20 {
		t.Fatalf("the microphone meter is not under the picture while recording: %+v %+v", mic, preview)
	}
	levels("mic", 0.5)
	levels("system", 0.25)
	tt.Frame()
	if n := len(a.micWave.levels); n == 0 || a.micWave.levels[n-1] != 0.5 {
		t.Fatalf("the recording's microphone level did not reach the history: %v", a.micWave.levels)
	}
	if n := len(a.speakerWave.levels); n == 0 || a.speakerWave.levels[n-1] != 0.25 {
		t.Fatalf("the recording's system level did not reach the history: %v", a.speakerWave.levels)
	}

	a.recording = false
	a.stopAudioMonitors()
	tt.Frame()
	levels("mic", 0.75) // a level still in flight from the finished recording
	tt.Frame()
	if len(a.micWave.levels) != 0 {
		t.Fatalf("the finished recording wrote into the monitor's history: %v", a.micWave.levels)
	}
	if got := strings.Join(starts, ","); got != "mic-1,speaker-1" {
		t.Fatalf("after the recording the monitors opened %q", got)
	}
}

// The record button says Start beside a play, Stop beside a stop, with a
// filled Pause before Stop while recording.
func TestRecordButtonSaysStartAndStop(t *testing.T) {
	a := recorderBarApp(t)
	tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight)
	tt.Frame()
	if !tt.HasText("Start") || tt.HasText("Pause") {
		t.Fatalf("the idle button does not say Start alone: %q", tt.Texts())
	}
	a.recording, a.startedAt = true, time.Now()
	tt.Frame()
	if !tt.HasText("Stop") || tt.HasText("Start") {
		t.Fatalf("the recording button does not say Stop: %q", tt.Texts())
	}
	pause, ok := tt.Find("Pause")
	stop, _ := tt.Find("Stop Recording")
	if !ok || pause.X+pause.W > stop.X || pause.H < 30 {
		t.Fatalf("Pause is not a full-height button before Stop: %+v %+v", pause, stop)
	}
}

// Live captions follow the bottom by default, pause auto-scroll when the user
// scrolls up (showing a button to jump back to bottom), and resume auto-scroll
// either via that button or when the user scrolls back to the bottom.
func TestLiveCaptionsAutoScrollAndResume(t *testing.T) {
	a := recorderBarApp(t)
	a.recording = true
	a.startedAt = time.Now()
	a.captionsOpen = true
	for i := 1; i <= 25; i++ {
		a.late = append(a.late, liveLine{
			at:        int64(i * 1000),
			utterance: int64(i),
			text:      "line of live captions to fill the scroll view",
			final:     true,
		})
	}
	tt := ui.NewTester(rooted(func() {
		a.liveTranscript(a.applyTheme())
	}), 340, 320)
	tt.Frame()
	if a.liveScroll().MaxY() <= 0 {
		t.Fatalf("expected scrollable live captions, MaxY=%v", a.liveScroll().MaxY())
	}
	if a.liveScroll().Y() < a.liveScroll().MaxY()-1 {
		t.Fatalf("default did not scroll to bottom: Y=%v MaxY=%v", a.liveScroll().Y(), a.liveScroll().MaxY())
	}
	if _, ok := tt.Find("Jump to latest"); ok {
		t.Fatal("Jump to latest button should be hidden while following bottom")
	}

	// New line arrives while following -> stays pinned to new bottom.
	oldMax := a.liveScroll().MaxY()
	a.late = append(a.late, liveLine{at: 26000, utterance: 26, text: "newest line", final: true})
	tt.Frame()
	if a.liveScroll().MaxY() <= oldMax || a.liveScroll().Y() < a.liveScroll().MaxY()-1 {
		t.Fatalf("did not follow new line: Y=%v MaxY=%v (oldMax=%v)", a.liveScroll().Y(), a.liveScroll().MaxY(), oldMax)
	}

	// User scrolls up -> detaches, new lines do NOT force scroll back down, button appears.
	a.liveScroll().ScrollTo(0, 0)
	tt.Frame()
	tt.Frame() // where a scroll lands is known as its frame shows: the next one follows it
	if !a.liveFollowDetached {
		t.Fatal("scrolling up did not detach auto-follow")
	}
	if _, ok := tt.Find("Jump to latest"); !ok {
		t.Fatalf("Jump to latest button did not appear after scrolling up: %q", tt.Texts())
	}
	a.late = append(a.late, liveLine{at: 27000, utterance: 27, text: "another line while reading", final: true})
	tt.Frame()
	if a.liveScroll().Y() > 1 {
		t.Fatalf("detached scroll jumped to Y=%v when new line arrived", a.liveScroll().Y())
	}

	// Clicking Jump to latest snaps to bottom, hides button, and resumes follow.
	if err := tt.Click("Jump to latest"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.liveFollowDetached || a.liveScroll().Y() < a.liveScroll().MaxY()-1 {
		t.Fatalf("Jump to latest left detached=%v Y=%v MaxY=%v", a.liveFollowDetached, a.liveScroll().Y(), a.liveScroll().MaxY())
	}
	if _, ok := tt.Find("Jump to latest"); ok {
		t.Fatal("Jump to latest button stayed visible after jumping to bottom")
	}

	// Detach again, then manually scroll back to the bottom -> resumes follow automatically.
	a.liveScroll().ScrollTo(0, 0)
	tt.Frame()
	tt.Frame() // where a scroll lands is known as its frame shows: the next one follows it
	if !a.liveFollowDetached {
		t.Fatal("second scroll up did not detach")
	}
	a.liveScroll().ScrollTo(0, a.liveScroll().MaxY())
	tt.Frame()
	tt.Frame() // where a scroll lands is known as its frame shows: the next one follows it
	if a.liveFollowDetached {
		t.Fatal("manually scrolling back to bottom did not resume auto-follow")
	}
	if _, ok := tt.Find("Jump to latest"); ok {
		t.Fatal("Jump to latest button stayed visible after scrolling back to bottom")
	}
}

type dynamicSourcesBackend struct {
	mu      sync.Mutex
	sources []capture.Source
}

func (b *dynamicSourcesBackend) Sources(context.Context) ([]capture.Source, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]capture.Source, len(b.sources))
	copy(out, b.sources)
	return out, nil
}

func (b *dynamicSourcesBackend) Open(context.Context, capture.StreamConfig) (capture.Stream, error) {
	return nil, capture.ErrUnsupported
}

func (b *dynamicSourcesBackend) Close() error { return nil }

// Opening the Window menu or refreshing discovers windows opened after launch,
// such as a Microsoft Teams meeting pop-out.
func TestWindowMenuRefreshesNewMeetingWindows(t *testing.T) {
	a := recorderBarApp(t)
	backend := &dynamicSourcesBackend{
		sources: []capture.Source{
			{ID: "display:0", Kind: "display", Name: "Display 1"},
		},
	}
	a.Rec.Backend = backend
	a.sources = []capture.Source{{ID: "display:0", Kind: "display", Name: "Display 1"}}
	a.pickSource()

	// Simulate a Teams meeting window opening after Ottr launched.
	backend.mu.Lock()
	backend.sources = append(backend.sources, capture.Source{
		ID:     "window:teams-call",
		Kind:   "window",
		Name:   "Microsoft Teams — Weekly Sync",
		Detail: "1280x720",
	})
	backend.mu.Unlock()

	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if err := tt.Click("Window"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Wait for the async source refresh goroutine to queue its update.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.hasSource("window:teams-call") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !a.hasSource("window:teams-call") {
		t.Fatalf("expected Teams meeting window after opening Window picker, got %+v", a.sources)
	}
	tt.Frame()
	if !tt.HasText("Microsoft Teams — Weekly Sync") {
		t.Fatalf("Window picker did not show newly opened Teams meeting: %q", tt.Texts())
	}
}

// While recording, the live transcript header shows a Pop out button on the
// right; clicking it opens the standalone pop-out view with recording progress
// and Pause/Stop/Dock back controls at the top.
func TestLiveSubtitlePopoutWindow(t *testing.T) {
	a, _ := newTestApp(t)
	a.recorderOpen = true
	a.captionsOpen = true
	a.recording = true
	a.startedAt = time.Now().Add(-65 * time.Second)
	a.late = []liveLine{
		{at: 1000, utterance: 1, text: "Hello from the standup", final: true},
	}

	// Render the recording subtitle panel and click Pop out.
	tt := ui.NewTester(rooted(func() {
		a.liveTranscript(a.applyTheme())
	}), 420, 520)
	tt.Frame()
	if err := tt.Click("Pop out"); err != nil {
		t.Fatalf("expected Pop out button on recording subtitle header: %v", err)
	}
	tt.Frame()
	if !a.livePoppedOut {
		t.Fatal("clicking Pop out did not set livePoppedOut")
	}

	// Render the standalone pop-out window view and verify top recording
	// progress, controls, and live captions.
	pop := ui.NewTester(rooted(func() {
		a.livePopoutFrame(a.applyTheme())
	}), livePopoutWidth, livePopoutHeight)
	pop.Frame()
	for _, want := range []string{"Recording", "00:01:", "Stop", "Hidden from recording", "Hello from the standup"} {
		if !strings.Contains(strings.Join(pop.Texts(), " "), want) {
			t.Fatalf("pop-out window missing %q: %q", want, pop.Texts())
		}
	}
	if _, ok := pop.Find("Pause"); !ok {
		t.Fatal("pop-out window missing Pause control")
	}
	if err := pop.Click("Dock back"); err != nil {
		t.Fatalf("Dock back button not clickable: %v", err)
	}
	pop.Frame()
	if a.livePoppedOut {
		t.Fatal("clicking Dock back did not clear livePoppedOut")
	}
}

func TestAudioNotesPageRendersSplitTranscriptAndNotes(t *testing.T) {
	a, _ := newTestApp(t)
	a.showAudioNotes()
	a.recording, a.audioRecording = true, true
	a.startedAt = time.Now().Add(-42 * time.Second)
	a.late = []liveLine{
		{at: 12000, utterance: 1, text: "Audio-only meeting check", final: true},
	}
	a.audioNotes = []audioKeyNote{
		{atMs: 12000, text: "Follow up on push protocol"},
	}
	tt := ui.NewTester(rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight)
	tt.Frame()
	joined := strings.Join(tt.Texts(), " ")
	for _, want := range []string{"New recording", "Audio-only meeting check", "Live summary", "Follow up on push protocol"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("audio notes page missing %q in %q", want, joined)
		}
	}
}
