package native

import (
	"context"
	"sync"
	"testing"
	"time"

	"ottr/internal/asr"
	"ottr/internal/providers"
)

// A partial revision of the same utterance replaces the line it belongs to; a
// final one freezes it and the next utterance starts a new line. The pane keeps
// the newest six finalized lines plus the one being spoken.
func TestLiveRevisionsUpdateInPlace(t *testing.T) {
	a := &App{}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, StartMs: 0, Text: "你"})
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, StartMs: 0, Text: "你好"})
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, StartMs: 0, Text: "你好，世界", Final: true})
	if len(a.late) != 1 {
		t.Fatalf("partials added lines: %+v", a.late)
	}
	if a.late[0].text != "你好，世界" || !a.late[0].final {
		t.Fatalf("line is %+v, want the final revision in place", a.late[0])
	}

	a.reviseLive(asr.LiveSubtitle{Utterance: 2, StartMs: 2000, Text: "下"})
	if len(a.late) != 2 || a.late[1].text != "下" || a.late[1].at != 2000 {
		t.Fatalf("a new utterance did not start a line: %+v", a.late)
	}
	if a.late[1].final {
		t.Error("a partial revision is marked final")
	}
}

func TestLivePaneKeepsEveryLine(t *testing.T) {
	a := &App{}
	for i := int64(1); i <= 40; i++ {
		a.reviseLive(asr.LiveSubtitle{Utterance: i, StartMs: i * 1000, Text: "line", Final: true})
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 41, StartMs: 41000, Text: "live"})
	if len(a.late) != 41 {
		t.Fatalf("the pane dropped history: got %d lines", len(a.late))
	}
	if a.late[0].utterance != 1 || a.late[len(a.late)-1].text != "live" {
		t.Errorf("the pane keeps %d..%d, want 1..41", a.late[0].utterance, a.late[len(a.late)-1].utterance)
	}
}

// A warning revision carries no text and must not become a line.
func TestLiveWarningIsNotALine(t *testing.T) {
	a := &App{}
	a.reviseLive(asr.LiveSubtitle{Warn: "behind"})
	if len(a.late) != 0 {
		t.Fatalf("a warning became a line: %+v", a.late)
	}
	if a.liveWarn != "behind" {
		t.Errorf("the warning is not kept for the pane: %q", a.liveWarn)
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "ok"})
	if a.liveWarn != "" {
		t.Errorf("text did not clear the warning: %q", a.liveWarn)
	}
}

// Live translation is opt-in, costs one request per finalized line, and drops
// the line when the target language changes so it is never shown stale.
func TestLiveTranslationFollowsFinalLines(t *testing.T) {
	a := &App{}
	var mu sync.Mutex
	calls := 0
	a.liveTranslator = func(_ context.Context, texts []string, source, target string) ([]string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return []string{"[" + target + "] " + texts[0]}, nil
	}
	a.trLang = "en"
	a.liveTranslate = true

	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好"})
	a.drain()
	if got := callCount(&mu, &calls); got != 0 {
		t.Fatalf("a line still being spoken was translated: %d calls", got)
	}

	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好，世界", Final: true})
	waitLive(t, a, func() bool { return a.liveTrans[1].translated != "" })
	if got := a.liveTrans[1].translated; got != "[en] 你好，世界" {
		t.Fatalf("translated line is %q", got)
	}

	// The same final revision again must not ask a second time.
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好，世界", Final: true})
	a.drain()
	if got := callCount(&mu, &calls); got != 1 {
		t.Fatalf("the same line was translated twice: %d calls", got)
	}

	a.trLang = "zh"
	a.restartLiveTranslation()
	waitLive(t, a, func() bool { return a.liveTrans[1].translated == "[zh] 你好，世界" })
	if got := callCount(&mu, &calls); got != 2 {
		t.Fatalf("changing the language did not translate the line again: %d calls", got)
	}
}

func callCount(mu *sync.Mutex, n *int) int {
	mu.Lock()
	defer mu.Unlock()
	return *n
}

func waitLive(t *testing.T, a *App, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		a.drain()
		if done() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the live translation did not arrive")
}

// A live line whose translation takes past the deadline is given up, not left
// translating, and says so.
func TestLiveLineGivesUpAtItsDeadline(t *testing.T) {
	old := liveLineDeadline
	liveLineDeadline = 30 * time.Millisecond
	defer func() { liveLineDeadline = old }()
	a := &App{trLang: "en", liveTranslate: true}
	a.liveTranslator = func(ctx context.Context, _ []string, _, _ string) ([]string, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好", Final: true})
	waitLive(t, a, func() bool { return len(a.liveTransBusy) == 0 && a.liveTransErr != "" })
	if a.liveTransErr != "The translator didn't answer in time." {
		t.Errorf("the line says %q", a.liveTransErr)
	}
}

// After a 429, final lines wait; when the pause ends, the ones left
// untranslated are sent.
func TestLiveTranslationPausesWhenLimited(t *testing.T) {
	old := liveLimitedPause
	liveLimitedPause = 50 * time.Millisecond
	defer func() { liveLimitedPause = old }()
	a := &App{trLang: "en", liveTranslate: true}
	var mu sync.Mutex
	calls := 0
	a.liveTranslator = func(_ context.Context, texts []string, _, _ string) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return nil, providers.ErrLimited
		}
		return []string{"T:" + texts[0]}, nil
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "一", Final: true})
	waitLive(t, a, func() bool { return a.liveTransPaused })
	a.reviseLive(asr.LiveSubtitle{Utterance: 2, Text: "二", Final: true})
	a.drain()
	if got := callCount(&mu, &calls); got != 1 {
		t.Fatalf("a line was sent during the pause: %d calls", got)
	}
	waitLive(t, a, func() bool { return a.liveTrans[1].translated != "" && a.liveTrans[2].translated != "" })
	if a.liveTransPaused || a.liveTransErr != "" {
		t.Errorf("after the pause: paused %v, error %q", a.liveTransPaused, a.liveTransErr)
	}
}

// If a final revision updates an utterance's text while an earlier translation
// for that utterance is still in flight, the updated text is translated once
// the in-flight request returns rather than dropped.
func TestLiveTranslationRetranslatesUpdatedFinalText(t *testing.T) {
	a := &App{trLang: "en", liveTranslate: true}
	release := make(chan struct{})
	firstStarted := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	a.liveTranslator = func(_ context.Context, texts []string, _, _ string) ([]string, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			close(firstStarted)
			<-release
		}
		return []string{"T:" + texts[0]}, nil
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "初版", Final: true})
	<-firstStarted
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "终版", Final: true})
	close(release)
	waitLive(t, a, func() bool { return a.liveTrans[1].translated == "T:终版" })
	if got := callCount(&mu, &calls); got != 2 {
		t.Fatalf("expected 2 translation calls, got %d", got)
	}
}

// Turning on translation mid-session in overlay-only Live Subtitles mode
// translates only the visible lines (subtitleShown) rather than blasting the
// entire history of off-screen utterances.
func TestLiveTranslationLateEnableOverlaySkipsOldHistory(t *testing.T) {
	a := &App{subtitling: true}
	for i := int64(1); i <= 25; i++ {
		a.late = append(a.late, liveLine{utterance: i, text: "line", final: true})
	}
	var mu sync.Mutex
	var batchSizes []int
	a.liveTranslator = func(_ context.Context, texts []string, _, target string) ([]string, error) {
		mu.Lock()
		batchSizes = append(batchSizes, len(texts))
		mu.Unlock()
		out := make([]string, len(texts))
		for i, s := range texts {
			out[i] = target + ":" + s
		}
		return out, nil
	}
	a.setLiveTarget("zh")
	waitLive(t, a, func() bool {
		return a.liveTrans[25].translated != "" && a.liveTrans[24].translated != "" && a.liveTransInFlight == 0
	})
	mu.Lock()
	calls := len(batchSizes)
	mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected 1 batched call for the last %d visible lines, got %d calls (%v)", subtitleShown, calls, batchSizes)
	}
	if a.liveTrans[1].translated != "" {
		t.Errorf("old off-screen line 1 should not have been translated in overlay-only mode")
	}
}

// Turning on translation mid-session during recording prioritizes newest lines
// first, caps concurrency to liveTransMaxConcurrent, and cancels in-flight
// contexts on reset.
func TestLiveTranslationLateEnablePrioritizesNewestAndCapsConcurrency(t *testing.T) {
	a := &App{recording: true}
	for i := int64(1); i <= 18; i++ {
		a.late = append(a.late, liveLine{utterance: i, text: "L" + string(rune('A'+i-1)), final: true})
	}
	var mu sync.Mutex
	inFlight, maxInFlight := 0, 0
	var batches [][]string
	a.liveTranslator = func(ctx context.Context, texts []string, _, _ string) ([]string, error) {
		mu.Lock()
		inFlight++
		if inFlight > maxInFlight {
			maxInFlight = inFlight
		}
		batches = append(batches, append([]string(nil), texts...))
		mu.Unlock()
		time.Sleep(15 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
		out := make([]string, len(texts))
		for i, s := range texts {
			out[i] = "T:" + s
		}
		return out, nil
	}
	a.setLiveTarget("en")
	waitLive(t, a, func() bool {
		return len(a.liveTrans) == 18 && a.liveTransInFlight == 0
	})
	if maxInFlight > liveTransMaxConcurrent {
		t.Errorf("concurrency spiked to %d, want <= %d", maxInFlight, liveTransMaxConcurrent)
	}
	// The newest line (utterance 18 -> "LR") must be in the initial wave of
	// concurrent batches, ahead of the oldest lines (LA..LF).
	hasNewest := false
	for _, b := range batches[:min(liveTransMaxConcurrent, len(batches))] {
		for _, s := range b {
			if s == "LR" {
				hasNewest = true
			}
		}
	}
	if !hasNewest {
		t.Errorf("initial wave did not prioritize newest line LR: %v", batches)
	}

	// Resetting live translation cancels all in-flight request contexts immediately.
	var cancelOnce sync.Once
	canceled := make(chan struct{})
	a.liveTranslator = func(ctx context.Context, _ []string, _, _ string) ([]string, error) {
		<-ctx.Done()
		cancelOnce.Do(func() { close(canceled) })
		return nil, ctx.Err()
	}
	a.setLiveTarget("ja")
	a.setLiveTarget("")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("resetLiveTranslation did not cancel in-flight request context")
	}
}

// The line still being spoken is translated as it grows, so the translation
// follows the speech instead of waiting for the pause that ends the line.
func TestLiveTranslationDraftsTheOpenLine(t *testing.T) {
	old := liveTransDraftEvery
	liveTransDraftEvery = 0
	defer func() { liveTransDraftEvery = old }()
	var mu sync.Mutex
	var asked []string
	a := &App{trLang: "en", liveTranslate: true}
	a.liveTranslator = func(_ context.Context, texts []string, _, target string) ([]string, error) {
		mu.Lock()
		asked = append(asked, texts[0])
		mu.Unlock()
		out := make([]string, len(texts))
		for i, s := range texts {
			out[i] = target + ":" + s
		}
		return out, nil
	}

	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好世界"})
	waitLive(t, a, func() bool { return a.liveTrans[1].translated == "en:你好世界" })
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好世界，今天天气很好", Final: true})
	waitLive(t, a, func() bool { return a.liveTrans[1].translated == "en:你好世界，今天天气很好" })
	mu.Lock()
	calls := len(asked)
	mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected a draft and a final translation, got %d calls %v", calls, asked)
	}
}

// Drafts are spaced out while the line keeps growing; short fragments are not
// sent at all.
func TestLiveTranslationDraftIsThrottledAndSkipsFragments(t *testing.T) {
	old := liveTransDraftEvery
	liveTransDraftEvery = time.Hour
	defer func() { liveTransDraftEvery = old }()
	var mu sync.Mutex
	calls := 0
	a := &App{trLang: "en", liveTranslate: true}
	a.liveTranslator = func(_ context.Context, texts []string, _, _ string) ([]string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return []string{"T:" + texts[0]}, nil
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好"}) // too short to draft
	a.drain()
	if got := callCount(&mu, &calls); got != 0 {
		t.Fatalf("a two-rune open line was drafted: %d calls", got)
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好世界"})
	waitLive(t, a, func() bool { return a.liveTrans[1].translated == "T:你好世界" })
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "你好世界，今天"})
	a.drain()
	if got := callCount(&mu, &calls); got != 1 {
		t.Fatalf("a second draft went out inside the interval: %d calls", got)
	}
}

// A draft that the final line overtook is dropped rather than shown as the
// final translation.
func TestLiveTranslationDropsADraftTheFinalOvertook(t *testing.T) {
	old := liveTransDraftEvery
	liveTransDraftEvery = 0
	defer func() { liveTransDraftEvery = old }()
	a := &App{trLang: "en", liveTranslate: true}
	release := make(chan struct{})
	firstStarted := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	a.liveTranslator = func(_ context.Context, texts []string, _, _ string) ([]string, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			close(firstStarted)
			<-release
		}
		return []string{"T:" + texts[0]}, nil
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "初版のテキスト"})
	select {
	case <-firstStarted:
	case <-time.After(time.Second):
		t.Fatal("the draft was never sent")
	}
	a.reviseLive(asr.LiveSubtitle{Utterance: 1, Text: "決定版のテキスト", Final: true})
	close(release)
	waitLive(t, a, func() bool { return a.liveTrans[1].translated == "T:決定版のテキスト" })
	if got := a.liveTrans[1].text; got != "決定版のテキスト" {
		t.Errorf("stored translation is for %q, want the final text", got)
	}
}
