package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestManagerDetectsCrispASRGGUF(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "crispasr-sensevoice-small-q4_k")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ggufPath := filepath.Join(dir, "sensevoice-small-q4_k.gguf")
	payload := []byte("GGUF-mock-weights")
	if err := os.WriteFile(ggufPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(base, base)
	mdl, err := m.FindASRModel()
	if err != nil {
		t.Fatal(err)
	}
	if !mdl.IsCrispASR() || mdl.Engine != EngineCrispASR {
		t.Fatalf("expected EngineCrispASR, got %+v", mdl)
	}
	if mdl.Kind != KindSenseVoice || mdl.Backend != "sensevoice" {
		t.Errorf("kind=%q backend=%q, want sense_voice / sensevoice", mdl.Kind, mdl.Backend)
	}
	if mdl.GGUF != ggufPath || mdl.Size != int64(len(payload)) {
		t.Errorf("gguf=%q size=%d", mdl.GGUF, mdl.Size)
	}

	offers := m.Available()
	var foundCrisp, foundSherpa bool
	for _, o := range offers {
		if o.ID == "crispasr-sensevoice-small-q4_k" {
			foundCrisp = true
			if !o.Installed || o.Path != dir || o.Engine != EngineCrispASR {
				t.Errorf("crispasr offer mismatch: %+v", o)
			}
		}
		if o.ID == "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17" {
			foundSherpa = true
			if o.Installed {
				t.Errorf("sherpa offer should not be marked installed by GGUF: %+v", o)
			}
		}
	}
	if !foundCrisp || !foundSherpa {
		t.Fatalf("expected both crisp (%v) and sherpa (%v) offers in %+v", foundCrisp, foundSherpa, offers)
	}
}

func TestInstallDownloadsSingleFileGGUF(t *testing.T) {
	payload := []byte("GGUF-fake-sensevoice-q4k-payload")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	m := NewManager(dir, dir)
	var last float64
	err := m.Install(context.Background(), Supported{
		ID:       "crispasr-sensevoice-small-q4_k",
		Kind:     KindSenseVoice,
		Engine:   EngineCrispASR,
		Name:     "SenseVoice Small (CrispASR Q4_K)",
		Size:     int64(len(payload)),
		URL:      srv.URL + "/sensevoice-small-q4_k.gguf",
		SHA256:   hex.EncodeToString(sum[:]),
		FileName: "sensevoice-small-q4_k.gguf",
	}, func(p float64) {
		last = p
	})
	if err != nil {
		t.Fatal(err)
	}
	if last != 1 {
		t.Errorf("final progress = %v, want 1", last)
	}
	mdl, err := m.FindASRModel()
	if err != nil {
		t.Fatal(err)
	}
	if !mdl.IsCrispASR() || filepath.Base(mdl.GGUF) != "sensevoice-small-q4_k.gguf" {
		t.Fatalf("installed model = %+v", mdl)
	}
}

func TestInstallGGUFRefusesBadChecksum(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("corrupted"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	m := NewManager(dir, dir)
	err := m.Install(context.Background(), Supported{
		ID:       "crispasr-sensevoice-small-q4_k",
		Kind:     KindSenseVoice,
		Engine:   EngineCrispASR,
		Name:     "SenseVoice Small (CrispASR Q4_K)",
		Size:     9,
		URL:      srv.URL + "/sensevoice-small-q4_k.gguf",
		SHA256:   "0000000000000000000000000000000000000000000000000000000000000000",
		FileName: "sensevoice-small-q4_k.gguf",
	}, nil)
	if err == nil {
		t.Fatal("expected checksum error")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "crispasr-sensevoice-small-q4_k")); !os.IsNotExist(statErr) {
		t.Fatalf("failed install left directory behind: %v", statErr)
	}
}
