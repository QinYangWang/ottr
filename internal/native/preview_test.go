package native

import (
	"context"
	"database/sql"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/providers"
	"ottr/internal/storage"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

// TestPreview draws the window to PNG files named as docs/design/screens is,
// so that a change can be compared before and after. It is off unless
// OTTR_PREVIEW names the folder to write them to.
func TestPreview(t *testing.T) {
	dir := os.Getenv("OTTR_PREVIEW")
	if dir == "" {
		t.Skip("set OTTR_PREVIEW=<folder> to write screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A machine without CJK fonts (a Linux container) draws 中文 as nothing;
	// OTTR_PREVIEW_CJK names one to register, as Windows has YaHei.
	if cjk := os.Getenv("OTTR_PREVIEW_CJK"); cjk != "" {
		data, err := os.ReadFile(cjk)
		if err != nil {
			t.Fatal(err)
		}
		if err := ui.RegisterFont(data, ""); err != nil {
			t.Fatal(err)
		}
	}
	a, ids, db := previewApp(t)
	sync := ids["Weekly product sync"]

	var hover [2]float32 // where the pointer rests, when a shot needs it
	shoot := func(name string, view func(), w, h int, dark bool) {
		t.Helper()
		tt := ui.NewTester(view, float32(w), float32(h))
		tt.SetTitleBar(ui.TitleBar{Height: TitleBarHeight, Right: 138})
		// Dark is the designed look; OTTR_PREVIEW_LIGHT=1 renders the light one.
		tt.SetDark(dark || os.Getenv("OTTR_PREVIEW_LIGHT") == "")
		if hover[0] > 0 {
			tt.Frame()
			tt.MoveTo(ui.Point{X: hover[0], Y: hover[1]})
		}
		for i := 0; i < 14; i++ {
			tt.Advance(80 * time.Millisecond)
			tt.Frame()
			time.Sleep(3 * time.Millisecond)
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}

	// The recorder and its library.
	a.closeDetail()
	shoot("01-library", a.view, WideWidth, WideHeight, false)
	a.subtitlesOpen = true
	shoot("24-live-subtitles", a.view, WideWidth, WideHeight, false)
	shoot("24b-live-subtitles-900", a.view, 900, 620, false)
	shoot("24c-live-subtitles-420", a.view, CompactWidth, CompactHeight, false)
	a.subtitlesOpen = false
	// The overlay with a line heard and translated: at rest, the text alone,
	// and with the pointer over it, on its plate under the dock.
	a.late = []liveLine{{utterance: 1, text: "月にはね、うさぎがいるんだって。", final: true}}
	a.liveTrans = map[int64]liveTranslation{1: {text: "月にはね、うさぎがいるんだって。", translated: "They say there's a rabbit living on the moon."}}
	a.liveTranslate = true
	// The overlay covers a screen's work area; these show it at 1280 by 720.
	shoot("26-overlay-rest", a.overlayView, 1280, 720, false)
	a.ov.hover = true
	shoot("26b-overlay-hover", a.overlayView, 1280, 720, false)
	// A dock menu draws in the window like the other dropdown buttons'; its
	// button stays lit.
	a.ov.spokenMenu = true
	shoot("26d-overlay-menu", a.overlayView, 1280, 720, false)
	a.ov.spokenMenu = false
	a.ov.hover = false
	a.setSubtitlesLocked(true)
	a.ov.peek = true
	shoot("26c-overlay-locked-peek", a.overlayView, 1280, 720, false)
	a.setSubtitlesLocked(false)
	a.late, a.liveTrans, a.liveTranslate = nil, nil, false
	a.recorderOpen = true
	shoot("02-new-recording", a.view, WideWidth, WideHeight, false)
	shoot("03-new-recording-dark", a.view, WideWidth, WideHeight, true)
	a.language = "zh"
	shoot("03b-new-recording-zh", a.view, WideWidth, WideHeight, true)
	a.showAudioNotes()
	shoot("03c-new-audio-recording-zh", a.view, WideWidth, WideHeight, true)
	a.openSettings()
	shoot("03d-general-permissions-collapsed-zh", a.view, WideWidth, WideHeight, true)
	a.permissionsExpanded = true
	shoot("03d-general-permissions-expanded-zh", a.view, WideWidth, WideHeight, true)
	shoot("03e-floating-audio-recorder-zh", a.audioNotesFloatView, audioNotesFloatWidth, audioNotesFloatHeight, true)
	a.closeAudioNotesFloat()
	a.closeSettings()
	a.recorderOpen = true
	a.audioTitle = ""
	a.language = ""

	// A recording under way, with live text and a translated final line.
	a.recording, a.startedAt = true, time.Now().Add(-12*time.Minute-48*time.Second)
	a.recName = "Recording 2026-11-11 13.27.04.mp4"
	a.modelLoaded = true
	a.modelList = []models.Offer{{ID: "sensevoice", Name: "SenseVoice", Detail: "Fast, four languages", Installed: true, Path: "/models/sensevoice"}}
	a.modelInUse = "/models/sensevoice"
	a.late = []liveLine{
		{at: 731000, utterance: 1, text: "So the export dialog is the last thing blocking 0.6.1.", final: true},
		{at: 735000, utterance: 2, text: "I'll take it and pair with you tomorrow morning.", final: true},
		{at: 744000, utterance: 3, text: "Keep SRT and plain text, and drop the", final: false},
	}
	a.liveTranslate, a.trLang = true, "zh"
	a.liveTrans = map[int64]liveTranslation{
		1: {text: a.late[0].text, translated: "所以导出对话框是 0.6.1 最后的阻碍。"},
		2: {text: a.late[1].text, translated: "我来做，明天上午和你结对。"},
	}
	// The recorder is not running, so the view must not mirror it.
	still := rooted(func() {
		th := a.applyTheme()
		a.drain()
		a.frame(th)
	})
	a.captionsOpen = true
	feed := a.recordingLevels()
	for i := 0; i < audioWaveSamples; i++ {
		feed("mic", previewLevel(i, false))
		feed("system", previewLevel(i, true))
	}
	shoot("04-recording", still, WideWidth, WideHeight, false)
	shoot("05-recording-dark", still, WideWidth, WideHeight, true)
	shoot("20b-recording-420", still, CompactWidth, CompactHeight, false)
	a.recorderOpen, a.captionsOpen = false, false
	a.recording, a.late, a.liveTrans = false, nil, nil
	a.recName, a.modelList, a.modelInUse = "", nil, ""

	// Transcribing after Stop: a job in recognition, the live lines kept.
	pending := ids["Bug triage"]
	if _, err := db.Exec(`UPDATE media SET transcript_status = 'pending' WHERE id = ?`, pending); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	if _, err := a.Jobs.Run(pending, jobs.KindTranscribe, func(ctx context.Context, progress func(float64)) error {
		progress(asr.PhaseRecognizing + 0.64*(asr.PhaseSpeakers-asr.PhaseRecognizing))
		<-release
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	a.provisional = []liveLine{
		{at: 731000, utterance: 1, text: "So the export dialog is the last thing blocking 0.6.1.", final: true},
		{at: 735000, utterance: 2, text: "I'll take it and pair with you tomorrow morning.", final: true},
	}
	a.provisionalID = pending
	a.reload()
	a.openDetail(pending)
	shoot("05-transcribing", a.view, WideWidth, WideHeight, false)
	close(release)
	a.closeDetail()

	// Playback of the sync: the line at the playhead, the chapters, 中文.
	open := func() {
		a.closeDetail()
		a.reload()
		a.openDetail(sync)
		a.trLang = "zh"
		a.loadTranscript()
		a.loadSummary()
		for i := 0; i < 200 && (!a.trLoaded || !a.sumLoaded); i++ {
			time.Sleep(3 * time.Millisecond)
			a.drain()
		}
		a.trans = translate.Translation{}
		for _, seg := range a.segs {
			if zh, ok := zhLines[seg.Text]; ok {
				a.trans.Segments = append(a.trans.Segments, translate.TranslationSegment{SegmentID: seg.ID, TranslatedText: zh})
			}
		}
		a.transLang, a.showTranslation = "zh", true
		a.playback = playback{id: sync, paused: true, offset: 12*time.Minute + 11*time.Second, seekSeconds: 731}
	}
	open()
	shoot("06-playback", a.view, WideWidth, WideHeight, false)
	hover = [2]float32{700, 300} // over the picture: its controls show
	shoot("06b-playback-controls", a.view, WideWidth, WideHeight, false)
	a.videoFull = true // the player alone, as full screen shows it
	shoot("06c-playback-full-screen", a.view, WideWidth, WideHeight, false)
	a.videoFull = false
	hover = [2]float32{}
	shoot("07-playback-dark", a.view, WideWidth, WideHeight, true)
	a.tab = tabSummary
	shoot("08-summary", a.view, WideWidth, WideHeight, false)
	a.tab = tabTranscript
	a.segSearchOpen, a.segQuery, a.segHit = true, "export", 1
	shoot("09-search", a.view, WideWidth, WideHeight, false)
	a.segSearchOpen, a.segQuery = false, ""
	shoot("21-playback-900", a.view, 900, 620, false)
	shoot("22-playback-420", a.view, CompactWidth, CompactHeight, false)

	// The dialogs, over the page they open from.
	a.askDelete(sync)
	shoot("16-dialog-delete", a.view, WideWidth, WideHeight, false)
	a.confirmDel = false
	m, _ := a.current()
	a.openExport(m)
	shoot("17-dialog-export", a.view, WideWidth, WideHeight, false)
	a.exportOpen = false
	a.failedJob = jobs.Job{Kind: jobs.KindTranscribe, State: jobs.StateFailed, MediaID: sync,
		Progress: asr.PhaseRecognizing + 0.62*(asr.PhaseSpeakers-asr.PhaseRecognizing),
		Error:    "sherpa-onnx: failed to allocate 412 MB for the encoder"}
	a.failedOpen = true
	shoot("18-dialog-failed", a.view, WideWidth, WideHeight, false)
	a.failedOpen = false

	// The library as a grid, then the responsive recorder.
	a.closeDetail()
	a.libraryGridView = true
	shoot("10-library-grid", a.view, WideWidth, WideHeight, false)
	a.libraryGridView = false
	a.recorderOpen = true
	shoot("20-new-recording-900", a.view, 900, 620, false)
	shoot("20c-recorder-420", a.view, CompactWidth, CompactHeight, false)
	a.recorderOpen = false

	// Settings, in the main window.
	a.DataPath = filepath.Join(filepath.Dir(a.Rec.Dir), "ottr.db")
	a.loadedProvider = true
	a.provider = providerSettings{TranslatePrompt: translate.DefaultPrompt, SummaryPrompt: summary.DefaultPrompt}
	a.providerSaved = a.provider // as read: nothing to save
	a.loadedTrans = true
	a.transCfg = translate.Settings{Provider: translate.ProviderIndex, Prompt: translate.DefaultPrompt}
	a.aiList = []providers.AI{
		{ID: "ai1", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", APIKey: "sk-preview", Model: "deepseek-chat"},
		{ID: "ai2", Name: "Ollama", BaseURL: "http://localhost:11434/v1", Model: "qwen2.5:7b"},
	}
	a.sumCfg = summary.Settings{Provider: "ai1", Prompt: summary.DefaultPrompt}
	for i, name := range []string{"12-settings-appearance", "13-settings-speech", "14-settings-translate", "16b-settings-logs", "16-settings-about"} {
		a.settingsTab = i
		a.settingsOpen = true
		shoot(name, a.view, WideWidth, WideHeight, false)
	}
	a.settingsTab = tabSpeech
	a.language = "zh"
	shoot("13b-settings-speech-vad-collapsed-zh", a.view, WideWidth, WideHeight, true)
	a.asrAdvancedOpen = true
	shoot("13b-settings-speech-vad-expanded-zh", a.view, WideWidth, 1120, true)
	a.asrAdvancedOpen = false
	a.language = ""
	a.perfMonitor, a.perfCPU, a.perfMem, a.perfAt = true, 2.4, 148<<20, time.Now()
	a.logEvent("perf", "CPU 2.4% · RAM 148 MB")
	a.logEvent("click", "left (142,208) view=settings/logs CPU 2.4% · RAM 148 MB")
	a.logEvent("app", "media: h264 encoder 1920x1080@30fps using hardware D3D11 (async)")
	a.settingsTab = tabLogs
	shoot("16b-settings-logs", a.view, WideWidth, WideHeight, false)
	a.perfMonitor = false
	a.logs().Clear()
	a.settingsTab = tabTranslate
	shoot("14e-settings-translate-whole", a.view, WideWidth, 1500, false)
	preset, _ := providers.PresetOf("https://openrouter.ai/api/v1")
	a.openPresetForm(preset) // connecting asks nothing until Fetch models
	shoot("14f-settings-translate-connect", a.view, WideWidth, WideHeight, false)
	a.providerForm.APIKey = "sk-preview"
	a.providerForm.Model = "openai/gpt-4o"
	a.providerModels = []string{"openai/gpt-4o", "anthropic/claude-sonnet-4", "qwen/qwen3-32b"}
	a.providerModelsBusy = false
	shoot("14b-settings-translate-add", a.view, WideWidth, 1500, false)
	shoot("14c-settings-translate-900", a.view, 900, 620, false)
	shoot("14d-settings-translate-420", a.view, CompactWidth, CompactHeight, false)
	a.providerForm.Thinking = providers.ThinkingMax // its last stop: Galaxy
	shoot("14g-settings-translate-thinking", a.view, 900, 620, false)
	a.providerForm, a.providerFormOpen = providers.AI{}, false
	a.settingsTab = tabGeneral
	a.settingsOpen = false
	a.sidebarToggled = true
	shoot("01b-library-no-sidebar", a.view, WideWidth, WideHeight, false)
	a.sidebarToggled = false

	// First run, with no model installed: 5-step guide with left Ottr animated
	// ASCII art card and right default-theme controls (light & dark).
	a.DataPath = filepath.Join(t.TempDir(), "ottr.db")
	a.onboarding, a.modelLoaded, a.onboardStep = true, true, 0
	a.modelList = []models.Offer{
		{ID: "sensevoice", Name: "SenseVoice", Detail: "Fast, four languages", DownloadSize: 160 << 20},
		{ID: "funasr_nano", Name: "FunASR Nano", Detail: "Small, accurate in Chinese", DownloadSize: 240 << 20},
		{ID: "qwen3_asr", Name: "Qwen3 ASR 0.6B", Detail: "Large, the most accurate", DownloadSize: 900 << 20},
	}
	shoot("25-first-run", a.view, WideWidth, WideHeight, false)
	shoot("25b-first-run-dark", a.view, WideWidth, WideHeight, true)
	a.onboardStep = 1
	shoot("25b2-first-run-storage", a.view, WideWidth, WideHeight, false)
	a.onboardStep = 2
	shoot("25c-first-run-asr", a.view, WideWidth, WideHeight, false)
	a.onboardStep = 3
	shoot("25d-first-run-translate-dark", a.view, WideWidth, WideHeight, true)
	a.onboardStep = 4
	shoot("25e-first-run-done", a.view, WideWidth, WideHeight, false)
	a.onboarding, a.onboardStep, a.modelList = false, 0, nil

	// Popped-out recording subtitle window with top progress & controls.
	a.recording, a.livePoppedOut = true, true
	a.startedAt = time.Now().Add(-125 * time.Second)
	a.late = []liveLine{
		{at: 2000, utterance: 1, text: "Let's review the onboarding redesign.", final: true},
		{at: 6000, utterance: 2, text: "And verify Teams window capture.", final: false},
	}
	shoot("27-live-popout", rooted(func() { a.livePopoutFrame(a.applyTheme()) }), livePopoutWidth, livePopoutHeight, false)
	a.recording, a.livePoppedOut, a.late = false, false, nil

	// Pure audio-only recording & live transcription split view (light & dark).
	a.closeDetail()
	a.audioNotesOpen, a.recording, a.audioRecording = true, true, true
	a.audioTitle = "新录音 2"
	a.startedAt = time.Now().Add(-89 * time.Second)
	a.late = []liveLine{
		{at: 55000, utterance: 1, text: "然后像这个内容整理，跟大家一起再回忆一下，详细的在会议上面没有跟他们讲，这个我们内部可以把这个会过一下。", final: true},
		{at: 74000, utterance: 2, text: "第一个就是咱们今天这次只做 push 协议，所以在里面的方案里加一个 request id。", final: true},
		{at: 86000, utterance: 3, text: "还有负荷认证和负荷检验这个作用，所以先确认一下边界", final: false},
	}
	a.audioNotes = []audioKeyNote{
		{atMs: 55000, text: "内部先对齐会议细节与后续改动范围"},
		{atMs: 74000, text: "本次只做 push 协议，补齐 request id 字段"},
	}
	shoot("28-audio-notes", rooted(func() { a.frame(a.applyTheme()) }), WideWidth, WideHeight, false)
	a.audioNotesOpen, a.recording, a.audioRecording, a.late, a.audioNotes, a.audioTitle = false, false, false, nil, nil, ""

	// The first run: nothing in the library.
	empty, _ := newTestApp(t)
	for _, m := range empty.media {
		if err := empty.Lib.Remove(m.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	empty.reload()
	empty.sources = a.sources
	empty.pickSource()
	empty.speakers, empty.speaker = a.speakers, a.speaker
	empty.preview, empty.previewW, empty.previewH = a.preview, a.previewW, a.previewH
	shoot("11-library-empty", empty.view, WideWidth, WideHeight, false)
}

// zhLines are the 中文 lines of the preview's sync.
var zhLines = map[string]string{
	"Fixed on Tuesday. It shows once now, under the grid, with Add back.":    "周二修好了。现在只在网格下方显示一次，带“添加回来”。",
	"So the export dialog is the last thing blocking 0.6.1.":                 "所以导出对话框是 0.6.1 最后的阻碍。",
	"I'll take it and pair with you tomorrow morning.":                       "我来做，明天上午和你结对。",
	"Keep SRT and plain text, and drop the Word option for now.":             "保留 SRT 和纯文本，Word 选项先去掉。",
	"Then the translation toggle goes into the same dialog?":                 "那翻译开关也放进同一个对话框？",
	"Yes, one switch: include the 中文 lines under each subtitle.":             "对，一个开关：在每条字幕下附上中文。",
	"I'll update the export screenshots in docs/design once it's in.":        "合进去后我来更新 docs/design 里的导出截图。",
	"Then we cut 0.6.1 on Friday, after the smoke test.":                     "然后周五冒烟测试后发布 0.6.1。",
	"The recorder work is done; Area capture stays disabled with a tooltip.": "录制部分完成了；区域录制保持禁用并带提示。",
}

// previewApp is an app over a library like the canvas's: a sync with named
// speakers, a summary and a translation, and the other rows of the list.
func previewApp(t *testing.T) (*App, map[string]int64, *sql.DB) {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lib := &library.Service{}
	lib.Open(db)
	modelsDir := filepath.Join(t.TempDir(), "models")
	mm := models.NewManager(modelsDir, filepath.Join(t.TempDir(), "bin"))
	mm.Open(db)
	js := &jobs.Service{}
	js.Open(db)
	asrSvc := asr.NewService(lib, mm, js)
	trSvc, sumSvc := translate.NewService(lib, asrSvc, js), summary.NewService(lib, asrSvc, js)
	asrSvc.Open(db)
	trSvc.Open(db)
	sumSvc.Open(db)

	for _, name := range []string{"sherpa-onnx-sense-voice-zh-en-ja-ko-yue", "funasr-nano-int8", "half-downloaded"} {
		modelDir := filepath.Join(modelsDir, name)
		if err := os.MkdirAll(modelDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if name == "half-downloaded" {
			continue
		}
		for _, f := range []string{"tokens.txt", "model.int8.onnx"} {
			if err := os.WriteFile(filepath.Join(modelDir, f), make([]byte, 5<<20), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	now := time.Now().UTC()
	ids := map[string]int64{}
	add := func(name, source, status, summaryStatus string, minutes, ago int) int64 {
		res, err := db.Exec(`INSERT INTO media (name, source, path, duration_ms, width, height, size, has_audio, has_video, created_at, transcript_status, summary_status)
			VALUES (?, ?, ?, ?, 1920, 1080, ?, 1, 1, ?, ?, ?)`,
			name, source, filepath.Join(t.TempDir(), "Videos", "Ottr", name+".mp4"), minutes*60000, int64(minutes)*10<<20,
			now.Add(-time.Duration(ago)*time.Minute).Format(time.RFC3339), status, summaryStatus)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		ids[name] = id
		return id
	}
	add("Interview: backend engineer", "recording", "error", "none", 58, 60*26)
	add("GopherCon keynote", "import", "done", "done", 47, 60*25)
	add("Bug triage", "recording", "none", "none", 17, 90)
	add("Lumen Studio — customer call", "recording", "done", "none", 31, 60)
	sync := add("Weekly product sync", "recording", "done", "done", 42, 30)

	if _, err := db.Exec(`INSERT INTO job (media_id, kind, state, progress, error, created_at, updated_at)
		VALUES (?, 'transcribe', 'failed', ?, 'out of memory', ?, ?)`, ids["Interview: backend engineer"],
		asr.PhaseRecognizing+0.62*(asr.PhaseSpeakers-asr.PhaseRecognizing), now.Format(time.RFC3339), now.Format(time.RFC3339)); err != nil {
		t.Logf("job fixture: %v", err)
	}

	speakers := []string{"Ana Ruiz", "Chen Ligan", "Speaker 3", "Jonas Keller"}
	for _, name := range speakers {
		if _, err := db.Exec(`INSERT INTO speaker (name, embedding, created_at) VALUES (?, x'00000000', ?)`,
			name, now.Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	lines := []struct {
		speaker int
		at      int
		text    string
	}{
		{2, 722, "Fixed on Tuesday. It shows once now, under the grid, with Add back."},
		{1, 729, "So the export dialog is the last thing blocking 0.6.1."},
		{0, 735, "I'll take it and pair with you tomorrow morning."},
		{1, 744, "Keep SRT and plain text, and drop the Word option for now."},
		{0, 751, "Then the translation toggle goes into the same dialog?"},
		{1, 760, "Yes, one switch: include the 中文 lines under each subtitle."},
		{2, 772, "I'll update the export screenshots in docs/design once it's in."},
		{3, 790, "Then we cut 0.6.1 on Friday, after the smoke test."},
	}
	for _, id := range []int64{sync, ids["Lumen Studio — customer call"], ids["GopherCon keynote"]} {
		tr, err := db.Exec(`INSERT INTO transcript (media_id, language, created_at) VALUES (?, 'en', ?)`, id, now.Format(time.RFC3339))
		if err != nil {
			t.Fatal(err)
		}
		trID, _ := tr.LastInsertId()
		for i, l := range lines {
			if _, err := db.Exec(`INSERT INTO segment (transcript_id, idx, start_ms, end_ms, text, speaker)
				VALUES (?, ?, ?, ?, ?, ?)`, trID, i+1, l.at*1000, l.at*1000+6000, l.text, l.speaker+1); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Exec(`INSERT INTO summary (media_id, overview, content_markdown, model, created_at, key_points_json, action_items_json, chapters_json, highlights_json)
		VALUES (?, ?, '# Weekly product sync', 'deepseek-chat', ?, ?, ?, ?, ?)`, sync,
		"The team went through what is left for Ottr 0.6.1. Recorder and library work is done, and the export dialog is the last blocker. Chen owns it, pairing with Ana. The release is cut on Friday after the smoke test.",
		now.Format(time.RFC3339),
		`["Recorder work is done; Area capture stays disabled with a tooltip.","The orphan-files banner now shows once, under the grid.","Export ships with SRT and plain text. Word waits until after 0.6.1.","中文 lines become one switch in the same export dialog."]`,
		`["Build the export dialog","Pair on the export review","Update export screenshots in docs/design","Smoke test and cut 0.6.1"]`,
		`[{"startMs":0,"title":"Release status"},{"startMs":691000,"title":"What is left for 0.6.1"},{"startMs":1450000,"title":"Export dialog scope"},{"startMs":2028000,"title":"Docs and release day"}]`,
		`[{"startMs":729000,"note":"So the export dialog is the last thing blocking 0.6.1."}]`,
	); err != nil {
		t.Logf("summary fixture: %v", err)
	}

	a := &App{Lib: lib, Rec: &capture.Recorder{Lib: lib, Dir: filepath.Join(t.TempDir(), "Videos", "Ottr")},
		ASR: asrSvc, Trans: trSvc, Sum: sumSvc, Jobs: js, MM: mm}
	a.sources = []capture.Source{
		{ID: "display:0", Kind: "display", Name: "Display 1", Detail: "2560x1440"},
		{ID: "display:1", Kind: "display", Name: "Display 2", Detail: "1920x1080"},
		{ID: "window:Ottr — Design", Kind: "window", Name: "Ottr — Design", Detail: "1560x992"},
	}
	a.pickSource()
	a.speakers = []capture.AudioDevice{{ID: "speakers", Name: "Speakers (Realtek Audio)"}}
	a.microphones = []capture.AudioDevice{{ID: "microphone", Name: "Microphone (USB Audio)"}}
	a.speaker, a.microphone = a.speakers[0], a.microphones[0]
	// The level histories draw a fixed speech-like pattern: the render shows
	// their look, not a device.
	a.Monitor = func(loopback bool, _ string, emit func(float32)) (func(), error) {
		for i := 0; i < audioWaveSamples; i++ {
			emit(previewLevel(i, loopback))
		}
		return func() {}, nil
	}
	a.preview = ui.NewBitmap(deskPicture())
	a.previewW, a.previewH = 1280, 720
	// Posters of their own: the files are not there to decode.
	a.thumbs = map[int64]*ui.Bitmap{}
	for name, id := range ids {
		if name == "Weekly product sync" || name == "Lumen Studio — customer call" {
			a.thumbs[id] = ui.NewBitmap(callPicture())
		} else {
			a.thumbs[id] = ui.NewBitmap(deskPicture())
		}
	}
	a.reload()
	a.trLang = "zh"
	return a, ids, db
}

// deskPicture is a stand-in for a recorded screen: a dark desk with a light
// document window and a title bar.
func deskPicture() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.Set(x, y, c)
			}
		}
	}
	fill(0, 0, 640, 360, color.RGBA{0x1B, 0x1E, 0x22, 255})
	fill(60, 40, 580, 320, color.RGBA{0xFF, 0xFF, 0xFF, 255})
	fill(60, 40, 580, 64, color.RGBA{0xE8, 0xEB, 0xEF, 255})
	fill(60, 64, 170, 320, color.RGBA{0xF3, 0xF5, 0xF7, 255})
	for i, w := range []int{180, 300, 260, 280, 200} {
		c := color.RGBA{0xD5, 0xDA, 0xE0, 255}
		if i == 0 {
			c = color.RGBA{0x9A, 0xA3, 0xAE, 255}
		}
		fill(196, 92+i*28, 196+w, 102+i*28, c)
	}
	return img
}

// callPicture is a stand-in for a video call: four tiles.
func callPicture() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	tiles := []color.RGBA{{0x2A, 0x33, 0x40, 255}, {0x28, 0x33, 0x2F, 255}, {0x36, 0x29, 0x3A, 255}, {0x2C, 0x2A, 0x3A, 255}}
	faces := []color.RGBA{{0x3E, 0x63, 0xDD, 255}, {0x12, 0xA5, 0x94, 255}, {0xD6, 0x40, 0x9F, 255}, {0x8E, 0x4E, 0xC6, 255}}
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{0x1B, 0x1E, 0x22, 255})
		}
	}
	for i := 0; i < 4; i++ {
		x0, y0 := 28+(i%2)*300, 20+(i/2)*166
		for y := y0; y < y0+154; y++ {
			for x := x0; x < x0+284; x++ {
				img.Set(x, y, tiles[i])
				dx, dy := x-(x0+142), y-(y0+72)
				if dx*dx+dy*dy < 34*34 {
					img.Set(x, y, faces[i])
				}
			}
		}
	}
	return img
}

// previewLevel is the preview's level i: syllables rising and falling, the
// system audio steadier than the voice.
func previewLevel(i int, system bool) float32 {
	if system {
		return float32(0.05 + 0.04*math.Sin(float64(i)*0.45) + 0.03*math.Sin(float64(i)*1.7))
	}
	v := math.Sin(float64(i)*0.55) * math.Sin(float64(i)*0.13+0.4)
	return float32(max(0, 0.18*v*v+0.02*math.Sin(float64(i)*2.3)))
}
