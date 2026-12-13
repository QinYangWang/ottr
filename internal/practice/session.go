package practice

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"ottr/internal/providers"
)

var ErrBusy = errors.New("practice: a reply is already in progress")

// Snapshot is a copy of the session, including any reply still streaming.
type Snapshot struct {
	State           State
	History         []Message
	Draft           string
	FeedbackPending bool
}

type Session struct {
	mu       sync.Mutex
	cfg      Config
	provider providers.Provider
	tts      TTSClient
	sink     AudioSink
	state    State
	history  []Message
	draft    strings.Builder
	nextID   uint64
	turn     uint64
	cancel   context.CancelFunc
	feedback map[uint64]context.CancelFunc
}

func NewSession(cfg Config, provider providers.Provider, tts TTSClient, sink AudioSink) *Session {
	if cfg.TargetLanguage == "" {
		cfg.TargetLanguage = "English"
	}
	if cfg.NativeLanguage == "" {
		cfg.NativeLanguage = cfg.TargetLanguage
	}
	if cfg.Scenario == "" {
		cfg.Scenario = ScenarioFreeConversation
	}
	provider.Headers = maps.Clone(provider.Headers)
	return &Session{cfg: cfg, provider: provider, tts: tts, sink: sink, feedback: make(map[uint64]context.CancelFunc)}
}

func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{State: s.state, History: slices.Clone(s.history), Draft: s.draft.String(), FeedbackPending: len(s.feedback) != 0}
}

// SetSpeech updates the speech output for the next turn without clearing the conversation.
func (s *Session) SetSpeech(cfg Config, tts TTSClient, sink AudioSink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.TTSBaseURL, s.cfg.TTSAPIKey = cfg.TTSBaseURL, cfg.TTSAPIKey
	s.cfg.TTSModel, s.cfg.TTSVoice, s.cfg.TTSSpeed = cfg.TTSModel, cfg.TTSVoice, cfg.TTSSpeed
	s.cfg.TTSBackend = cfg.TTSBackend
	s.cfg.VoiceCloneRefPath, s.cfg.VoiceCloneAuthorized = cfg.VoiceCloneRefPath, cfg.VoiceCloneAuthorized
	s.cfg.OutputDeviceID = cfg.OutputDeviceID
	s.tts, s.sink = tts, sink
}

// StartListening marks the session as listening; the caller owns microphone capture.
func (s *Session) StartListening() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == StateThinking || s.state == StateSpeaking {
		return ErrBusy
	}
	s.state = StateListening
	return nil
}

// Cancel stops the active turn and outstanding feedback without clearing history.
func (s *Session) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	for id, cancel := range s.feedback {
		cancel()
		delete(s.feedback, id)
	}
	s.turn = 0
	s.state = StateIdle
	s.draft.Reset()
}

// SendText handles one completed learner turn. Feedback, if enabled, is fetched
// separately after the spoken reply and does not delay this method's return.
// Keep ctx alive to allow feedback to finish after the reply.
func (s *Session) SendText(ctx context.Context, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("practice: a learner message is required")
	}
	s.mu.Lock()
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.state == StateThinking || s.state == StateSpeaking {
		s.mu.Unlock()
		return ErrBusy
	}
	turnCtx, cancel := context.WithCancel(ctx)
	turn := s.appendMessage(RoleUser, text)
	s.turn, s.cancel, s.state = turn, cancel, StateThinking
	history := slices.Clone(s.history)
	cfg, tts, sink := s.cfg, s.tts, s.sink
	s.mu.Unlock()

	answered := false
	defer func() {
		s.finishTurn(ctx, turnCtx, turn, text, answered)
		cancel()
	}()

	var sentences chan string
	var speechResult chan error
	var enqueue func(string)
	if tts != nil && sink != nil {
		sentences = make(chan string, 8)
		speechResult = make(chan error, 1)
		speechCtx, stopSpeech := context.WithCancel(turnCtx)
		defer stopSpeech()
		go func() {
			defer stopSpeech()
			speechResult <- playSentences(speechCtx, sentences, cfg, tts, sink, func() {
				s.mu.Lock()
				defer s.mu.Unlock()
				if s.turn == turn && turnCtx.Err() == nil {
					s.state = StateSpeaking
				}
			})
		}()
		enqueue = func(sentence string) {
			select {
			case sentences <- sentence:
			case <-speechCtx.Done():
			}
		}
	}
	var pending speechBuffer
	reply, err := StreamChat(turnCtx, s.provider, history, s.systemPrompt(), func(delta string) {
		s.mu.Lock()
		if s.turn == turn && turnCtx.Err() == nil {
			s.draft.WriteString(delta)
		}
		s.mu.Unlock()
		if enqueue != nil {
			pending.write(delta, enqueue)
		}
	})
	if err == nil {
		s.mu.Lock()
		err = turnCtx.Err()
		if err == nil {
			s.appendMessage(RoleAssistant, reply)
			s.draft.Reset()
			answered = true
		}
		s.mu.Unlock()
	}
	if sentences != nil {
		if err != nil {
			cancel()
		} else if tail := strings.TrimSpace(pending.String()); tail != "" {
			enqueue(tail)
		}
		close(sentences)
		playErr := <-speechResult
		if err == nil && playErr != nil {
			return playErr
		}
	}
	if err != nil {
		return err
	}
	return turnCtx.Err()
}

func (s *Session) appendMessage(role Role, text string) uint64 {
	s.nextID++
	s.history = append(s.history, Message{ID: s.nextID, Role: role, Text: text, CreatedAt: time.Now()})
	return s.nextID
}

func (s *Session) systemPrompt() string {
	return fmt.Sprintf("You are a supportive oral %s tutor. Role-play this scenario: %s. Speak in %s. Keep each reply short and natural for spoken conversation. Ask one relevant follow-up question. Do not include stage directions or a grammar critique.", s.cfg.TargetLanguage, s.cfg.Scenario, s.cfg.TargetLanguage)
}

func (s *Session) finishTurn(parent, turnCtx context.Context, turn uint64, text string, answered bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.turn != turn {
		return
	}
	s.turn, s.cancel, s.state = 0, nil, StateIdle
	s.draft.Reset()
	if answered && s.cfg.EnableFeedback && turnCtx.Err() == nil {
		ctx, cancel := context.WithCancel(parent)
		s.feedback[turn] = cancel
		go s.fetchFeedback(ctx, turn, text)
	}
}

func (s *Session) fetchFeedback(ctx context.Context, turn uint64, text string) {
	feedback, err := RequestFeedback(ctx, s.provider, s.cfg.TargetLanguage, s.cfg.NativeLanguage, text)
	s.mu.Lock()
	defer s.mu.Unlock()
	cancel, pending := s.feedback[turn]
	if !pending {
		return
	}
	defer cancel()
	delete(s.feedback, turn)
	if err != nil || ctx.Err() != nil {
		return
	}
	for i := range s.history {
		if s.history[i].ID == turn {
			s.history[i].Feedback = feedback
			break
		}
	}
}
