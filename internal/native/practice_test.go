package native

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/native/kit"
	"ottr/internal/practice"
	"ottr/internal/providers"
)

func voiceClick(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func addPracticeProvider(t *testing.T, a *App, baseURL string) {
	t.Helper()
	_, err := a.Trans.AI().Save(providers.Provider{Name: "Local tutor", BaseURL: baseURL, Model: "tutor"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPracticeVoiceOnlyStreamingAndReset(t *testing.T) {
	a, _ := newTestApp(t)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if !req.Stream {
			io.WriteString(w, `{"choices":[{"message":{"content":"Try a more natural greeting."}}]}`)
			return
		}
		if got := req.Messages[len(req.Messages)-1].Content; got != "Hello tutor" {
			t.Errorf("learner text = %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Welcome!\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\" How are you?\"}}]}\n\ndata: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(a.cancelPractice)
	addPracticeProvider(t, a, server.URL)
	microphone := make(chan func(asr.LiveSubtitle), 1)
	a.ListenMicrophone = func(_, _ string, emit func(asr.LiveSubtitle)) (func(), error) {
		microphone <- emit
		return func() {}, nil
	}
	tt := ui.NewTester(a.view, 1100, 720)
	voiceClick(t, tt, "Practice")
	if a.voiceMode != modePractice || !tt.HasText("Press Speak to start the conversation.") {
		t.Fatalf("Practice did not open: %q", tt.Texts())
	}
	if !tt.HasText("Local tutor") {
		t.Fatal("Practice did not load the configured provider")
	}
	if control, ok := tt.AccessByRole(ui.RoleTextField, ""); ok {
		t.Fatalf("voice-only Practice has a text field: %+v", control)
	}
	if tt.HasText("Send") {
		t.Fatal("voice-only Practice has a Send button")
	}
	voiceClick(t, tt, "Speak")
	waitFor(t, tt, "Stop")
	select {
	case emit := <-microphone:
		emit(asr.LiveSubtitle{Utterance: 1, Text: "Hello tutor", Final: true})
	case <-time.After(5 * time.Second):
		t.Fatal("microphone did not start")
	}
	waitFor(t, tt, "Welcome!")
	if !tt.HasText("Stop") || !tt.HasText("Thinking…") {
		t.Fatal("no in-flight state or stop control during streaming")
	}
	close(release)
	waitFor(t, tt, "Welcome! How are you?")
	waitFor(t, tt, "Feedback: Try a more natural greeting.")
	voiceClick(t, tt, "Clear conversation")
	if tt.HasText("Welcome! How are you?") || !tt.HasText("Ready to practice") {
		t.Fatal("Clear conversation did not restore the empty session")
	}
}

func TestPracticeMicrophoneFinalUtterances(t *testing.T) {
	a := newTTSSettingsTestApp(t)
	heard := make(chan string, 8)
	spoken := make(chan string, 8)
	firstAudio := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			var req struct{ Input string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			io.WriteString(w, req.Input)
			return
		}
		var req struct {
			Stream   bool
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if !req.Stream {
			io.WriteString(w, `{"choices":[{"message":{"content":"Good phrasing."}}]}`)
			return
		}
		text := req.Messages[len(req.Messages)-1].Content
		heard <- text
		if text != "My name is Lee." {
			io.WriteString(w, `{"choices":[{"message":{"content":"I agree."}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Nice to meet you.\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-firstAudio:
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\" How are you\"}}]}\n\ndata: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(a.cancelPractice)
	addPracticeProvider(t, a, server.URL)
	loadExternalTTSForTest(t, a, server.URL, "test-tts", "")
	a.VoiceOutput = voiceTestSink(func(ctx context.Context, wav []byte, _ string) error {
		select {
		case spoken <- string(wav):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	microphone := make(chan func(asr.LiveSubtitle), 2)
	stopped := make(chan struct{}, 1)
	a.ListenMicrophone = func(_, language string, emit func(asr.LiveSubtitle)) (func(), error) {
		if language != "en" {
			t.Errorf("English Practice opened ASR in %q, want en", language)
		}
		microphone <- emit
		return func() {
			emit(asr.LiveSubtitle{Utterance: 5, Text: "Discard on stop.", Final: true})
			stopped <- struct{}{}
		}, nil
	}
	next := func(ch <-chan string) string {
		t.Helper()
		select {
		case got := <-ch:
			return got
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for chat or speech")
			return ""
		}
	}
	tt := ui.NewTester(a.view, 1100, 720)
	voiceClick(t, tt, "Practice")
	voiceClick(t, tt, "Speak")
	waitFor(t, tt, "Stop")
	var emit func(asr.LiveSubtitle)
	select {
	case emit = <-microphone:
	case <-time.After(5 * time.Second):
		t.Fatal("microphone did not start")
	}
	emit(asr.LiveSubtitle{Utterance: 1, Text: "My draft"})
	waitFor(t, tt, "My draft")
	emit(asr.LiveSubtitle{Utterance: 1, Text: "My name is Lee.", Final: true})
	waitFor(t, tt, "Speaking…")
	if got := next(heard); got != "My name is Lee." {
		t.Fatalf("first utterance = %q", got)
	}
	if got := next(spoken); got != "Nice to meet you." {
		t.Fatalf("first audio before chat finishes = %q", got)
	}
	emit(asr.LiveSubtitle{Utterance: 2, Text: "Tutor echo"})
	tt.Frame()
	close(firstAudio)
	waitFor(t, tt, "Listening…")
	if got := next(spoken); got != "How are you" {
		t.Fatalf("flushed audio tail = %q", got)
	}
	emit(asr.LiveSubtitle{Utterance: 2, Text: "Tutor echo", Final: true})
	emit(asr.LiveSubtitle{Utterance: 1, Text: "Duplicate", Final: true})
	emit(asr.LiveSubtitle{Utterance: 3, Text: " ", Final: true})
	emit(asr.LiveSubtitle{Utterance: 4, Text: "Nice day.", Final: true})
	waitFor(t, tt, "I agree.")
	waitFor(t, tt, "Listening…")
	if got := next(heard); got != "Nice day." {
		t.Fatalf("second utterance = %q", got)
	}
	if got := next(spoken); got != "I agree." {
		t.Fatalf("second audio = %q", got)
	}
	if tt.HasText("Tutor echo") || tt.HasText("Duplicate") {
		t.Fatal("echo or duplicate appeared in the transcript")
	}
	voiceClick(t, tt, "Stop")
	waitFor(t, tt, "Ready to practice")
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not close the microphone")
	}
	tt.Frame()
	select {
	case got := <-heard:
		t.Fatalf("unexpected extra utterance %q", got)
	default:
	}
	select {
	case <-microphone:
		t.Fatal("microphone was restarted between turns")
	default:
	}
}

func TestPracticeASRLanguage(t *testing.T) {
	codes := map[string]string{
		"English": "en", "Japanese": "ja", "Spanish": "es", "French": "fr", "Chinese": "zh",
		"German": "de", "Korean": "ko", "Italian": "it", "Portuguese": "pt",
	}
	for _, target := range practice.TargetLanguages() {
		if want := codes[target]; want == "" || practiceASRLanguage(target) != want {
			t.Errorf("Practice ASR language for %q = %q, want %q", target, practiceASRLanguage(target), want)
		}
	}
	if got := practiceASRLanguage(""); got != "auto" {
		t.Errorf("unset Practice language = %q, want auto", got)
	}
}

func TestPracticeMicrophoneUnavailableAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		listen     func(string, string, func(asr.LiveSubtitle)) (func(), error)
	}{
		{name: "unavailable", want: "Microphone or live speech recognition is unavailable."},
		{name: "startup error", want: "Microphone or live speech recognition is unavailable. no ASR model", listen: func(string, string, func(asr.LiveSubtitle)) (func(), error) {
			return nil, errors.New("no ASR model")
		}},
		{name: "empty", want: "No speech was recognized. Try again.", listen: func(string, string, func(asr.LiveSubtitle)) (func(), error) {
			return func() {}, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newTestApp(t)
			addPracticeProvider(t, a, "http://127.0.0.1:1")
			a.ListenMicrophone = tc.listen
			tt := ui.NewTester(a.view, 1100, 720)
			voiceClick(t, tt, "Practice")
			voiceClick(t, tt, "Speak")
			if tc.name == "empty" {
				waitFor(t, tt, "Stop")
				voiceClick(t, tt, "Stop")
			}
			waitFor(t, tt, tc.want)
		})
	}
}

type voiceTestSink func(context.Context, []byte, string) error

func (s voiceTestSink) PlayWAV(ctx context.Context, wav []byte, device string) error {
	return s(ctx, wav, device)
}

func TestVirtualMicTestVoiceAndOptIn(t *testing.T) {
	a := newTTSSettingsTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/audio/speech" || req["response_format"] != "wav" || req["voice"] != "speaker" || req["input"] != "こんにちは！" {
			t.Errorf("unexpected speech request: %s %v", r.URL.Path, req)
		}
		if _, sent := req["reference_audio"]; sent {
			t.Error("reference audio was sent without authorization")
		}
		io.WriteString(w, "test audio")
	}))
	t.Cleanup(server.Close)
	t.Cleanup(a.stopVoiceTest)
	sink := make(chan string, 1)
	a.VoiceOutput = voiceTestSink(func(_ context.Context, wav []byte, device string) error {
		if string(wav) != "test audio" {
			t.Errorf("unexpected audio %q", wav)
		}
		sink <- device
		return nil
	})
	tt := ui.NewTester(a.view, 1100, 1320)
	voiceClick(t, tt, "Virtual Mic")
	if a.voiceMode != modeVirtualMic || a.tts.activeProvider().VoiceCloneAuthorized {
		t.Fatal("virtual mic page did not open with opt-in off")
	}
	voiceClick(t, tt, "Settings")
	voiceClick(t, tt, "TTS")
	if a.settingsTab != tabTTS || !tt.HasText("Built-in CrispASR") {
		t.Fatal("TTS settings did not open with the built-in provider selected")
	}
	openTTSProviderPreset(t, tt, "OpenAI TTS")
	if f := a.tts.form; f.BaseURL != "https://api.openai.com/v1" || f.Model != "gpt-4o-mini-tts" || f.Voice != "alloy" {
		t.Fatalf("unexpected preset: %+v", f)
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "Reference audio"); !ok || !field.Disabled {
		t.Fatal("reference audio must be disabled until voice cloning is enabled")
	}
	a.tts.form.BaseURL = ""
	voiceClick(t, tt, "Save")
	waitFor(t, tt, "Enter an HTTP(S) TTS URL and model.")
	a.virtualMic.device = "virtual-cable"
	a.tts.form.Model, a.tts.form.Voice = "tts", "speaker"
	typeTTSSetting(t, tt, "TTS URL", server.URL)
	typeTTSSetting(t, tt, "API Key", "test-key")
	typeTTSSetting(t, tt, "Speed", "NaN")
	tt.Frame()
	voiceClick(t, tt, "Save")
	waitFor(t, tt, "Enter a valid speech speed in TTS settings.")
	clickTTSControl(t, tt, ui.RoleTextField, "Speed")
	tt.Key(0, ui.KeyEnd)
	for range len("NaN") {
		tt.Key(0, ui.KeyBackspace)
	}
	typeTTSSetting(t, tt, "Speed", "1.1")
	voiceClick(t, tt, "Save")
	if a.tts.activeProvider().ID != ttsBuiltin || len(a.tts.Providers) != 1 {
		t.Fatal("saved provider should be available without replacing the built-in provider")
	}
	clickTTSControl(t, tt, ui.RolePopUpButton, "Language")
	voiceClick(t, tt, "日本語")
	typeTTSSetting(t, tt, "Sample text", "こんにちは！")
	clickTTSControl(t, tt, ui.RoleButton, "Test OpenAI TTS")
	waitFor(t, tt, "Voice test complete.")
	select {
	case got := <-sink:
		if got != "virtual-cable" {
			t.Fatalf("output device = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("voice test never played audio")
	}
	clickTTSControl(t, tt, ui.RoleButton, "Configure OpenAI TTS")
	a.tts.form.Name = "Edited provider"
	voiceClick(t, tt, "Save")
	clickTTSControl(t, tt, ui.RoleButton, "Use Edited provider")
	clickTTSControl(t, tt, ui.RoleSwitch, "Voice Clone")
	typeTTSSetting(t, tt, "Reference audio", "unused.wav")
	fresh := &App{Prefs: a.Prefs}
	fresh.loadTTSSettings()
	cfg, err := fresh.activeTTSConfig("English")
	if err != nil || !cfg.VoiceCloneAuthorized || !strings.HasSuffix(cfg.VoiceCloneRefPath, "unused.wav") ||
		cfg.TTSBaseURL != server.URL || cfg.TTSAPIKey != "test-key" || cfg.TTSModel != "tts" || cfg.TTSVoice != "speaker" || cfg.TTSSpeed != 1.1 {
		t.Fatal("enabling the opt-in did not apply the reference path")
	}
	clickTTSControl(t, tt, ui.RoleButton, "Use Built-in CrispASR")
	fresh.loadTTSSettings()
	if cfg, err := fresh.activeTTSConfig("Japanese"); err != nil || cfg.TTSBaseURL != "" || cfg.VoiceCloneAuthorized ||
		cfg.VoiceCloneRefPath != "" || cfg.TTSSpeed != 1 || fresh.tts.activeProvider().ID != ttsBuiltin || tt.HasText("TTS URL") {
		t.Fatal("switching to built-in should persist and ignore external settings")
	}
	clickTTSControl(t, tt, ui.RoleButton, "Use Edited provider")
	fresh.loadTTSSettings()
	if cfg, err := fresh.activeTTSConfig("English"); err != nil || cfg.TTSBaseURL != server.URL || cfg.VoiceCloneRefPath != "unused.wav" {
		t.Fatal("switching providers should retain external configuration")
	}
	clickTTSControl(t, tt, ui.RoleButton, "Remove Edited provider")
	fresh.loadTTSSettings()
	if len(fresh.tts.Providers) != 0 || fresh.tts.activeProvider().ID != ttsBuiltin {
		t.Fatal("deleting the active provider did not restore the built-in provider")
	}
}

func TestVirtualMicFormFieldsFitCards(t *testing.T) {
	a, _ := newTestApp(t)
	a.showVoiceMode(modeVirtualMic)
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()

	bounds := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.H <= 0 {
			t.Fatalf("missing or empty %q: %+v", name, r)
		}
		return r
	}
	input := func(name string) ui.Rect {
		t.Helper()
		role := ui.RoleTextField
		if name == "Output" {
			role = ui.RolePopUpButton
		}
		field, ok := tt.AccessByRole(role, name)
		if !ok {
			t.Fatalf("missing control %q", name)
		}
		return field.Bounds
	}
	label, field, next := bounds("Output"), input("Output"), bounds("Session History")
	if field.H != kit.ControlHeight || field.W <= 0 || label.Y+label.H > field.Y || field.Y+field.H > next.Y {
		t.Fatalf("output is clipped or overlaps: label %+v, field %+v, next %+v", label, field, next)
	}
	for _, name := range []string{"TTS Settings", "TTS URL", "API Key", "Voice Clone", "Test"} {
		if tt.HasText(name) {
			t.Errorf("Virtual Mic still shows %q", name)
		}
	}
	voiceClick(t, tt, "Settings")
	voiceClick(t, tt, "TTS")
	openTTSProviderPreset(t, tt, "Custom provider")
	var prev ui.Rect
	for _, name := range []string{"TTS URL", "API Key", "Model", "Voice", "Speed", "Reference audio"} {
		label, field := bounds(name), input(name)
		if field.H <= 0 || field.W <= 0 || label.X+label.W > field.X || prev.Y+prev.H > field.Y {
			t.Errorf("%q input is clipped or overlaps: label %+v, field %+v, previous %+v", name, label, field, prev)
		}
		prev = field
	}
}
