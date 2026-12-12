package native

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/practice"
)

type virtualMicState struct {
	device, endpoint, apiKey, model, voice, speed, reference string
	authorized                                               bool
	testCancel                                               context.CancelFunc
	testID                                                   uint64
	notice                                                   string
}

func (s *virtualMicState) config() (practice.Config, error) {
	cfg := practice.Config{
		TTSBaseURL: strings.TrimSpace(s.endpoint), TTSAPIKey: strings.TrimSpace(s.apiKey),
		TTSModel: strings.TrimSpace(s.model), TTSVoice: strings.TrimSpace(s.voice),
		OutputDeviceID: strings.TrimSpace(s.device), TTSSpeed: 1,
	}
	if cfg.TTSBaseURL != "" && strings.TrimSpace(s.speed) != "" {
		n, err := strconv.ParseFloat(strings.TrimSpace(s.speed), 64)
		if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return practice.Config{}, errors.New("invalid speech speed")
		}
		cfg.TTSSpeed = n
	}
	if s.authorized {
		cfg.VoiceCloneAuthorized = true
		cfg.VoiceCloneRefPath = strings.TrimSpace(s.reference)
	}
	return cfg, nil
}

func (a *App) stopVoiceTest() {
	s := &a.virtualMic
	if s.testCancel != nil {
		s.testCancel()
		s.testCancel = nil
		s.testID++
		s.notice = ""
	}
}

func (a *App) testVoice() {
	s := &a.virtualMic
	if s.testCancel != nil {
		return
	}
	sink := a.VoiceOutput
	if sink == nil {
		s.notice = a.tr("Audio playback is unavailable.")
		return
	}
	cfg, err := s.config()
	if err != nil {
		s.notice = a.tr("Enter a valid speech speed in Virtual Mic.")
		return
	}
	if cfg.TTSBaseURL == "" || cfg.TTSModel == "" {
		s.notice = a.tr("Enter a TTS endpoint and model to test the voice.")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.testCancel = cancel
	s.testID++
	id := s.testID
	s.notice = a.tr("Testing voice…")
	go func() {
		defer cancel()
		wav, err := (practice.OpenAITTSClient{}).Synthesize(ctx, "Hello! Let's practice speaking together.", cfg)
		if err == nil && ctx.Err() == nil {
			err = sink.PlayWAV(ctx, wav, cfg.OutputDeviceID)
		}
		a.update(func() {
			if id != s.testID {
				return
			}
			s.testCancel = nil
			if err == nil {
				s.notice = a.tr("Voice test complete.")
			} else {
				s.notice = a.tr("Voice test failed") + ": " + err.Error()
			}
		})
	}()
}

func (a *App) virtualMicPage(c *ui.Context, t *ui.Theme) {
	s, p := &a.virtualMic, pal(t)
	busy := s.testCancel != nil
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		a.toolbar(c, t, func() {
			toolbarTitle(c, t, a.tr("Virtual Mic"))
		}, nil)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(8, 16, 16, 16).Gap(12).Children(func() {
				ui.Text(c, a.tr("Output routing")).TextColor(p.Label).FontWeight(600)
				kit.Group(c, t, func() {
					ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
						a.voiceField(c, t, &s.device, a.tr("Virtual audio device name or ID"), "", busy, false)
						ui.Text(c, a.tr("The built-in player uses the system default. Leave the device field blank and set the virtual cable as your system output; explicit device IDs require a device-aware player.")).TextColor(p.Label2).FontSize(12)
						ui.Text(c, a.tr("macOS: Install BlackHole 2ch separately. Select BlackHole 2ch as system output and as the microphone in your meeting app.")).TextColor(p.Label2).FontSize(12)
						ui.Text(c, a.tr("Windows: Install VB-CABLE. Select CABLE Input as system output and CABLE Output as the microphone in your meeting app.")).TextColor(p.Label2).FontSize(12)
					})
				})
				ui.Text(c, a.tr("TTS & Voice Cloning")).TextColor(p.Label).FontWeight(600)
				kit.Group(c, t, func() {
					ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() {
						a.voiceField(c, t, &s.endpoint, a.tr("TTS endpoint URL"), "http://127.0.0.1:8080/v1", busy, false)
						ui.Text(c, a.tr("Use an OpenAI-compatible speech endpoint, such as a local cosyvoice.cpp or PocketTTS.cpp server.")).TextColor(p.Label2).FontSize(12)
						a.voiceField(c, t, &s.apiKey, a.tr("TTS API key"), "", busy, true)
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							a.voiceField(c, t, &s.model, a.tr("TTS model"), "", busy, false).Grow(1).Basis(0)
							a.voiceField(c, t, &s.voice, a.tr("TTS voice"), "", busy, false).Grow(1).Basis(0)
							a.voiceField(c, t, &s.speed, a.tr("Speech speed"), "1", busy, false).Grow(1).Basis(0)
						})
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							label := a.tr("Authorized Voice Clone")
							kit.Switch(c.Key("authorize-voice-clone"), t, &s.authorized, label).Disabled(busy)
							ui.Text(c, label).FontSize(13).TextColor(p.Label)
						})
						ui.Text(c, a.tr("Only use a voice you own or have permission to clone. When enabled, the reference audio is sent to your configured TTS endpoint.")).TextColor(p.Label2).FontSize(12)
						a.voiceField(c, t, &s.reference, a.tr("Reference audio path"), "", busy || !s.authorized, false)
					})
				})
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					if busy {
						if kit.Button(c.Key("cancel-voice-test"), t, kit.Secondary, nil, a.tr("Cancel"), false).Clicked() {
							a.stopVoiceTest()
						}
					} else if kit.Button(c.Key("test-voice"), t, kit.Primary, nil, a.tr("Test Voice"), false).Clicked() {
						a.testVoice()
					}
					if s.notice != "" {
						ui.Text(c, s.notice).Grow(1).MinWidth(0).TextColor(p.Label2).FontSize(12)
					}
				})
			})
		})
	})
}

func (a *App) voiceField(c *ui.Context, t *ui.Theme, value *string, label, placeholder string, disabled, secret bool) ui.Element {
	return ui.Column(c.Key(label)).FillWidth().MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(pal(t).Label2).SingleLine()
		ui.Row(c).FillWidth().Children(func() {
			input := kit.Field(c, t, value, label, nil).Placeholder(placeholder).Disabled(disabled)
			if secret {
				input.Password()
			}
		})
	})
}
