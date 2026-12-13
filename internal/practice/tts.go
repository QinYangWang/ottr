package practice

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type TTSClient interface {
	Synthesize(ctx context.Context, text string, cfg Config) ([]byte, error)
}

type AudioSink interface {
	PlayWAV(ctx context.Context, wav []byte, deviceID string) error
}

type speechBuffer struct {
	strings.Builder
	emitted bool
}

func (b *speechBuffer) write(delta string, emit func(string)) {
	const sentences, clauses = ".!?。！？\n", ",，;；"
	for {
		breaks := sentences
		if !b.emitted {
			breaks += clauses
		}
		i := strings.IndexAny(delta, breaks)
		if i < 0 {
			b.WriteString(delta)
			return
		}
		mark, size := utf8.DecodeRuneInString(delta[i:])
		b.WriteString(delta[:i+size])
		delta = delta[i+size:]
		text := strings.TrimSpace(b.String())
		if strings.ContainsRune(clauses, mark) && utf8.RuneCountInString(strings.TrimSpace(strings.TrimSuffix(text, string(mark)))) < 24 {
			continue
		}
		if strings.Trim(text, sentences+clauses+" \t\r") != "" {
			b.emitted = true
			emit(text)
		}
		b.Reset()
	}
}

func playSentences(ctx context.Context, sentences <-chan string, cfg Config, tts TTSClient, sink AudioSink, speaking func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	audio := make(chan []byte)
	synthesized := make(chan error, 1)
	go func() {
		defer close(audio)
		synthesized <- synthesizeSentences(ctx, sentences, cfg, tts, audio)
	}()
	for wav := range audio {
		if err := ctx.Err(); err != nil {
			cancel()
			<-synthesized
			return err
		}
		speaking()
		if err := sink.PlayWAV(ctx, wav, cfg.OutputDeviceID); err != nil {
			cancel()
			<-synthesized
			return err
		}
	}
	return <-synthesized
}

func synthesizeSentences(ctx context.Context, sentences <-chan string, cfg Config, tts TTSClient, audio chan<- []byte) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case text, ok := <-sentences:
			if !ok {
				return ctx.Err()
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			wav, err := tts.Synthesize(ctx, text, cfg)
			if err != nil {
				return err
			}
			select {
			case audio <- wav:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

type OpenAITTSClient struct{}

type CrispPresetTTSClient struct{}

type CrispCloneTTSClient struct {
	VoiceDir string
}

var speechClient = newHTTPClient(2 * time.Minute)

var crispSpeechClient = &http.Client{
	Timeout:       2 * time.Minute,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: speechClient.CheckRedirect,
}

const (
	maxReferenceBytes = 10 << 20
	maxSpeechBytes    = 32 << 20
)

func (OpenAITTSClient) Synthesize(ctx context.Context, text string, cfg Config) ([]byte, error) {
	return synthesizeWAV(ctx, speechClient, text, cfg, false, "")
}

func (CrispPresetTTSClient) Synthesize(ctx context.Context, text string, cfg Config) ([]byte, error) {
	if cfg.VoiceCloneRefPath != "" {
		return nil, errors.New("practice speech: a built-in preset cannot use a reference recording")
	}
	return synthesizeWAV(ctx, crispSpeechClient, text, cfg, true, "")
}

func (c CrispCloneTTSClient) Synthesize(ctx context.Context, text string, cfg Config) ([]byte, error) {
	if !cfg.VoiceCloneAuthorized {
		return nil, errors.New("practice speech: voice cloning requires authorization")
	}
	if c.VoiceDir == "" || cfg.VoiceCloneRefPath == "" {
		return nil, errors.New("practice speech: a local voice directory and reference recording are required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ref, err := readReference(cfg.VoiceCloneRefPath)
	if err != nil {
		return nil, err
	}
	if len(ref) < 44 || string(ref[:4]) != "RIFF" || string(ref[8:12]) != "WAVE" {
		return nil, errors.New("practice speech: built-in voice cloning requires WAV reference audio")
	}
	f, err := os.CreateTemp(c.VoiceDir, "voice-*.wav")
	if err != nil {
		return nil, errors.New("practice speech: cannot stage reference audio")
	}
	defer os.Remove(f.Name())
	_, err = f.Write(ref)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return nil, errors.New("practice speech: cannot stage reference audio")
	}
	cfg.TTSVoice = strings.TrimSuffix(filepath.Base(f.Name()), ".wav")
	cfg.VoiceCloneRefPath = ""
	return synthesizeWAV(ctx, crispSpeechClient, text, cfg, false, "I have the speaker's permission to use their voice, or it is my own.")
}

func synthesizeWAV(ctx context.Context, client *http.Client, text string, cfg Config, crispPreset bool, consent string) ([]byte, error) {
	if strings.TrimSpace(text) == "" || strings.TrimSpace(cfg.TTSModel) == "" {
		return nil, errors.New("practice speech: text and a TTS model are required")
	}
	endpoint, err := apiEndpoint(cfg.TTSBaseURL, "/audio/speech")
	if err != nil {
		return nil, err
	}
	speed := cfg.TTSSpeed
	if speed == 0 {
		speed = 1
	}
	if speed < 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		return nil, errors.New("practice speech: speed must be positive and finite")
	}
	request := struct {
		Model              string  `json:"model"`
		Input              string  `json:"input"`
		Voice              string  `json:"voice"`
		Speed              float64 `json:"speed"`
		ResponseFormat     string  `json:"response_format"`
		ReferenceAudio     string  `json:"reference_audio,omitempty"`
		SpokenDisclaimer   *bool   `json:"spoken_disclaimer,omitempty"`
		MarkingAttestation string  `json:"marking_attestation,omitempty"`
		ConsentAttestation string  `json:"consent_attestation,omitempty"`
	}{Model: cfg.TTSModel, Input: text, Voice: cfg.TTSVoice, Speed: speed, ResponseFormat: "wav", ConsentAttestation: consent}
	if crispPreset {
		spoken := false
		request.SpokenDisclaimer = &spoken
		request.MarkingAttestation = "Ottr visibly labels this speech as AI-generated and tells users to notify meeting participants."
	}
	if cfg.VoiceCloneRefPath != "" {
		if !cfg.VoiceCloneAuthorized {
			return nil, errors.New("practice speech: voice cloning requires authorization")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ref, err := readReference(cfg.VoiceCloneRefPath)
		if err != nil {
			return nil, err
		}
		request.ReferenceAudio = base64.StdEncoding.EncodeToString(ref)
	}
	resp, err := postJSON(ctx, client, endpoint, cfg.TTSAPIKey, nil, request)
	if err != nil {
		return nil, fmt.Errorf("practice speech: %w", err)
	}
	defer resp.Body.Close()
	wav, err := readAudio(resp.Body, maxSpeechBytes)
	if err != nil {
		return nil, fmt.Errorf("practice speech: %w", err)
	}
	return wav, nil
}

func readReference(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("practice speech: reference audio must be a readable regular file")
	}
	if info.Size() > maxReferenceBytes {
		return nil, errors.New("practice speech: reference audio is too large")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("practice speech: cannot open reference audio")
	}
	defer f.Close()
	data, err := readAudio(f, maxReferenceBytes)
	if err != nil {
		if _, ok := errors.AsType[*os.PathError](err); ok {
			return nil, errors.New("practice speech: cannot read reference audio")
		}
		return nil, fmt.Errorf("practice speech: reference audio: %w", err)
	}
	return data, nil
}

func readAudio(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("could not read audio: %w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("empty audio")
	}
	if int64(len(data)) > limit {
		return nil, errors.New("audio is too large")
	}
	return data, nil
}
