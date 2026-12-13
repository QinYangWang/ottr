package practice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ottr/internal/providers"
)

func testProvider(server *httptest.Server) providers.Provider {
	return providers.Provider{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"}
}

func writeReply(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, text)
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for operation")
		var zero T
		return zero
	}
}

func TestStreamChatDeliversDeltasBeforeDone(t *testing.T) {
	seen := make(chan string, 2)
	next := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("X-Test") != "practice" {
			t.Error("wrong chat request method, path, or headers")
		}
		var request chatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		want := chatRequest{Model: "test-model", Stream: true, Messages: []chatMessage{{RoleSystem, "Tutor"}, {RoleUser, "Hello"}}}
		if !reflect.DeepEqual(request, want) {
			t.Errorf("request = %+v, want %+v", request, want)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": heartbeat\r\n\r\ndata: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\r\n\r\ndata: {\"choices\":[{\"delta\":{\"content\":\"Good\"}}]}\r\n\r\n")
		w.(http.Flusher).Flush()
		select {
		case <-next:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[\ndata: {\"delta\":{\"content\":\" morning\"}}]}\n\ndata: [DONE]\n\ndata: ignored\n\n")
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := testProvider(server)
	p.BaseURL += "/v1/chat/completions"
	p.Headers = map[string]string{"X-Test": "practice"}
	result := make(chan string, 1)
	go func() {
		reply, err := StreamChat(ctx, p, []Message{{Role: RoleUser, Text: "Hello"}}, "Tutor", func(delta string) { seen <- delta })
		if err != nil {
			t.Error(err)
		}
		result <- reply
	}()
	if first := receive(t, seen); first != "Good" {
		t.Errorf("first delta = %q", first)
	}
	close(next)
	if second := receive(t, seen); second != " morning" {
		t.Errorf("second delta = %q", second)
	}
	if reply := receive(t, result); reply != "Good morning" {
		t.Errorf("reply = %q", reply)
	}
}

func TestStreamChatFallbackAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name, body, want, wantError string
		status                      int
	}{
		{name: "JSON fallback", body: `{"choices":[{"message":{"content":"Bonjour"}}]}`, want: "Bonjour"},
		{name: "empty JSON", body: `{"choices":[]}`, wantError: "empty chat reply"},
		{name: "empty SSE", body: "data: [DONE]\n\n", wantError: "empty chat reply"},
		{name: "bad SSE", body: "data: not-json\n\n", wantError: "decode chat event"},
		{name: "provider error", body: `{"error":{"message":"model not loaded"}}`, wantError: "model not loaded"},
		{name: "HTTP error", status: http.StatusBadGateway, wantError: "502"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			var deltas []string
			got, err := StreamChat(context.Background(), testProvider(server), []Message{{Role: RoleUser, Text: "Hi"}}, "", func(s string) { deltas = append(deltas, s) })
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || len(deltas) != 0 {
					t.Fatalf("got %q with %v and deltas %v, want %s", got, err, deltas, tt.wantError)
				}
				return
			}
			if err != nil || got != tt.want || !reflect.DeepEqual(deltas, []string{tt.want}) {
				t.Fatalf("got %q with %v and deltas %v", got, err, deltas)
			}
		})
	}
}

func TestSessionMultiTurnHistory(t *testing.T) {
	requests := make(chan chatRequest, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		requests <- req
		writeReply(w, "¿Algo más?")
	}))
	defer server.Close()
	s := NewSession(Config{TargetLanguage: "Spanish", Scenario: ScenarioCoffeeShop}, testProvider(server), nil, nil)
	if err := s.StartListening(); err != nil || s.Snapshot().State != StateListening {
		t.Fatalf("start listening: %v, state = %v", err, s.Snapshot().State)
	}
	if err := s.SendText(context.Background(), " "); err == nil || s.Snapshot().State != StateListening {
		t.Fatalf("blank text: %v, state = %v", err, s.Snapshot().State)
	}
	for _, line := range []string{" Un café ", "Con leche"} {
		if err := s.SendText(context.Background(), line); err != nil {
			t.Fatal(err)
		}
	}
	first, second := receive(t, requests), receive(t, requests)
	if len(first.Messages) != 2 || first.Messages[0].Role != RoleSystem || !strings.Contains(first.Messages[0].Content, "Spanish") || !strings.Contains(first.Messages[0].Content, "Coffee Shop") {
		t.Fatalf("initial prompt = %+v", first)
	}
	want := []chatMessage{{RoleUser, "Un café"}, {RoleAssistant, "¿Algo más?"}, {RoleUser, "Con leche"}}
	if len(second.Messages) < 1 || !reflect.DeepEqual(second.Messages[1:], want) {
		t.Fatalf("second request = %+v", second)
	}
	view := s.Snapshot()
	if view.State != StateIdle || view.Draft != "" || len(view.History) != 4 {
		t.Fatalf("session = %+v", view)
	}
	for i, m := range view.History {
		if m.ID != uint64(i+1) || m.CreatedAt.IsZero() {
			t.Fatalf("message = %+v", m)
		}
	}
	view.History[0].Text = "external mutation"
	if s.Snapshot().History[0].Text != "Un café" {
		t.Fatal("snapshot mutated the session")
	}
}

func TestSessionCancelAndBargeIn(t *testing.T) {
	streaming := make(chan struct{})
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Messages[len(req.Messages)-1].Content == "second" {
			writeReply(w, "replacement")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		close(streaming)
		<-r.Context().Done()
		close(stopped)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewSession(Config{}, testProvider(server), nil, nil)
	first := make(chan error, 1)
	go func() { first <- s.SendText(ctx, "first") }()
	receive(t, streaming)
	deadline := time.Now().Add(5 * time.Second)
	for s.Snapshot().Draft != "partial" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := s.Snapshot(); got.State != StateThinking || got.Draft != "partial" {
		t.Fatalf("streaming snapshot = %+v", got)
	}
	if err := s.StartListening(); !errors.Is(err, ErrBusy) {
		t.Errorf("start while thinking returned %v", err)
	}
	if err := s.SendText(ctx, "busy"); !errors.Is(err, ErrBusy) {
		t.Errorf("send while thinking returned %v", err)
	}
	s.Cancel()
	if got := s.Snapshot(); got.State != StateIdle || got.Draft != "" {
		t.Fatalf("after cancel = %+v", got)
	}
	if err := s.StartListening(); err != nil {
		t.Fatal(err)
	}
	if err := s.SendText(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	receive(t, stopped)
	if err := receive(t, first); !errors.Is(err, context.Canceled) {
		t.Fatalf("first turn returned %v", err)
	}
	got := s.Snapshot()
	if got.State != StateIdle || len(got.History) != 3 || got.History[2].Text != "replacement" {
		t.Fatalf("after replacement = %+v", got)
	}
}

type audioSinkFunc func(context.Context, []byte, string) error

func (f audioSinkFunc) PlayWAV(ctx context.Context, wav []byte, deviceID string) error {
	return f(ctx, wav, deviceID)
}

func TestSessionSpeechAndAsyncFeedback(t *testing.T) {
	feedbackStarted := make(chan struct{})
	releaseFeedback := make(chan struct{})
	wav := "RIFF....WAVE"
	var s *Session
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			var req chatRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if req.Stream {
				writeReply(w, "Try another sentence.")
				return
			}
			if len(req.Messages) != 2 || !strings.Contains(req.Messages[0].Content, "Chinese") || !strings.Contains(req.Messages[0].Content, "English") || req.Messages[1].Content != "I goes." {
				t.Errorf("feedback request = %+v", req)
			}
			close(feedbackStarted)
			select {
			case <-releaseFeedback:
				writeReply(w, "Say: I go.")
			case <-r.Context().Done():
			}
		case "/v1/audio/speech":
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			want := map[string]any{"model": "tts", "input": "Try another sentence.", "voice": "alloy", "speed": 0.95, "response_format": "wav"}
			if !reflect.DeepEqual(req, want) || r.Header.Get("Authorization") != "Bearer tts-key" {
				t.Errorf("speech request = %+v", req)
			}
			fmt.Fprint(w, wav)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s = NewSession(Config{
		TargetLanguage: "English", NativeLanguage: "Chinese", EnableFeedback: true,
		TTSBaseURL: server.URL + "/v1/audio/speech", TTSAPIKey: "tts-key", TTSModel: "tts", TTSVoice: "alloy",
		TTSSpeed: 0.95, OutputDeviceID: "virtual-cable",
	}, testProvider(server), OpenAITTSClient{}, audioSinkFunc(func(_ context.Context, audio []byte, device string) error {
		if string(audio) != wav || device != "virtual-cable" || s.Snapshot().State != StateSpeaking {
			return fmt.Errorf("sink got %q and %q in state %v", audio, device, s.Snapshot().State)
		}
		return nil
	}))
	completed := make(chan error, 1)
	go func() { completed <- s.SendText(ctx, "I goes.") }()
	receive(t, feedbackStarted)
	if err := receive(t, completed); err != nil {
		t.Fatal(err)
	}
	if state := s.Snapshot(); state.State != StateIdle || state.History[0].Feedback != "" {
		t.Fatalf("feedback blocked or arrived early: %+v", state)
	}
	close(releaseFeedback)
	deadline := time.Now().Add(5 * time.Second)
	for s.Snapshot().History[0].Feedback == "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := s.Snapshot().History[0].Feedback; got != "Say: I go." {
		t.Fatalf("feedback = %q", got)
	}
}

func TestSessionCancelDuringPlayback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			io.WriteString(w, "RIFF....WAVE")
			return
		}
		writeReply(w, "Hello")
	}))
	defer server.Close()
	playing := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewSession(Config{TTSBaseURL: server.URL, TTSModel: "tts"}, testProvider(server), OpenAITTSClient{}, audioSinkFunc(func(ctx context.Context, _ []byte, _ string) error {
		close(playing)
		<-ctx.Done()
		return ctx.Err()
	}))
	done := make(chan error, 1)
	go func() { done <- s.SendText(ctx, "Hi") }()
	receive(t, playing)
	s.Cancel()
	if err := receive(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("playback returned %v", err)
	}
	if got := s.Snapshot(); got.State != StateIdle || len(got.History) != 2 {
		t.Fatalf("after cancel = %+v", got)
	}
}

func TestSessionStreamsSpeechBeforeChatEnds(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			var req struct{ Input string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			fmt.Fprint(w, req.Input)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, delta := range []string{"こんにちは", "。元気"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", delta)
		}
		w.(http.Flusher).Flush()
		select {
		case <-release:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ですか？\u0021\\nSure. Yes！ What? Okay\"}}]}\n\ndata: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	played := make(chan string, 8)
	s := NewSession(Config{TTSBaseURL: server.URL, TTSModel: "tts"}, testProvider(server), OpenAITTSClient{}, audioSinkFunc(func(_ context.Context, wav []byte, _ string) error {
		played <- string(wav)
		return nil
	}))
	done := make(chan error, 1)
	go func() { done <- s.SendText(ctx, "こんにちは") }()
	if got := receive(t, played); got != "こんにちは。" {
		t.Fatalf("first sentence = %q", got)
	}
	if s.Snapshot().State != StateSpeaking {
		t.Fatal("not speaking during the chat stream")
	}
	close(release)
	for _, want := range []string{"元気ですか？", "Sure.", "Yes！", "What?", "Okay"} {
		if got := receive(t, played); got != want {
			t.Fatalf("sentence = %q, want %q", got, want)
		}
	}
	if err := receive(t, done); err != nil {
		t.Fatal(err)
	}
	select {
	case extra := <-played:
		t.Fatalf("extra audio: %q", extra)
	default:
	}
}

type synthFunc func(context.Context, string, Config) ([]byte, error)

func (f synthFunc) Synthesize(ctx context.Context, text string, cfg Config) ([]byte, error) {
	return f(ctx, text, cfg)
}

func TestSpeechPipelineSynthesizesWhilePlaying(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	firstPlaying, secondMade := make(chan struct{}), make(chan struct{})
	sentences := make(chan string, 2)
	sentences <- "First"
	sentences <- "Second"
	close(sentences)
	var played []string
	err := playSentences(ctx, sentences, Config{}, synthFunc(func(ctx context.Context, text string, _ Config) ([]byte, error) {
		if text == "Second" {
			select {
			case <-firstPlaying:
				close(secondMade)
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return []byte(text), nil
	}), audioSinkFunc(func(ctx context.Context, wav []byte, _ string) error {
		played = append(played, string(wav))
		if string(wav) == "First" {
			close(firstPlaying)
			select {
			case <-secondMade:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}), func() {})
	if err != nil || !reflect.DeepEqual(played, []string{"First", "Second"}) {
		t.Fatalf("playback = %v, %v", played, err)
	}
}

func TestSpeechPipelinePlaybackErrorCancelsSynthesis(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	synthesizing, canceled := make(chan struct{}), make(chan struct{})
	sentences := make(chan string, 2)
	sentences <- "First"
	sentences <- "Second"
	close(sentences)
	playErr := errors.New("output unavailable")
	err := playSentences(ctx, sentences, Config{}, synthFunc(func(ctx context.Context, text string, _ Config) ([]byte, error) {
		if text == "Second" {
			close(synthesizing)
			<-ctx.Done()
			close(canceled)
			return nil, ctx.Err()
		}
		return []byte(text), nil
	}), audioSinkFunc(func(ctx context.Context, wav []byte, _ string) error {
		select {
		case <-synthesizing:
			return playErr
		case <-ctx.Done():
			return ctx.Err()
		}
	}), func() {})
	if !errors.Is(err, playErr) {
		t.Fatalf("playback error = %v, want %v", err, playErr)
	}
	select {
	case <-canceled:
	default:
		t.Fatal("pending synthesis was not canceled")
	}
}

func TestSpeechBufferSplitsOnlyTheFirstLongClause(t *testing.T) {
	var buffer speechBuffer
	var chunks []string
	emit := func(text string) { chunks = append(chunks, text) }
	buffer.write("；", emit)
	buffer.write("短，", emit)
	if len(chunks) != 0 {
		t.Fatalf("short clause emitted: %v", chunks)
	}
	clause := strings.Repeat("あ", 24)
	buffer.write(clause+"；", emit)
	buffer.write(clause+", still the same sentence. ", emit)
	want := []string{"；短，" + clause + "；", clause + ", still the same sentence."}
	if !reflect.DeepEqual(chunks, want) || strings.TrimSpace(buffer.String()) != "" {
		t.Fatalf("chunks = %q, rest = %q; want %q", chunks, buffer.String(), want)
	}
}

func TestSessionCancelsSpeechDuringChat(t *testing.T) {
	for _, stage := range []string{"synthesis", "playback"} {
		t.Run(stage, func(t *testing.T) {
			chatStopped, speechStarted, speechStopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/audio/speech" {
					io.Copy(io.Discard, r.Body)
					if stage == "synthesis" {
						close(speechStarted)
						<-r.Context().Done()
						close(speechStopped)
						return
					}
					io.WriteString(w, "RIFF....WAVE")
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello.\"}}]}\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				close(chatStopped)
			}))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := NewSession(Config{TTSBaseURL: server.URL, TTSModel: "tts"}, testProvider(server), OpenAITTSClient{}, audioSinkFunc(func(ctx context.Context, _ []byte, _ string) error {
				close(speechStarted)
				<-ctx.Done()
				close(speechStopped)
				return ctx.Err()
			}))
			done := make(chan error, 1)
			go func() { done <- s.SendText(ctx, "Hi") }()
			receive(t, speechStarted)
			s.Cancel()
			receive(t, chatStopped)
			receive(t, speechStopped)
			if err := receive(t, done); !errors.Is(err, context.Canceled) {
				t.Fatalf("SendText = %v", err)
			}
			if got := s.Snapshot(); got.State != StateIdle || len(got.History) != 1 || got.Draft != "" {
				t.Fatalf("after cancel = %+v", got)
			}
		})
	}
}

func TestSessionSpeechErrorDoesNotBlockChat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/audio/speech" {
			http.Error(w, "synthesis failed", http.StatusBadGateway)
			return
		}
		writeReply(w, strings.Repeat("Another sentence. ", 16))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := NewSession(Config{TTSBaseURL: server.URL, TTSModel: "tts"}, testProvider(server), OpenAITTSClient{}, audioSinkFunc(func(_ context.Context, _ []byte, _ string) error {
		t.Error("played failed synthesis")
		return nil
	}))
	if err := s.SendText(ctx, "Hi"); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("SendText = %v", err)
	}
	if got := s.Snapshot(); got.State != StateIdle || len(got.History) != 2 {
		t.Fatalf("after failed speech = %+v", got)
	}
}

func TestOpenAITTSVoiceReferenceRequiresAuthorization(t *testing.T) {
	reference := []byte("RIFF....WAVE reference")
	path := filepath.Join(t.TempDir(), "reference.wav")
	if err := os.WriteFile(path, reference, 0600); err != nil {
		t.Fatal(err)
	}
	requests := make(chan map[string]any, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		requests <- req
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	cfg := Config{TTSBaseURL: server.URL, TTSModel: "tts", VoiceCloneRefPath: path}
	client := OpenAITTSClient{}
	if _, err := client.Synthesize(context.Background(), "Hi", cfg); err == nil || !strings.Contains(err.Error(), "authorization") || len(requests) != 0 {
		t.Fatalf("unauthorized request: %v", err)
	}
	cfg.VoiceCloneAuthorized = true
	if _, err := client.Synthesize(context.Background(), " ", cfg); err == nil || len(requests) != 0 {
		t.Fatalf("empty input: %v", err)
	}
	if _, err := client.Synthesize(context.Background(), "Hi", cfg); err == nil || !strings.Contains(err.Error(), "empty audio") {
		t.Fatalf("empty response: %v", err)
	}
	request := receive(t, requests)
	if request["reference_audio"] != base64.StdEncoding.EncodeToString(reference) || request["speed"] != float64(1) {
		t.Errorf("authorized request sent the wrong reference or speed")
	}
}
