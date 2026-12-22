package native

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/models"
	"ottr/internal/providers"
	"ottr/internal/settings"
)

// Live Subtitles opens from the Modes section, listens with nothing
// recorded, shows what it heard and stops.
func TestLiveSubtitlesListenAndStop(t *testing.T) {
	a, _ := newTestApp(t)
	var emit func(asr.LiveSubtitle)
	stopped := false
	a.Listen = func(deviceID string, e func(asr.LiveSubtitle)) (func(), error) {
		emit = e
		return func() { stopped = true }, nil
	}
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if !tt.HasText("Practice") || !tt.HasText("Virtual Mic") {
		t.Fatalf("the modes are missing: %q", tt.Texts())
	}
	if err := tt.Click("Live Subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Start Subtitles"); err != nil {
		t.Fatalf("no Start Subtitles: %v %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.subtitling || emit == nil {
		t.Fatal("Start Subtitles did not listen")
	}
	emit(asr.LiveSubtitle{Utterance: 1, StartMs: 1000, Text: "月がきれい", Final: true})
	tt.Frame()
	if !tt.HasText("月がきれい") {
		t.Fatalf("the heard line is not shown: %q", tt.Texts())
	}
	if err := tt.Click("Stop Subtitles"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.subtitling || !stopped {
		t.Error("Stop Subtitles did not stop listening")
	}
}

// The overlay preview takes the whole row; the settings sit under it, what to
// listen to beside the overlay's options, then this session; Start is in the
// toolbar.
func TestLiveSubtitlesPreviewSpansTheRow(t *testing.T) {
	a, _ := newTestApp(t)
	a.showSubtitles()
	for _, size := range [][2]int{{WideWidth, WideHeight}, {900, 620}} {
		tt := ui.NewTester(a.view, float32(size[0]), float32(size[1]))
		tt.Frame()
		preview, ok := tt.Find("Overlay preview")
		start, startOK := tt.Find("Start Subtitles")
		sound, soundOK := tt.Find("System audio device")
		overlay, overlayOK := tt.Find("Lock in place")
		if !ok || !startOK || !soundOK || !overlayOK {
			t.Fatalf("%dx%d: the page lacks its parts: %q", size[0], size[1], tt.Texts())
		}
		if right := float32(size[0]) - (preview.X + preview.W); preview.W < float32(size[0])/2 || right > 60 {
			t.Errorf("%dx%d: the preview does not span the row: %+v", size[0], size[1], preview)
		}
		if d := (preview.X + preview.W) - (start.X + start.W); d < -1 || d > 1 {
			t.Errorf("%dx%d: the preview ends at x=%v, Start at x=%v", size[0], size[1], preview.X+preview.W, start.X+start.W)
		}
		if start.Y+start.H > preview.Y {
			t.Errorf("%dx%d: Start is not in the toolbar above the preview: %+v %+v", size[0], size[1], start, preview)
		}
		if sound.Y < preview.Y+preview.H || overlay.Y < preview.Y+preview.H || overlay.X < sound.X+sound.W {
			t.Errorf("%dx%d: the settings are not under the preview, side by side: %+v %+v", size[0], size[1], sound, overlay)
		}
	}
}

// The Text group sets the overlay's size and the colours of its two lines;
// the preview follows them, they are saved, and a new window reads them back.
func TestLiveSubtitlesTextStyleIsSaved(t *testing.T) {
	a, _, db := newTestAppDB(t)
	a.Prefs = &settings.Service{}
	a.Prefs.Open(db)
	a.showSubtitles()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if tt.HasText("This Session") {
		t.Error("the page still shows This Session")
	}
	const line = "月にはね、うさぎがいるんだって。"
	before, ok := tt.Find(line)
	px, pxOK := tt.Find("24 px")
	if !ok || !pxOK {
		t.Fatalf("no preview line or text size: %q", tt.Texts())
	}
	// The slider ends 10px before its value, its track 8px inside that.
	tt.ClickAt(ui.Point{X: px.X - 12, Y: px.Y + px.H/2})
	tt.Frame()
	if a.subSize != subSizeMax {
		t.Fatalf("the slider's end set the size to %v, not %v", a.subSize, subSizeMax)
	}
	if after, _ := tt.Find(line); after.H < before.H*1.4 {
		t.Errorf("the preview did not follow the size: %v high before, %v after", before.H, after.H)
	}
	if err := tt.Click("Original color · Cyan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.subOriginalColor != "#64D2FF" || a.subOriginalHex != "#64D2FF" {
		t.Errorf("Cyan set the original to %q, its field to %q", a.subOriginalColor, a.subOriginalHex)
	}
	a.subTranslationHex = "#12a"
	tt.Frame()
	if a.subTranslationColor != subTranslationDefault {
		t.Errorf("a half-typed hex applied: %q", a.subTranslationColor)
	}
	a.subTranslationHex = "#12abef"
	tt.Frame()
	if a.subTranslationColor != "#12ABEF" {
		t.Errorf("the typed hex did not apply: %q", a.subTranslationColor)
	}
	want := map[string]string{
		settings.LiveSubtitleSize:             "40",
		settings.LiveSubtitleOriginalColor:    "#64D2FF",
		settings.LiveSubtitleTranslationColor: "#12ABEF",
	}
	deadline := time.Now().Add(3 * time.Second)
	for key, value := range want {
		for a.Prefs.Get(key) != value && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := a.Prefs.Get(key); got != value {
			t.Errorf("%s saved as %q, not %q", key, got, value)
		}
	}
	fresh := &App{Prefs: a.Prefs}
	fresh.loadSubtitleStyle()
	if fresh.subSize != 40 || fresh.subOriginalColor != "#64D2FF" || fresh.subTranslationColor != "#12ABEF" {
		t.Errorf("a new window read %v %q %q", fresh.subSize, fresh.subOriginalColor, fresh.subTranslationColor)
	}
}

func TestHexColor(t *testing.T) {
	for in, want := range map[string]string{
		"#ffd60a": "#FFD60A", "64d2ff": "#64D2FF", "#fff": "#FFFFFF", " #000000 ": "#000000",
		"#12345": "", "#GGGGGG": "", "": "", "#+12345": "",
	} {
		got, ok := hexColor(in)
		if ok != (want != "") || got != want {
			t.Errorf("hexColor(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

// At rest the lines cast their light shadow; on the plate they cast none.
func TestSubtitleTextShadowsOnlyAtRest(t *testing.T) {
	a, _ := newTestApp(t)
	ink := func(shadow bool) (dark int) {
		tt := ui.NewTester(rooted(func() {
			a.applyTheme()
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { a.subtitleText("月がきれい", "", shadow) })
		}), 300, 80)
		tt.SetDark(false)
		tt.Frame()
		img := tt.Image()
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				if c := img.RGBAAt(x, y); c.R < 200 {
					dark++
				}
			}
		}
		return dark
	}
	if plain, shadowed := ink(false), ink(true); shadowed <= plain {
		t.Errorf("the shadow darkens %d pixels, the plain text %d", shadowed, plain)
	}
}

// The overlay shows the line being spoken under the one before it, each with
// its own translation, and skips lines without text.
func TestSubtitleLinesShowsTheLastTwo(t *testing.T) {
	a, _ := newTestApp(t)
	a.late = []liveLine{
		{utterance: 1, text: "最近か", final: true},
		{utterance: 2, text: "食べ物だけじゃなくって", final: true},
		{utterance: 3, text: "", final: false},
		{utterance: 4, text: "他のこと", final: false},
		{utterance: 5, text: "うん。", final: true},
	}
	a.liveTrans = map[int64]liveTranslation{2: {text: "食べ物だけじゃなくって", translated: "不光是吃的"}}
	got := a.subtitleLines()
	want := []subtitlePair{{"食べ物だけじゃなくって", "不光是吃的"}, {"他のこと", ""}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("subtitleLines() = %+v, want %+v", got, want)
	}
}

// What Live Subtitles heard is not the recording's: once they stop, the
// recording's live captions start empty, and a line the stopped listener still
// sends (closing it decodes the last of its audio) is dropped.
func TestLiveSubtitlesLeaveNothingInTheRecordingsCaptions(t *testing.T) {
	a, _ := newTestApp(t)
	var emit func(asr.LiveSubtitle)
	a.Listen = func(deviceID string, e func(asr.LiveSubtitle)) (func(), error) {
		emit = e
		return func() {}, nil
	}
	a.showSubtitles()
	a.startSubtitles()
	emit(asr.LiveSubtitle{Utterance: 1, Text: "月がきれい", Final: true})
	a.drain()
	a.liveTrans = map[int64]liveTranslation{1: {text: "月がきれい", translated: "月色真美"}}
	if len(a.late) != 1 {
		t.Fatalf("the heard line was not kept while listening: %+v", a.late)
	}
	a.stopSubtitles()
	emit(asr.LiveSubtitle{Utterance: 2, Text: "遅れて届いた行", Final: true})
	a.drain()
	if len(a.late) != 0 || len(a.liveTrans) != 0 {
		t.Fatalf("Live Subtitles left lines %+v and translations %+v behind", a.late, a.liveTrans)
	}
	a.showRecorder()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	for _, text := range []string{"月がきれい", "月色真美", "遅れて届いた行"} {
		if tt.HasText(text) {
			t.Errorf("the recorder shows %q from Live Subtitles", text)
		}
	}
}

// In Chinese, the text size readout ("24 像素") must stay on one line and not wrap.
func TestLiveSubtitlesChineseTextSizeNoWrap(t *testing.T) {
	a, _ := newTestApp(t)
	a.language = "zh"
	a.showSubtitles()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	px, ok := tt.Find("24 像素")
	if !ok {
		t.Fatalf("missing Chinese text size label: %q", tt.Texts())
	}
	if px.H > 22 {
		t.Errorf("Chinese text size label wrapped onto multiple lines: %+v", px)
	}
}

// Floating subtitles are left-aligned, and Spoken language and Translate into
// both expose model selectors.
func TestLiveSubtitlesLeftAlignedAndModelSelectors(t *testing.T) {
	a, _ := newTestApp(t)
	a.modelLoaded = true
	a.modelList = []models.Offer{
		{ID: "sensevoice", Name: "SenseVoice Small", Installed: true, Path: "/m/sv"},
		{ID: "haas-ja", Name: "Haas-ja", Installed: true, Path: "/m/haas"},
	}
	a.modelInUse = "/m/sv"
	a.loadedTrans = true
	a.aiList = []providers.AI{{ID: "ai1", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"}}
	a.late = []liveLine{{utterance: 1, text: "短い", final: true}}
	a.liveTrans = map[int64]liveTranslation{1: {text: "短い", translated: "Short"}}
	a.ov.hover = true
	ov := overlayTester(a)
	settle(ov)
	line, ok := ov.Find("短い")
	if !ok {
		t.Fatalf("overlay missing line: %q", ov.Texts())
	}
	// Default overlay plate starts at (0.5 - 0.3)*1280 = 256, plus 22px left padding = 278.
	// Left-aligned text must start near x=278 rather than centered around x=640.
	if line.X > 310 {
		t.Errorf("floating subtitle is not left-aligned: x=%.1f (expected near 278)", line.X)
	}

	// Live Subtitles page exposes both ASR and translation model selects.
	a.showSubtitles()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if _, ok := tt.Find("Speech recognition model"); !ok {
		t.Errorf("Live Subtitles page missing Speech recognition model select: %q", tt.Texts())
	}
	if _, ok := tt.Find("Translation model"); !ok {
		t.Errorf("Live Subtitles page missing Translation model select: %q", tt.Texts())
	}
}

func TestLiveHanRepliesAreNotFillers(t *testing.T) {
	for _, reply := range []string{"对。", "不", "好", "是"} {
		if isFillerUtterance(reply) {
			t.Errorf("hid reply %q", reply)
		}
	}
	if !isFillerUtterance("嗯。") {
		t.Error("lost explicit filler filter")
	}
}
