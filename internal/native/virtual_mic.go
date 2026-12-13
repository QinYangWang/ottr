package native

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/native/kit"
	"ottr/internal/practice"
)

type virtualMicState struct {
	sourceLang, targetLang                                   string
	device, endpoint, apiKey, model, voice, speed, reference string
	outputs                                                  []capture.OutputDevice
	authorized                                               bool
	testCancel                                               context.CancelFunc
	testID                                                   uint64
	notice                                                   string
	live                                                     *virtualMicLive
	lastSource, lastTarget                                   string
	liveNotice                                               string
}

type virtualMicLive struct {
	translator *practice.VirtualMicTranslator
	stopMic    func()
	stopped    bool
}

func (s *virtualMicState) ensureDefaults() {
	if s.sourceLang == "" {
		s.sourceLang = "zh"
	}
	if s.targetLang == "" {
		s.targetLang = "ja"
	}
}

func (s *virtualMicState) config() (practice.Config, error) {
	cfg := practice.Config{
		TTSBaseURL: strings.TrimSpace(s.endpoint), TTSAPIKey: strings.TrimSpace(s.apiKey),
		TTSModel: strings.TrimSpace(s.model), TTSVoice: strings.TrimSpace(s.voice),
		OutputDeviceID: strings.TrimSpace(s.device), TTSSpeed: 1,
	}
	if strings.TrimSpace(s.speed) != "" {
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

func (a *App) virtualMicTranslator() practice.TextTranslator {
	if a.VoiceTranslate != nil {
		return a.VoiceTranslate
	}
	send := a.liveSendFunc()
	if send == nil {
		return nil
	}
	return func(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
		out, err := send(ctx, []string{text}, sourceLang, targetLang)
		if err != nil {
			return "", err
		}
		if len(out) == 0 {
			return "", nil
		}
		return out[0], nil
	}
}

func (a *App) virtualMicTTS() practice.TTSClient {
	if a.VoiceTTS != nil {
		return a.VoiceTTS
	}
	return practice.OpenAITTSClient{}
}

func needsTTSEndpoint(cfg practice.Config, tts practice.TTSClient) bool {
	_, externalOnly := tts.(practice.OpenAITTSClient)
	return (externalOnly && cfg.TTSBaseURL == "") ||
		((externalOnly || cfg.TTSBaseURL != "") && cfg.TTSModel == "")
}

func (a *App) startVirtualMic() {
	s := &a.virtualMic
	s.ensureDefaults()
	if s.live != nil || s.testCancel != nil {
		return
	}
	if a.ListenMicrophone == nil {
		s.liveNotice = a.tr("Microphone or live speech recognition is unavailable.")
		return
	}
	translator := a.virtualMicTranslator()
	if translator == nil {
		s.liveNotice = a.tr("Translation service is unavailable.")
		return
	}
	if a.VoiceOutput == nil {
		s.liveNotice = a.tr("Audio playback is unavailable.")
		return
	}
	cfg, err := s.config()
	if err != nil {
		s.liveNotice = a.tr("Enter a valid speech speed in Virtual Mic.")
		return
	}
	tts := a.virtualMicTTS()
	if needsTTSEndpoint(cfg, tts) {
		s.liveNotice = a.tr("Enter a TTS endpoint and model to start Virtual Mic.")
		return
	}
	cfg.TargetLanguage = s.targetLang

	vm := practice.NewVirtualMicTranslator(
		practice.VirtualMicConfig{
			SourceLang: s.sourceLang,
			TargetLang: s.targetLang,
			Speech:     cfg,
		},
		translator,
		tts,
		a.VoiceOutput,
		func() { a.update(func() {}) },
	)
	if err := vm.Start(); err != nil {
		s.liveNotice = err.Error()
		return
	}

	run := &virtualMicLive{translator: vm}
	s.live = run
	s.liveNotice = ""
	device := a.microphone.ID
	go func() {
		stop, err := a.ListenMicrophone(device, func(sub asr.LiveSubtitle) {
			if sub.Error != "" {
				a.update(func() { a.virtualMicError(run, sub.Error) })
				return
			}
			vm.HandleSubtitle(sub.Utterance, sub.Text, sub.Final)
		})
		a.update(func() {
			if err != nil || stop == nil {
				if !run.stopped {
					detail := ""
					if err != nil {
						detail = err.Error()
					}
					a.virtualMicError(run, detail)
				}
				if stop != nil {
					go stop()
				}
				return
			}
			run.stopMic = stop
			if run.stopped {
				go stop()
			}
		})
	}()
}

func (a *App) virtualMicError(run *virtualMicLive, detail string) {
	s := &a.virtualMic
	if s.live != run || run.stopped {
		return
	}
	a.stopVirtualMic()
	s.liveNotice = a.tr("Microphone or live speech recognition is unavailable.")
	if detail != "" {
		s.liveNotice += " " + detail
	}
}

func (a *App) stopVirtualMic() {
	s := &a.virtualMic
	run := s.live
	if run == nil {
		return
	}
	run.stopped = true
	s.live = nil
	snap := run.translator.Snapshot()
	if snap.SourceText != "" {
		s.lastSource = snap.SourceText
	}
	if snap.TargetText != "" {
		s.lastTarget = snap.TargetText
	}
	stopMic := run.stopMic
	run.stopMic = nil
	go func() {
		if stopMic != nil {
			stopMic()
		}
		run.translator.Stop()
		a.update(func() {})
	}()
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
	if s.testCancel != nil || s.live != nil {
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
	tts := a.virtualMicTTS()
	if needsTTSEndpoint(cfg, tts) {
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
		wav, err := tts.Synthesize(ctx, "Hello! Let's practice speaking together.", cfg)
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

func (a *App) virtualMicLanguageOptions(includeAuto bool) []kit.SelectOption[string] {
	var options []kit.SelectOption[string]
	if includeAuto {
		options = append(options, kit.SelectOption[string]{Value: "auto", Label: a.tr("Auto")})
	}
	for _, l := range langs {
		options = append(options, kit.SelectOption[string]{Value: l.code, Label: l.name})
	}
	return options
}

func (a *App) virtualMicStatus(snap practice.VirtualMicSnapshot) string {
	if a.virtualMic.live == nil {
		return a.tr("Idle")
	}
	if a.virtualMic.live.stopMic == nil {
		return a.tr("Starting…")
	}
	switch snap.State {
	case practice.VirtualMicTranslating:
		return a.tr("Translating")
	case practice.VirtualMicSpeaking:
		return a.tr("Speaking")
	case practice.VirtualMicListening:
		return a.tr("Listening")
	default:
		return a.tr("Idle")
	}
}

func (a *App) virtualMicPage(c *ui.Context, t *ui.Theme) {
	s, p := &a.virtualMic, pal(t)
	s.ensureDefaults()
	liveActive := s.live != nil
	testBusy := s.testCancel != nil
	busy := liveActive || testBusy
	var snap practice.VirtualMicSnapshot
	if liveActive {
		snap = s.live.translator.Snapshot()
		c.After(50 * time.Millisecond)
	}
	sourceText := snap.SourceText
	if sourceText == "" {
		sourceText = s.lastSource
	}
	targetText := snap.TargetText
	if targetText == "" {
		targetText = s.lastTarget
	}
	liveNotice := s.liveNotice
	if liveNotice == "" && snap.LastError != "" {
		liveNotice = snap.LastError
	}
	status := a.virtualMicStatus(snap)

	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		a.toolbar(c, t, func() {
			toolbarTitle(c, t, a.tr("Virtual Mic"))
		}, nil)
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(8, 16, 12, 16).Gap(8).Children(func() {
				kit.Group(c, t, func() {
					ui.Column(c).FillWidth().Padding(10).Gap(8).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, a.tr("Live Translation")).Grow(1).MinWidth(0).TextColor(p.Label).FontWeight(600)
							voiceStatusPill(c, t, status, liveActive)
						})
						ui.Text(c, a.tr("AI-generated audio. Notify meeting participants.")).TextColor(p.Label2).FontSize(11)
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.End).Children(func() {
							clearCaptions := func() { s.lastSource, s.lastTarget = "", "" }
							practiceSelect(c, t, a.tr("Source"), &s.sourceLang, a.virtualMicLanguageOptions(true), busy, clearCaptions)
							if kit.Button(c.Key("swap-virtual-mic"), t, kit.Secondary, nil, a.tr("Swap ⇄"), false).
								Disabled(busy || s.sourceLang == "auto" || s.sourceLang == s.targetLang).Clicked() {
								s.sourceLang, s.targetLang = s.targetLang, s.sourceLang
								clearCaptions()
								a.warmVoice(s.targetLang)
							}
							practiceSelect(c, t, a.tr("Target"), &s.targetLang, a.virtualMicLanguageOptions(false), busy, func() {
								clearCaptions()
								a.warmVoice(s.targetLang)
							})
							if liveActive {
								if kit.Button(c.Key("stop-virtual-mic"), t, kit.Primary, iconStopSolid, a.tr("Stop"), false).Clicked() {
									a.stopVirtualMic()
								}
							} else {
								if kit.Button(c.Key("start-virtual-mic"), t, kit.Primary, iconMic, a.tr("Start"), testBusy).Clicked() {
									a.startVirtualMic()
								}
							}
						})
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Stretch).Children(func() {
							a.virtualMicCaptionBox(c, t, "vm-source-box", a.tr("Original"), sourceText, p.Label2)
							a.virtualMicCaptionBox(c, t, "vm-target-box", a.tr("Translated"), targetText, p.AccentInk)
						})
						if liveNotice != "" {
							ui.Text(c, liveNotice).TextColor(p.Label2).FontSize(12)
						}
					})
				})
				kit.Group(c, t, func() {
					ui.Column(c).FillWidth().Padding(10).Gap(6).Children(func() {
						ui.Text(c, a.tr("Settings")).Role(ui.RoleHeading).TextColor(p.Label).FontWeight(600)
						a.virtualMicOutputSelect(c, t, busy)
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							placeholder := "http://127.0.0.1:8080/v1"
							if a.VoiceTTS != nil {
								placeholder = a.tr("Built-in CrispASR")
							}
							a.voiceField(c, t, &s.endpoint, a.tr("TTS URL"), placeholder, busy, false).Grow(1).Basis(0)
							a.voiceField(c, t, &s.apiKey, a.tr("API Key"), "", busy, true).Grow(1).Basis(0)
						})
						ui.Row(c).FillWidth().Gap(8).Children(func() {
							a.voiceField(c, t, &s.model, a.tr("Model"), "", busy, false).Grow(1).Basis(0)
							a.voiceField(c, t, &s.voice, a.tr("Voice"), "", busy, false).Grow(1).Basis(0)
							a.voiceField(c, t, &s.speed, a.tr("Speed"), "1", busy, false).Grow(1).Basis(0)
						})
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							label := a.tr("Voice Clone")
							kit.Switch(c.Key("authorize-voice-clone"), t, &s.authorized, label).
								Tooltip(a.tr("Authorized voices only. Reference audio is sent to TTS.")).Disabled(busy)
							ui.Text(c, label).FontSize(13).TextColor(p.Label)
						})
						a.voiceField(c, t, &s.reference, a.tr("Reference audio"), "", busy || !s.authorized, false)
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							if testBusy {
								if kit.Button(c.Key("cancel-voice-test"), t, kit.Secondary, nil, a.tr("Cancel"), false).Clicked() {
									a.stopVoiceTest()
								}
							} else if kit.Button(c.Key("test-voice"), t, kit.Secondary, nil, a.tr("Test"), false).Disabled(liveActive).Clicked() {
								a.testVoice()
							}
							if s.notice != "" {
								ui.Text(c, s.notice).Grow(1).MinWidth(0).TextColor(p.Label2).FontSize(12)
							}
						})
					})
				})
			})
		})
	})
}

func (a *App) virtualMicOutputSelect(c *ui.Context, t *ui.Theme, busy bool) {
	s := &a.virtualMic
	label := a.tr("Output")
	options := []kit.SelectOption[string]{{Label: a.tr("System default")}}
	seen := map[string]bool{"": true}
	for _, device := range s.outputs {
		if !seen[device.ID] {
			options = append(options, kit.SelectOption[string]{Value: device.ID, Label: device.Name})
			seen[device.ID] = true
		}
	}
	if !seen[s.device] {
		options = append(options, kit.SelectOption[string]{Value: s.device, Label: s.device})
	}
	ui.Column(c.Key("virtual-mic-output")).FillWidth().MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(pal(t).Label2).SingleLine()
		if busy {
			for _, option := range options {
				if option.Value == s.device {
					ui.Text(c, option.Label).Height(kit.ControlHeight).FontSize(13).SingleLine()
					break
				}
			}
		} else {
			kit.Select(c, t, &s.device, options, kit.SelectStyle{Name: label}, func(string) {})
		}
	})
}

func (a *App) virtualMicCaptionBox(c *ui.Context, t *ui.Theme, key, label, value string, headingInk ui.Color) {
	p := pal(t)
	ui.Column(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Radius(kit.RadiusCard).Background(p.Cell).
		Border(1, p.Separator).Padding(8, 10).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(headingInk).SingleLine()
		if value != "" {
			ui.Text(c, value).FontSize(13).TextColor(p.Label)
		} else {
			ui.Text(c, "—").FontSize(13).TextColor(p.Label3)
		}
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
