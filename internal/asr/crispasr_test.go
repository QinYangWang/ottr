package asr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"ottr/internal/models"
)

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
	mdl := models.ASRModel{
		Kind:    models.KindSenseVoice,
		Engine:  models.EngineCrispASR,
		Backend: "sensevoice",
		GGUF:    "/tmp/sensevoice-small-q4_k.gguf",
	}
	got := crispASRBaseArgs(mdl, "ZH", 2, "/tmp/firered-vad.gguf")
	want := []string{"-m", "/tmp/sensevoice-small-q4_k.gguf", "-t", "2", "--backend", "sensevoice", "-l", "zh", "--vad", "--vad-model", "/tmp/firered-vad.gguf", "-ng"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cpu+vad args = %v, want %v", got, want)
	}

	t.Setenv("OTTR_CRISPASR_GPU", "1")
	gotGPU := crispASRBaseArgs(mdl, "auto", 4, "")
	wantGPU := []string{"-m", "/tmp/sensevoice-small-q4_k.gguf", "-t", "4", "--backend", "sensevoice"}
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
	wantCohere := []string{"-m", "/tmp/cohere-transcribe-2-nano-q8_0.gguf", "-t", "4", "--backend", "cohere_v2", "-l", "de", "-ng"}
	if !reflect.DeepEqual(gotCohere, wantCohere) {
		t.Errorf("cohere_v2 supported lang args = %v, want %v", gotCohere, wantCohere)
	}
	gotCohereUnsupported := crispASRBaseArgs(cohereMdl, "yue", 4, "")
	wantCohereUnsupported := []string{"-m", "/tmp/cohere-transcribe-2-nano-q8_0.gguf", "-t", "4", "--backend", "cohere_v2", "-ng"}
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
	wantHaasJA := []string{"-m", "/tmp/haas-ja-v1.0-q8_0.gguf", "-t", "4", "--backend", "haas", "-l", "ja", "-ng"}
	if !reflect.DeepEqual(gotHaasJA, wantHaasJA) {
		t.Errorf("haas ja args = %v, want %v", gotHaasJA, wantHaasJA)
	}
	gotHaasNonJA := crispASRBaseArgs(haasMdl, "en", 4, "")
	wantHaasNonJA := []string{"-m", "/tmp/haas-ja-v1.0-q8_0.gguf", "-t", "4", "--backend", "haas", "-ng"}
	if !reflect.DeepEqual(gotHaasNonJA, wantHaasNonJA) {
		t.Errorf("haas non-ja args = %v, want %v", gotHaasNonJA, wantHaasNonJA)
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
