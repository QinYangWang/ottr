package native

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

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
	cancel      context.CancelFunc
	turn        uint64
	mic         *practiceMic
}

type practiceMic struct {
	stop                func()
	stopping, discarded bool
	mu                  sync.Mutex
	lines               map[int64]asr.LiveSubtitle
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
		a.virtualMic.outputs = nil
		if a.OutputDevices != nil {
			a.virtualMic.outputs = a.OutputDevices()
		}
	}
	if mode == modePractice {
		a.loadPracticeProviders()
	}
}

func (a *App) leaveVoiceMode() {
	switch a.voiceMode {
	case modePractice:
		a.cancelPractice()
	case modeVirtualMic:
		a.stopVirtualMic()
		a.stopVoiceTest()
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
	if s.mic != nil {
		s.mic.discarded = true
		a.finishPracticeMic(s.mic)
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.turn++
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

func (a *App) sendPracticeUtterance(text string) {
	s := &a.practice
	if s.cancel != nil || s.mic != nil {
		return
	}
	session := a.practiceSession()
	if session == nil {
		return
	}
	cfg, err := a.virtualMic.config()
	if err != nil {
		if session.Snapshot().State == practice.StateListening {
			session.Cancel()
		}
		s.notice = a.tr("Enter a valid speech speed in Virtual Mic.")
		return
	}
	var tts practice.TTSClient
	if cfg.TTSBaseURL != "" {
		tts = practice.OpenAITTSClient{}
	}
	session.SetSpeech(cfg, tts, a.VoiceOutput)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.turn++
	turn := s.turn
	s.notice = ""
	go func() {
		err := session.SendText(ctx, text)
		a.update(func() {
			if s.turn != turn {
				return
			}
			s.cancel = nil
			if err != nil && !errors.Is(err, context.Canceled) {
				s.notice = a.tr("Practice failed") + ": " + err.Error()
			}
		})
	}()
}

func (a *App) togglePracticeMic() {
	s := &a.practice
	if s.mic != nil {
		a.finishPracticeMic(s.mic)
		return
	}
	if a.ListenMicrophone == nil {
		s.notice = a.tr("Microphone or live speech recognition is unavailable.")
		return
	}
	session := a.practiceSession()
	if session == nil || s.cancel != nil {
		return
	}
	if err := session.StartListening(); err != nil {
		s.notice = err.Error()
		return
	}
	m := &practiceMic{lines: make(map[int64]asr.LiveSubtitle)}
	s.mic, s.notice = m, ""
	device := a.microphone.ID
	go func() {
		stop, err := a.ListenMicrophone(device, func(sub asr.LiveSubtitle) {
			if sub.Error != "" {
				a.update(func() { a.practiceMicError(m, sub.Error) })
			}
			if sub.Text != "" {
				m.mu.Lock()
				if !m.lines[sub.Utterance].Final {
					m.lines[sub.Utterance] = sub
				}
				m.mu.Unlock()
			}
		})
		a.update(func() {
			if err != nil || stop == nil {
				if !m.discarded {
					detail := ""
					if err != nil {
						detail = err.Error()
					}
					a.practiceMicError(m, detail)
				}
				s.mic = nil
				if stop != nil {
					go stop()
				}
				return
			}
			m.stop = stop
			if m.discarded {
				a.finishPracticeMic(m)
			}
		})
	}()
}

func (a *App) practiceMicError(m *practiceMic, detail string) {
	s := &a.practice
	if s.mic != m || m.discarded {
		return
	}
	a.cancelPractice()
	s.notice = a.tr("Microphone or live speech recognition is unavailable.")
	if detail != "" {
		s.notice += " " + detail
	}
}

func (a *App) finishPracticeMic(m *practiceMic) {
	if m.stop == nil || m.stopping {
		return
	}
	m.stopping = true
	go func() {
		m.stop()
		text := m.text(true)
		a.update(func() {
			s := &a.practice
			s.mic = nil
			if m.discarded {
				return
			}
			if text == "" {
				s.session.Cancel()
				s.notice = a.tr("No speech was recognized. Try again.")
				return
			}
			a.sendPracticeUtterance(text)
		})
	}()
}

func (m *practiceMic) text(finalOnly bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []int64
	for id, line := range m.lines {
		if !finalOnly || line.Final {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	var parts []string
	for _, id := range ids {
		parts = append(parts, strings.TrimSpace(m.lines[id].Text))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func (a *App) practicePage(c *ui.Context, t *ui.Theme) {
	s, p := &a.practice, pal(t)
	var snap practice.Snapshot
	if s.session != nil {
		snap = s.session.Snapshot()
	}
	if s.cancel != nil && snap.State != practice.StateSpeaking {
		snap.State = practice.StateThinking
	}
	if s.cancel != nil || s.mic != nil || snap.FeedbackPending {
		c.After(50 * time.Millisecond)
	}
	busy := s.mic != nil || s.cancel != nil
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		a.toolbar(c, t, func() {
			toolbarTitle(c, t, a.tr("Practice"))
		}, func() {
			if kit.Button(c.Key("clear-practice"), t, kit.Ghost, nil, a.tr("Clear conversation"), false).Clicked() {
				a.resetPractice()
			}
		})
		ui.Row(c).FillWidth().Padding(0, 16, 8, 16).Gap(8).Children(func() {
			a.practiceSelectors(c, t, busy)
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
		if m := s.mic; m != nil && !m.discarded {
			if m.stop == nil {
				status = a.tr("Starting…")
			} else if m.stopping {
				status = a.tr("Finishing recognition…")
			}
		}
		ui.Column(c).FillWidth().Shrink(0).AlignItems(ui.Center).Padding(0, 12, 12, 12).Gap(6).Children(func() {
			orb.View(c, snap.State, level, 136)
			voiceStatusPill(c, t, status, snap.State != practice.StateIdle)
		})
		a.practiceTranscript(c, t, snap)
		ui.Column(c).FillWidth().Shrink(0).Padding(9, 16, 12, 16).Gap(8).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
			notice := s.notice
			if notice == "" && len(s.providers) == 0 {
				notice = a.tr("Add an AI provider in Settings to practice.")
				if s.providerErr != nil {
					notice += " " + s.providerErr.Error()
				}
			}
			if notice != "" {
				ui.Text(c, notice).TextColor(p.Label2).FontSize(12)
			}
			a.practiceControls(c, t)
		})
	})
}

func voiceStatusPill(c *ui.Context, t *ui.Theme, status string, active bool) {
	p := pal(t)
	dot, fill, ink, line := p.Label3, p.Cell, p.Label2, p.Separator
	if active {
		dot, fill, ink, line = p.Accent, p.AccentSoft, p.AccentInk, p.AccentLine
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Padding(4, 9).Gap(6).
		Radius(kit.RadiusPill).Background(fill).Border(1, line).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dot)
		ui.Text(c, status).TextColor(ink).FontWeight(500).FontSize(12).SingleLine()
	})
}

func (a *App) practiceSelectors(c *ui.Context, t *ui.Theme, busy bool) {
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
	practiceSelect(c, t, a.tr("Target language"), &s.cfg.TargetLanguage, languages, busy, a.resetPractice)
	practiceSelect(c, t, a.tr("Scenario"), &s.cfg.Scenario, scenarios, busy, a.resetPractice)
	practiceSelect(c, t, a.tr("AI provider"), &s.cfg.ProviderID, options, busy, a.resetPractice)
}

func practiceSelect[T comparable](c *ui.Context, t *ui.Theme, label string, selected *T, options []kit.SelectOption[T], busy bool, changed func()) {
	ui.Column(c.Key(label)).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(pal(t).Label2).SingleLine()
		if busy {
			for _, option := range options {
				if option.Value == *selected {
					ui.Text(c, option.Label).Height(kit.ControlHeight).FontSize(13).SingleLine()
					return
				}
			}
		}
		kit.Select(c, t, selected, options, kit.SelectStyle{Name: label}, func(T) { changed() })
	})
}

func (a *App) practiceTranscript(c *ui.Context, t *ui.Theme, snap practice.Snapshot) {
	p := pal(t)
	heard := ""
	if m := a.practice.mic; m != nil && !m.discarded {
		heard = m.text(false)
	}
	ui.Scroll(c.Key("practice-transcript")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(8, 16).Gap(8).Children(func() {
			if len(snap.History) == 0 && heard == "" {
				ui.Text(c, a.tr("Press Speak to start the conversation.")).TextColor(p.Label3).FontSize(13)
			}
			message := func(key any, role practice.Role, text, feedback string) {
				label, fill, ink := a.tr("Tutor"), p.Cell, p.Label2
				if role == practice.RoleUser {
					label, fill, ink = a.tr("You"), p.Fill, p.AccentInk
				}
				ui.Column(c.Key(key)).FillWidth().Radius(kit.RadiusCard).Background(fill).
					Border(1, p.Separator).Padding(10, 12).Gap(5).Children(func() {
					ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(ink)
					ui.Text(c, text).FontSize(14).TextColor(p.Label)
					if feedback != "" {
						ui.Column(c).FillWidth().Padding(6, 8).Radius(kit.RadiusControl).
							Background(p.AccentSoft).Border(1, p.AccentLine).Children(func() {
							ui.Text(c, a.tr("Feedback")+": "+feedback).FontSize(12).TextColor(p.AccentInk)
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

func (a *App) practiceControls(c *ui.Context, t *ui.Theme) {
	s := &a.practice
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		if s.cancel != nil || (s.mic != nil && (s.mic.stop == nil || s.mic.stopping)) {
			if kit.Button(c.Key("cancel-practice"), t, kit.Secondary, nil, a.tr("Cancel"), true).Clicked() {
				a.cancelPractice()
			}
			return
		}
		label, icon := a.tr("Speak"), iconMic
		if s.mic != nil {
			label, icon = a.tr("Stop"), iconStopSolid
		}
		if kit.Button(c.Key("practice-mic"), t, kit.Primary, icon, label, true).Clicked() {
			a.togglePracticeMic()
		}
	})
}
