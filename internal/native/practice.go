package native

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/native/kit"
	"ottr/internal/native/kit/orb"
	"ottr/internal/practice"
	"ottr/internal/providers"
)

type voiceMode uint8

const (
	modePractice voiceMode = iota + 1
	modeVirtualMic
)

type practicePageState struct {
	session     *practice.Session
	cfg         practice.Config
	providers   []providers.Provider
	providerErr error
	notice      string
	mic         *practiceMic
}

type practiceMic struct {
	ctx      context.Context
	cancel   context.CancelFunc
	stop     func()
	stopped  bool
	replying bool
	heard    bool
	draft    string
	draftID  int64
	seen     map[int64]bool
	epoch    atomic.Uint64
}

func (a *App) showVoiceMode(mode voiceMode) {
	if a.recording || a.busy || a.voiceMode == mode {
		return
	}
	a.leaveVoiceMode()
	a.closeSettings()
	a.closeDetail()
	a.recorderOpen, a.subtitlesOpen, a.audioNotesOpen = false, false, false
	a.voiceMode = mode
	if mode == modeVirtualMic {
		a.virtualMic.ensureDefaults()
		a.virtualMic.outputs = nil
		if a.OutputDevices != nil {
			a.virtualMic.outputs = a.OutputDevices()
		}
		a.warmVoice(a.virtualMic.targetLang)
	}
	if mode == modePractice {
		a.loadPracticeProviders()
		a.warmVoice(a.practice.cfg.TargetLanguage)
	}
}

func (a *App) warmVoice(language string) {
	warmer, ok := a.speechTTS().(interface {
		Warm(context.Context, practice.Config) error
	})
	if !ok {
		return
	}
	cfg, err := a.activeTTSConfig(language)
	if err != nil {
		return
	}
	go func() { _ = warmer.Warm(context.Background(), cfg) }()
}

func (a *App) leaveVoiceMode() {
	switch a.voiceMode {
	case modePractice:
		a.cancelPractice()
	case modeVirtualMic:
		a.stopVirtualMic()
	}
	a.voiceMode = 0
}

func (a *App) loadPracticeProviders() {
	s := &a.practice
	var store *providers.Store
	if a.Trans != nil {
		store = a.Trans.AI()
	} else if a.Sum != nil {
		store = a.Sum.AI()
	}
	s.providers, s.providerErr = store.List()
	if s.cfg.TargetLanguage == "" {
		s.cfg.TargetLanguage = "English"
		if a.language == "zh" {
			s.cfg.NativeLanguage = "Chinese"
		} else {
			s.cfg.NativeLanguage = "English"
		}
		s.cfg.Scenario = practice.ScenarioFreeConversation
		s.cfg.EnableFeedback = true
	}
	if i := slices.IndexFunc(s.providers, func(p providers.Provider) bool { return p.ID == s.cfg.ProviderID }); i >= 0 {
		return
	}
	if len(s.providers) > 0 {
		s.cfg.ProviderID = s.providers[0].ID
	} else {
		s.cfg.ProviderID = ""
	}
	a.resetPractice()
}

func (a *App) resetPractice() {
	a.cancelPractice()
	a.practice.session = nil
	a.practice.notice = ""
}

func (a *App) cancelPractice() {
	s := &a.practice
	if m := s.mic; m != nil && !m.stopped {
		m.stopped = true
		m.cancel()
		a.closePracticeMic(m)
	}
	if s.session != nil {
		s.session.Cancel()
	}
}

func (a *App) practiceSession() *practice.Session {
	s := &a.practice
	for _, provider := range s.providers {
		if provider.ID == s.cfg.ProviderID {
			if s.session == nil {
				s.session = practice.NewSession(s.cfg, provider, nil, nil)
			}
			return s.session
		}
	}
	s.notice = a.tr("Add an AI provider in Settings to practice.")
	return nil
}

func (a *App) sendPracticeUtterance(m *practiceMic, text string) {
	s := &a.practice
	session := s.session
	m.replying, m.heard, m.draft = true, true, ""
	m.epoch.Add(1)
	go func() {
		err := session.SendText(m.ctx, text)
		a.update(func() {
			if s.mic != m || m.stopped {
				return
			}
			m.replying = false
			_ = session.StartListening()
			m.epoch.Add(1)
			if err != nil && !errors.Is(err, context.Canceled) {
				s.notice = a.tr("Practice failed") + ": " + err.Error()
			}
		})
	}()
}

func practiceASRLanguage(target string) string {
	switch target {
	case "English":
		return "en"
	case "Japanese":
		return "ja"
	case "Spanish":
		return "es"
	case "French":
		return "fr"
	case "Chinese":
		return "zh"
	case "German":
		return "de"
	case "Korean":
		return "ko"
	case "Italian":
		return "it"
	case "Portuguese":
		return "pt"
	default:
		return "auto"
	}
}

func (a *App) togglePracticeMic() {
	s := &a.practice
	if m := s.mic; m != nil {
		if !m.stopped {
			a.cancelPractice()
			if !m.heard {
				s.notice = a.tr("No speech was recognized. Try again.")
			}
		}
		return
	}
	if a.ListenMicrophone == nil {
		s.notice = a.tr("Microphone or live speech recognition is unavailable.")
		return
	}
	session := a.practiceSession()
	if session == nil {
		return
	}
	if err := session.StartListening(); err != nil {
		s.notice = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &practiceMic{ctx: ctx, cancel: cancel, seen: make(map[int64]bool)}
	s.mic, s.notice = m, ""
	cfg, err := a.activeTTSConfig(s.cfg.TargetLanguage)
	tts := a.speechTTS()
	if err != nil {
		s.notice = a.tr("Enter a valid speech speed in TTS settings.")
		tts = nil
	} else if needsTTSEndpoint(cfg, tts) {
		tts = nil
		if a.tts.activeProvider().ID != ttsBuiltin {
			s.notice = a.tr("Enter a TTS model for the configured endpoint.")
		}
	}
	session.SetSpeech(cfg, tts, a.VoiceOutput)
	device := a.microphone.ID
	language := practiceASRLanguage(s.cfg.TargetLanguage)
	go func() {
		stop, err := a.ListenMicrophone(device, language, func(sub asr.LiveSubtitle) {
			epoch := m.epoch.Load()
			a.update(func() { a.practiceSubtitle(m, sub, epoch) })
		})
		a.update(func() {
			m.stop = stop
			if err != nil || stop == nil {
				detail := ""
				if err != nil {
					detail = err.Error()
				}
				a.practiceMicError(m, detail)
				if stop == nil && s.mic == m {
					s.mic = nil
				}
			}
			if m.stopped {
				a.closePracticeMic(m)
			}
		})
	}()
}

func (a *App) practiceSubtitle(m *practiceMic, sub asr.LiveSubtitle, epoch uint64) {
	if a.practice.mic != m || m.stopped {
		return
	}
	if sub.Error != "" {
		a.practiceMicError(m, sub.Error)
		return
	}
	text := strings.TrimSpace(sub.Text)
	if m.seen[sub.Utterance] {
		return
	}
	if m.replying || epoch != m.epoch.Load() {
		if text != "" || sub.Final {
			m.seen[sub.Utterance] = true
		}
		return
	}
	if !sub.Final {
		if text != "" {
			m.draft, m.draftID = text, sub.Utterance
		}
		return
	}
	m.seen[sub.Utterance] = true
	if text != "" {
		a.sendPracticeUtterance(m, text)
	} else if sub.Utterance == m.draftID {
		m.draft = ""
	}
}

func (a *App) practiceMicError(m *practiceMic, detail string) {
	s := &a.practice
	if s.mic != m || m.stopped {
		return
	}
	a.cancelPractice()
	s.notice = a.tr("Microphone or live speech recognition is unavailable.")
	if detail != "" {
		s.notice += " " + detail
	}
}

func (a *App) closePracticeMic(m *practiceMic) {
	stop := m.stop
	if stop == nil {
		return
	}
	m.stop = nil
	go func() {
		stop()
		a.update(func() {
			if a.practice.mic == m {
				a.practice.mic = nil
			}
		})
	}()
}

func (a *App) practicePage(t *ui.Theme) {
	s, p := &a.practice, pal(t)
	var snap practice.Snapshot
	if s.session != nil {
		snap = s.session.Snapshot()
	}
	if m := s.mic; m != nil && !m.stopped && m.replying && snap.State != practice.StateSpeaking {
		snap.State = practice.StateThinking
	}
	if s.mic != nil || snap.FeedbackPending {
		a.after(50 * time.Millisecond)
	}
	busy := s.mic != nil
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		a.toolbar(t, func() {
			toolbarTitle(t, a.tr("Practice"))
		}, func() {
			kit.Button(t, kit.Ghost, nil, a.tr("Clear conversation"), false).OnClick(kit.Then(a.resetPractice))
		})
		ui.Row().Style(style.Width(style.Fill), style.Padding(0, 16, 8, 16), style.Gap(8)).Children(func() {
			a.practiceSelectors(t, busy)
		})
		status, level := a.tr("Ready to practice"), float32(0)
		switch snap.State {
		case practice.StateListening:
			status, level = a.tr("Listening…"), 0.45
		case practice.StateThinking:
			status, level = a.tr("Thinking…"), 0.25
		case practice.StateSpeaking:
			status, level = a.tr("Speaking…"), 0.72
		}
		if m := s.mic; m != nil && !m.stopped && !m.replying && m.stop == nil {
			status = a.tr("Starting…")
		}
		ui.Column().Style(style.Width(style.Fill), style.Shrink(0), style.Align(style.Center), style.Padding(0, 12, 12, 12), style.Gap(6)).Children(func() {
			orb.View(snap.State, level, 136)
			voiceStatusPill(t, status, snap.State != practice.StateIdle)
			ui.Text(a.tr("AI-generated audio")).Style(style.FontSize(11), style.TextColor(p.Label2))
		})
		a.practiceTranscript(t, snap)
		ui.Column().Style(style.Width(style.Fill), style.Shrink(0), style.Padding(9, 16, 12, 16), style.Gap(8)).
			Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Separator)).Children(func() {
			notice := s.notice
			if notice == "" && len(s.providers) == 0 {
				notice = a.tr("Add an AI provider in Settings to practice.")
				if s.providerErr != nil {
					notice += " " + s.providerErr.Error()
				}
			}
			if notice != "" {
				ui.Text(notice).Style(style.TextColor(p.Label2), style.FontSize(12))
			}
			a.practiceControls(t)
		})
	})
}

func voiceStatusPill(t *ui.Theme, status string, active bool) {
	p := pal(t)
	dot, fill, ink, line := p.Label3, p.Cell, p.Label2, p.Separator
	if active {
		dot, fill, ink, line = p.Accent, p.AccentSoft, p.AccentInk, p.AccentLine
	}
	ui.Row().Style(style.Shrink(0), style.Align(style.Center), style.Padding(4, 9), style.Gap(6)).
		Style(style.Radius(kit.RadiusPill), style.Background(fill), style.BorderWidth(1), style.BorderColor(line)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Shrink(0), style.Background(dot))
		ui.Text(status).Style(style.TextColor(ink), style.FontWeight(500), style.FontSize(12), style.SingleLine(true))
	})
}

func (a *App) practiceSelectors(t *ui.Theme, busy bool) {
	s := &a.practice
	var languages []kit.SelectOption[string]
	for _, lang := range practice.TargetLanguages() {
		languages = append(languages, kit.SelectOption[string]{Value: lang, Label: a.tr(lang)})
	}
	var scenarios []kit.SelectOption[practice.Scenario]
	for _, scenario := range practice.Scenarios() {
		scenarios = append(scenarios, kit.SelectOption[practice.Scenario]{Value: scenario, Label: a.tr(string(scenario))})
	}
	options := []kit.SelectOption[string]{{Label: a.tr("No AI provider")}}
	if len(s.providers) != 0 {
		options = nil
	}
	for _, provider := range s.providers {
		name := provider.Name
		if name == "" {
			name = provider.Model
		}
		options = append(options, kit.SelectOption[string]{Value: provider.ID, Label: name})
	}
	practiceSelect(t, a.tr("Target language"), &s.cfg.TargetLanguage, languages, busy, func() {
		a.resetPractice()
		a.warmVoice(s.cfg.TargetLanguage)
	})
	practiceSelect(t, a.tr("Scenario"), &s.cfg.Scenario, scenarios, busy, a.resetPractice)
	practiceSelect(t, a.tr("AI provider"), &s.cfg.ProviderID, options, busy, a.resetPractice)
}

func practiceSelect[T comparable](t *ui.Theme, label string, selected *T, options []kit.SelectOption[T], busy bool, changed func()) {
	ui.Column().Key(label).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.TextColor(pal(t).Label2), style.SingleLine(true))
		if busy {
			for _, option := range options {
				if option.Value == *selected {
					ui.Text(option.Label).Style(style.Height(kit.ControlHeight), style.FontSize(13), style.SingleLine(true))
					return
				}
			}
		}
		kit.Select(t, selected, options, kit.SelectStyle{Name: label}, func(T) { changed() })
	})
}

func (a *App) practiceTranscript(t *ui.Theme, snap practice.Snapshot) {
	p := pal(t)
	heard := ""
	if m := a.practice.mic; m != nil && !m.stopped {
		heard = m.draft
	}
	kit.ScrollView("practice-transcript").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 16), style.Gap(8)).Children(func() {
			if len(snap.History) == 0 && heard == "" {
				ui.Text(a.tr("Press Speak to start the conversation.")).Style(style.TextColor(p.Label3), style.FontSize(13))
			}
			message := func(key any, role practice.Role, text, feedback string) {
				label, fill, ink := a.tr("Tutor"), p.Cell, p.Label2
				if role == practice.RoleUser {
					label, fill, ink = a.tr("You"), p.Fill, p.AccentInk
				}
				ui.Column().Key(key).Style(style.Width(style.Fill), style.Radius(kit.RadiusCard), style.Background(fill)).
					Style(style.BorderWidth(1), style.BorderColor(p.Separator), style.Padding(10, 12), style.Gap(5)).Children(func() {
					ui.Text(label).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(ink))
					ui.Text(text).Style(style.FontSize(14), style.TextColor(p.Label))
					if feedback != "" {
						ui.Column().Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(kit.RadiusControl)).
							Style(style.Background(p.AccentSoft), style.BorderWidth(1), style.BorderColor(p.AccentLine)).Children(func() {
							ui.Text(a.tr("Feedback")+": "+feedback).Style(style.FontSize(12), style.TextColor(p.AccentInk))
						})
					}
				})
			}
			for _, m := range snap.History {
				message(m.ID, m.Role, m.Text, m.Feedback)
			}
			if heard != "" {
				message("heard", practice.RoleUser, heard, "")
			}
			if snap.Draft != "" {
				message("draft", practice.RoleAssistant, snap.Draft, "")
			}
		})
	})
}

func (a *App) practiceControls(t *ui.Theme) {
	s := &a.practice
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.Center)).Children(func() {
		label, icon := a.tr("Speak"), iconMic
		if s.mic != nil && !s.mic.stopped {
			label, icon = a.tr("Stop"), iconStopSolid
		}
		kit.Button(t, kit.Primary, icon, label, true).
			Disabled(s.mic != nil && s.mic.stopped).OnClick(kit.Then(a.togglePracticeMic))
	})
}
