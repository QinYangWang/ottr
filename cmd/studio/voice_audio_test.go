package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ottr/internal/practice"
)

type testVoiceServer func(context.Context) (string, error)

func (s testVoiceServer) BaseURL(ctx context.Context) (string, error) { return s(ctx) }

func (s testVoiceServer) Synthesize(ctx context.Context, request func(string) ([]byte, error)) ([]byte, error) {
	url, err := s(ctx)
	if err != nil {
		return nil, err
	}
	return request(url)
}

func TestVoiceTTSRouting(t *testing.T) {
	for _, tc := range []struct {
		name, language, apiKey, model string
		external                      bool
	}{
		{name: "external", language: "Japanese", apiKey: "external-key", model: "chosen-model", external: true},
		{name: "built-in Piper", language: "English", apiKey: "unused-external-key"},
		{name: "built-in Irodori", language: "ja"},
		{name: "built-in Japanese practice", language: "Japanese"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Close == tc.external {
					t.Errorf("request Close = %t, external = %t", r.Close, tc.external)
				}
				var req struct {
					Input, Model       string
					SpokenDisclaimer   *bool  `json:"spoken_disclaimer"`
					MarkingAttestation string `json:"marking_attestation"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				model, auth := tc.model, "Bearer "+tc.apiKey
				if !tc.external {
					model, auth = "piper", ""
					if tc.language != "English" {
						model = "irodori-tts"
					}
				}
				switch {
				case tc.external && (req.MarkingAttestation != "" || req.SpokenDisclaimer != nil):
					t.Error("sent local disclosure settings to external endpoint")
				case !tc.external && (req.MarkingAttestation == "" || req.SpokenDisclaimer == nil || *req.SpokenDisclaimer):
					t.Error("built-in preset did not request visual disclosure")
				}
				if r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != auth ||
					req.Input != "Hello." || req.Model != model {
					t.Errorf("unexpected speech request: path = %q, input = %q, model = %q", r.URL.Path, req.Input, req.Model)
				}
				_, _ = io.WriteString(w, "RIFF....WAVE")
			}))
			defer server.Close()
			var calls []string
			resolve := func(model string) testVoiceServer {
				return func(context.Context) (string, error) {
					calls = append(calls, model)
					return server.URL + "/v1", nil
				}
			}
			client := voiceTTSClient{local: resolve("piper"), japanese: resolve("irodori-tts")}
			cfg := practice.Config{TTSBaseURL: " ", TTSAPIKey: tc.apiKey, TTSModel: tc.model, TargetLanguage: tc.language}
			if tc.external {
				cfg.TTSBaseURL = server.URL + "/v1"
			}
			wav, err := client.Synthesize(context.Background(), "Hello.", cfg)
			if err != nil || string(wav) != "RIFF....WAVE" {
				t.Fatalf("speech = %q, %v", wav, err)
			}
			switch {
			case tc.external && len(calls) == 0:
			case !tc.external && len(calls) == 1 && (calls[0] == "piper") == (tc.language == "English"):
			default:
				t.Fatalf("built-in URL calls = %v", calls)
			}
		})
	}
}

func TestVoiceTTSWarm(t *testing.T) {
	calls := ""
	client := voiceTTSClient{local: testVoiceServer(func(context.Context) (string, error) {
		calls += "en "
		return "http://127.0.0.1:37210/v1", nil
	}), japanese: testVoiceServer(func(context.Context) (string, error) {
		calls += "ja "
		return "http://127.0.0.1:37211/v1", nil
	})}
	for _, cfg := range []practice.Config{
		{TargetLanguage: "English"},
		{TargetLanguage: "Japanese"},
		{TargetLanguage: "Japanese", TTSBaseURL: "http://example.test"},
		{TargetLanguage: "Japanese", VoiceCloneRefPath: "reference.wav"},
	} {
		if err := client.Warm(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	if calls != "en ja " {
		t.Fatalf("warm calls = %q", calls)
	}
}

func TestVoiceTTSLocalErrors(t *testing.T) {
	startErr := errors.New("cannot start sidecar")
	client := voiceTTSClient{local: testVoiceServer(func(context.Context) (string, error) { return "", startErr })}
	if _, err := client.Synthesize(context.Background(), "Hello.", practice.Config{}); !errors.Is(err, startErr) {
		t.Fatalf("local failure = %v", err)
	}
	client.local = testVoiceServer(func(context.Context) (string, error) {
		t.Error("started local TTS for a voice clone")
		return "", startErr
	})
	if _, err := client.Synthesize(context.Background(), "Hello.", practice.Config{
		VoiceCloneAuthorized: true, VoiceCloneRefPath: "reference.wav",
	}); err == nil {
		t.Fatal("built-in Piper accepted a voice clone")
	}
}

func TestVoiceTTSLocalOverrideAndClone(t *testing.T) {
	dir := t.TempDir()
	ref := filepath.Join(t.TempDir(), "reference.wav")
	wav := []byte("RIFF....WAVE" + strings.Repeat("x", 32))
	if err := os.WriteFile(ref, wav, 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.Close {
			t.Error("local clone speech enabled HTTP keep-alive")
		}
		var req struct {
			Model, Voice string
			Speed        float64
			Consent      string `json:"consent_attestation"`
			Reference    string `json:"reference_audio"`
			Disclaimer   *bool  `json:"spoken_disclaimer"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Model != japaneseTTSModel || req.Speed != 1.25 || req.Consent == "" || req.Reference != "" ||
			req.Disclaimer != nil || r.Header.Get("Authorization") != "Bearer test-local-key" {
			t.Error("incorrect Irodori clone request")
		}
		staged, err := os.ReadFile(filepath.Join(dir, filepath.Base(req.Voice)+".wav"))
		if err != nil || string(staged) != string(wav) {
			t.Errorf("staged reference did not match: %v", err)
		}
		_, _ = w.Write(wav)
	}))
	defer server.Close()
	client := voiceTTSClient{
		japanese: testVoiceServer(func(context.Context) (string, error) { return server.URL, nil }),
		voiceDir: dir, voiceKey: "test-local-key",
	}
	cfg := practice.Config{TargetLanguage: "English", TTSBackend: japaneseTTSModel, TTSSpeed: 1.25, VoiceCloneRefPath: ref}
	if _, err := client.Synthesize(context.Background(), "Sample", cfg); err == nil {
		t.Fatal("unauthorized cloning did not fail")
	}
	cfg.VoiceCloneAuthorized = true
	if got, err := client.Synthesize(context.Background(), "Sample", cfg); err != nil || string(got) != string(wav) {
		t.Fatalf("clone speech = %q, %v", got, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("staged reference was not removed: %v, %v", files, err)
	}
}

func TestVoiceTTSKokoroOverrideWarmsSelectedBackend(t *testing.T) {
	calls := 0
	client := voiceTTSClient{kokoro: testVoiceServer(func(context.Context) (string, error) {
		calls++
		return "http://127.0.0.1:37212/v1", nil
	})}
	cfg := practice.Config{TargetLanguage: "Japanese", TTSBackend: "kokoro"}
	if err := client.Warm(context.Background(), cfg); err != nil || calls != 1 {
		t.Fatalf("warm Kokoro: %v, calls = %d", err, calls)
	}
}
