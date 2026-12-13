package asr

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"ottr/internal/models"
	"ottr/internal/settings"
)

func TestStartLiveWithLanguageKeepsTranscriptionDefault(t *testing.T) {
	svc, _ := setupTestASR(t)
	db, err := svc.store()
	if err != nil {
		t.Fatal(err)
	}
	prefs := &settings.Service{}
	prefs.Open(db)
	if err := prefs.Set(settings.TranscriptionLanguage, "ja"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.models.ModelsDir(), "sensevoice.gguf"), []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(svc.models.BinDir(), CrispASRBinaryName(runtime.GOOS))
	// The test binary need not recognize CrispASR flags; inspect the launched
	// command rather than depending on a native model or speech capture.
	if err := os.Link(exe, bin); err != nil {
		data, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	svc.rtCache = Runtime{Path: bin, Version: "test"}

	for _, tc := range []struct{ name, language, want string }{
		{"override", " EN ", "en"},
		{"explicit auto", "auto", ""},
		{"blank", "", "ja"},
		{"unsupported by model", "es", ""},
		{"recording", "", "ja"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := svc.StartLiveWithLanguage
			if tc.name == "recording" {
				start = func(rate, channels int, _ string, emit func(LiveSubtitle)) (io.WriteCloser, error) {
					return svc.StartLive(rate, channels, emit)
				}
			}
			writer, err := start(16000, 1, tc.language, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Close()
			args := writer.(*crispasrLiveSink).cmd.Args
			got := ""
			if i := slices.Index(args, "-l"); i >= 0 {
				got = args[i+1]
			}
			if got != tc.want {
				t.Errorf("CrispASR language = %q, want %q; args: %v", got, tc.want, args)
			}
			if prefs.Get(settings.TranscriptionLanguage) != "ja" {
				t.Error("live ASR changed the saved transcription language")
			}
		})
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := []struct {
		name string
		text []string
		want string
	}{
		{"chinese", []string{"今天我们讨论一下发布计划", "下周一之前完成"}, "zh"},
		{"japanese", []string{"今日はリリースについて話します"}, "ja"},
		{"korean", []string{"오늘 회의를 시작하겠습니다"}, "ko"},
		{"english", []string{"Let us talk about the release plan."}, "en"},
		{"chinese with an english word", []string{"我们用 Docker 部署这个服务"}, "zh"},
		{"nothing to judge by", []string{"", "12345"}, DefaultLanguage},
		{"no segments", nil, DefaultLanguage},
	}
	for _, tc := range cases {
		var segs []Segment
		for i, text := range tc.text {
			segs = append(segs, Segment{Idx: i + 1, Text: text})
		}
		if got := DetectLanguage(segs); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTranscriptLanguageIsDetectedAndCanBeSet(t *testing.T) {
	svc, _ := setupTestASR(t)
	db, _ := svc.store()

	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio)
		VALUES ('english', 'import', '/tmp/english.mp4', ?, 1)`, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	mediaID, _ := res.LastInsertId()

	if err := svc.saveTranscript(mediaID, []Segment{{Idx: 1, StartMs: 0, EndMs: 1000, Text: "hello there"}}); err != nil {
		t.Fatal(err)
	}
	tr, err := svc.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Language != "en" {
		t.Errorf("saved language is %q, want the detected en", tr.Language)
	}

	// The user can say otherwise, and that is what translation reads.
	if err := svc.SetLanguage(mediaID, "JA"); err != nil {
		t.Fatal(err)
	}
	if tr, err = svc.Get(mediaID); err != nil {
		t.Fatal(err)
	}
	if tr.Language != "ja" {
		t.Errorf("language after SetLanguage is %q, want ja", tr.Language)
	}

	if err := svc.SetLanguage(mediaID+1, "en"); err == nil {
		t.Error("setting the language of a media file without a transcript reported no error")
	}
}

func TestNormalizeAndModelLanguageMapping(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"und", ""},
		{"auto", ""},
		{" AUTO ", ""},
		{" EN ", "en"},
		{"ja", "ja"},
		{"ZH", "zh"},
	} {
		if got := NormalizeLanguage(tc.in); got != tc.want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Recognizer-level config values (reloaded when changed).
	for _, tc := range []struct{ kind, lang, want string }{
		{models.KindSenseVoice, "", "auto"},
		{models.KindSenseVoice, DefaultLanguage, "auto"},
		{models.KindSenseVoice, "ja", "ja"},
		{models.KindSenseVoice, "en", "en"},
		{models.KindSenseVoice, "zh", "zh"},
		{models.KindSenseVoice, "fr", "auto"},
		{models.KindFunASRNano, "", ""},
		{models.KindFunASRNano, DefaultLanguage, ""},
		{models.KindFunASRNano, "zh", "中文"},
		{models.KindFunASRNano, "en", "英文"},
		{models.KindFunASRNano, "ja", "日文"},
		{models.KindQwen3ASR, "ja", ""},
		{models.KindQwen3ASR, "en", ""},
	} {
		if got := recognizerLanguage(tc.kind, tc.lang); got != tc.want {
			t.Errorf("recognizerLanguage(%q, %q) = %q, want %q", tc.kind, tc.lang, got, tc.want)
		}
	}

	// Per-stream option values (Qwen3 ASR takes language hints per stream).
	for _, tc := range []struct{ kind, lang, want string }{
		{models.KindQwen3ASR, "", ""},
		{models.KindQwen3ASR, DefaultLanguage, ""},
		{models.KindQwen3ASR, "en", "English"},
		{models.KindQwen3ASR, "zh", "Chinese"},
		{models.KindQwen3ASR, "ja", "Japanese"},
		{models.KindQwen3ASR, "ko", "Korean"},
		{models.KindSenseVoice, "ja", ""},
		{models.KindFunASRNano, "ja", ""},
	} {
		if got := streamLanguage(tc.kind, tc.lang); got != tc.want {
			t.Errorf("streamLanguage(%q, %q) = %q, want %q", tc.kind, tc.lang, got, tc.want)
		}
	}
}

func TestSaveTranscriptHonorsExplicitLanguage(t *testing.T) {
	svc, _ := setupTestASR(t)
	db, _ := svc.store()

	res, err := db.Exec(`INSERT INTO media (name, source, path, created_at, has_audio)
		VALUES ('kanji', 'import', '/tmp/kanji.mp4', ?, 1)`, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	mediaID, _ := res.LastInsertId()

	// Kanji-only text looks like Chinese to DetectLanguage, so an explicit "ja"
	// choice must be preserved instead of reverting to "zh".
	segs := []Segment{{Idx: 1, StartMs: 0, EndMs: 1000, Text: "会議開始"}}
	if err := svc.saveTranscriptWithLanguage(mediaID, "ja", segs); err != nil {
		t.Fatal(err)
	}
	tr, err := svc.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Language != "ja" {
		t.Fatalf("explicit language saved as %q, want ja", tr.Language)
	}

	// Auto (DefaultLanguage) falls back to DetectLanguage.
	if err := svc.saveTranscriptWithLanguage(mediaID, DefaultLanguage, segs); err != nil {
		t.Fatal(err)
	}
	tr, err = svc.Get(mediaID)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Language != "zh" {
		t.Fatalf("auto language saved as %q, want detected zh", tr.Language)
	}

	// Default spoken language setting is read from the settings table.
	prefs := &settings.Service{}
	prefs.Open(db)
	if err := prefs.Set(settings.TranscriptionLanguage, "ja"); err != nil {
		t.Fatal(err)
	}
	if got := svc.defaultLanguage(); got != "ja" {
		t.Fatalf("defaultLanguage() = %q, want ja", got)
	}
}
