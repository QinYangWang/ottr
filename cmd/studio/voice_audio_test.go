package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"ottr/internal/practice"
)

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
			resolve := func(model string) func(context.Context) (string, error) {
				return func(context.Context) (string, error) {
					calls = append(calls, model)
					return server.URL + "/v1", nil
				}
			}
			client := voiceTTSClient{localURL: resolve("piper"), japaneseURL: resolve("irodori-tts")}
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
	client := voiceTTSClient{localURL: func(context.Context) (string, error) {
		calls += "en "
		return "http://127.0.0.1:37210/v1", nil
	}, japaneseURL: func(context.Context) (string, error) {
		calls += "ja "
		return "http://127.0.0.1:37211/v1", nil
	}}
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
	client := voiceTTSClient{localURL: func(context.Context) (string, error) { return "", startErr }}
	if _, err := client.Synthesize(context.Background(), "Hello.", practice.Config{}); !errors.Is(err, startErr) {
		t.Fatalf("local failure = %v", err)
	}
	client.localURL = func(context.Context) (string, error) {
		t.Error("started local TTS for a voice clone")
		return "", startErr
	}
	if _, err := client.Synthesize(context.Background(), "Hello.", practice.Config{
		VoiceCloneAuthorized: true, VoiceCloneRefPath: "reference.wav",
	}); err == nil {
		t.Fatal("built-in Piper accepted a voice clone")
	}
}
