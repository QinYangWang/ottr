package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	localURL, japaneseURL func(context.Context) (string, error)
}

func (c voiceTTSClient) localSpeech(language string) (func(context.Context) (string, error), string) {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "ja", "japanese":
		return c.japaneseURL, japaneseTTSModel
	default:
		return c.localURL, englishTTSModel
	}
}

func (c voiceTTSClient) Warm(ctx context.Context, cfg practice.Config) error {
	if strings.TrimSpace(cfg.TTSBaseURL) != "" || cfg.VoiceCloneRefPath != "" {
		return nil
	}
	resolve, _ := c.localSpeech(cfg.TargetLanguage)
	_, err := resolve(ctx)
	return err
}

func (c voiceTTSClient) Synthesize(ctx context.Context, text string, cfg practice.Config) ([]byte, error) {
	if strings.TrimSpace(cfg.TTSBaseURL) == "" {
		if cfg.VoiceCloneRefPath != "" {
			return nil, errors.New("configure an external TTS endpoint to use voice cloning")
		}
		resolve, model := c.localSpeech(cfg.TargetLanguage)
		baseURL, err := resolve(ctx)
		if err != nil {
			return nil, fmt.Errorf("start built-in TTS: %w", err)
		}
		cfg.TTSBaseURL, cfg.TTSAPIKey, cfg.TTSVoice = baseURL, "", ""
		if strings.TrimSpace(cfg.TTSModel) == "" {
			cfg.TTSModel = model
		}
		return (practice.CrispPresetTTSClient{}).Synthesize(ctx, text, cfg)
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
