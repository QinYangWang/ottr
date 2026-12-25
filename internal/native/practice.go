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
	winW, _ := winSize()
	wide := winW >= 900
	narrow := layoutOf(winW) == "narrow"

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
	notice := s.notice
	if notice == "" && len(s.providers) == 0 {
		notice = a.tr("Add an AI provider in Settings to practice.")
		if s.providerErr != nil {
			notice += " " + s.providerErr.Error()
		}
	}

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Background(p.Window)).Children(func() {
		a.toolbar(t, func() {
			toolbarTitle(t, a.tr("Practice"))
		}, func() {
			kit.Button(t, kit.Ghost, nil, a.tr("Clear conversation"), false).OnClick(kit.Then(a.resetPractice))
		})
		if wide {
			ui.Row().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Padding(8, 24, 24, 24), style.Gap(20)).Children(func() {
				ui.Column().Style(style.Width(320), style.NoShrink(true), style.Height(style.Fill), style.Padding(20), style.Gap(18), style.Radius(kit.RadiusCard), style.Background(p.Grouped)).Children(func() {
					a.practiceSelectorsStacked(t, busy)
					ui.Spacer()
					ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(8, 0), style.Gap(8)).Children(func() {
						orb.View(snap.State, level, 120)
						voiceStatusPill(t, status, snap.State != practice.StateIdle)
						ui.Text(a.tr("AI-generated audio")).Style(style.FontSize(11), style.TextColor(p.Label3))
					})
					ui.Spacer()
					if notice != "" {
						ui.Text(notice).Style(style.TextColor(p.Label2), style.FontSize(12), style.LineHeight(1.45))
					}
					a.practiceControls(t)
				})
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(style.Fill), style.Radius(kit.RadiusCard), style.BorderWidth(1), style.BorderColor(p.Separator), style.Background(p.Window), style.Overflow(style.Clip)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Padding(18, 22, 10, 22), style.Align(style.Center)).Children(func() {
						ui.Text(a.tr("Transcript")).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(p.Label))
					})
					a.practiceTranscript(t, snap)
				})
			})
			return
		}
		if narrow {
			ui.Column().Style(style.Width(style.Fill), style.Padding(4, 16, 8, 16)).Children(func() {
				a.practiceSelectorsCompact(t, busy)
			})
		} else {
			ui.Row().Style(style.Width(style.Fill), style.Padding(0, 20, 8, 20), style.Gap(12)).Children(func() {
				a.practiceSelectors(t, busy)
			})
		}
		orbSize := float32(112)
		orbPad := style.Padding(4, 12, 12, 12)
		if narrow {
			orbSize, orbPad = 84, style.Padding(0, 12, 10, 12)
		}
		ui.Column().Style(style.Width(style.Fill), style.Shrink(0), style.Align(style.Center), orbPad, style.Gap(6)).Children(func() {
			orb.View(snap.State, level, orbSize)
			voiceStatusPill(t, status, snap.State != practice.StateIdle)
			ui.Text(a.tr("AI-generated audio")).Style(style.FontSize(11), style.TextColor(p.Label2))
		})
		a.practiceTranscript(t, snap)
		ui.Column().Style(style.Width(style.Fill), style.Shrink(0), style.Padding(9, 16, 12, 16), style.Gap(8)).
			Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Separator)).Children(func() {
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
	languages, scenarios, providers := a.practiceOptions()
	wrap := func(fn func()) {
		ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(fn)
	}
	wrap(func() {
		practiceSelect(t, a.tr("Target language"), &s.cfg.TargetLanguage, languages, busy, func() {
			a.resetPractice()
			a.warmVoice(s.cfg.TargetLanguage)
		})
	})
	wrap(func() {
		practiceSelect(t, a.tr("Scenario"), &s.cfg.Scenario, scenarios, busy, a.resetPractice)
	})
	wrap(func() {
		practiceSelect(t, a.tr("AI provider"), &s.cfg.ProviderID, providers, busy, a.resetPractice)
	})
}

// practiceSelectorsCompact pairs each label with its select on one row so three
// selectors fit on a phone without squeezing three columns side by side.
func (a *App) practiceSelectorsCompact(t *ui.Theme, busy bool) {
	s := &a.practice
	languages, scenarios, providers := a.practiceOptions()
	row := func(label string, fn func()) {
		ui.Row().Key(label).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Text(label).Style(style.Width(108), style.FontSize(12), style.FontWeight(500), style.TextColor(pal(t).Label2), style.SingleLine(true))
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(fn)
		})
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		row(a.tr("Target language"), func() {
			if busy {
				a.practiceBusyValue(t, s.cfg.TargetLanguage, languages)
			} else {
				kit.Select(t, &s.cfg.TargetLanguage, languages, kit.SelectStyle{Name: a.tr("Target language")}, func(string) {
					a.resetPractice()
					a.warmVoice(s.cfg.TargetLanguage)
				})
			}
		})
		row(a.tr("Scenario"), func() {
			if busy {
				for _, option := range scenarios {
					if option.Value == s.cfg.Scenario {
						ui.Text(option.Label).Style(style.Height(kit.ControlHeight), style.FontSize(13), style.SingleLine(true))
					}
				}
			} else {
				kit.Select(t, &s.cfg.Scenario, scenarios, kit.SelectStyle{Name: a.tr("Scenario")}, func(practice.Scenario) { a.resetPractice() })
			}
		})
		row(a.tr("AI provider"), func() {
			if busy {
				a.practiceBusyValue(t, s.cfg.ProviderID, providers)
			} else {
				kit.Select(t, &s.cfg.ProviderID, providers, kit.SelectStyle{Name: a.tr("AI provider")}, func(string) { a.resetPractice() })
			}
		})
	})
}

func (a *App) practiceBusyValue(t *ui.Theme, selected string, options []kit.SelectOption[string]) {
	for _, option := range options {
		if option.Value == selected {
			ui.Text(option.Label).Style(style.Height(kit.ControlHeight), style.FontSize(13), style.SingleLine(true))
			return
		}
	}
}

func (a *App) practiceSelectorsStacked(t *ui.Theme, busy bool) {
	s := &a.practice
	languages, scenarios, providers := a.practiceOptions()
	ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		practiceSelect(t, a.tr("Target language"), &s.cfg.TargetLanguage, languages, busy, func() {
			a.resetPractice()
			a.warmVoice(s.cfg.TargetLanguage)
		})
		practiceSelect(t, a.tr("Scenario"), &s.cfg.Scenario, scenarios, busy, a.resetPractice)
		practiceSelect(t, a.tr("AI provider"), &s.cfg.ProviderID, providers, busy, a.resetPractice)
	})
}

func (a *App) practiceOptions() ([]kit.SelectOption[string], []kit.SelectOption[practice.Scenario], []kit.SelectOption[string]) {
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
	return languages, scenarios, options
}

func practiceSelect[T comparable](t *ui.Theme, label string, selected *T, options []kit.SelectOption[T], busy bool, changed func()) {
	ui.Column().Key(label).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(5)).Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal(t).Label2), style.SingleLine(true))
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
		ui.Column().Style(style.Width(style.Fill), style.Padding(12, 22, 20, 22), style.Gap(12)).Children(func() {
			if len(snap.History) == 0 && heard == "" && snap.Draft == "" {
				ui.Column().Style(style.Width(style.Fill), style.Padding(48, 20), style.Gap(12), style.Align(style.Center), style.Radius(kit.RadiusCard), style.Background(p.Grouped)).Children(func() {
					ui.Column().Style(style.Width(44), style.Height(44), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.Background(p.AccentSoft)).Children(func() {
						ui.Icon(iconMic).Style(style.FontSize(20), style.TextColor(p.Accent))
					})
					ui.Text(a.tr("Press Speak to start the conversation.")).Style(style.TextColor(p.Label2), style.FontSize(14))
				})
				return
			}
			message := func(key any, role practice.Role, text, feedback string) {
				label, fill, ink := a.tr("Tutor"), p.Grouped, p.Label2
				align := style.Start
				if role == practice.RoleUser {
					label, fill, ink = a.tr("You"), p.AccentSoft, p.AccentInk
					align = style.End
				}
				ui.Row().Key(key).Style(style.Width(style.Fill), style.Justify(align)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.MaxWidth(600), style.Radius(kit.RadiusCard), style.Background(fill)).Style(style.Padding(12, 16), style.Gap(6)).Children(func() {
						ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(ink))
						ui.Text(text).Style(style.FontSize(14), style.LineHeight(1.55), style.TextColor(p.Label))
						if feedback != "" {
							ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(kit.RadiusControl)).Style(style.Background(p.Cell)).Children(func() {
								ui.Text(a.tr("Feedback")+": "+feedback).Style(style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Label2))
							})
						}
					})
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
		b := kit.Button(t, kit.Primary, icon, label, true).
			Disabled(s.mic != nil && s.mic.stopped)
		b.OnClick(kit.Then(a.togglePracticeMic))
	})
}
