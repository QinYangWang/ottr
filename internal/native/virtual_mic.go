package native

import (
	"context"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/native/kit"
	"ottr/internal/practice"
)

type virtualMicState struct {
	sourceLang, targetLang string
	device                 string
	outputs                []capture.OutputDevice
	live                   *virtualMicLive
	lastSource, lastTarget string
	liveNotice             string
	history                []practice.TranslationTurn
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

func (a *App) virtualMicTranslator() practice.TextTranslator {
	if a.VoiceTranslate != nil {
		return a.VoiceTranslate
	}
	send := a.liveSendFunc()
	if send == nil {
		return nil
	}
	return func(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
		out, err := send(ctx, []string{text}, sourceLang, targetLang, "")
		if err != nil {
			return "", err
		}
		if len(out) == 0 {
			return "", nil
		}
		return out[0].Translated, nil
	}
}

func needsTTSEndpoint(cfg practice.Config, tts practice.TTSClient) bool {
	_, externalOnly := tts.(practice.OpenAITTSClient)
	return (externalOnly && cfg.TTSBaseURL == "") ||
		((externalOnly || cfg.TTSBaseURL != "") && cfg.TTSModel == "")
}

func (a *App) startVirtualMic() {
	s := &a.virtualMic
	s.ensureDefaults()
	if s.live != nil {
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
	cfg, err := a.activeTTSConfig(s.targetLang)
	if err != nil {
		s.liveNotice = a.tr("Enter a valid speech speed in TTS settings.")
		return
	}
	tts := a.speechTTS()
	if needsTTSEndpoint(cfg, tts) {
		s.liveNotice = a.tr("Enter a TTS endpoint and model to start Virtual Mic.")
		return
	}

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
	language := s.sourceLang
	go func() {
		stop, err := a.ListenMicrophone(device, language, func(sub asr.LiveSubtitle) {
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
	s.history = append(s.history, snap.History...)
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
	s := &a.tts
	if s.testCancel != nil {
		s.testCancel()
		s.testCancel = nil
		s.testID++
		s.notice = ""
	}
}

func (a *App) testVoice(provider ttsProvider) {
	s := &a.tts
	if s.testCancel != nil {
		return
	}
	sink := a.VoiceOutput
	if sink == nil {
		s.notice = a.tr("Audio playback is unavailable.")
		return
	}
	language := a.ttsSampleLanguage()
	text := a.ttsSample(language)
	cfg, err := a.ttsConfig(provider, language)
	if err != nil {
		s.notice = a.tr("Enter a valid speech speed in TTS settings.")
		return
	}
	tts := a.ttsClient(provider)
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
		wav, err := tts.Synthesize(ctx, text, cfg)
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

func (a *App) virtualMicPage(t *ui.Theme) {
	s, p := &a.virtualMic, pal(t)
	s.ensureDefaults()
	liveActive := s.live != nil
	var snap practice.VirtualMicSnapshot
	if liveActive {
		snap = s.live.translator.Snapshot()
		a.after(50 * time.Millisecond)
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

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Background(p.Window)).Children(func() {
		a.toolbar(t, func() {
			toolbarTitle(t, a.tr("Virtual Mic"))
		}, func() {
			kit.Button(t, kit.Ghost, nil, a.tr("Clear"), false).
				Disabled(len(s.history)+len(snap.History) == 0).OnClick(kit.Then(func() {
				s.history = nil
				if s.live != nil {
					s.live.translator.ClearHistory()
				}
			}))
		})
		kit.ScrollView("virtual-mic").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			winW, _ := winSize()
			narrow := winW < 640
			pagePad, cardPad := float32(24), float32(22)
			if narrow {
				pagePad, cardPad = 14, 16
			}
			ui.Column().Style(style.Width(style.Fill), style.Padding(12, pagePad, 24, pagePad), style.Gap(16)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(cardPad, cardPad+2), style.Gap(16), style.Radius(kit.RadiusCard), style.BorderWidth(1), style.BorderColor(p.Separator), style.Background(p.Cell)).Children(func() {
					actionButton := func() {
						if liveActive {
							kit.Button(t, kit.Primary, iconStopSolid, a.tr("Stop"), false).OnClick(kit.Then(a.stopVirtualMic))
						} else {
							kit.Button(t, kit.Primary, iconMic, a.tr("Start"), false).OnClick(kit.Then(a.startVirtualMic))
						}
					}
					titleBlock := func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
							ui.Text(a.tr("Live Translation")).Style(style.TextColor(p.Label), style.FontSize(17), style.FontWeight(600), style.LetterSpacing(-0.2), style.SingleLine(narrow))
							if !narrow {
								ui.Text(a.tr("AI-generated audio. Notify meeting participants.")).Style(style.TextColor(p.Label3), style.FontSize(12))
							}
						})
					}
					iconTile := func() {
						ui.Column().Style(style.Width(42), style.Height(42), style.Radius(12), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Background(p.AccentSoft)).Children(func() {
							ui.Icon(iconLanguages).Style(style.FontSize(20), style.TextColor(p.Accent))
						})
					}
					if narrow {
						ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
								iconTile()
								titleBlock()
								actionButton()
							})
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
								ui.Text(a.tr("AI-generated audio. Notify meeting participants.")).Style(style.TextColor(p.Label3), style.FontSize(12), style.Grow(1), style.MinWidth(0))
								voiceStatusPill(t, status, liveActive)
							})
						})
					} else {
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
							iconTile()
							titleBlock()
							voiceStatusPill(t, status, liveActive)
							actionButton()
						})
					}
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.End)).Children(func() {
						ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
							practiceSelect(t, a.tr("Source"), &s.sourceLang, a.virtualMicLanguageOptions(true), liveActive, func() { s.lastSource, s.lastTarget = "", "" })
						})
						disabled := liveActive || s.sourceLang == "auto" || s.sourceLang == s.targetLang
						swap := kit.ButtonShell(a.tr("Swap languages")).Style(style.Width(34), style.Height(kit.ControlHeight), style.Margin(0, 0, 0, 0), style.Background(p.Fill)).Disabled(disabled)
						swap.Children(func() {
							ink := p.Label2
							if disabled {
								ink = p.Label3
							}
							ui.Text("⇄").Style(style.FontSize(16), style.TextColor(ink))
						})
						swap.OnClick(kit.Then(func() {
							s.sourceLang, s.targetLang = s.targetLang, s.sourceLang
							s.lastSource, s.lastTarget = "", ""
							a.warmVoice(s.targetLang)
						}))
						ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
							practiceSelect(t, a.tr("Target"), &s.targetLang, a.virtualMicLanguageOptions(false), liveActive, func() {
								s.lastSource, s.lastTarget = "", ""
								a.warmVoice(s.targetLang)
							})
						})
					})
					ui.Column().Style(style.Width(style.Fill), style.MaxWidth(460)).Children(func() {
						a.virtualMicOutputSelect(t, liveActive)
					})
					if liveNotice != "" {
						ui.Text(liveNotice).Style(style.TextColor(p.Label2), style.FontSize(12), style.LineHeight(1.45))
					}
				})
				captions := ui.Row().Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Stretch))
				if narrow {
					captions = ui.Column().Style(style.Width(style.Fill), style.Gap(12))
				}
				captions.Children(func() {
					a.virtualMicCaptionBox(t, "vm-source-box", a.tr("Original"), sourceText, p.Label2)
					a.virtualMicCaptionBox(t, "vm-target-box", a.tr("Translated"), targetText, p.Accent)
				})
				a.virtualMicHistory(t, s.history, snap.History)
			})
		})
	})
}

func (a *App) virtualMicHistory(t *ui.Theme, saved, live []practice.TranslationTurn) {
	p := pal(t)
	ui.Text(a.tr("Session History")).Role(ui.RoleHeading).Style(style.TextColor(p.Label), style.FontWeight(600))
	if len(saved)+len(live) == 0 {
		ui.Text(a.tr("No translations yet.")).Style(style.TextColor(p.Label3), style.FontSize(13))
		return
	}
	index := 0
	for _, history := range [][]practice.TranslationTurn{saved, live} {
		for _, turn := range history {
			ui.Column().Key(index).Style(style.Width(style.Fill), style.Radius(kit.RadiusCard), style.Background(p.Grouped)).
				Style(style.Padding(12, 16), style.Gap(6)).Children(func() {
				ui.Text(turn.Original).Style(style.FontSize(13), style.LineHeight(1.45), style.TextColor(p.Label2))
				ui.Text(turn.Translated).Style(style.FontSize(15), style.LineHeight(1.45), style.FontWeight(500), style.TextColor(p.Label))
			})
			index++
		}
	}
}

func (a *App) virtualMicOutputSelect(t *ui.Theme, busy bool) {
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
	ui.Column().Key("virtual-mic-output").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(4)).Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.TextColor(pal(t).Label2), style.SingleLine(true))
		if busy {
			for _, option := range options {
				if option.Value == s.device {
					ui.Text(option.Label).Style(style.Height(kit.ControlHeight), style.FontSize(13), style.SingleLine(true))
					break
				}
			}
		} else {
			kit.Select(t, &s.device, options, kit.SelectStyle{Name: label}, func(string) {})
		}
	})
}

func (a *App) virtualMicCaptionBox(t *ui.Theme, key, label, value string, headingInk style.Color) {
	p := pal(t)
	winW, _ := winSize()
	minH := float32(168)
	if winW < 640 {
		minH = 112
	}
	ui.Column().Key(key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(minH), style.Radius(kit.RadiusCard), style.Background(p.Cell)).
		Style(style.BorderWidth(1), style.BorderColor(p.Separator), style.Padding(18, 20), style.Gap(12)).Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(headingInk), style.SingleLine(true))
		if value != "" {
			ui.Text(value).Style(style.FontSize(18), style.LineHeight(1.45), style.FontWeight(500), style.TextColor(p.Label))
		} else {
			ui.Text("—").Style(style.FontSize(20), style.TextColor(p.Label3))
		}
	})
}
