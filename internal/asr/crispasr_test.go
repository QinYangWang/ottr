package asr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"ottr/internal/models"
	"ottr/internal/storage"
)

func TestCrispASRLiveWriteDuringClose(t *testing.T) {
	done := make(chan struct{})
	close(done)
	s := &crispasrLiveSink{
		conv: NewConverter(48000, 1), queue: make(chan []byte, 2), done: done, readEnd: done,
	}
	var workers sync.WaitGroup
	workers.Go(func() { _, _ = s.Write(make([]byte, 480*4)) })
	workers.Go(func() { _ = s.Close() })
	workers.Wait()
	if _, err := s.Write(make([]byte, 4)); err != io.ErrClosedPipe {
		t.Fatalf("write after close returned %v", err)
	}
}

func TestEncodePCM16LE(t *testing.T) {
	in := []float32{0, 0.5, -0.5, 1.0, -1.0, 1.5, -1.5}
	raw := encodePCM16LE(in)
	if len(raw) != len(in)*2 {
		t.Fatalf("len = %d, want %d", len(raw), len(in)*2)
	}
	want := []int16{0, 16384, -16384, 32767, -32767, 32767, -32767}
	for i, w := range want {
		got := int16(binary.LittleEndian.Uint16(raw[i*2:]))
		if got != w {
			t.Errorf("sample[%d] = %d, want %d", i, got, w)
		}
	}
}

func TestParseCrispASRJSON(t *testing.T) {
	raw := []byte(`{
		"crispasr": {"backend": "sensevoice", "language": "zh"},
		"transcription": [
			{"offsets": {"from": 240, "to": 1800}, "text": "  你好世界  ", "speaker": "(speaker 0)"},
			{"offsets": {"from": 1800, "to": 2100}, "text": "   "},
			{"offsets": {"from": 2200, "to": 4100}, "text": "第二位说话人", "speaker": "(speaker 1)"},
			{"offsets": {"from": 4200, "to": 5500}, "text": "回到第一位", "speaker": "(speaker 0)"}
		]
	}`)
	segs, err := parseCrispASRJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 3 {
		t.Fatalf("got %d segments, want 3: %+v", len(segs), segs)
	}
	if segs[0].Idx != 1 || segs[0].StartMs != 240 || segs[0].EndMs != 1800 || segs[0].Text != "你好世界" || segs[0].Speaker != 1 {
		t.Errorf("seg[0] = %+v", segs[0])
	}
	if segs[1].Speaker != 2 || segs[2].Speaker != 1 {
		t.Errorf("speakers = [%d %d %d], want [1 2 1]", segs[0].Speaker, segs[1].Speaker, segs[2].Speaker)
	}
}

func TestParseCrispASRStreamEvent(t *testing.T) {
	cases := []struct {
		name string
		line string
		want LiveSubtitle
		ok   bool
	}{
		{
			name: "partial",
			line: `{"type":"partial","utterance_id":1,"text":"is that they can be","t0":10.2,"t1":13.2}`,
			want: LiveSubtitle{Utterance: 1, StartMs: 10200, EndMs: 13200, Text: "is that they can be", Final: false},
			ok:   true,
		},
		{
			name: "final",
			line: `{"type":"final","utterance_id":1,"text":"is that they can be tuned.","speaker":"(Speaker 1)","t0":10.2,"t1":17.8}`,
			want: LiveSubtitle{Utterance: 1, StartMs: 10200, EndMs: 17800, Text: "is that they can be tuned.", Final: true},
			ok:   true,
		},
		{
			name: "silence heartbeat",
			line: `{"type":"silence","t":18.6}`,
			ok:   false,
		},
		{
			name: "empty text ignored",
			line: `{"type":"partial","utterance_id":2,"text":"   ","t0":1.0,"t1":2.0}`,
			ok:   false,
		},
		{
			name: "non-json stderr/noise ignored",
			line: `crispasr: loaded model`,
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseCrispASRStreamEvent([]byte(tc.line))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.ok, got)
			}
			if ok && got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCrispASRBaseArgs(t *testing.T) {
	t.Setenv("OTTR_CRISPASR_GPU", "")
	t.Setenv("OTTR_VAD_THRESHOLD", "")
	mdl := models.ASRModel{
		Kind:    models.KindSenseVoice,
		Engine:  models.EngineCrispASR,
		Backend: "sensevoice",
		GGUF:    "/tmp/sensevoice-small-q4_k.gguf",
	}
	got := crispASRBaseArgs(mdl, "ZH", 2, "/tmp/firered-vad.gguf")
	want := []string{"-m", "/tmp/sensevoice-small-q4_k.gguf", "-t", "2", "--backend", "sensevoice", "-l", "zh", "-sns", "--sensitivity", "conservative", "--vad", "--vad-model", "/tmp/firered-vad.gguf", "--vad-threshold", "0.68", "--vad-min-speech-duration-ms", "400", "-ng"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cpu+vad args = %v, want %v", got, want)
	}

	t.Setenv("OTTR_CRISPASR_GPU", "1")
	gotGPU := crispASRBaseArgs(mdl, "auto", 4, "")
	wantGPU := []string{"-m", "/tmp/sensevoice-small-q4_k.gguf", "-t", "4", "--backend", "sensevoice", "-sns", "--sensitivity", "conservative"}
	if !reflect.DeepEqual(gotGPU, wantGPU) {
		t.Errorf("gpu args = %v, want %v", gotGPU, wantGPU)
	}

	t.Setenv("OTTR_CRISPASR_GPU", "")
	cohereMdl := models.ASRModel{
		Kind:    models.KindCohereTranscribe2Nano,
		Engine:  models.EngineCrispASR,
		Backend: "cohere_v2",
		GGUF:    "/tmp/cohere-transcribe-2-nano-q8_0.gguf",
	}
	gotCohere := crispASRBaseArgs(cohereMdl, "de", 4, "")
	wantCohere := []string{"-m", "/tmp/cohere-transcribe-2-nano-q8_0.gguf", "-t", "4", "--backend", "cohere_v2", "-l", "de", "-sns", "--sensitivity", "conservative", "-ng"}
	if !reflect.DeepEqual(gotCohere, wantCohere) {
		t.Errorf("cohere_v2 supported lang args = %v, want %v", gotCohere, wantCohere)
	}
	gotCohereUnsupported := crispASRBaseArgs(cohereMdl, "yue", 4, "")
	wantCohereUnsupported := []string{"-m", "/tmp/cohere-transcribe-2-nano-q8_0.gguf", "-t", "4", "--backend", "cohere_v2", "-sns", "--sensitivity", "conservative", "-ng"}
	if !reflect.DeepEqual(gotCohereUnsupported, wantCohereUnsupported) {
		t.Errorf("cohere_v2 unsupported lang args = %v, want %v", gotCohereUnsupported, wantCohereUnsupported)
	}

	haasMdl := models.ASRModel{
		Kind:    models.KindHaasJA,
		Engine:  models.EngineCrispASR,
		Backend: "haas",
		GGUF:    "/tmp/haas-ja-v1.0-q8_0.gguf",
	}
	gotHaasJA := crispASRBaseArgs(haasMdl, "ja", 4, "")
	wantHaasJA := []string{"-m", "/tmp/haas-ja-v1.0-q8_0.gguf", "-t", "4", "--backend", "haas", "-l", "ja", "-sns", "--sensitivity", "conservative", "-ng"}
	if !reflect.DeepEqual(gotHaasJA, wantHaasJA) {
		t.Errorf("haas ja args = %v, want %v", gotHaasJA, wantHaasJA)
	}
	gotHaasNonJA := crispASRBaseArgs(haasMdl, "en", 4, "")
	wantHaasNonJA := []string{"-m", "/tmp/haas-ja-v1.0-q8_0.gguf", "-t", "4", "--backend", "haas", "-sns", "--sensitivity", "conservative", "-ng"}
	if !reflect.DeepEqual(gotHaasNonJA, wantHaasNonJA) {
		t.Errorf("haas non-ja args = %v, want %v", gotHaasNonJA, wantHaasNonJA)
	}
}

func TestIsHallucinatedSpeech(t *testing.T) {
	hallucinated := []string{
		"♪",
		"♪ 音楽 ♪",
		"[Music]",
		"[音楽]",
		"（拍手）",
		"【BGM】",
		"あああああ",
		"うん、うん、うん、うん",
		"la la la la",
		"ご視聴ありがとうございました。",
		"Thank you for watching!",
		"请不吝点赞订阅转发打赏支持明镜与点点栏目",
	}
	for _, s := range hallucinated {
		if !isHallucinatedSpeech(s) {
			t.Errorf("expected %q to be filtered as BGM hallucination", s)
		}
	}
	realSpeech := []string{
		"月にはね、うさぎがいるんだって。",
		"今日は本当にありがとうございました。",
		"Thank you for coming to the meeting today.",
		"好的，我们明天上午讨论这个方案。",
		"うん、わかったよ。",
		"はいはいはい。",
		"そうそうそう。",
	}
	for _, s := range realSpeech {
		if isHallucinatedSpeech(s) {
			t.Errorf("real speech %q was falsely filtered", s)
		}
	}
}

// The live segmentation window is what keeps a sentence in one piece: a line
// closed after 450 ms of silence cuts Japanese speech mid-phrase, and the
// recognizer then decodes the fragment without its context.
func TestCrispASRStreamArgsLiveSegmentation(t *testing.T) {
	t.Setenv("OTTR_LIVE_THREADS", "2")
	t.Setenv("OTTR_LIVE_STEP_MS", "800")
	t.Setenv("OTTR_CRISPASR_GPU", "")
	t.Setenv("OTTR_VAD_THRESHOLD", "")
	mdl := models.ASRModel{
		Kind:    models.KindCohereTranscribe2Nano,
		Engine:  models.EngineCrispASR,
		Backend: "cohere_v2",
		GGUF:    "/tmp/cohere-transcribe-2-nano-q8_0.gguf",
	}
	args := crispASRStreamArgsWithTuning(mdl, "ja", "/tmp/firered-vad.gguf", DefaultTuning())
	want := []string{
		"--stream", "--stream-json",
		"-m", "/tmp/cohere-transcribe-2-nano-q8_0.gguf", "-t", "2", "--backend", "cohere_v2", "-l", "ja",
		"-sns", "--sensitivity", "conservative",
		"--vad", "--vad-model", "/tmp/firered-vad.gguf", "--vad-threshold", "0.68", "--vad-min-speech-duration-ms", "400",
		"-ng",
		"--stream-step", "800",
		"--stream-final-on-silence-ms", "800",
		"--stream-vad-merge-gap-ms", "400",
		"--stream-utterance-max-sec", "15",
		"--vad-max-speech-duration-s", "15",
		"--transcript-mode", "clean",
	}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("stream args = %v, want %v", args, want)
	}
}

func TestLiveStreamMergeGapStaysBelowSilenceWindow(t *testing.T) {
	for _, silence := range []int{200, 400, 450, 800, 1200, 2000} {
		gap := liveStreamMergeGap(silence)
		if gap < 100 || gap > 400 {
			t.Errorf("merge gap for %d ms = %d, want 100..400", silence, gap)
		}
		if gap >= silence {
			t.Errorf("merge gap %d for %d ms silence closes a line before it can merge", gap, silence)
		}
	}
}

func TestDefaultTuningKeepsSentencesTogether(t *testing.T) {
	want := DefaultTuning()
	if want.SilenceFinalMs != 800 || want.MaxUtteranceSec != 15 {
		t.Fatalf("default silence window = %d ms / %d s, want 800 ms / 15 s", want.SilenceFinalMs, want.MaxUtteranceSec)
	}
	filled := Tuning{Sensitivity: "conservative"}.Normalized()
	if filled.SilenceFinalMs != want.SilenceFinalMs || filled.MaxUtteranceSec != want.MaxUtteranceSec {
		t.Errorf("Normalized filled %d ms / %d s, want the defaults", filled.SilenceFinalMs, filled.MaxUtteranceSec)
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

func TestServiceTracksWorkerPIDs(t *testing.T) {
	s := NewService(nil, nil, nil)
	if pids := s.WorkerPIDs(); len(pids) != 0 || s.WorkerPID() != 0 {
		t.Fatalf("empty service reported PIDs %v / %d", pids, s.WorkerPID())
	}
	drop2 := s.TrackWorkerPID(200)
	drop1 := s.TrackWorkerPID(100)
	if got := s.WorkerPIDs(); len(got) != 2 || got[0] != 100 || got[1] != 200 || s.WorkerPID() != 100 {
		t.Fatalf("tracked PIDs = %v (first %d), want [100 200]", got, s.WorkerPID())
	}
	drop1()
	drop1() // idempotent
	if got := s.WorkerPIDs(); len(got) != 1 || got[0] != 200 {
		t.Fatalf("after drop1: %v, want [200]", got)
	}
	drop2()
	if got := s.WorkerPIDs(); len(got) != 0 || s.WorkerPID() != 0 {
		t.Fatalf("after drop2: %v / %d, want empty", got, s.WorkerPID())
	}
}

func TestServiceTuningAndCustomPresets(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "tuning.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	s := NewService(nil, nil, nil)
	s.Open(db)

	if got := s.GetTuning(); !got.SameValues(DefaultTuning()) {
		t.Fatalf("initial tuning = %+v, want default %+v", got, DefaultTuning())
	}
	if presets := s.TuningPresets(); len(presets) < 4 {
		t.Fatalf("expected >=4 built-in presets, got %d", len(presets))
	}

	custom := Tuning{
		Sensitivity:        "aggressive",
		SuppressNST:        false,
		FilterHallucinated: false,
		VADThreshold:       0.42,
		VADMinSpeechMs:     200,
		SilenceFinalMs:     700,
		MaxUtteranceSec:    12,
	}
	saved, err := s.SaveCustomPreset("Podcast Studio", custom)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Builtin || saved.Name != "Podcast Studio" || saved.ID == "" {
		t.Fatalf("unexpected saved preset: %+v", saved)
	}
	if got := s.GetTuning(); got.PresetID != saved.ID || !got.SameValues(custom) {
		t.Fatalf("active tuning after SaveCustomPreset = %+v", got)
	}

	// Verify crispASRBaseArgsWithTuning applies the custom tuning values.
	t.Setenv("OTTR_CRISPASR_GPU", "")
	t.Setenv("OTTR_VAD_THRESHOLD", "")
	mdl := models.ASRModel{Kind: models.KindSenseVoice, Backend: "sensevoice", GGUF: "/tmp/sv.gguf"}
	args := crispASRBaseArgsWithTuning(mdl, "ja", 2, "/tmp/vad.gguf", custom)
	want := []string{"-m", "/tmp/sv.gguf", "-t", "2", "--backend", "sensevoice", "-l", "ja", "--sensitivity", "aggressive", "--vad", "--vad-model", "/tmp/vad.gguf", "--vad-threshold", "0.42", "--vad-min-speech-duration-ms", "200", "-ng"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("custom tuning args = %v, want %v", args, want)
	}

	// Deleting custom preset removes it from TuningPresets and clears active PresetID.
	if err := s.DeleteCustomPreset(saved.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range s.TuningPresets() {
		if p.ID == saved.ID {
			t.Errorf("deleted preset %s still listed", saved.ID)
		}
	}
	if got := s.GetTuning(); got.PresetID != "" {
		t.Errorf("deleted preset left PresetID=%q", got.PresetID)
	}
}

func TestMixedNanoLiveDefaults(t *testing.T) {
	for cpus, want := range map[int]int{1: 1, 4: 2, 8: 4, 12: 4, 24: 4} {
		if got := liveThreadsFor(cpus); got != want {
			t.Errorf("%d CPUs: %d threads, want %d", cpus, got, want)
		}
	}
	t.Setenv("OTTR_LIVE_THREADS", "6")
	t.Setenv("OTTR_LIVE_STEP_MS", "0")
	t.Setenv("OTTR_VAD_THRESHOLD", "")
	var tuning Tuning
	for _, p := range BuiltinTuningPresets() {
		if p.ID == "mixed_speech" {
			tuning = p.Tuning
		}
	}
	mdl := models.ASRModel{Kind: models.KindCohereTranscribe2Nano, Backend: "cohere_v2"}
	args := crispASRStreamArgsWithTuning(mdl, "auto", "vad", tuning)
	want := map[string]string{"-t": "6", "--stream-step": "1200", "--transcript-mode": "verbatim",
		"--vad-threshold": "0.52", "--vad-min-speech-duration-ms": "200", "--stream-final-on-silence-ms": "1000"}
	for i, arg := range args {
		if arg == "-l" {
			t.Fatal("forced a language in auto mode")
		}
		if v, ok := want[arg]; ok && i+1 < len(args) && args[i+1] == v {
			delete(want, arg)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing %v in %v", want, args)
	}
}

func TestLiveQueueCountsFractionalPacketsAndWarns(t *testing.T) {
	var warnings []string
	s := &crispasrLiveSink{queue: make(chan []byte, 3), emit: func(sub LiveSubtitle) {
		warnings = append(warnings, sub.Warn)
	}}
	s.push(make([]byte, 16))
	s.push(make([]byte, 16))
	s.push(make([]byte, 1999*32))
	s.push(make([]byte, 250*32))
	if s.queued != 2000*32 || s.dropped != 250*32 || len(warnings) != 2 {
		t.Fatalf("queued=%d dropped=%d warnings=%v", s.queued, s.dropped, warnings)
	}
}
