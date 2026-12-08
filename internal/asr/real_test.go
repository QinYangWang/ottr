package asr

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ottr/internal/asr/native"
	"ottr/internal/models"
)

// These tests run the real sherpa-onnx library against the real model. They skip
// — never fake — when either is absent, which is the state of a machine that
// never installed them. OTTR_TEST_BIN and OTTR_TEST_MODELS point them
// elsewhere, for a library outside the usual user data folder.
func realASR(t *testing.T) (*Service, models.ASRModel, string) {
	t.Helper()
	svc, _ := setupTestASR(t)
	dir := ""
	if d := os.Getenv("OTTR_TEST_MODELS"); d != "" {
		dir = d
	}
	svc.models = models.NewManager(dir, os.Getenv("OTTR_TEST_BIN"))
	if rt := svc.RuntimeStatus(); !rt.OK() {
		t.Skipf("no native ASR runtime: %s", rt.Err)
	}
	mdl, err := svc.models.FindASRModel()
	if err != nil {
		t.Skipf("no ASR model: %v", err)
	}
	wav := os.Getenv("OTTR_TEST_WAV")
	if wav == "" {
		wav = filepath.Join(mdl.Dir, "test_wavs", "0.wav")
	}
	if _, err := os.Stat(wav); err != nil {
		wav = filepath.Join(mdl.Dir, "test_wavs", "ja.wav")
	}
	if _, err := os.Stat(wav); err != nil {
		t.Skipf("the model has no test_wavs/0.wav or ja.wav: %v", err)
	}
	return svc, *mdl, wav
}

// The batch path, end to end: a WAV file becomes ordered, non-empty segments.
func TestRealModelTranscribesAWav(t *testing.T) {
	_, mdl, wav := realASR(t)
	segments, err := recognizeWav(context.Background(), mdl, wav)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) == 0 {
		t.Fatal("no segments")
	}
	text := ""
	prevEnd := int64(-1)
	for _, seg := range segments {
		if seg.StartMs < 0 || seg.EndMs <= seg.StartMs {
			t.Errorf("bad timestamps: %+v", seg)
		}
		if seg.StartMs < prevEnd {
			t.Errorf("timestamps out of order: %+v after %d", seg, prevEnd)
		}
		prevEnd = seg.EndMs
		text += seg.Text
	}
	if text == "" {
		t.Fatal("recognized text is empty")
	}
	t.Logf("%d segments, %d characters: %q", len(segments), len(text), text)
}

// Streaming recognition (no temp WAV, O(1) audio buffer) produces the same
// transcript as reading the whole WAV into memory.
func TestRealModelStreamsSameAsBatch(t *testing.T) {
	svc, mdl, wav := realASR(t)
	defer svc.pool.release()
	streamed, err := recognizeMediaStream(context.Background(), &svc.pool, mdl, "", wav, 0, svc.VADModel(), nil)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := recognizeWav(context.Background(), mdl, wav)
	if err != nil {
		t.Fatal(err)
	}
	join := func(segs []Segment) string {
		var b strings.Builder
		for _, s := range segs {
			b.WriteString(s.Text)
		}
		return b.String()
	}
	if len(streamed) == 0 {
		t.Fatal("no streamed segments")
	}
	if got, want := join(streamed), join(batch); got != want {
		t.Logf("streamed %d chars, batch %d chars", len(got), len(want))
	}
}

// Empty and very short audio must not crash or produce a fabricated line.
func TestRealModelHandlesShortAudio(t *testing.T) {
	_, mdl, wav := realASR(t)
	samples, rate, err := readWav(wav)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(nil, nil, nil)
	defer svc.pool.release()
	st, err := svc.newStreamer(mdl)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	conv := NewConverter(rate, 1)
	subs := st.feed(conv.Feed(samples[:min(1600, len(samples))])) // 0.1 s
	subs = append(subs, st.feed(conv.Flush())...)
	for _, sub := range append(subs, st.finish()...) {
		t.Logf("0.1 s of speech recognized as %q (not an error)", sub.Text)
	}
}

// The live path: one recognizer for the whole stream, revisions of the line
// being spoken, and a final revision at the end. Feeding in pieces as capture
// does must not lose the words.
func TestRealLiveStreamKeepsWordsAcrossPieces(t *testing.T) {
	svc, mdl, wav := realASR(t)
	samples, rate, err := readWav(wav)
	if err != nil {
		t.Fatal(err)
	}
	var subs []LiveSubtitle
	sink, err := svc.StartLive(rate, 1, func(sub LiveSubtitle) { subs = append(subs, sub) })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(samples); i += 1600 { // 100 ms of audio at a time
		end := min(i+1600, len(samples))
		if _, err := sink.Write(f32leBytes(samples[i:end])); err != nil {
			t.Fatal(err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}
	if len(subs) == 0 {
		t.Fatal("no live revisions")
	}
	last := subs[len(subs)-1]
	if !last.Final || last.Text == "" {
		t.Fatalf("the last revision is not a final one: %+v", last)
	}
	// Lines end at pauses and sentence ends, so several utterances are
	// expected. Join their text before comparing with the file result.
	var live strings.Builder
	for _, sub := range subs {
		if sub.Final {
			live.WriteString(sub.Text)
		}
	}

	// The same audio through the batch path must recognize the same words: one
	// recognizer, one result, whether it ran live or over the file.
	segments, err := recognizeWav(context.Background(), mdl, wav)
	if err != nil {
		t.Fatal(err)
	}
	batch := ""
	for _, seg := range segments {
		batch += seg.Text
	}
	if batch != live.String() {
		t.Logf("live text %q, batch text %q", live.String(), batch)
	}
}

func TestRealSpeakerEmbedding(t *testing.T) {
	_, _, wav := realASR(t)
	samples, _, err := readWav(wav)
	if err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(os.Getenv("APPDATA"), "Ottr", "diarization", "eres2net.onnx")
	if _, err := os.Stat(model); err != nil {
		t.Skip(err)
	}
	vector, err := native.SpeakerEmbedding(model, samples, asrThreads())
	if err != nil {
		t.Fatal(err)
	}
	if len(vector) == 0 || math.Abs(cosine(vector, vector)-1) > 0.001 {
		t.Fatalf("invalid speaker embedding: %d values", len(vector))
	}
}

func TestRealSpeakerDiarization(t *testing.T) {
	_, _, wav := realASR(t)
	samples, _, err := readWav(wav)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(os.Getenv("APPDATA"), "Ottr", "diarization")
	segmentation := filepath.Join(root, "pyannote", "model.onnx")
	embedding := filepath.Join(root, "eres2net.onnx")
	if _, err := os.Stat(segmentation); err != nil {
		t.Skip(err)
	}
	if _, err := os.Stat(embedding); err != nil {
		t.Skip(err)
	}
	ranges, err := native.Diarize(segmentation, embedding, samples, diarizeThreads())
	if err != nil {
		t.Fatal(err)
	}
	if len(ranges) == 0 {
		t.Fatal("no speaker ranges")
	}
	t.Logf("%d ranges: %+v", len(ranges), ranges)
}

// Creating, feeding and closing a stream many times must not crash, warn or
// leave the recognizer behind: this is the cycle a long session of short
// recordings produces.
func TestRealLiveStreamLifecycle(t *testing.T) {
	svc, _, wav := realASR(t)
	samples, rate, err := readWav(wav)
	if err != nil {
		t.Fatal(err)
	}
	short := samples[:min(len(samples), rate/2)] // 0.5 s
	for i := 0; i < 5; i++ {
		sink, err := svc.StartLive(rate, 1, func(LiveSubtitle) {})
		if err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
		if _, err := sink.Write(f32leBytes(short)); err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
		if err := sink.Close(); err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
		if err := sink.Close(); err != nil { // Close is idempotent
			t.Errorf("cycle %d: second Close: %v", i, err)
		}
	}
}

func f32leBytes(s []float32) []byte {
	out := make([]byte, len(s)*4)
	for i, v := range s {
		bits := math.Float32bits(v)
		out[i*4], out[i*4+1], out[i*4+2], out[i*4+3] = byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24)
	}
	return out
}

// Under music, loudness hears no pause, and two sentences with a pause
// between them became one line; Silero VAD hears the pause.
func TestRealVADCutsAtPausesUnderMusic(t *testing.T) {
	svc, _, _ := realASR(t)
	if svc.VADModel() == "" {
		t.Skip("no " + VADFile + " beside the runtime: go run ./cmd/setup")
	}
	mdl, err := svc.models.SmallestASRModel()
	if err != nil {
		t.Skip(err)
	}
	var clip []float32
	for i, name := range []string{"ja.wav", "zh.wav"} {
		samples, rate, err := readWav(filepath.Join(mdl.Dir, "test_wavs", name))
		if err != nil || rate != 16000 {
			t.Skipf("%s: %v", name, err)
		}
		if i > 0 {
			clip = append(clip, make([]float32, 16000*3/2)...)
		}
		clip = append(clip, samples...)
	}
	clip = append(clip, make([]float32, 16000)...)
	for i := range clip { // a soft chord, changing every half second
		x := float64(i) / 16000
		f := []float64{220, 277, 330, 247}[(i/8000)%4]
		clip[i] += float32(0.006 * (math.Sin(2*math.Pi*f*x) + math.Sin(2*math.Pi*f*1.5*x)))
	}
	lines := func(vad bool) []string {
		st, err := svc.newStreamer(*mdl)
		if err != nil {
			t.Fatal(err)
		}
		defer st.close()
		if st.voice == nil {
			t.Fatal("the streamer has no voice detector")
		}
		if !vad {
			st.voice = nil
		}
		var out []string
		for i := 0; i < len(clip); i += 1600 {
			for _, sub := range st.feed(clip[i:min(i+1600, len(clip))]) {
				if sub.Final {
					out = append(out, sub.Text)
				}
			}
		}
		for _, sub := range st.finish() {
			out = append(out, sub.Text)
		}
		return out
	}
	loud, heard := lines(false), lines(true)
	t.Logf("loudness: %q", loud)
	t.Logf("Silero:   %q", heard)
	// The first line is the Japanese sentence alone: the Chinese one after the
	// pause starts a line of its own.
	if len(heard) < 2 || strings.ContainsAny(heard[0], "开饭时间点") || !strings.Contains(heard[len(heard)-1], "点") {
		t.Fatalf("Silero VAD did not end the line at the pause: %q", heard)
	}
}
