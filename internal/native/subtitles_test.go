package native

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
)

// Live Subtitles opens from the Modes section, listens with nothing
// recorded, shows what it heard and stops; Practice and Virtual Mic say they
// are not built.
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
	if !tt.HasText("Practice") || !tt.HasText("Virtual Mic") || !tt.HasText("SOON") {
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
