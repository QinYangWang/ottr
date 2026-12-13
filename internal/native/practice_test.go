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
	a.ListenMicrophone = func(_ string, emit func(asr.LiveSubtitle)) (func(), error) {
		return func() {
			emit(asr.LiveSubtitle{Utterance: 1, Text: "Hello tutor", Final: true})
		}, nil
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
	voiceClick(t, tt, "Stop")
	waitFor(t, tt, "Welcome!")
	if !tt.HasText("Cancel") || !tt.HasText("Thinking…") {
		t.Fatal("no in-flight state or cancel control during streaming")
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
	a, _ := newTestApp(t)
	heard := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Stream {
			heard <- req.Messages[len(req.Messages)-1].Content
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"Nice to meet you."}}]}`)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(a.cancelPractice)
	addPracticeProvider(t, a, server.URL)
	a.ListenMicrophone = func(_ string, emit func(asr.LiveSubtitle)) (func(), error) {
		emit(asr.LiveSubtitle{Utterance: 1, Text: "My draft"})
		emit(asr.LiveSubtitle{Utterance: 2, Text: "Nice day.", Final: true})
		return func() {
			emit(asr.LiveSubtitle{Utterance: 1, Text: "My name is Lee.", Final: true})
		}, nil
	}
	tt := ui.NewTester(a.view, 1100, 720)
	voiceClick(t, tt, "Practice")
	voiceClick(t, tt, "Speak")
	waitFor(t, tt, "Stop")
	voiceClick(t, tt, "Stop")
	waitFor(t, tt, "Nice to meet you.")
	select {
	case got := <-heard:
		if got != "My name is Lee. Nice day." {
			t.Fatalf("unexpected combined utterance %q", got)
		}
	default:
		t.Fatal("microphone utterance never reached the provider")
	}
}

func TestPracticeMicrophoneUnavailableAndEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		listen     func(string, func(asr.LiveSubtitle)) (func(), error)
	}{
		{name: "unavailable", want: "Microphone or live speech recognition is unavailable."},
		{name: "startup error", want: "Microphone or live speech recognition is unavailable. no ASR model", listen: func(string, func(asr.LiveSubtitle)) (func(), error) {
			return nil, errors.New("no ASR model")
		}},
		{name: "empty", want: "No speech was recognized. Try again.", listen: func(string, func(asr.LiveSubtitle)) (func(), error) {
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
	a, _ := newTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/audio/speech" || req["response_format"] != "wav" || req["voice"] != "speaker" {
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
	tt := ui.NewTester(a.view, 1100, 800)
	voiceClick(t, tt, "Virtual Mic")
	if a.voiceMode != modeVirtualMic || a.virtualMic.authorized || !tt.HasText("Settings") {
		t.Fatal("virtual mic page did not open with opt-in off")
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "Reference audio"); !ok || !field.Disabled {
		t.Fatal("reference audio must be disabled until voice cloning is enabled")
	}
	voiceClick(t, tt, "Test")
	waitFor(t, tt, "Enter a TTS endpoint and model to test the voice.")
	a.virtualMic.endpoint, a.virtualMic.model, a.virtualMic.voice = server.URL, "tts", "speaker"
	a.virtualMic.device, a.virtualMic.reference = "virtual-cable", "unused.wav"
	a.virtualMic.speed = "NaN"
	tt.Frame()
	voiceClick(t, tt, "Test")
	waitFor(t, tt, "Enter a valid speech speed in Virtual Mic.")
	a.virtualMic.speed = "1.1"
	tt.Frame()
	voiceClick(t, tt, "Test")
	waitFor(t, tt, "Voice test complete.")
	select {
	case got := <-sink:
		if got != "virtual-cable" {
			t.Fatalf("output device = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("voice test never played audio")
	}
	voiceClick(t, tt, "Voice Clone")
	cfg, err := a.virtualMic.config()
	if err != nil || !cfg.VoiceCloneAuthorized || !strings.HasSuffix(cfg.VoiceCloneRefPath, "unused.wav") {
		t.Fatal("enabling the opt-in did not apply the reference path")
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
	model := input("Model")
	if model.H <= 0 {
		t.Fatal("the model input is not visible")
	}
	for _, row := range []struct {
		fields []string
		next   string
	}{
		{[]string{"Output"}, "TTS URL"},
		{[]string{"TTS URL", "API Key"}, "Model"},
		{[]string{"Model", "Voice", "Speed"}, "Voice Clone"},
		{[]string{"Reference audio"}, "Test"},
	} {
		next := bounds(row.next)
		var prev ui.Rect
		for i, name := range row.fields {
			label, field := bounds(name), input(name)
			height := model.H
			if name == "Output" {
				height = kit.ControlHeight
			}
			if field.H != height || field.W <= 0 {
				t.Errorf("%q control is clipped: %+v, want height %.1f", name, field, height)
			}
			if label.Y+label.H > field.Y || field.Y+field.H > next.Y {
				t.Errorf("%q intersects its label or following content: label %+v, field %+v, next %+v", name, label, field, next)
			}
			if i > 0 && (prev.Y != field.Y || prev.X+prev.W > field.X) {
				t.Errorf("%q does not fit beside the previous field: %+v and %+v", name, prev, field)
			}
			prev = field
		}
	}
}
