package practice

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
)

// VirtualMicState describes the real-time speech-to-speech translator stage.
type VirtualMicState uint8

const (
	VirtualMicIdle VirtualMicState = iota
	VirtualMicListening
	VirtualMicTranslating
	VirtualMicSpeaking
)

// TextTranslator translates one finalized spoken utterance from sourceLang into targetLang.
type TextTranslator func(ctx context.Context, text, sourceLang, targetLang string) (string, error)

// VirtualMicConfig configures a live speech-to-speech Virtual Mic session.
type VirtualMicConfig struct {
	SourceLang string
	TargetLang string
	Speech     Config
}

// VirtualMicSnapshot is a thread-safe view of the live translator's latest state.
type VirtualMicSnapshot struct {
	State      VirtualMicState
	SourceText string
	TargetText string
	LastError  string
	History    []TranslationTurn
}

type TranslationTurn struct {
	Original, Translated string
}

const virtualMicQueueLimit = 16

// VirtualMicTranslator turns finalized microphone utterances into translated
// target-language speech routed to an AudioSink.
type VirtualMicTranslator struct {
	mu         sync.Mutex
	cfg        VirtualMicConfig
	translator TextTranslator
	tts        TTSClient
	sink       AudioSink
	onChange   func()

	running    bool
	state      VirtualMicState
	sourceText string
	targetText string
	lastError  string
	history    []TranslationTurn

	seenFinal map[int64]bool
	queue     []string
	wake      chan struct{}
	cancel    context.CancelFunc
	done      chan struct{}
}

// NewVirtualMicTranslator creates a live speech-to-speech translator.
// SourceLang defaults to "zh" (Chinese) and TargetLang defaults to "ja" (Japanese).
func NewVirtualMicTranslator(cfg VirtualMicConfig, translator TextTranslator, tts TTSClient, sink AudioSink, onChange func()) *VirtualMicTranslator {
	cfg.SourceLang = strings.TrimSpace(cfg.SourceLang)
	cfg.TargetLang = strings.TrimSpace(cfg.TargetLang)
	if cfg.SourceLang == "" {
		cfg.SourceLang = "zh"
	}
	if cfg.TargetLang == "" {
		cfg.TargetLang = "ja"
	}
	return &VirtualMicTranslator{
		cfg:        cfg,
		translator: translator,
		tts:        tts,
		sink:       sink,
		onChange:   onChange,
		seenFinal:  make(map[int64]bool),
		wake:       make(chan struct{}, 1),
	}
}

// Start begins processing finalized utterances and moves the state to Listening.
func (v *VirtualMicTranslator) Start() error {
	v.mu.Lock()
	if v.running {
		v.mu.Unlock()
		return nil
	}
	if v.translator == nil {
		v.mu.Unlock()
		return errors.New("virtual mic: translator is required")
	}
	if v.tts == nil {
		v.mu.Unlock()
		return errors.New("virtual mic: TTS client is required")
	}
	if v.sink == nil {
		v.mu.Unlock()
		return errors.New("virtual mic: audio sink is required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	v.running = true
	v.state = VirtualMicListening
	v.lastError = ""
	v.queue = nil
	clear(v.seenFinal)
	v.cancel = cancel
	v.done = done
	v.mu.Unlock()

	v.notify()
	go v.loop(ctx, done)
	return nil
}

// Stop cancels any in-flight translation or playback, waits for the worker to
// exit, and returns to Idle.
func (v *VirtualMicTranslator) Stop() {
	v.mu.Lock()
	if !v.running {
		v.mu.Unlock()
		return
	}
	v.running = false
	v.queue = nil
	cancel := v.cancel
	done := v.done
	v.cancel = nil
	v.done = nil
	v.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	v.signal()
	if done != nil {
		<-done
	}

	v.mu.Lock()
	v.state = VirtualMicIdle
	v.mu.Unlock()
	v.notify()
}

// Snapshot returns the current state, latest source/target text, and last error.
func (v *VirtualMicTranslator) Snapshot() VirtualMicSnapshot {
	v.mu.Lock()
	defer v.mu.Unlock()
	return VirtualMicSnapshot{
		State:      v.state,
		SourceText: v.sourceText,
		TargetText: v.targetText,
		LastError:  v.lastError,
		History:    slices.Clone(v.history),
	}
}

func (v *VirtualMicTranslator) ClearHistory() {
	v.mu.Lock()
	v.history = nil
	v.mu.Unlock()
	v.notify()
}

// HandleSubtitle ingests a live ASR subtitle event. Partial results update the
// displayed source utterance; finalized utterances are queued for translation,
// TTS synthesis, and virtual-mic playback.
func (v *VirtualMicTranslator) HandleSubtitle(utterance int64, text string, final bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	v.mu.Lock()
	if !v.running {
		v.mu.Unlock()
		return
	}
	if !final {
		if v.state == VirtualMicListening {
			v.sourceText = text
		}
		v.mu.Unlock()
		v.notify()
		return
	}
	if utterance > 0 {
		if v.seenFinal[utterance] {
			v.mu.Unlock()
			return
		}
		v.seenFinal[utterance] = true
	}
	if v.state == VirtualMicListening {
		v.sourceText = text
	}
	if len(v.queue) >= virtualMicQueueLimit {
		v.queue = v.queue[1:]
	}
	v.queue = append(v.queue, text)
	v.mu.Unlock()

	v.signal()
	v.notify()
}

func (v *VirtualMicTranslator) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	for {
		text, ok := v.nextItem(ctx)
		if !ok {
			return
		}
		v.processUtterance(ctx, text)
	}
}

func (v *VirtualMicTranslator) nextItem(ctx context.Context) (string, bool) {
	for {
		v.mu.Lock()
		if !v.running || ctx.Err() != nil {
			v.mu.Unlock()
			return "", false
		}
		if len(v.queue) > 0 {
			text := v.queue[0]
			v.queue = v.queue[1:]
			v.mu.Unlock()
			return text, true
		}
		if v.state != VirtualMicListening {
			v.state = VirtualMicListening
			v.mu.Unlock()
			v.notify()
		} else {
			v.mu.Unlock()
		}

		select {
		case <-ctx.Done():
			return "", false
		case <-v.wake:
		}
	}
}

func (v *VirtualMicTranslator) processUtterance(ctx context.Context, text string) {
	v.mu.Lock()
	if !v.running || ctx.Err() != nil {
		v.mu.Unlock()
		return
	}
	v.sourceText = text
	v.lastError = ""
	v.state = VirtualMicTranslating
	cfg := v.cfg
	translator, tts, sink := v.translator, v.tts, v.sink
	v.mu.Unlock()
	v.notify()

	var translated string
	var err error
	if cfg.SourceLang != "auto" && strings.EqualFold(cfg.SourceLang, cfg.TargetLang) {
		translated = text
	} else {
		translated, err = translator(ctx, text, cfg.SourceLang, cfg.TargetLang)
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		v.recordError(err)
		return
	}
	translated = strings.TrimSpace(translated)
	if translated == "" {
		v.setListening()
		return
	}

	v.mu.Lock()
	if !v.running || ctx.Err() != nil {
		v.mu.Unlock()
		return
	}
	v.targetText = translated
	v.history = append(v.history, TranslationTurn{Original: text, Translated: translated})
	v.state = VirtualMicSpeaking
	v.mu.Unlock()
	v.notify()

	wav, err := tts.Synthesize(ctx, translated, cfg.Speech)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		v.recordError(err)
		return
	}
	if err := sink.PlayWAV(ctx, wav, cfg.Speech.OutputDeviceID); err != nil {
		if ctx.Err() != nil {
			return
		}
		v.recordError(err)
		return
	}
	v.setListening()
}

func (v *VirtualMicTranslator) recordError(err error) {
	v.mu.Lock()
	if !v.running {
		v.mu.Unlock()
		return
	}
	v.lastError = err.Error()
	v.state = VirtualMicListening
	v.mu.Unlock()
	v.notify()
}

func (v *VirtualMicTranslator) setListening() {
	v.mu.Lock()
	if !v.running {
		v.mu.Unlock()
		return
	}
	v.state = VirtualMicListening
	v.mu.Unlock()
	v.notify()
}

func (v *VirtualMicTranslator) signal() {
	select {
	case v.wake <- struct{}{}:
	default:
	}
}

func (v *VirtualMicTranslator) notify() {
	if v.onChange != nil {
		v.onChange()
	}
}
