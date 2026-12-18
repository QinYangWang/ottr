package native

import (
	"context"
	"testing"
	"time"

	"ottr/internal/asr"
)

func TestStandaloneSubtitleHistoryPrunesLiveState(t *testing.T) {
	a := &App{
		subtitling:       true,
		liveReveals:      map[int64]*liveReveal{},
		liveTransReveals: map[int64]*liveReveal{},
		liveTrans:        map[int64]liveTranslation{},
		liveTransBusy:    map[int64]bool{},
		liveTransFailed:  map[int64]string{},
		liveTransDraftAt: map[int64]time.Time{},
	}
	const count = 20 * liveRenderMax
	for id := int64(1); id <= count; id++ {
		a.reviseLive(asr.LiveSubtitle{Utterance: id, Text: "spoken line"})
		a.liveReveals[id] = &liveReveal{}
		a.liveTransReveals[id] = &liveReveal{}
		a.liveTrans[id] = liveTranslation{translated: "translated line"}
		a.liveTransBusy[id] = true
		a.liveTransFailed[id] = "earlier revision"
		a.liveTransDraftAt[id] = time.Now()
	}
	for name, n := range map[string]int{
		"history": len(a.late), "source reveals": len(a.liveReveals), "translated reveals": len(a.liveTransReveals),
		"translations": len(a.liveTrans), "busy": len(a.liveTransBusy), "failed": len(a.liveTransFailed),
		"draft timestamps": len(a.liveTransDraftAt),
	} {
		if n != liveRenderMax {
			t.Errorf("%s retained %d entries, want %d", name, n, liveRenderMax)
		}
	}
	if a.late[0].utterance != count-liveRenderMax+1 || a.late[len(a.late)-1].utterance != count || cap(a.late) > 2*liveRenderMax {
		t.Fatal("history does not retain only the newest lines in bounded storage")
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: count, Text: "final revision", Final: true})
	if last := a.late[len(a.late)-1]; len(a.late) != liveRenderMax || last.text != "final revision" || !last.final {
		t.Fatalf("latest revision was not retained: %+v", last)
	}
}

func TestRecordingPreservesHistoryBeforeResettingLiveTranslation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := &App{
		recording:         true,
		liveTransCtx:      ctx,
		liveTransCancel:   cancel,
		liveTransGen:      1,
		liveTrans:         map[int64]liveTranslation{1: {text: "original", corrected: "proofread"}},
		liveReveals:       map[int64]*liveReveal{1: {}},
		liveTransReveals:  map[int64]*liveReveal{1: {}},
		liveTransBusy:     map[int64]bool{1: true},
		liveTransFailed:   map[int64]string{1: "old"},
		liveTransDraftAt:  map[int64]time.Time{1: {}},
		liveTransInFlight: 1,
		liveTransErr:      "old error",
		liveTransPaused:   true,
	}
	for id := int64(1); id <= 2*liveRenderMax; id++ {
		a.reviseLive(asr.LiveSubtitle{Utterance: id, Text: "original", Final: true})
	}
	lines := a.takeRecordingLiveLines()
	if len(lines) != 2*liveRenderMax || lines[0].text != "proofread" || lines[len(lines)-1].text != "original" {
		t.Fatal("provisional transcript lost history or the corrected text")
	}
	if ctx.Err() != context.Canceled || a.liveTransGen != 2 || a.liveTransInFlight != 0 ||
		a.liveTransCtx != nil || a.liveTransCancel != nil || a.liveTransPaused || a.liveTransErr != "" ||
		a.late != nil || a.liveTrans != nil || a.liveReveals != nil || a.liveTransReveals != nil ||
		a.liveTransBusy != nil || a.liveTransFailed != nil || a.liveTransDraftAt != nil {
		t.Fatal("recording stop retained live translation state")
	}
}

func TestCloseMainWindowStopsSubtitlesAndDrainsRecordingWork(t *testing.T) {
	stopped := make(chan struct{})
	workDone := make(chan struct{})
	a := &App{subtitling: true, subStop: func() { close(stopped) }, recordingWork: workDone}
	done := make(chan struct{})
	go func() {
		a.closeMainWindow()
		close(done)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("closing the window did not stop subtitles")
	}
	select {
	case <-done:
		t.Fatal("closing the window did not wait for recording work")
	default:
	}
	close(workDone)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("window close did not finish")
	}
	if a.subtitling || a.subStop != nil || a.recording || a.audioRecording {
		t.Fatal("closed window still reports an active session")
	}
}
