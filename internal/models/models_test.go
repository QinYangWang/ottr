package models

import (
	"os"
	"path/filepath"
	"testing"

	"ottr/internal/storage"
)

func TestManagerNoModels(t *testing.T) {
	emptyDir := t.TempDir()
	m := NewManager(emptyDir, emptyDir)
	list, err := m.ListModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 models, got %d", len(list))
	}
	if _, err := m.FindASRModel(); err == nil {
		t.Fatal("expected error when no model installed")
	}
}

func TestManagerDetectsModel(t *testing.T) {
	base := t.TempDir()
	modelDir := filepath.Join(base, "sensevoice-test-model")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "sensevoice-small-q4_k.gguf"), []byte("dummy-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(base, base)
	list, err := m.ListModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Installed {
		t.Fatalf("expected 1 installed model, got %+v", list)
	}
	if list[0].Name != "SenseVoice Small" {
		t.Errorf("display name = %q", list[0].Name)
	}
	mdl, err := m.FindASRModel()
	if err != nil {
		t.Fatal(err)
	}
	if mdl.Dir != modelDir {
		t.Errorf("wrong dir: %s", mdl.Dir)
	}
	if mdl.Size != int64(len("dummy-data")) {
		t.Errorf("wrong size: %d", mdl.Size)
	}
	if mdl.Kind != KindSenseVoice || mdl.Engine != EngineCrispASR {
		t.Errorf("model kind=%q engine=%q", mdl.Kind, mdl.Engine)
	}
}

func TestSelectedModelIsUsedAndRemembered(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	base := t.TempDir()
	for _, name := range []string{"first-model", "second-model"} {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sensevoice-small-q4_k.gguf"), []byte("dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	m := NewManager(base, base)
	m.Open(db)
	if mdl, err := m.FindASRModel(); err != nil || mdl.Dir != filepath.Join(base, "first-model") {
		t.Fatalf("default model: %+v, %v", mdl, err)
	}

	second := filepath.Join(base, "second-model")
	if err := m.Select(second); err != nil {
		t.Fatal(err)
	}
	if mdl, err := m.FindASRModel(); err != nil || mdl.Dir != second {
		t.Fatalf("chosen model: %+v, %v", mdl, err)
	}

	first := filepath.Join(base, "first-model")
	if err := m.SelectLive(first); err != nil {
		t.Fatal(err)
	}
	reopened := NewManager(base, base)
	reopened.Open(db)
	if got := reopened.SelectedDir(); got != second {
		t.Errorf("the choice was not remembered: %q", got)
	}

	if mdl, err := reopened.FindLiveASRModel(); err != nil || mdl.Dir != first {
		t.Fatalf("live override: %+v, %v", mdl, err)
	}
	if err := os.RemoveAll(first); err != nil {
		t.Fatal(err)
	}
	if mdl, err := reopened.FindLiveASRModel(); err != nil || mdl.Dir != second {
		t.Fatalf("missing live override fallback: %+v, %v", mdl, err)
	}
	if err := reopened.SelectLive(""); err != nil || reopened.LiveDir() != "" {
		t.Fatalf("restore follow mode: %v", err)
	}

	if err := os.Remove(filepath.Join(second, "sensevoice-small-q4_k.gguf")); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.FindASRModel(); err == nil {
		t.Error("a broken chosen model was used anyway")
	}
}

func TestAvailableListsEverySupportedModel(t *testing.T) {
	m := NewManager(t.TempDir(), t.TempDir())
	offers := m.Available()
	if len(offers) != len(SupportedModels()) {
		t.Fatalf("%d offers for %d models", len(offers), len(SupportedModels()))
	}
	for _, offer := range offers {
		if offer.Installed || offer.DownloadSize == 0 || offer.Name == "" || offer.Engine != EngineCrispASR {
			t.Errorf("offer: %+v", offer)
		}
	}
}

func writeFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("dummy-data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGGUFClassification(t *testing.T) {
	cases := map[string]struct{ kind, backend string }{
		"sensevoice-small-q4_k.gguf":         {KindSenseVoice, "sensevoice"},
		"cohere-transcribe-2-nano-q4_k.gguf": {KindCohereTranscribe2Nano, "cohere_v2"},
		"cohere-transcribe-2-nano-q8_0.gguf": {KindCohereTranscribe2Nano, "cohere_v2"},
		"cohere-transcribe-2-q4_k.gguf":      {KindCohereTranscribe2, "cohere_v2"},
		"cohere-transcribe-2-q8_0.gguf":      {KindCohereTranscribe2, "cohere_v2"},
		"haas-ja-v1.0-q4_k.gguf":             {KindHaasJA, "haas"},
		"haas-ja-v1.0-q8_0.gguf":             {KindHaasJA, "haas"},
		"funasr-nano-q4_k.gguf":              {KindFunASRNano, "funasr"},
		"qwen3-asr-0.6b-q4_k.gguf":           {KindQwen3ASR, "qwen3"},
		"whisper-large-v3-q4_k.gguf":         {KindGGUF, ""},
	}
	for file, want := range cases {
		kind, backend := classifyGGUF(file)
		if kind != want.kind || backend != want.backend {
			t.Errorf("classifyGGUF(%q) = (%q, %q), want (%q, %q)", file, kind, backend, want.kind, want.backend)
		}
	}
}
