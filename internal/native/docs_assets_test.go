package native

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/models"
	"ottr/internal/providers"
	"ottr/internal/translate"
)

// TestDocsAssets renders the frame sequences behind docs/assets' GIFs and
// Practice/Virtual Mic demo, plus the two voice-page stills, from fixed
// synthetic fixtures and a fixed clock. It is off unless OTTR_DOCS_OUT names
// the output folder; scripts/docs-assets.sh runs it and encodes the assets.
func TestDocsAssets(t *testing.T) {
	out := os.Getenv("OTTR_DOCS_OUT")
	if out == "" {
		t.Skip("set OTTR_DOCS_OUT=<folder> (or run scripts/docs-assets.sh)")
	}
	time.Local = time.UTC
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	now := previewNow

	t.Run("onboarding", func(t *testing.T) {
		a, _, _ := previewApp(t)
		a.closeDetail()
		a.onboarding, a.modelLoaded, a.loadedTrans, a.localTransLoaded = true, true, true, true
		a.DataPath = "/demo/Ottr/data/ottr.db"
		a.Rec.Dir = "/demo/Ottr/recordings"
		a.MM.SetDirs("/demo/Ottr/models", "/demo/Ottr/bin")
		a.modelList = []models.Offer{
			{ID: "sensevoice", Name: "SenseVoice", Detail: "Fast, four languages", DownloadSize: 160 << 20},
			{ID: "funasr_nano", Name: "FunASR Nano", Detail: "Small, accurate in Chinese", DownloadSize: 240 << 20},
			{ID: "qwen3_asr", Name: "Qwen3 ASR 0.6B", Detail: "Large, the most accurate", DownloadSize: 900 << 20},
		}
		tt := docsAssetsTester(a.view, false)
		rec := newDocsAssetsWriter(t, out, "onboarding")
		for i := 0; i < 40; i++ {
			a.onboardStep = i / 8
			tt.Advance(125 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	})

	t.Run("library", func(t *testing.T) {
		a, ids, _ := previewApp(t)
		a.closeDetail()
		tt := docsAssetsTester(a.view, false)
		rec := newDocsAssetsWriter(t, out, "library")
		for i := 0; i < 40; i++ {
			switch {
			case i < 8:
				a.libraryGridView, a.inspectID = true, ids["Weekly product sync"]
			case i < 16:
				a.libraryGridView, a.inspectID = true, ids["Lumen Studio — customer call"]
			case i < 24:
				a.libraryGridView, a.inspectID = true, ids["Weekly product sync"]
			default:
				a.libraryGridView, a.inspectID = false, ids["Weekly product sync"]
			}
			tt.Advance(125 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	})

	t.Run("recording", func(t *testing.T) {
		a, _, _ := previewApp(t)
		a.closeDetail()
		a.recorderOpen, a.recording = true, true
		base := now.Add(-12*time.Minute - 48*time.Second)
		a.recName = "Recording 2026-11-11 13.27.04.mp4"
		a.modelLoaded = true
		a.modelList = []models.Offer{{ID: "sensevoice", Name: "SenseVoice", Detail: "Fast, four languages", Installed: true, Path: "/models/sensevoice"}}
		a.modelInUse = "/models/sensevoice"
		a.liveTranslate, a.trLang = true, "zh"
		a.captionsOpen = true
		l1 := liveLine{at: 768000, utterance: 1, text: "So the export dialog is the last thing blocking 0.6.1.", final: true}
		l2 := liveLine{at: 772000, utterance: 2, text: "I'll take it and pair with you tomorrow morning.", final: true}
		l3 := liveLine{at: 777000, utterance: 3, text: "Keep SRT and plain text, and drop the Word option.", final: true}
		trs := map[int64]liveTranslation{
			1: {text: l1.text, translated: "所以导出对话框是 0.6.1 最后的阻碍。"},
			2: {text: l2.text, translated: "我来做，明天上午和你结对。"},
			3: {text: l3.text, translated: "保留 SRT 和纯文本，去掉 Word 选项。"},
		}
		still := rooted(func() { th := a.applyTheme(); a.drain(); a.frame(th) })
		tt := docsAssetsTester(still, false)
		rec := newDocsAssetsWriter(t, out, "recording")
		feed := a.recordingLevels()
		for i := 0; i < 40; i++ {
			a.startedAt = base.Add(-time.Duration(i) * 125 * time.Millisecond)
			switch {
			case i < 8:
				a.late = []liveLine{l1}
			case i < 20:
				a.late = []liveLine{l1, l2}
			default:
				a.late = []liveLine{l1, l2, l3}
			}
			a.liveTrans = trs
			for j := 0; j < 4; j++ {
				seed := i*4 + j
				feed("mic", previewLevel(seed, false))
				feed("system", previewLevel(seed+11, true))
			}
			a.flushMeters()
			tt.Advance(125 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	})

	t.Run("audio-notes", func(t *testing.T) {
		a, _, _ := previewApp(t)
		a.closeDetail()
		a.audioNotesOpen, a.recording, a.audioRecording = true, true, true
		a.audioTitle = "Launch notes"
		base := now.Add(-89 * time.Second)
		l1 := liveLine{at: 55000, utterance: 1, text: "Let's record a quick voice note about the launch checklist.", final: true}
		l2 := liveLine{at: 64000, utterance: 2, text: "The preview build is ready, and the docs review is tomorrow morning.", final: true}
		l3 := liveLine{at: 86000, utterance: 3, text: "We still need to collect feedback before shipping.", final: true}
		n1 := audioKeyNote{atMs: 55000, text: "Record a quick launch checklist update"}
		n2 := audioKeyNote{atMs: 64000, text: "Review docs before tomorrow morning"}
		still := rooted(func() { th := a.applyTheme(); a.drain(); a.frame(th) })
		tt := docsAssetsTester(still, false)
		rec := newDocsAssetsWriter(t, out, "audio-notes")
		feed := a.recordingLevels()
		for i := 0; i < 40; i++ {
			a.startedAt = base.Add(-time.Duration(i) * 125 * time.Millisecond)
			switch {
			case i < 8:
				a.late, a.audioNotes = []liveLine{l1}, nil
			case i < 20:
				a.late, a.audioNotes = []liveLine{l1, l2}, []audioKeyNote{n1}
			default:
				a.late, a.audioNotes = []liveLine{l1, l2, l3}, []audioKeyNote{n1, n2}
			}
			for j := 0; j < 4; j++ {
				seed := i*4 + j
				feed("mic", previewLevel(seed, false))
				feed("system", previewLevel(seed+17, true))
			}
			a.flushMeters()
			tt.Advance(125 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	})

	t.Run("live-subtitles", func(t *testing.T) {
		a, _, _ := previewApp(t)
		a.closeDetail()
		a.subtitlesOpen = true
		a.modelLoaded, a.loadedTrans, a.localTransLoaded = true, true, true
		a.liveTranslate, a.trLang = true, "zh"
		lines := []liveLine{
			{at: 1000, utterance: 1, text: "月にはね、うさぎがいるんだって。", final: true},
			{at: 5000, utterance: 2, text: "まだ始めたばかりだけど、とても楽しいよ。", final: true},
			{at: 9000, utterance: 3, text: "一緒に練習してみよう。", final: true},
		}
		trs := map[int64]liveTranslation{
			1: {text: lines[0].text, translated: "听说月亮上住着兔子。"},
			2: {text: lines[1].text, translated: "虽然才刚开始，但很有趣哦。"},
			3: {text: lines[2].text, translated: "一起练习看看吧。"},
		}
		tt := docsAssetsTester(a.view, false)
		rec := newDocsAssetsWriter(t, out, "live-subtitles")
		for i := 0; i < 40; i++ {
			switch {
			case i < 10:
				a.late, a.liveTrans = []liveLine{lines[0]}, map[int64]liveTranslation{1: trs[1]}
			case i < 20:
				a.late, a.liveTrans = []liveLine{lines[0], lines[1]}, map[int64]liveTranslation{1: trs[1], 2: trs[2]}
			case i < 30:
				a.late, a.liveTrans = []liveLine{lines[0], lines[1], lines[2]}, map[int64]liveTranslation{1: trs[1], 2: trs[2], 3: trs[3]}
			default:
				a.late, a.liveTrans = []liveLine{lines[1], lines[2]}, map[int64]liveTranslation{2: trs[2], 3: trs[3]}
			}
			tt.Advance(125 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	})

	t.Run("playback", func(t *testing.T) {
		a, ids, _ := previewApp(t)
		sync := ids["Weekly product sync"]
		a.closeDetail()
		a.reload()
		a.openDetail(sync)
		a.trLang = "zh"
		a.loadTranscript()
		a.loadSummary()
		for i := 0; i < 200 && (!a.trLoaded || !a.sumLoaded); i++ {
			time.Sleep(2 * time.Millisecond)
			a.drain()
		}
		a.trans = translate.Translation{}
		for _, seg := range a.segs {
			if zh, ok := zhLines[seg.Text]; ok {
				a.trans.Segments = append(a.trans.Segments, translate.TranslationSegment{SegmentID: seg.ID, TranslatedText: zh})
			}
		}
		a.transLang, a.showTranslation, a.tab = "zh", true, tabTranscript
		base := 12*time.Minute + 9*time.Second
		tt := docsAssetsTester(a.view, false)
		rec := newDocsAssetsWriter(t, out, "playback")
		for i := 0; i < 40; i++ {
			off := base + time.Duration(i)*500*time.Millisecond
			a.playback = playback{id: sync, paused: true, offset: off, seekSeconds: float64(off / time.Second)}
			tt.Advance(125 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	})

	t.Run("voice-stills", func(t *testing.T) {
		dir := filepath.Join(out, "stills")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		a, _ := newTestApp(t)
		a.nowFn = func() time.Time { return now }
		t.Cleanup(a.cancelPractice)
		if _, err := a.Trans.AI().Save(providers.Provider{Name: "Local tutor", BaseURL: "http://127.0.0.1:1", Model: "tutor"}); err != nil {
			t.Fatal(err)
		}
		a.showVoiceMode(modePractice)
		tt := docsAssetsTester(a.view, false)
		for i := 0; i < 16; i++ {
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
		saveDocsPNG(t, filepath.Join(dir, "practice.png"), tt.Image())

		b, _ := newTestApp(t)
		b.nowFn = func() time.Time { return now }
		b.showVoiceMode(modeVirtualMic)
		tb := docsAssetsTester(b.view, false)
		for i := 0; i < 16; i++ {
			tb.Advance(50 * time.Millisecond)
			tb.Frame()
		}
		saveDocsPNG(t, filepath.Join(dir, "virtual-mic.png"), tb.Image())
	})

	t.Run("practice-demo", func(t *testing.T) {
		rec := newDocsAssetsWriter(t, out, "practice-demo")
		docsCaptureVoiceDemo(t, rec)
	})
}

func docsAssetsTester(view func(), dark bool) *ui.Tester {
	tt := ui.NewTester(view, 1280, 800)
	tt.SetTitleBar(ui.TitleBar{Height: TitleBarHeight, Right: 138})
	tt.SetDark(dark)
	return tt
}

type docsAssetsWriter struct {
	dir string
	n   int
}

func newDocsAssetsWriter(t *testing.T, root, name string) *docsAssetsWriter {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return &docsAssetsWriter{dir: dir}
}

func (r *docsAssetsWriter) add(t *testing.T, img image.Image) {
	t.Helper()
	saveDocsPNG(t, filepath.Join(r.dir, fmt.Sprintf("frame-%03d.png", r.n)), img)
	r.n++
}

func saveDocsPNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

type docsStreamChunk struct {
	text string
	ack  chan struct{}
}

// docsCaptureVoiceDemo renders the Practice & Virtual Mic demo video frames.
// Every async boundary is driven by a channel and a wait for the resulting UI
// text, never by a wall-clock sleep, so the frames are the same on every run.
func docsCaptureVoiceDemo(t *testing.T, rec *docsAssetsWriter) {
	t.Helper()
	now := previewNow
	capFrames := func(tt *ui.Tester, n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			tt.Advance(83 * time.Millisecond)
			tt.Frame()
			rec.add(t, tt.Image())
		}
	}

	// Practice: speak an order, stream a tutor reply, show feedback.
	a, _ := newTestApp(t)
	a.nowFn = func() time.Time { return now }
	a.logs().nowFn = func() time.Time { return now }
	t.Cleanup(a.cancelPractice)
	chunks := make(chan docsStreamChunk)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Messages []struct{ Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			io.WriteString(w, `{"choices":[{"message":{"content":"Nice order! More natural: I'd like a small latte, please."}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			c := <-chunks
			if c.text == "" {
				io.WriteString(w, "data: [DONE]\n\n")
				close(c.ack)
				return
			}
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", c.text)
			w.(http.Flusher).Flush()
			close(c.ack)
		}
	}))
	t.Cleanup(server.Close)
	addPracticeProvider(t, a, server.URL)
	microphone := make(chan func(asr.LiveSubtitle), 1)
	a.ListenMicrophone = func(_, _ string, emit func(asr.LiveSubtitle)) (func(), error) {
		microphone <- emit
		return func() {}, nil
	}
	tt := docsAssetsTester(a.view, false)
	voiceClick(t, tt, "Practice")
	waitFor(t, tt, "Local tutor")
	capFrames(tt, 6)
	voiceClick(t, tt, "Speak")
	waitFor(t, tt, "Stop")
	var emit func(asr.LiveSubtitle)
	select {
	case emit = <-microphone:
	case <-time.After(5 * time.Second):
		t.Fatal("practice microphone did not start")
	}
	emit(asr.LiveSubtitle{Utterance: 1, Text: "Hi, I'd like a", Final: false})
	waitFor(t, tt, "Hi, I'd like a")
	capFrames(tt, 6)
	emit(asr.LiveSubtitle{Utterance: 1, Text: "Hi, I'd like a latte, please.", Final: true})
	waitFor(t, tt, "Hi, I'd like a latte, please.")
	sendChunk := func(text string) {
		t.Helper()
		c := docsStreamChunk{text: text, ack: make(chan struct{})}
		chunks <- c
		<-c.ack
	}
	for _, part := range []string{"Welcome to the café! ", "What size would you like — ", "small or large?"} {
		sendChunk(part)
		waitFor(t, tt, part)
		capFrames(tt, 5)
	}
	sendChunk("")
	waitFor(t, tt, "Nice order!")
	capFrames(tt, 8)
	a.cancelPractice()

	// Virtual Mic: Chinese speech translated to Japanese and spoken out.
	b := newTTSSettingsTestApp(t)
	b.nowFn = func() time.Time { return now }
	b.logs().nowFn = func() time.Time { return now }
	t.Cleanup(b.stopVirtualMic)
	transStarted := make(chan struct{}, 1)
	transRelease := make(chan struct{})
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		transStarted <- struct{}{}
		<-transRelease
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"こんにちは、はじめまして。"}}]}`)
	}))
	t.Cleanup(aiServer.Close)
	p, err := b.Trans.AI().Save(providers.Provider{Name: "Local Translator", BaseURL: aiServer.URL, Model: "translator-model"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Trans.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	ttsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, "WAV-JA-AUDIO")
	}))
	t.Cleanup(ttsServer.Close)
	loadExternalTTSForTest(t, b, ttsServer.URL, "cosyvoice", "ja-voice")
	playStarted := make(chan struct{}, 1)
	playRelease := make(chan struct{})
	b.VoiceOutput = voiceTestSink(func(ctx context.Context, _ []byte, _ string) error {
		playStarted <- struct{}{}
		select {
		case <-playRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	emitCh := make(chan func(asr.LiveSubtitle), 1)
	b.ListenMicrophone = func(_, _ string, emit func(asr.LiveSubtitle)) (func(), error) {
		emitCh <- emit
		return func() {}, nil
	}
	tb := docsAssetsTester(b.view, false)
	voiceClick(t, tb, "Virtual Mic")
	waitFor(t, tb, "Idle")
	capFrames(tb, 6)
	voiceClick(t, tb, "Start")
	waitFor(t, tb, "Stop")
	waitFor(t, tb, "Listening")
	var emitB func(asr.LiveSubtitle)
	select {
	case emitB = <-emitCh:
	case <-time.After(5 * time.Second):
		t.Fatal("virtual mic microphone did not start")
	}
	emitB(asr.LiveSubtitle{Utterance: 1, Text: "你好", Final: false})
	waitFor(t, tb, "你好")
	capFrames(tb, 5)
	emitB(asr.LiveSubtitle{Utterance: 1, Text: "你好，很高兴认识你。", Final: true})
	waitFor(t, tb, "Translating")
	waitFor(t, tb, "你好，很高兴认识你。")
	select {
	case <-transStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("translator was never called")
	}
	capFrames(tb, 6)
	close(transRelease)
	select {
	case <-playStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("audio sink was never called")
	}
	waitFor(t, tb, "Speaking")
	waitFor(t, tb, "こんにちは、はじめまして。")
	capFrames(tb, 8)
	close(playRelease)
	waitFor(t, tb, "Listening")
	capFrames(tb, 8)
}
