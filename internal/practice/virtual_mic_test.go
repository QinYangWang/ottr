package practice

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type stubTTS func(ctx context.Context, text string, cfg Config) ([]byte, error)

func (f stubTTS) Synthesize(ctx context.Context, text string, cfg Config) ([]byte, error) {
	return f(ctx, text, cfg)
}

type stubSink func(ctx context.Context, wav []byte, deviceID string) error

func (f stubSink) PlayWAV(ctx context.Context, wav []byte, deviceID string) error {
	return f(ctx, wav, deviceID)
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestVirtualMicTranslatorChineseToJapanesePipeline(t *testing.T) {
	transStart := make(chan struct{})
	transRelease := make(chan struct{})
	playStart := make(chan struct{})
	playRelease := make(chan struct{})

	var gotSrc, gotDst, gotIn, gotTTS, gotDevice string
	var gotAuth bool
	var gotRef string

	translator := func(ctx context.Context, text, src, dst string) (string, error) {
		gotIn, gotSrc, gotDst = text, src, dst
		close(transStart)
		select {
		case <-transRelease:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return "こんにちは、よろしくお願いします。", nil
	}
	tts := stubTTS(func(_ context.Context, text string, cfg Config) ([]byte, error) {
		gotTTS = text
		gotAuth = cfg.VoiceCloneAuthorized
		gotRef = cfg.VoiceCloneRefPath
		return []byte("RIFF-ja-wav"), nil
	})
	sink := stubSink(func(ctx context.Context, wav []byte, deviceID string) error {
		if string(wav) != "RIFF-ja-wav" {
			t.Errorf("unexpected wav: %q", wav)
		}
		gotDevice = deviceID
		close(playStart)
		select {
		case <-playRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	vm := NewVirtualMicTranslator(VirtualMicConfig{
		Speech: Config{
			TTSModel:             "cosyvoice",
			TTSVoice:             "ja-speaker",
			OutputDeviceID:       "BlackHole 2ch",
			VoiceCloneAuthorized: true,
			VoiceCloneRefPath:    "/tmp/ref.wav",
		},
	}, translator, tts, sink, nil)

	if snap := vm.Snapshot(); snap.State != VirtualMicIdle {
		t.Fatalf("initial state = %v, want Idle", snap.State)
	}
	if err := vm.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer vm.Stop()

	if snap := vm.Snapshot(); snap.State != VirtualMicListening {
		t.Fatalf("started state = %v, want Listening", snap.State)
	}

	// Partial updates display without triggering translation.
	vm.HandleSubtitle(1, "你好", false)
	if snap := vm.Snapshot(); snap.SourceText != "你好" || snap.State != VirtualMicListening {
		t.Fatalf("partial snapshot = %+v", snap)
	}

	// Finalized utterance enters Translating -> Speaking -> Listening.
	vm.HandleSubtitle(1, "你好，请多关照。", true)
	// Duplicate final utterance with same ID must be ignored.
	vm.HandleSubtitle(1, "你好，请多关照。", true)

	receive(t, transStart)
	if snap := vm.Snapshot(); snap.State != VirtualMicTranslating || snap.SourceText != "你好，请多关照。" {
		t.Fatalf("translating snapshot = %+v", snap)
	}
	close(transRelease)

	receive(t, playStart)
	if snap := vm.Snapshot(); snap.State != VirtualMicSpeaking || snap.TargetText != "こんにちは、よろしくお願いします。" {
		t.Fatalf("speaking snapshot = %+v", snap)
	}
	close(playRelease)

	waitUntil(t, func() bool { return vm.Snapshot().State == VirtualMicListening })

	if gotSrc != "zh" || gotDst != "ja" || gotIn != "你好，请多关照。" {
		t.Fatalf("translator args = (%q, %q, %q)", gotIn, gotSrc, gotDst)
	}
	if gotTTS != "こんにちは、よろしくお願いします。" || !gotAuth || gotRef != "/tmp/ref.wav" {
		t.Fatalf("tts got (%q, auth=%v, ref=%q)", gotTTS, gotAuth, gotRef)
	}
	if gotDevice != "BlackHole 2ch" {
		t.Fatalf("sink device = %q, want BlackHole 2ch", gotDevice)
	}

	vm.Stop()
	if snap := vm.Snapshot(); snap.State != VirtualMicIdle {
		t.Fatalf("stopped state = %v, want Idle", snap.State)
	}
}

func TestVirtualMicTranslatorFIFOAndErrorRecovery(t *testing.T) {
	var mu sync.Mutex
	var played []string

	translator := func(_ context.Context, text, src, dst string) (string, error) {
		if text == "坏掉的一句" {
			return "", errors.New("translator timeout")
		}
		if text == "空翻译" {
			return " ", nil
		}
		return dst + ":" + text, nil
	}
	tts := stubTTS(func(_ context.Context, text string, _ Config) ([]byte, error) {
		return []byte(text), nil
	})
	sink := stubSink(func(_ context.Context, wav []byte, _ string) error {
		mu.Lock()
		played = append(played, string(wav))
		mu.Unlock()
		return nil
	})

	vm := NewVirtualMicTranslator(VirtualMicConfig{
		SourceLang: "zh",
		TargetLang: "ja",
	}, translator, tts, sink, nil)
	if err := vm.Start(); err != nil {
		t.Fatal(err)
	}
	defer vm.Stop()

	vm.HandleSubtitle(1, "第一句", true)
	vm.HandleSubtitle(2, "坏掉的一句", true)
	vm.HandleSubtitle(4, "空翻译", true)
	vm.HandleSubtitle(3, "第三句", true)

	waitUntil(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(played) == 2 && vm.Snapshot().State == VirtualMicListening
	})

	mu.Lock()
	got := append([]string(nil), played...)
	mu.Unlock()
	if len(got) != 2 || got[0] != "ja:第一句" || got[1] != "ja:第三句" {
		t.Fatalf("played = %v, want [ja:第一句 ja:第三句]", got)
	}
	if snap := vm.Snapshot(); snap.LastError != "" || snap.TargetText != "ja:第三句" {
		t.Fatalf("snapshot after recovery = %+v", snap)
	}
	want := []TranslationTurn{{"第一句", "ja:第一句"}, {"第三句", "ja:第三句"}}
	snap := vm.Snapshot()
	if !slices.Equal(snap.History, want) {
		t.Fatalf("history = %v, want %v", snap.History, want)
	}
	snap.History[0].Original = "not shared"
	if !slices.Equal(vm.Snapshot().History, want) {
		t.Fatal("snapshot changes leaked back into history")
	}
	vm.ClearHistory()
	if snap := vm.Snapshot(); len(snap.History) != 0 || snap.TargetText != "ja:第三句" {
		t.Fatalf("clear should remove only the history: %+v", snap)
	}
}

func TestVirtualMicTranslatorSameLanguageBypassAndStopCancels(t *testing.T) {
	calledTranslator := false
	playing := make(chan struct{})
	canceled := make(chan struct{})

	vm := NewVirtualMicTranslator(VirtualMicConfig{
		SourceLang: "ja",
		TargetLang: "ja",
	}, func(_ context.Context, _, _, _ string) (string, error) {
		calledTranslator = true
		return "", nil
	}, stubTTS(func(_ context.Context, text string, _ Config) ([]byte, error) {
		return []byte(text), nil
	}), stubSink(func(ctx context.Context, _ []byte, _ string) error {
		close(playing)
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	}), nil)

	if err := vm.Start(); err != nil {
		t.Fatal(err)
	}
	vm.HandleSubtitle(1, "おはようございます", true)
	receive(t, playing)
	vm.Stop()
	receive(t, canceled)

	if calledTranslator {
		t.Fatal("translator should be bypassed when source and target languages match")
	}
	if snap := vm.Snapshot(); snap.State != VirtualMicIdle {
		t.Fatalf("state after stop = %v, want Idle", snap.State)
	}
}
