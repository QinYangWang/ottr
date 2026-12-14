package native

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/practice"
	"ottr/internal/providers"
)

func TestVirtualMicOutputSelection(t *testing.T) {
	a, _ := newTestApp(t)
	a.OutputDevices = func() []capture.OutputDevice {
		return []capture.OutputDevice{{ID: "physical", Name: "Speakers", Default: true}, {ID: "ottr-id", Name: "Ottr Virtual Mic"}}
	}
	a.showVoiceMode(modeVirtualMic)
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()
	if !tt.HasText("System default") || a.virtualMic.device != "" {
		t.Fatal("system default was not the initial output")
	}
	openOutput := func() {
		t.Helper()
		picker, ok := tt.AccessByRole(ui.RolePopUpButton, "Output")
		if !ok {
			t.Fatal("missing output picker")
		}
		r := picker.Bounds
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Frame()
	}
	openOutput()
	voiceClick(t, tt, "Ottr Virtual Mic")
	cfg, err := a.activeTTSConfig("ja")
	if err != nil || cfg.OutputDeviceID != "ottr-id" {
		t.Fatalf("selected output ID = %q, err %v", cfg.OutputDeviceID, err)
	}
	openOutput()
	voiceClick(t, tt, "System default")
	if a.virtualMic.device != "" {
		t.Fatalf("system default translated to %q, want empty ID", a.virtualMic.device)
	}
	a.virtualMic.device = "Previously selected output"
	tt.Frame()
	if !tt.HasText(a.virtualMic.device) {
		t.Fatal("a device missing from enumeration was not shown")
	}
}

func TestVirtualMicLiveSpeechToSpeechChineseToJapanese(t *testing.T) {
	a := newTTSSettingsTestApp(t)

	transStarted := make(chan struct{})
	transRelease := make(chan struct{})
	playStarted := make(chan struct{})
	playRelease := make(chan struct{})
	var gotTranslatePrompt string

	// Real translate.Service -> OpenAI-compatible AI provider HTTP server.
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.Messages) > 0 {
			gotTranslatePrompt = req.Messages[len(req.Messages)-1].Content
		}
		close(transStarted)
		select {
		case <-transRelease:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"1. こんにちは、はじめまして。"}}]}`)
	}))
	t.Cleanup(aiServer.Close)

	p, err := a.Trans.AI().Save(providers.Provider{
		Name:    "Local Translator",
		BaseURL: aiServer.URL,
		Model:   "translator-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Trans.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}

	// Real practice.OpenAITTSClient -> OpenAI-compatible TTS HTTP server.
	var gotTTSInput, gotTTSModel, gotTTSVoice string
	ttsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model          string `json:"model"`
			Input          string `json:"input"`
			Voice          string `json:"voice"`
			ResponseFormat string `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		gotTTSModel, gotTTSInput, gotTTSVoice = req.Model, req.Input, req.Voice
		io.WriteString(w, "WAV-JA-AUDIO")
	}))
	t.Cleanup(ttsServer.Close)

	var playedWAV, playedDevice string
	a.VoiceOutput = voiceTestSink(func(ctx context.Context, wav []byte, device string) error {
		playedWAV, playedDevice = string(wav), device
		close(playStarted)
		select {
		case <-playRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	emitCh := make(chan func(asr.LiveSubtitle), 1)
	var micStopped atomic.Bool
	a.ListenMicrophone = func(_, language string, emit func(asr.LiveSubtitle)) (func(), error) {
		if language != "zh" {
			t.Errorf("Chinese-to-Japanese Virtual Mic opened ASR in %q, want zh", language)
		}
		emitCh <- emit
		return func() { micStopped.Store(true) }, nil
	}
	t.Cleanup(a.stopVirtualMic)

	tt := ui.NewTester(a.view, 1100, 800)
	voiceClick(t, tt, "Virtual Mic")

	if a.virtualMic.sourceLang != "zh" || a.virtualMic.targetLang != "ja" {
		t.Fatalf("default languages = (%q, %q), want (zh, ja)", a.virtualMic.sourceLang, a.virtualMic.targetLang)
	}
	if !tt.HasText("中文") || !tt.HasText("日本語") || !tt.HasText("Idle") {
		t.Fatalf("expected default Chinese -> Japanese and Idle status, got %q", tt.Texts())
	}

	loadExternalTTSForTest(t, a, ttsServer.URL, "cosyvoice", "ja-voice")
	a.virtualMic.device = "BlackHole 2ch"
	tt.Frame()

	voiceClick(t, tt, "Start")
	waitFor(t, tt, "Stop")
	waitFor(t, tt, "Listening")
	if swap, ok := tt.AccessByRole(ui.RoleButton, "Swap languages"); !ok || !swap.Disabled {
		t.Fatal("Swap should be disabled during live translation")
	}

	var emit func(asr.LiveSubtitle)
	select {
	case emit = <-emitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("ListenMicrophone was never called")
	}

	// Partial Chinese utterance displays live while staying in Listening.
	emit(asr.LiveSubtitle{Utterance: 1, Text: "你好", Final: false})
	waitFor(t, tt, "你好")

	// Finalized Chinese utterance flows through Translate -> TTS -> AudioSink.
	emit(asr.LiveSubtitle{Utterance: 1, Text: "你好，很高兴认识你。", Final: true})

	select {
	case <-transStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("translator was never called")
	}
	waitFor(t, tt, "Translating")
	waitFor(t, tt, "你好，很高兴认识你。")
	close(transRelease)

	select {
	case <-playStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("audio sink was never called")
	}
	waitFor(t, tt, "Speaking")
	waitFor(t, tt, "こんにちは、はじめまして。")
	close(playRelease)

	waitFor(t, tt, "Listening")

	if !strings.Contains(gotTranslatePrompt, "Simplified Chinese") || !strings.Contains(gotTranslatePrompt, "Japanese") || !strings.Contains(gotTranslatePrompt, "你好，很高兴认识你。") {
		t.Fatalf("unexpected translation prompt: %q", gotTranslatePrompt)
	}
	if gotTTSModel != "cosyvoice" || gotTTSVoice != "ja-voice" || gotTTSInput != "こんにちは、はじめまして。" {
		t.Fatalf("unexpected TTS request: model=%q voice=%q input=%q", gotTTSModel, gotTTSVoice, gotTTSInput)
	}
	if playedWAV != "WAV-JA-AUDIO" || playedDevice != "BlackHole 2ch" {
		t.Fatalf("unexpected AudioSink call: wav=%q device=%q", playedWAV, playedDevice)
	}

	// Stop returns to Idle while keeping the latest captions visible.
	voiceClick(t, tt, "Stop")
	waitFor(t, tt, "Start")
	waitFor(t, tt, "Idle")
	if !tt.HasText("你好，很高兴认识你。") || !tt.HasText("こんにちは、はじめまして。") {
		t.Fatal("last recognized and translated text should remain visible after stopping")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !micStopped.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !micStopped.Load() {
		t.Fatal("stopping Virtual Mic did not stop microphone capture")
	}
}

func TestVirtualMicLiveValidationAndErrors(t *testing.T) {
	a, _ := newTestApp(t)
	a.VoiceOutput = voiceTestSink(func(context.Context, []byte, string) error { return nil })
	tt := ui.NewTester(a.view, 1100, 800)
	voiceClick(t, tt, "Virtual Mic")

	// Missing microphone listener.
	voiceClick(t, tt, "Start")
	waitFor(t, tt, "Microphone or live speech recognition is unavailable.")

	// Missing TTS endpoint/model.
	a.ListenMicrophone = func(string, string, func(asr.LiveSubtitle)) (func(), error) {
		return nil, errors.New("no mic")
	}
	voiceClick(t, tt, "Start")
	waitFor(t, tt, "Enter a TTS endpoint and model to start Virtual Mic.")

	// Mic startup error.
	a.tts.ttsProfiles = ttsProfiles{
		ActiveID:  "external",
		Providers: []ttsProvider{{ID: "external", BaseURL: "http://127.0.0.1:8080/v1", Model: "tts"}},
	}
	tt.Frame()
	voiceClick(t, tt, "Start")
	waitFor(t, tt, "Microphone or live speech recognition is unavailable. no mic")
}

type virtualMicTestTTS func(context.Context, string, practice.Config) ([]byte, error)

func (tts virtualMicTestTTS) Synthesize(ctx context.Context, text string, cfg practice.Config) ([]byte, error) {
	return tts(ctx, text, cfg)
}

type voiceWarmTestTTS struct {
	virtualMicTestTTS
	warmed chan string
}

func (tts voiceWarmTestTTS) Warm(_ context.Context, cfg practice.Config) error {
	tts.warmed <- cfg.TargetLanguage
	return nil
}

func TestPracticeAndVirtualMicPrewarmOnEntry(t *testing.T) {
	a, _ := newTestApp(t)
	warmed := make(chan string, 2)
	a.VoiceTTS = voiceWarmTestTTS{warmed: warmed}
	tt := ui.NewTester(a.view, 1100, 1000)
	for _, tc := range []struct{ page, language string }{{"Practice", "English"}, {"Virtual Mic", "ja"}} {
		voiceClick(t, tt, tc.page)
		select {
		case got := <-warmed:
			if got != tc.language {
				t.Fatalf("%s warmed %q, want %q", tc.page, got, tc.language)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not prewarm on entry", tc.page)
		}
		if tc.page == "Practice" && !tt.HasText("AI-generated audio") {
			t.Fatal("missing Practice audio disclosure")
		}
		if tc.page == "Virtual Mic" && !tt.HasText("AI-generated audio. Notify meeting participants.") {
			t.Fatal("missing Virtual Mic audio disclosure")
		}
	}
}

func TestVirtualMicBuiltInTTSWithoutEndpoint(t *testing.T) {
	a, _ := newTestApp(t)
	a.ListenMicrophone = func(_, _ string, emit func(asr.LiveSubtitle)) (func(), error) {
		emit(asr.LiveSubtitle{Utterance: 1, Text: "你好", Final: true})
		return func() {}, nil
	}
	a.VoiceTranslate = func(context.Context, string, string, string) (string, error) {
		return "こんにちは", nil
	}
	a.VoiceTTS = virtualMicTestTTS(func(_ context.Context, text string, cfg practice.Config) ([]byte, error) {
		if cfg.TTSBaseURL != "" || cfg.TTSModel != "" {
			t.Error("expected built-in TTS without an endpoint or model")
		}
		if text == "こんにちは" && cfg.TargetLanguage != "ja" {
			t.Errorf("speech target language = %q, want ja", cfg.TargetLanguage)
		}
		return []byte(text), nil
	})
	played := make(chan string, 2)
	a.VoiceOutput = voiceTestSink(func(_ context.Context, wav []byte, _ string) error {
		played <- string(wav)
		return nil
	})
	t.Cleanup(a.stopVirtualMic)
	t.Cleanup(a.stopVoiceTest)
	tt := ui.NewTester(a.view, 1100, 1000)
	voiceClick(t, tt, "Virtual Mic")
	voiceClick(t, tt, "Settings")
	voiceClick(t, tt, "TTS")
	voiceClick(t, tt, "Test")
	waitFor(t, tt, "Voice test complete.")
	voiceClick(t, tt, "Close")
	voiceClick(t, tt, "Virtual Mic")
	voiceClick(t, tt, "Start")
	waitFor(t, tt, "こんにちは")
	want := []string{"Hello! Let's practice speaking together.", "こんにちは"}
	for _, text := range want {
		select {
		case got := <-played:
			if got != text {
				t.Fatalf("played %q, want %q", got, text)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("did not play %q", text)
		}
	}
	voiceClick(t, tt, "Stop")
}

func TestVirtualMicSwapLanguages(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 800)
	voiceClick(t, tt, "Virtual Mic")
	s := &a.virtualMic
	s.lastSource, s.lastTarget = "Previous source", "Previous translation"
	tt.Frame()
	accessibleLabels := 0
	for _, text := range tt.Texts() {
		if text == "Swap languages" {
			accessibleLabels++
			continue
		}
		if strings.Contains(text, "Swap") {
			t.Fatalf("icon-only swap draws text %q", text)
		}
	}
	if accessibleLabels != 1 || !tt.HasText("⇄") {
		t.Fatal("swap should have an accessible name and draw only the icon")
	}
	voiceClick(t, tt, "Swap languages")
	if s.sourceLang != "ja" || s.targetLang != "zh" {
		t.Fatalf("swapped languages = (%q, %q), want (ja, zh)", s.sourceLang, s.targetLang)
	}
	if tt.HasText("Previous source") || tt.HasText("Previous translation") {
		t.Fatal("captions from the old direction are still displayed")
	}
	voiceClick(t, tt, "Swap languages")
	if s.sourceLang != "zh" || s.targetLang != "ja" {
		t.Fatalf("restored languages = (%q, %q), want (zh, ja)", s.sourceLang, s.targetLang)
	}
	for _, source := range []string{"auto", s.targetLang} {
		s.sourceLang = source
		tt.Frame()
		if swap, ok := tt.AccessByRole(ui.RoleButton, "Swap languages"); !ok || !swap.Disabled {
			t.Fatalf("Swap should be disabled with source %q and target %q", source, s.targetLang)
		}
	}
}

func TestVirtualMicSessionHistory(t *testing.T) {
	a, _ := newTestApp(t)
	mic := make(chan func(asr.LiveSubtitle), 1)
	a.ListenMicrophone = func(_, _ string, emit func(asr.LiveSubtitle)) (func(), error) {
		mic <- emit
		return func() {}, nil
	}
	a.VoiceTranslate = func(_ context.Context, text, _, _ string) (string, error) {
		return "Translation of " + text, nil
	}
	a.VoiceTTS = virtualMicTestTTS(func(context.Context, string, practice.Config) ([]byte, error) { return nil, nil })
	a.VoiceOutput = voiceTestSink(func(context.Context, []byte, string) error { return nil })
	t.Cleanup(a.stopVirtualMic)
	tt := ui.NewTester(a.view, 1100, 900)
	voiceClick(t, tt, "Virtual Mic")
	if clear, ok := tt.AccessByRole(ui.RoleButton, "Clear"); !tt.HasText("No translations yet.") || !ok || !clear.Disabled {
		t.Fatal("empty history should show a placeholder and disable Clear")
	}
	voiceClick(t, tt, "Start")
	var emit func(asr.LiveSubtitle)
	select {
	case emit = <-mic:
	case <-time.After(2 * time.Second):
		t.Fatal("microphone did not start")
	}
	emit(asr.LiveSubtitle{Utterance: 1, Text: "First", Final: true})
	emit(asr.LiveSubtitle{Utterance: 2, Text: "Second", Final: true})
	waitFor(t, tt, "Translation of Second")
	heading, hasHeading := tt.Find("Session History")
	original, hasOriginal := tt.Find("First")
	translated, hasTranslated := tt.Find("Translation of First")
	secondCopies := 0
	for _, text := range tt.Texts() {
		if text == "Translation of Second" {
			secondCopies++
		}
	}
	if !hasHeading || !hasOriginal || !hasTranslated || original.Y <= heading.Y || translated.Y <= original.Y || secondCopies != 2 {
		t.Fatalf("expected two paired turns below the live captions, got %q", tt.Texts())
	}
	voiceClick(t, tt, "Clear")
	waitFor(t, tt, "No translations yet.")
	if tt.HasText("Translation of First") {
		t.Fatal("cleared turn is still visible")
	}
	emit(asr.LiveSubtitle{Utterance: 3, Text: "Third", Final: true})
	waitFor(t, tt, "Translation of Third")
	voiceClick(t, tt, "Stop")
	if len(a.virtualMic.history) != 1 || a.virtualMic.history[0] != (practice.TranslationTurn{Original: "Third", Translated: "Translation of Third"}) {
		t.Fatalf("history after stopping = %+v", a.virtualMic.history)
	}
	voiceClick(t, tt, "Clear")
	waitFor(t, tt, "No translations yet.")
	if !tt.HasText("Translation of Third") {
		t.Fatal("clear changed the live caption")
	}
}

func TestVirtualMicLiveLayoutNonOverlap(t *testing.T) {
	a, _ := newTestApp(t)
	a.showVoiceMode(modeVirtualMic)
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()

	bounds := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing or empty %q: %+v", name, r)
		}
		return r
	}
	rectsOverlap := func(a, b ui.Rect) bool {
		return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
	}

	speechHeader := bounds("Live Translation")
	srcLabel := bounds("Source")
	dstLabel := bounds("Target")
	startBtn := bounds("Start")
	swapBtn := bounds("⇄")
	statusLbl := bounds("Idle")
	recLabel := bounds("Original")
	trLabel := bounds("Translated")
	history := bounds("Session History")
	output := bounds("Output")
	emptyCaptions := 0
	for _, text := range tt.Texts() {
		if text == "—" {
			emptyCaptions++
		}
	}
	if emptyCaptions != 2 {
		t.Errorf("empty caption placeholders = %d, want 2", emptyCaptions)
	}

	// Horizontal row controls must not overlap each other.
	rowItems := []struct {
		name string
		r    ui.Rect
	}{
		{"Source", srcLabel},
		{"⇄", swapBtn},
		{"Target", dstLabel},
		{"Start", startBtn},
		{"Idle", statusLbl},
	}
	for i := 0; i < len(rowItems); i++ {
		for j := i + 1; j < len(rowItems); j++ {
			if rectsOverlap(rowItems[i].r, rowItems[j].r) {
				t.Errorf("%q %+v overlaps %q %+v", rowItems[i].name, rowItems[i].r, rowItems[j].name, rowItems[j].r)
			}
		}
	}

	// Side-by-side caption boxes must not overlap.
	if recLabel.X+recLabel.W > trLabel.X || recLabel.Y != trLabel.Y {
		t.Errorf("Original %+v and Translated %+v are not side-by-side", recLabel, trLabel)
	}

	// Vertical ordering across sections must be strictly non-overlapping.
	verticalOrder := []struct {
		name string
		r    ui.Rect
	}{
		{"Live Translation", speechHeader},
		{"Source", srcLabel},
		{"Output", output},
		{"Original", recLabel},
		{"Session History", history},
	}
	for i := 0; i+1 < len(verticalOrder); i++ {
		cur, next := verticalOrder[i], verticalOrder[i+1]
		if cur.r.Y+cur.r.H > next.r.Y {
			t.Errorf("%q %+v overlaps or sits below %q %+v", cur.name, cur.r, next.name, next.r)
		}
	}
}
