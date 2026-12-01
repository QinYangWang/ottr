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
	modelDir := filepath.Join(base, "sherpa-streaming-test-model")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"tokens.txt", "model.int8.onnx"} {
		if err := os.WriteFile(filepath.Join(modelDir, f), []byte("dummy-data"), 0o644); err != nil {
			t.Fatal(err)
		}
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
	if mdl.Size != int64(len("dummy-data")*2) {
		t.Errorf("wrong size: %d", mdl.Size)
	}
	if mdl.Kind != KindSenseVoice {
		t.Errorf("model kind = %q", mdl.Kind)
	}
}

// Choosing a model in the Models page is what FindASRModel uses, and it is
// remembered in the settings table.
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
		for _, f := range []string{"tokens.txt", "model.int8.onnx"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("dummy"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	m := NewManager(base, base)
	m.Open(db)
	// Without a choice, the first valid directory is used.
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

	// Another launch reads the same choice.
	reopened := NewManager(base, base)
	reopened.Open(db)
	if got := reopened.SelectedDir(); got != second {
		t.Errorf("the choice was not remembered: %q", got)
	}

	// A chosen model that is no longer valid says so instead of quietly
	// transcribing with something else.
	if err := os.Remove(filepath.Join(second, "model.int8.onnx")); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.FindASRModel(); err == nil {
		t.Error("a broken chosen model was used anyway")
	}
}

// Every supported model is offered, whether or not one is on disk.
func TestAvailableListsEverySupportedModel(t *testing.T) {
	m := NewManager(t.TempDir(), t.TempDir())
	offers := m.Available()
	if len(offers) != len(SupportedModels()) {
		t.Fatalf("%d offers for %d models", len(offers), len(SupportedModels()))
	}
	for _, offer := range offers {
		if offer.Installed || offer.DownloadSize == 0 || offer.Name == "" {
			t.Errorf("offer: %+v", offer)
		}
	}
}

// A download is checked, unpacked and validated before it becomes the model.
func TestInstallDownloadsAndUnpacks(t *testing.T) {
	archive, err := os.ReadFile("testdata/tiny.tar.bz2")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	}))
	defer srv.Close()
	sum := sha256.Sum256(archive)
	dir := t.TempDir()
	m := NewManager(dir, dir)

	var reports []float64
	err = m.Install(context.Background(), Supported{
		ID: "tiny-model", Kind: KindSenseVoice, Name: "Tiny", Size: int64(len(archive)),
		URL: srv.URL, SHA256: hex.EncodeToString(sum[:]),
	}, func(p float64) {
		if len(reports) > 0 && p < reports[len(reports)-1] {
			t.Errorf("progress went back from %v to %v", reports[len(reports)-1], p)
		}
		reports = append(reports, p)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) == 0 || reports[len(reports)-1] != 1 {
		t.Fatalf("progress ended at %v", reports)
	}
	if len(reports) < 2 || reports[len(reports)-2] <= InstallUnpacksAt {
		t.Error("nothing was reported while the archive was checked and unpacked")
	}
	mdl, err := m.FindASRModel()
	if err != nil {
		t.Fatal(err)
	}
	if mdl.Kind != KindSenseVoice || filepath.Base(mdl.Dir) != "tiny-model" {
		t.Errorf("installed model: %+v", mdl)
	}
	offers := m.Available()
	if len(offers) == 0 || !offers[0].Installed || offers[0].Path != mdl.Dir {
		t.Errorf("the installed model is not offered: %+v", offers)
	}
}

// An archive with bytes the decompressor never touches still reports the
// whole install done: the unpack's fraction stays under 1, so the last report
// is what lands on it.
func TestInstallReportsDoneWithUnreadTail(t *testing.T) {
	archive, err := os.ReadFile("testdata/tiny.tar.bz2")
	if err != nil {
		t.Fatal(err)
	}
	padded := append(append([]byte{}, archive...), make([]byte, 64<<10)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(padded)
	}))
	defer srv.Close()
	sum := sha256.Sum256(padded)
	dir := t.TempDir()
	m := NewManager(dir, dir)

	var last float64
	err = m.Install(context.Background(), Supported{
		ID: "tiny-model", Kind: KindSenseVoice, Name: "Tiny", Size: int64(len(padded)),
		URL: srv.URL, SHA256: hex.EncodeToString(sum[:]),
	}, func(p float64) { last = p })
	if err != nil {
		t.Fatal(err)
	}
	if last != 1 {
		t.Errorf("progress ended at %v", last)
	}
}

// An archive that does not hash as pinned is dropped and installs nothing.
func TestInstallRefusesAnotherArchive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not the pinned bytes"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	m := NewManager(dir, dir)
	err := m.Install(context.Background(), Supported{
		ID: "tiny-model", Kind: KindSenseVoice, Name: "Tiny", Size: 20, URL: srv.URL,
		SHA256: "0000000000000000000000000000000000000000000000000000000000000000",
	}, nil)
	if err == nil {
		t.Fatal("an archive with another digest was installed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("a failed install left files: %v", entries)
	}
}

// writeFiles creates files under dir, each with a little content.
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

// The pinned Qwen3 ASR archive keeps its tokenizer in tokenizer/ (vocab.json
// and merges.txt, no tokenizer.json), as sherpa-onnx's qwen3_asr.tokenizer
// takes it: that layout is Qwen3 ASR, and the tokenizer is the folder.
func TestQwen3ASRArchiveLayout(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, "tokenizer/vocab.json", "tokenizer/merges.txt", "tokenizer/tokenizer_config.json",
		"conv_frontend.onnx", "encoder.int8.onnx", "decoder.int8.onnx")
	mdl, err := inspectASRDir(dir)
	if err != nil {
		t.Fatalf("the Qwen3 ASR archive layout is refused: %v", err)
	}
	if mdl.Kind != KindQwen3ASR || mdl.Tokenizer != filepath.Join(dir, "tokenizer") {
		t.Errorf("read as %s with tokenizer %q", mdl.Kind, mdl.Tokenizer)
	}
}

// FunASR Nano's archive keeps its tokenizer in Qwen3-0.6B/.
func TestFunASRNanoArchiveLayout(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, "Qwen3-0.6B/tokenizer.json", "Qwen3-0.6B/vocab.json", "Qwen3-0.6B/merges.txt",
		"embedding.int8.onnx", "encoder_adaptor.int8.onnx", "llm.int8.onnx")
	mdl, err := inspectASRDir(dir)
	if err != nil || mdl.Kind != KindFunASRNano || mdl.Tokenizer != filepath.Join(dir, "Qwen3-0.6B") {
		t.Fatalf("read as %+v, %v", mdl, err)
	}
}
