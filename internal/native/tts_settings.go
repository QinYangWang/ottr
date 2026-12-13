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

const (
	ttsBuiltin   = "builtin"
	ttsOpenAI    = "openai"
	ttsProvider  = "tts_provider"
	ttsBaseURL   = "tts_base_url"
	ttsAPIKey    = "tts_api_key"
	ttsModel     = "tts_model"
	ttsVoice     = "tts_voice"
	ttsSpeed     = "tts_speed"
	ttsClone     = "tts_voice_clone_authorized"
	ttsReference = "tts_voice_clone_ref_path"
)

type ttsSettingsState struct {
	provider, endpoint, apiKey, model, voice, speed, reference string
	authorized                                                 bool
	testCancel                                                 context.CancelFunc
	testID                                                     uint64
	notice, saveError                                          string
}

func (s *ttsSettingsState) activeProvider() string {
	if s.provider == ttsOpenAI {
		return ttsOpenAI
	}
	return ttsBuiltin
}

func (a *App) loadTTSSettings() {
	if a.Prefs == nil {
		return
	}
	s, get := &a.tts, a.Prefs.Get
	s.provider = get(ttsProvider)
	s.endpoint, s.apiKey, s.model = get(ttsBaseURL), get(ttsAPIKey), get(ttsModel)
	s.voice, s.speed, s.reference = get(ttsVoice), get(ttsSpeed), get(ttsReference)
	s.authorized = get(ttsClone) == "true"
}

func (a *App) saveTTSSetting(key, value string) {
	if a.Prefs != nil {
		a.tts.saveError = ""
		if err := a.Prefs.Set(key, value); err != nil {
			a.tts.saveError = a.tr("Could not save TTS settings.")
		}
	}
}

func (a *App) speechConfig(language string) (practice.Config, error) {
	s := &a.tts
	cfg := practice.Config{OutputDeviceID: strings.TrimSpace(a.virtualMic.device), TargetLanguage: language, TTSSpeed: 1}
	if s.activeProvider() != ttsOpenAI {
		return cfg, nil
	}
	cfg.TTSBaseURL, cfg.TTSAPIKey = strings.TrimSpace(s.endpoint), strings.TrimSpace(s.apiKey)
	cfg.TTSModel, cfg.TTSVoice = strings.TrimSpace(s.model), strings.TrimSpace(s.voice)
	if speed := strings.TrimSpace(s.speed); speed != "" {
		n, err := strconv.ParseFloat(speed, 64)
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

func (a *App) speechTTS() practice.TTSClient {
	if a.tts.activeProvider() == ttsBuiltin && a.VoiceTTS != nil {
		return a.VoiceTTS
	}
	return practice.OpenAITTSClient{}
}

func (a *App) ttsSettings(c *ui.Context, t *ui.Theme) {
	s, p := &a.tts, pal(t)
	busy := s.testCancel != nil
	provider := s.activeProvider()
	kit.Group(c, t, func() {
		label := a.tr("TTS provider")
		kit.GroupRow(c, t, true, label, a.tr("Choose the voice provider for Practice and Virtual Mic."), func() {
			options := []kit.SelectOption[string]{
				{Value: ttsBuiltin, Label: a.tr("Built-in CrispASR")},
				{Value: ttsOpenAI, Label: a.tr("OpenAI-compatible")},
			}
			if busy {
				for _, option := range options {
					if option.Value == provider {
						ui.Text(c, option.Label).TextColor(p.Label2)
					}
				}
			} else {
				kit.Select(c, t, &provider, options, kit.SelectStyle{Name: label, Width: 170}, func(choice string) {
					s.provider, s.notice = choice, ""
					a.saveTTSSetting(ttsProvider, choice)
				})
			}
		})
		if provider == ttsOpenAI {
			a.ttsField(c, t, false, a.tr("TTS URL"), "http://127.0.0.1:8080/v1", ttsBaseURL, &s.endpoint, busy, false)
			a.ttsField(c, t, false, a.tr("API Key"), "", ttsAPIKey, &s.apiKey, busy, true)
			a.ttsField(c, t, false, a.tr("Model"), "", ttsModel, &s.model, busy, false)
			a.ttsField(c, t, false, a.tr("Voice"), "", ttsVoice, &s.voice, busy, false)
			a.ttsField(c, t, false, a.tr("Speed"), "1", ttsSpeed, &s.speed, busy, false)
		}
	})
	if provider == ttsOpenAI {
		kit.Group(c, t, func() {
			label := a.tr("Voice Clone")
			hint := a.tr("Authorized voices only. Reference audio is sent to TTS.")
			kit.GroupRow(c, t, true, label, "", func() {
				kit.Switch(c.Key(ttsClone), t, &s.authorized, label).Tooltip(hint).Disabled(busy).
					OnChange(func() { a.saveTTSSetting(ttsClone, strconv.FormatBool(s.authorized)) })
			})
			a.ttsField(c, t, false, a.tr("Reference audio"), "", ttsReference, &s.reference, busy || !s.authorized, false)
		})
	}
	kit.Group(c, t, func() {
		kit.GroupRow(c, t, true, a.tr("Test voice"), "", func() {
			if busy {
				if kit.Button(c.Key("cancel-voice-test"), t, kit.Secondary, nil, a.tr("Cancel"), false).Clicked() {
					a.stopVoiceTest()
				}
			} else if kit.Button(c.Key("test-voice"), t, kit.Secondary, nil, a.tr("Test"), false).Clicked() {
				a.testVoice()
			}
		})
	})
	for _, notice := range []string{s.notice, s.saveError} {
		if notice != "" {
			ui.Text(c, notice).TextColor(p.Label2).FontSize(12)
		}
	}
}

func (a *App) ttsField(c *ui.Context, t *ui.Theme, first bool, label, placeholder, key string, value *string, disabled, secret bool) {
	kit.GroupPathRow(c.Key(key), t, first, label, "", func() {
		input := kit.Field(c, t, value, label, nil).Placeholder(placeholder).Disabled(disabled).
			OnChange(func() { a.saveTTSSetting(key, *value) })
		if secret {
			input.Password()
		}
	}, nil)
}
