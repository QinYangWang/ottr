package native

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/providers"
)

func correctionChat(content string) string {
	raw, _ := json.Marshal(content)
	return `{"choices":[{"message":{"role":"assistant","content":` + string(raw) + `}}]}`
}

// When an AI translation with proofreading enabled arrives, the corrected
// source replaces the previous ASR line in the UI instead of staying beside
// the old text.
func TestLiveTranslationCorrectionOverwritesLineInUI(t *testing.T) {
	const raw = "我们明天上午十点在三楼会议室开回。"
	const corrected = "我们明天上午十点在三楼会议室开会。"
	const translated = "We will meet in the third-floor meeting room at 10 a.m. tomorrow."

	request := make(chan string, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		request <- string(body)
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, correctionChat(`[{"id":1,"corrected":"`+corrected+`","translation":"`+translated+`"}]`))
	}))
	defer srv.Close()

	a, _ := newTestApp(t)
	p, err := a.Trans.AI().Save(providers.Provider{Name: "Proofreader", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Trans.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Trans.SetCorrectSource(true); err != nil {
		t.Fatal(err)
	}
	a.modelLoaded, a.loadedTrans, a.localTransLoaded = true, true, true
	a.liveTranslate, a.trLang = true, "en"
	a.liveOCR = "Project Phoenix · launch checklist"
	a.showSubtitles()
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: raw, Final: true})

	deadline := time.Now().Add(3 * time.Second)
	var body string
	for {
		tt.Frame()
		select {
		case body = <-request:
		case <-time.After(5 * time.Millisecond):
			if time.Now().Before(deadline) {
				continue
			}
			t.Fatal("the translation request was never sent")
		}
		break
	}
	if !strings.Contains(body, "Project Phoenix") {
		t.Fatalf("OCR context was not sent with the subtitle request: %s", body)
	}
	tt.Frame()
	if !tt.HasText(raw) {
		t.Fatalf("the ASR line is not shown while translation waits: %q", tt.Texts())
	}
	if tt.HasText(corrected) {
		t.Fatalf("the corrected line appeared before the AI answered: %q", tt.Texts())
	}

	close(release)
	waitLive(t, a, func() bool { return a.liveTrans[1].translated != "" })
	tt.Frame()
	if !tt.HasText(corrected) || !tt.HasText(translated) {
		t.Fatalf("the corrected line/translation did not replace the old one: %q", tt.Texts())
	}
	if tt.HasText(raw) {
		t.Fatalf("the old ASR line is still drawn: %q", tt.Texts())
	}
	if got := a.liveShownText(a.late[0]); got != corrected {
		t.Fatalf("liveShownText = %q, want %q", got, corrected)
	}
	if got := a.correctedLiveLines(a.late)[0].text; got != corrected {
		t.Fatalf("correctedLiveLines = %q, want %q", got, corrected)
	}
}

// Offline translation with proofreading stores the corrected source in the
// saved translation and the transcript tab shows it in place of the ASR text.
func TestTranslationCorrectionOverwritesTranscriptAndStoresIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, correctionChat(`[
			{"id":1,"corrected":"Corrected alpha.","translation":"译文甲"},
			{"id":2,"corrected":"Corrected beta.","translation":"译文乙"}
		]`))
	}))
	defer srv.Close()

	a, id := newTestApp(t)
	p, err := a.Trans.AI().Save(providers.Provider{Name: "Proofreader", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Trans.UseProvider(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Trans.SetCorrectSource(true); err != nil {
		t.Fatal(err)
	}
	tr, err := a.Trans.Translate(context.Background(), id, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Segments) != 2 || tr.Segments[0].OriginalText != "Corrected alpha." || tr.Segments[0].TranslatedText != "译文甲" {
		t.Fatalf("stored translation = %+v", tr.Segments)
	}
	a.selectMedia(id)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (!a.trLoaded || len(a.trans.Segments) == 0) {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	a.trans, a.transLang, a.showTranslation = tr, "en", true
	tt.Frame()
	if !tt.HasText("Corrected alpha.") || !tt.HasText("译文甲") {
		t.Fatalf("the transcript did not overwrite with the corrected source: %q", tt.Texts())
	}
	if tt.HasText("first line") || tt.HasText("second line") {
		t.Fatalf("the old ASR lines are still drawn: %q", tt.Texts())
	}
}

func TestSettingsCorrectSourceSwitchPersists(t *testing.T) {
	a, _, _ := newTestAppDB(t)
	tt := settingsTester(a, tabTranslate, WideWidth, 1500)
	tt.Frame()
	waitUntil(t, tt, "translation settings did not load", func() bool {
		_, ok := tt.Find("Prompt templates")
		return ok
	})
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Correct speech recognition errors")
	if !ok {
		t.Fatalf("missing correction switch: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Frame()
	waitUntil(t, tt, "correction switch did not save", func() bool { return a.Trans.GetSettings().CorrectSource })
	sw, ok = tt.AccessByRole(ui.RoleSwitch, "Correct speech recognition errors")
	if !ok || !sw.Checked {
		t.Fatalf("switch is not checked after enabling: %+v", sw)
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Frame()
	waitUntil(t, tt, "correction switch did not save off", func() bool { return !a.Trans.GetSettings().CorrectSource })
}

func TestSettingsOCRWarnsAndPersists(t *testing.T) {
	a, _, _ := newTestAppDB(t)
	tt := settingsTester(a, tabTranslate, WideWidth, 1500)
	tt.Frame()
	waitUntil(t, tt, "translation settings did not load", func() bool {
		_, ok := tt.Find("Prompt templates")
		return ok
	})
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Use on-screen OCR context")
	if !ok {
		t.Fatalf("missing OCR switch: %q", tt.Texts())
	}
	clickAt := func(n ui.AccessInfo) {
		tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
		tt.Frame()
	}
	clickAt(sw)
	if !tt.HasText("Enable on-screen OCR?") || !tt.HasText("No screenshot is uploaded") {
		t.Fatalf("OCR warning dialog did not open: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("no Cancel in OCR warning: %v %q", err, tt.Texts())
	}
	tt.Frame()
	if a.Trans.GetSettings().ScreenOCR {
		t.Fatal("Cancel enabled OCR")
	}
	sw, ok = tt.AccessByRole(ui.RoleSwitch, "Use on-screen OCR context")
	if !ok || sw.Checked {
		t.Fatalf("OCR switch is still on after Cancel: %+v", sw)
	}
	clickAt(sw)
	if err := tt.Click("Enable OCR"); err != nil {
		t.Fatalf("no Enable OCR button: %v %q", err, tt.Texts())
	}
	tt.Frame()
	waitUntil(t, tt, "OCR did not enable", func() bool { return a.Trans.GetSettings().ScreenOCR })
	sw, ok = tt.AccessByRole(ui.RoleSwitch, "Use on-screen OCR context")
	if !ok || !sw.Checked {
		t.Fatalf("OCR switch is not on after enabling: %+v", sw)
	}
}
