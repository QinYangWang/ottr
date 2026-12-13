package main

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/audio"

	"ottr/internal/capture"
	"ottr/internal/practice"
)

const (
	englishTTSModel  = "piper"
	japaneseTTSModel = "irodori-tts"
)

type voiceTTSClient struct {
	local, japanese, kokoro localVoiceServer
	voiceDir, voiceKey      string
}

type localVoiceServer interface {
	BaseURL(context.Context) (string, error)
	Synthesize(context.Context, func(string) ([]byte, error)) ([]byte, error)
}

func (c voiceTTSClient) localSpeech(cfg practice.Config) (localVoiceServer, string) {
	backend := cfg.TTSBackend
	if backend == "" {
		switch strings.ToLower(strings.TrimSpace(cfg.TargetLanguage)) {
		case "ja", "japanese":
			backend = japaneseTTSModel
		}
	}
	switch backend {
	case japaneseTTSModel:
		return c.japanese, japaneseTTSModel
	case "kokoro":
		return c.kokoro, "kokoro"
	default:
		return c.local, englishTTSModel
	}
}

func (c voiceTTSClient) Warm(ctx context.Context, cfg practice.Config) error {
	if strings.TrimSpace(cfg.TTSBaseURL) != "" || cfg.VoiceCloneRefPath != "" {
		return nil
	}
	server, _ := c.localSpeech(cfg)
	_, err := server.BaseURL(ctx)
	return err
}

func (c voiceTTSClient) Synthesize(ctx context.Context, text string, cfg practice.Config) ([]byte, error) {
	if strings.TrimSpace(cfg.TTSBaseURL) == "" {
		server, model := c.localSpeech(cfg)
		cloning := cfg.VoiceCloneRefPath != ""
		if cloning && !cfg.VoiceCloneAuthorized {
			return nil, errors.New("voice cloning requires authorization")
		}
		if cloning && (model != japaneseTTSModel || c.voiceDir == "") {
			return nil, errors.New("built-in voice cloning requires an available Irodori voice server")
		}
		cfg.TTSAPIKey, cfg.TTSVoice = "", ""
		if strings.TrimSpace(cfg.TTSModel) == "" {
			cfg.TTSModel = model
		}
		if model == japaneseTTSModel {
			cfg.TTSAPIKey = c.voiceKey
		}
		return server.Synthesize(ctx, func(baseURL string) ([]byte, error) {
			cfg.TTSBaseURL = baseURL
			if cloning {
				return (practice.CrispCloneTTSClient{VoiceDir: c.voiceDir}).Synthesize(ctx, text, cfg)
			}
			return (practice.CrispPresetTTSClient{}).Synthesize(ctx, text, cfg)
		})
	}
	return (practice.OpenAITTSClient{}).Synthesize(ctx, text, cfg)
}

type defaultVoiceOutput struct{}

func (defaultVoiceOutput) PlayWAV(ctx context.Context, wav []byte, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deviceID = strings.TrimSpace(deviceID); deviceID != "" {
		return capture.PlayWAVToDevice(ctx, wav, deviceID)
	}
	decoder, format, err := audio.NewDecoder(bytes.NewReader(wav))
	if err != nil {
		return err
	}
	if format != "wav" {
		return errors.New("the speech endpoint did not return WAV audio")
	}
	if decoder.Len() == 0 {
		return errors.New("the speech endpoint returned an empty WAV")
	}
	player := audio.NewPlayer(decoder)
	defer player.Close()
	done := make(chan struct{}, 1)
	off := player.OnEnd(func() {
		select {
		case done <- struct{}{}:
		default:
		}
	})
	defer off()
	player.Play()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return audio.Err()
	}
}
