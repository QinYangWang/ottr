package asr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"ottr/internal/models"
)

func TestEncodePCM16WAVRoundTrip(t *testing.T) {
	in := []float32{0, 0.5, -0.5, 1.0, -1.0, 1.5, -1.5}
	wav := encodePCM16WAV(16000, in)
	p := filepath.Join(t.TempDir(), "test.wav")
	if err := os.WriteFile(p, wav, 0o644); err != nil {
		t.Fatal(err)
	}
	got, rate, err := readWav(p)
	if err != nil {
		t.Fatal(err)
	}
	if rate != 16000 {
		t.Fatalf("rate = %d, want 16000", rate)
	}
	if len(got) != len(in) {
		t.Fatalf("len = %d, want %d", len(got), len(in))
	}
	want := []float32{0, 0.5, -0.5, 1.0, -1.0, 1.0, -1.0}
	for i := range want {
		if math.Abs(float64(got[i]-want[i])) > 0.001 {
			t.Errorf("sample[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestCrispASRClientDecodeBatchAndLoad(t *testing.T) {
	var gotLang, gotModel string
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/inference":
			calls++
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			gotLang = r.FormValue("language")
			f, _, err := r.FormFile("file")
			if err != nil {
				http.Error(w, "missing file", http.StatusBadRequest)
				return
			}
			f.Close()
			resp := crispasrInferenceResp{
				Backend:  "sensevoice",
				Duration: 1.0,
				Text:     "你好世界",
				Segments: []crispasrSegment{
					{
						T0:   0,
						T1:   1000,
						Text: "你好世界",
						Tokens: []crispasrToken{
							{Text: "你好", T0: 100, T1: 500},
							{Text: "世界", T0: 500, T1: 900},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/load":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			gotModel = r.FormValue("model")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := newCrispASRClientForURL(srv.URL)
	results, err := client.DecodeBatch(16000, "zh", [][]float32{
		make([]float32, 1600),
		make([]float32, 800),
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || gotLang != "zh" {
		t.Fatalf("calls=%d gotLang=%q, want 2 / zh", calls, gotLang)
	}
	if len(results) != 2 || results[0].Text != "你好世界" {
		t.Fatalf("unexpected results: %+v", results)
	}
	if len(results[0].Tokens) != 2 || results[0].Stamps[0] != 0.1 || results[0].Stamps[1] != 0.5 {
		t.Errorf("tokens/stamps = %v / %v", results[0].Tokens, results[0].Stamps)
	}

	if err := client.loadModel(models.ASRModel{GGUF: "/tmp/other.gguf", Backend: "sensevoice"}); err != nil {
		t.Fatal(err)
	}
	if gotModel != "/tmp/other.gguf" {
		t.Errorf("load model = %q", gotModel)
	}
}

func TestCrispASRClientDiarization(t *testing.T) {
	var gotDiarize, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotDiarize = r.FormValue("diarize")
		gotMethod = r.FormValue("diarize_method")
		resp := crispasrInferenceResp{
			Backend: "sensevoice",
			Segments: []crispasrSegment{
				{T0: 0, T1: 1500, Text: "Hello", Speaker: "(speaker 0) "},
				{T0: 1500, T1: 3000, Text: "Hi there", Speaker: "(speaker 1) "},
				{T0: 3000, T1: 4200, Text: "How are you?", Speaker: "(speaker 0) "},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newCrispASRClientForURL(srv.URL)
	segs, err := client.InferWithDiarization(context.Background(), 16000, "en", make([]float32, 1600), "")
	if err != nil {
		t.Fatal(err)
	}
	if gotDiarize != "true" || gotMethod != "foxnose" {
		t.Fatalf("diarize=%q method=%q, want true / foxnose", gotDiarize, gotMethod)
	}
	if len(segs) != 3 {
		t.Fatalf("got %d segments, want 3", len(segs))
	}
	if segs[0].Speaker != 1 || segs[1].Speaker != 2 || segs[2].Speaker != 1 {
		t.Errorf("speakers = [%d %d %d], want [1 2 1]", segs[0].Speaker, segs[1].Speaker, segs[2].Speaker)
	}
}

func TestCrispASRBatchSizeAndLanguage(t *testing.T) {
	crisp := models.ASRModel{Kind: models.KindSenseVoice, Engine: models.EngineCrispASR, GGUF: "sv.gguf"}
	sherpa := models.ASRModel{Kind: models.KindSenseVoice, Engine: models.EngineSherpa}
	if offlineBatchSizeFor(crisp) != 1 {
		t.Errorf("crispasr batch size = %d, want 1", offlineBatchSizeFor(crisp))
	}
	if offlineBatchSizeFor(sherpa) != 8 {
		t.Errorf("sherpa SenseVoice batch size = %d, want 8", offlineBatchSizeFor(sherpa))
	}
	if got := decodeLanguage(crisp, "ZH"); got != "zh" {
		t.Errorf("decodeLanguage(crisp, ZH) = %q, want zh", got)
	}
	if got := decodeLanguage(crisp, "auto"); got != "" {
		t.Errorf("decodeLanguage(crisp, auto) = %q, want empty", got)
	}
}

func TestUnpackCrispASRTarGzAndZip(t *testing.T) {
	tmp := t.TempDir()

	// 1. tar.gz (macOS arm64)
	tgzPath := filepath.Join(tmp, "crispasr-macos-arm64.tar.gz")
	f, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	for name, data := range map[string]string{
		"crispasr-macos-arm64/crispasr":        "bin",
		"crispasr-macos-arm64/libc2pa_c.dylib": "lib",
		"crispasr-macos-arm64/README.txt":      "skip",
	} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	_ = f.Close()

	macDir := filepath.Join(tmp, "mac-out")
	if err := os.MkdirAll(macDir, 0o755); err != nil {
		t.Fatal(err)
	}
	written, err := unpackCrispASR(tgzPath, Target{OS: "darwin", Arch: "arm64"}, macDir, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 2 {
		t.Errorf("mac written = %v, want 2 files", written)
	}
	if err := CheckCrispASR(CurrentCrispASR, macDir, Target{OS: "darwin", Arch: "arm64"}); err != nil {
		t.Errorf("CheckCrispASR mac: %v", err)
	}

	// 2. zip (Windows amd64)
	zipPath := filepath.Join(tmp, "crispasr-windows-x86_64-cpu.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for name, data := range map[string]string{
		"crispasr.exe": "exe",
		"README.txt":   "skip",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	_ = zw.Close()
	_ = zf.Close()

	winDir := filepath.Join(tmp, "win-out")
	if err := os.MkdirAll(winDir, 0o755); err != nil {
		t.Fatal(err)
	}
	written, err = unpackCrispASR(zipPath, Target{OS: "windows", Arch: "amd64"}, winDir, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[0] != "crispasr.exe" {
		t.Errorf("win written = %v, want [crispasr.exe]", written)
	}
	if err := CheckCrispASR(CurrentCrispASR, winDir, Target{OS: "windows", Arch: "amd64"}); err != nil {
		t.Errorf("CheckCrispASR win: %v", err)
	}
}
