package main

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/audio"

	"ottr/internal/capture"
)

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
