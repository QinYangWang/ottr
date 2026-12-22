package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ottr/internal/asr"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCorpusAndScoring(t *testing.T) {
	dir := t.TempDir()
	for _, group := range []string{"zh", "en", "ja"} {
		stem := filepath.Join(dir, group, "sample")
		put(t, stem+".mp4", "sample")
		put(t, stem+".srt", "1\r\n00:00:01,100 --> 00:00:02,200\r\n<i>A</i>\r\nB\r\n")
	}
	cases, err := corpus(options{data: dir, synthetic: true})
	if err != nil || len(cases) != 5 || cases[0].Ref != "A B" {
		t.Fatalf("fixtures %+v, err %v", cases, err)
	}
	for _, tc := range []struct {
		group, ref, hyp string
		n, distance     int
	}{
		{"zh", "你好！", "你", 2, 1},
		{"ja", "はい", "はい。", 2, 0},
		{"en", "It's a test.", "its test", 3, 1},
		{"zh-en", "部署 Kubernetes 和 Docker", "部署 kubernetes 和 Go", 5, 1},
	} {
		unit := metric(tc.group)
		ref, got := tokens(tc.ref, unit), tokens(tc.hyp, unit)
		if len(ref) != tc.n || edits(ref, got) != tc.distance {
			t.Errorf("%v -> %v", ref, got)
		}
	}
}

func TestDownloadCache(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "fixture")
	}))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "clip")
	if err := cached(t.Context(), path, s.URL); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := cached(t.Context(), path, s.URL); err != nil {
		t.Fatal(err)
	}
	put(t, path, "modified")
	if err := cached(t.Context(), path, s.URL); err == nil {
		t.Fatal("accepted modified cache")
	}
}

func TestExtractAndDecode(t *testing.T) {
	dir := t.TempDir()
	tsv, archive := filepath.Join(dir, "test.tsv"), filepath.Join(dir, "audio.tar.gz")
	put(t, tsv, "1\t12.wav\t原始字幕\tother\n")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	data := testWAV()
	if err := w.WriteHeader(&tar.Header{Name: "test/12.wav", Size: int64(len(data)), Mode: 0600}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	for _, closeFile := range []func() error{w.Close, z.Close, f.Close} {
		if err := closeFile(); err != nil {
			t.Fatal(err)
		}
	}
	if err := extractFleurs(dir, archive, tsv, 1); err != nil {
		t.Fatal(err)
	}
	cases, err := corpus(options{data: dir})
	if err != nil || len(cases) != 1 || cases[0].Ref != "原始字幕" {
		t.Fatalf("%v %v", cases, err)
	}
	pcm, err := cases[0].load(t.Context())
	if err != nil || len(pcm) < 15900 || len(pcm) > 16100 {
		t.Fatalf("decoded length %d: %v", len(pcm), err)
	}
}

func TestRealNoiseAndEventTiming(t *testing.T) {
	pcm, err := mix([]float32{0.1, 0.1}, []float32{-1, 1}, "0")
	if err != nil || math.Abs(float64(pcm[0])) > 1e-6 || math.Abs(float64(pcm[1])-0.2) > 1e-6 {
		t.Fatalf("mixed %v: %v", pcm, err)
	}
	s := asr.BenchmarkStream{PeriodMS: 4000, Events: []asr.BenchmarkEvent{
		{AtMS: 100, LiveSubtitle: asr.LiveSubtitle{Warn: "empty"}},
		{AtMS: 500, LiveSubtitle: asr.LiveSubtitle{Text: "a"}},
		{AtMS: 1200, LiveSubtitle: asr.LiveSubtitle{Text: "b", Final: true, EndMs: 900}},
		{AtMS: 5200, LiveSubtitle: asr.LiveSubtitle{Text: "c", Final: true, StartMs: 4100, EndMs: 4900}},
	}}
	rows := streamScores(s, 2)
	if rows[0].FirstMS != 500 || rows[0].Rewrites != 1 || rows[1].Text != "c" || rows[1].FinalMS[0] != 300 {
		t.Fatal(rows)
	}
}

func TestReportAndRegression(t *testing.T) {
	root := t.TempDir()
	r := report{Corpus: "demo", Rounds: 2, Rows: []result{
		{Units: 9, Seconds: 1, Text: "<script>evil()</script>"},
		{Units: 1, Errors: 1, Seconds: 1},
	}}
	o := options{maxError: -1, delta: 1}
	r.summarize(nil, o)
	if len(r.Issues) != 0 || r.Summary[0].Rate != 10 {
		t.Fatal(r)
	}
	if err := save(root, r); err != nil {
		t.Fatal(err)
	}
	if err := cli(context.Background(), []string{"report", "--root", root}); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "runs", "*", "report.html"))
	if err != nil || len(files) != 1 {
		t.Fatalf("reports %v: %v", files, err)
	}
	s, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(s), "&lt;script&gt;evil()") {
		t.Fatalf("missing escaped text: %v", err)
	}
	next := report{Rows: append([]result(nil), r.Rows...)}
	next.Rows[0].Errors++
	next.summarize(&r, o)
	if len(next.Issues) != 1 {
		t.Fatal("expected one regression")
	}
}

func testWAV() []byte {
	data := make([]byte, 44+32000)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for off, n := range map[int]uint32{4: 32036, 16: 16, 20: 65537, 24: 16000, 28: 32000, 32: 16<<16 | 2, 40: 32000} {
		binary.LittleEndian.PutUint32(data[off:], n)
	}
	return data
}

// Run a copy of this test binary as the actual child process. This exercises
// the production stdin, stdout, file-output and shutdown protocols without
// relying on an ASR installation or real speech in CI.
func TestMain(m *testing.M) {
	if os.Getenv("OTTR_ASRBENCH_STUB") == "1" && filepath.Base(os.Args[0]) == asr.CrispASRBinaryName(runtime.GOOS) {
		if slices.Contains(os.Args, "--stream-json") {
			if n, err := io.Copy(io.Discard, os.Stdin); err != nil || n < 120000 {
				os.Exit(2)
			}
			fmt.Println(`{"type":"partial","utterance_id":1,"t0":0,"t1":0.5,"text":"draft"}`)
			fmt.Println(`{"type":"final","utterance_id":1,"t0":0,"t1":1,"text":"A test"}`)
			os.Exit(0)
		}
		i := slices.Index(os.Args, "-of")
		if i < 0 || i+1 >= len(os.Args) {
			os.Exit(3)
		}
		if err := os.WriteFile(os.Args[i+1]+".json", []byte(`{"transcription":[{"text":"A test"}]}`), 0600); err != nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestBenchmarkCLI(t *testing.T) {
	t.Setenv("OTTR_ASRBENCH_STUB", "1")
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(bin, asr.FireRedVADFile), "vad")
	child := filepath.Join(bin, asr.CrispASRBinaryName(runtime.GOOS))
	if err := os.Link(exe, child); err != nil {
		b, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(child, b, 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(root, "models", "cohere-transcribe-2-nano-q8_0.gguf"), "model")
	stem := filepath.Join(root, "data", "en", "clip")
	put(t, stem+".wav", string(testWAV()))
	put(t, stem+".txt", "A test")
	for _, profile := range []string{"accuracy", "smoke"} {
		t.Run(profile, func(t *testing.T) {
			if err := cli(t.Context(), []string{"run", "--root", root, "--bin-dir", bin, "--profile", profile, "--max-error", "0"}); err != nil {
				t.Fatal(err)
			}
			paths, err := filepath.Glob(filepath.Join(root, "runs", "*", "results.json"))
			if err != nil || len(paths) == 0 {
				t.Fatalf("results: %v", err)
			}
			r, err := readReport(paths[len(paths)-1])
			if err != nil || r.Profile != profile || len(r.Rows) != 1 || r.Rows[0].Text != "A test" || r.Summary[0].Rate != 0 {
				t.Fatalf("%+v, %v", r, err)
			}
			if profile == "smoke" && (r.Rows[0].Rewrites != 1 || r.Summary[0].FinalN != 1) {
				t.Fatalf("missing partial or final: %+v", r.Rows[0])
			}
		})
	}
}
