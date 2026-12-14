package native

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/practice"
	"ottr/internal/providers"
)

const (
	ttsBuiltin        = "builtin"
	ttsOpenAI         = "openai"
	ttsLegacyProvider = "tts_provider"
	ttsProfilesKey    = "tts_providers"
	ttsBaseURL        = "tts_base_url"
	ttsAPIKey         = "tts_api_key"
	ttsModel          = "tts_model"
	ttsVoice          = "tts_voice"
	ttsSpeed          = "tts_speed"
	ttsClone          = "tts_voice_clone_authorized"
	ttsReference      = "tts_voice_clone_ref_path"
)

type ttsProvider struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	BaseURL              string `json:"base_url"`
	APIKey               string `json:"api_key,omitempty"`
	Model                string `json:"model"`
	Voice                string `json:"voice,omitempty"`
	Speed                string `json:"speed,omitempty"`
	VoiceCloneAuthorized bool   `json:"voice_clone_authorized,omitempty"`
	VoiceCloneRefPath    string `json:"voice_clone_ref_path,omitempty"`
}

type ttsProfiles struct {
	Providers []ttsProvider `json:"providers"`
	ActiveID  string        `json:"active_provider_id"`
	Builtin   ttsProvider   `json:"builtin"`
	Backend   string        `json:"builtin_backend,omitempty"`
}

type ttsSettingsState struct {
	ttsProfiles
	form                   *ttsProvider
	formError              string
	sample, sampleLanguage string
	testCancel             context.CancelFunc
	testID                 uint64
	notice, saveError      string
}

func (s *ttsSettingsState) activeProvider() ttsProvider {
	for _, p := range s.Providers {
		if p.ID != "" && p.ID != ttsBuiltin && p.ID == s.ActiveID {
			return p
		}
	}
	p := s.Builtin
	p.ID = ttsBuiltin
	return p
}

func (a *App) loadTTSSettings() {
	if a.Prefs == nil {
		return
	}
	s, get := &a.tts, a.Prefs.Get
	if raw := get(ttsProfilesKey); raw != "" {
		var profiles ttsProfiles
		if err := json.Unmarshal([]byte(raw), &profiles); err != nil {
			s.saveError = a.tr("Could not load TTS providers.")
			return
		}
		s.ttsProfiles = profiles
		return
	}
	s.ttsProfiles = ttsProfiles{}
	legacy := ttsProvider{
		ID: ttsOpenAI, Name: a.tr("OpenAI-compatible"), BaseURL: get(ttsBaseURL), APIKey: get(ttsAPIKey),
		Model: get(ttsModel), Voice: get(ttsVoice), Speed: get(ttsSpeed),
		VoiceCloneAuthorized: get(ttsClone) == "true", VoiceCloneRefPath: get(ttsReference),
	}
	configured := get(ttsLegacyProvider) == ttsOpenAI
	if configured || legacy.BaseURL != "" || legacy.APIKey != "" || legacy.Model != "" || legacy.Voice != "" ||
		legacy.Speed != "" || legacy.VoiceCloneAuthorized || legacy.VoiceCloneRefPath != "" {
		s.Providers = []ttsProvider{legacy}
		if configured {
			s.ActiveID = legacy.ID
		}
	}
}

func (a *App) saveTTSProfiles(profiles ttsProfiles) bool {
	if a.Prefs != nil {
		data, err := json.Marshal(profiles)
		if err != nil || a.Prefs.Set(ttsProfilesKey, string(data)) != nil {
			a.tts.saveError = a.tr("Could not save TTS settings.")
			return false
		}
	}
	a.tts.ttsProfiles = profiles
	a.tts.saveError = ""
	return true
}

func (a *App) activeTTSConfig(language string) (practice.Config, error) {
	return a.ttsConfig(a.tts.activeProvider(), language)
}

func (a *App) ttsConfig(provider ttsProvider, language string) (practice.Config, error) {
	cfg := practice.Config{OutputDeviceID: strings.TrimSpace(a.virtualMic.device), TargetLanguage: language, TTSSpeed: 1}
	if provider.ID == ttsBuiltin {
		cfg.TTSBackend = a.tts.Backend
	} else {
		cfg.TTSBaseURL, cfg.TTSAPIKey = strings.TrimSpace(provider.BaseURL), strings.TrimSpace(provider.APIKey)
		cfg.TTSModel, cfg.TTSVoice = strings.TrimSpace(provider.Model), strings.TrimSpace(provider.Voice)
	}
	if speed := strings.TrimSpace(provider.Speed); speed != "" {
		n, err := strconv.ParseFloat(speed, 64)
		if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) || (provider.ID == ttsBuiltin && (n < 0.25 || n > 4)) {
			return practice.Config{}, errors.New("invalid speech speed")
		}
		cfg.TTSSpeed = n
	}
	if provider.VoiceCloneAuthorized {
		cfg.VoiceCloneAuthorized = true
		cfg.VoiceCloneRefPath = strings.TrimSpace(provider.VoiceCloneRefPath)
	}
	return cfg, nil
}

func (a *App) speechTTS() practice.TTSClient {
	return a.ttsClient(a.tts.activeProvider())
}

func (a *App) ttsClient(provider ttsProvider) practice.TTSClient {
	if provider.ID == ttsBuiltin && a.VoiceTTS != nil {
		return a.VoiceTTS
	}
	return practice.OpenAITTSClient{}
}

func (a *App) ttsSettings(t *ui.Theme) {
	s, p := &a.tts, pal(t)
	busy := s.testCancel != nil
	active := s.activeProvider()
	kit.Label(t, a.tr("TTS providers"))
	kit.Group(t, func() {
		builtin := s.Builtin
		builtin.ID, builtin.Name = ttsBuiltin, a.tr("Built-in CrispASR")
		a.ttsProviderRow(t, true, builtin, active.ID, busy)
		for _, provider := range s.Providers {
			a.ttsProviderRow(t, false, provider, active.ID, busy)
		}
		kit.GroupRow(t, false, a.tr("Add TTS provider"), "", func() {
			kit.IconButton(t, iconPlus, a.tr("Add TTS provider"), func() { a.openTTSForm(ttsProvider{}) })
		})
	})
	if s.form != nil {
		a.ttsProviderForm(t)
	}
	a.ttsBuiltinSettings(t, busy)
	kit.Label(t, a.tr("Voice Clone"))
	kit.Group(t, func() {
		a.ttsCloneFields(t, "active:"+active.ID, true, &active, busy, func() { a.saveTTSProvider(active) })
	})
	kit.Label(t, a.tr("Test voice"))
	kit.Group(t, func() {
		language := a.ttsSampleLanguage()
		a.ttsField(t, "preview", true, a.tr("Sample text"), a.tr("Leave blank for the default sample"), &s.sample, busy, false, nil)
		kit.GroupRow(t, false, a.tr("Language"), "", func() {
			kit.Select(t, &language, []kit.SelectOption[string]{
				{Value: "English", Label: "English"}, {Value: "Japanese", Label: "日本語"}, {Value: "Chinese", Label: "中文"},
			}, kit.SelectStyle{Name: a.tr("Language"), Width: 144}, func(choice string) { s.sampleLanguage = choice })
		})
		kit.GroupRow(t, false, a.tr("Test voice"), "", func() {
			if busy {
				kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(kit.Then(a.stopVoiceTest))
			} else {
				kit.Button(t, kit.Secondary, nil, a.tr("Test"), false).OnClick(kit.Then(func() { a.testVoice(active) }))
			}
		})
	})
	for _, notice := range []string{s.notice, s.saveError} {
		if notice != "" {
			ui.Text(notice).Style(style.TextColor(p.Label2), style.FontSize(12))
		}
	}
}

func (a *App) ttsProviderRow(t *ui.Theme, first bool, provider ttsProvider, active string, busy bool) {
	detail := strings.Trim(strings.Join([]string{provider.Model, providers.HostOf(provider.BaseURL)}, " · "), " ·")
	if first {
		detail = a.tr("On this device · works offline after download")
	}
	if !first {
		kit.GroupDivider(t, 14)
	}
	p := pal(t)
	ui.Row().Key(provider.ID).Style(style.Width(style.Fill), style.MinHeight(56), style.Padding(8, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(provider.Name).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.Label), style.SingleLine(true), style.MinWidth(0))
			ui.Text(detail).Style(style.FontSize(11), style.TextColor(p.Label3), style.SingleLine(true), style.MinWidth(0)).Tooltip(detail)
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Shrink(0)).Children(func() {
			if provider.ID == active {
				ui.Text(a.tr("In use")).Style(style.FontSize(12), style.TextColor(p.AccentInk))
			} else {
				kit.Button(t, kit.Secondary, nil, a.tr("Use"), false).Label(a.trf("Use %s", provider.Name)).OnClick(kit.Then(func() {
					current := a.tts.ttsProfiles
					current.ActiveID = provider.ID
					if a.saveTTSProfiles(current) && !busy {
						a.tts.notice = ""
					}
				}))
			}
			kit.Button(t, kit.Secondary, nil, a.tr("Test"), false).Label(a.trf("Test %s", provider.Name)).Disabled(busy).
				OnClick(kit.Then(func() { a.testVoice(provider) }))
			if !first {
				kit.IconButton(t, iconSliders, a.trf("Configure %s", provider.Name), func() { a.openTTSForm(provider) })
				kit.DeleteButton(t, iconTrash, a.trf("Remove %s", provider.Name), func() { a.deleteTTSProvider(provider.ID) })
			}
		})
	})
}

func (a *App) openTTSForm(provider ttsProvider) {
	a.tts.form, a.tts.formError = &provider, ""
}

func (a *App) ttsProviderForm(t *ui.Theme) {
	s := &a.tts
	f := s.form
	title := a.tr("Add TTS provider")
	if f.ID != "" {
		title = a.tr("Edit TTS provider")
	}
	kit.Label(t, title)
	kit.Group(t, func() {
		if f.ID == "" {
			kit.GroupRow(t, true, a.tr("Presets"), "", func() {
				options := []kit.SelectOption[ttsProvider]{
					{Label: a.tr("Choose a preset")},
					{Label: "OpenAI TTS", Value: ttsProvider{Name: "OpenAI TTS", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini-tts", Voice: "alloy"}},
					{Label: "SiliconFlow", Value: ttsProvider{Name: "SiliconFlow", BaseURL: "https://api.siliconflow.cn/v1"}},
					{Label: a.tr("Custom provider"), Value: ttsProvider{Name: a.tr("Custom provider"), BaseURL: "http://127.0.0.1:8080/v1"}},
				}
				preset := ttsProvider{}
				kit.Select(t, &preset, options, kit.SelectStyle{Name: a.tr("Presets"), Width: 182}, func(choice ttsProvider) {
					if choice != (ttsProvider{}) {
						a.openTTSForm(choice)
					}
				})
			})
		}
		a.ttsField(t, "form", f.ID != "", a.tr("Name"), "", &f.Name, false, false, nil)
		a.ttsField(t, "form", false, a.tr("TTS URL"), "http://127.0.0.1:8080/v1", &f.BaseURL, false, false, nil)
		a.ttsField(t, "form", false, a.tr("API Key"), "", &f.APIKey, false, true, nil)
		a.ttsField(t, "form", false, a.tr("Model"), "", &f.Model, false, false, nil)
		a.ttsField(t, "form", false, a.tr("Voice"), "", &f.Voice, false, false, nil)
		a.ttsField(t, "form", false, a.tr("Speed"), "1", &f.Speed, false, false, nil)
		a.ttsCloneFields(t, "form", false, f, false, nil)
		kit.GroupRow(t, false, "", "", func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(kit.Then(func() {
					s.form, s.formError = nil, ""
				}))
				kit.Button(t, kit.Primary, nil, a.tr("Save"), false).OnClick(kit.Then(func() { a.saveTTSForm(*f) }))
			})
		})
		if s.formError != "" {
			ui.Text(s.formError).Style(style.FontSize(12), style.TextColor(pal(t).Label2), style.Padding(0, 14, 10, 14))
		}
	})
}

func (a *App) saveTTSForm(provider ttsProvider) {
	s := &a.tts
	provider.BaseURL = strings.TrimSpace(provider.BaseURL)
	provider.Model = strings.TrimSpace(provider.Model)
	u, err := url.Parse(provider.BaseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || provider.Model == "" {
		s.formError = a.tr("Enter an HTTP(S) TTS URL and model.")
		return
	}
	if _, err := a.ttsConfig(provider, ""); err != nil {
		s.formError = a.tr("Enter a valid speech speed in TTS settings.")
		return
	}
	provider.Name = strings.TrimSpace(provider.Name)
	if provider.Name == "" {
		provider.Name = providers.HostOf(provider.BaseURL)
	}
	if provider.ID == "" {
		provider.ID = rand.Text()
	}
	if a.saveTTSProvider(provider) {
		s.form, s.formError = nil, ""
	}
}

func (a *App) saveTTSProvider(provider ttsProvider) bool {
	profiles := a.tts.ttsProfiles
	if provider.ID == ttsBuiltin {
		profiles.Builtin = provider
	} else {
		profiles.Providers = slices.Clone(profiles.Providers)
		index := slices.IndexFunc(profiles.Providers, func(p ttsProvider) bool { return p.ID == provider.ID })
		if index >= 0 {
			profiles.Providers[index] = provider
		} else {
			profiles.Providers = append(profiles.Providers, provider)
		}
	}
	return a.saveTTSProfiles(profiles)
}

func (a *App) deleteTTSProvider(id string) {
	profiles := a.tts.ttsProfiles
	profiles.Providers = slices.DeleteFunc(slices.Clone(profiles.Providers), func(p ttsProvider) bool { return p.ID == id })
	if profiles.ActiveID == id {
		profiles.ActiveID = ttsBuiltin
	}
	if a.saveTTSProfiles(profiles) && a.tts.form != nil && a.tts.form.ID == id {
		a.tts.form = nil
	}
}

func (a *App) ttsBuiltinSettings(t *ui.Theme, busy bool) {
	s := &a.tts
	kit.Label(t, a.tr("Built-in CrispASR parameters"))
	kit.Group(t, func() {
		label := a.tr("Local backend")
		kit.GroupRow(t, true, label, "", func() {
			backend := s.Backend
			kit.Select(t, &backend, []kit.SelectOption[string]{
				{Value: "", Label: a.tr("Auto (Piper / Irodori)")}, {Value: "piper", Label: "Piper"},
				{Value: "irodori-tts", Label: "Irodori"}, {Value: "kokoro", Label: "Kokoro"},
			}, kit.SelectStyle{Name: label, Width: 186}, func(choice string) {
				profiles := s.ttsProfiles
				profiles.Backend = choice
				a.saveTTSProfiles(profiles)
			})
		})
		provider := s.Builtin
		provider.ID = ttsBuiltin
		a.ttsField(t, "builtin", false, a.tr("Speed"), "1", &provider.Speed, busy, false, func() { a.saveTTSProvider(provider) })
	})
}

func (a *App) ttsCloneFields(t *ui.Theme, section string, first bool, provider *ttsProvider, busy bool, save func()) {
	label := a.tr("Voice Clone")
	hint := a.tr("Authorized voices only. Reference audio is sent to TTS.")
	detail := ""
	if provider.ID == ttsBuiltin {
		detail = a.tr("Built-in voice cloning requires Irodori and a WAV file.")
	}
	kit.GroupRow(t, first, label, detail, func() {
		kit.SwitchOf(t, kit.Bound(&provider.VoiceCloneAuthorized, save), label).Tooltip(hint).Disabled(busy)
	})
	a.ttsField(t, section, false, a.tr("Reference audio"), "", &provider.VoiceCloneRefPath, busy || !provider.VoiceCloneAuthorized, false, save)
}

func (a *App) ttsSampleLanguage() string {
	if a.tts.sampleLanguage == "" {
		return "English"
	}
	return a.tts.sampleLanguage
}

func (a *App) ttsSample(language string) string {
	if sample := strings.TrimSpace(a.tts.sample); sample != "" {
		return sample
	}
	switch language {
	case "Japanese":
		return "こんにちは。一緒に話す練習をしましょう。"
	case "Chinese":
		return "你好！我们一起练习说话吧。"
	default:
		return "Hello! Let's practice speaking together."
	}
}

func (a *App) ttsField(t *ui.Theme, section string, first bool, label, placeholder string, value *string, disabled, secret bool, save func()) {
	kit.GroupPathRow(t, first, label, "", func() {
		input := kit.FieldOf(t, kit.Bound(value, save), label, nil).Placeholder(placeholder)
		key := "tts-field:" + section + ":" + label
		input.Key(key).Disabled(disabled)
		kit.KeepFocus(input.Element, key)
		if secret {
			input.Password(true)
		}
	}, nil)
}
