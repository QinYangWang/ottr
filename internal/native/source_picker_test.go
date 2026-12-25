package native

import (
	"context"
	"image"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
)

// TestSourcePickerSelectsEveryWindowCard clicks through every window card,
// including cards with duplicate titles, no resolution detail, or non-first
// positions, and verifies each choice sticks instead of reverting to a screen.
func TestSourcePickerSelectsEveryWindowCard(t *testing.T) {
	a := recorderBarApp(t)
	a.Preview = nil // placeholder path + no background preview goroutines
	windows := []capture.Source{
		{ID: "window:w1", Kind: "window", Name: "Editor", Detail: "1280x800"},
		{ID: "window:w2", Kind: "window", Name: "Same Title", Detail: "900x600"},
		{ID: "window:w3", Kind: "window", Name: "No Detail", Detail: ""},
		{ID: "window:w4", Kind: "window", Name: "Browser", Detail: "1440x900"},
		{ID: "window:w5", Kind: "window", Name: "Same Title", Detail: "1024x768"},
		{ID: "window:w6", Kind: "window", Name: "Terminal — zsh", Detail: "800x600"},
	}
	a.sources = append([]capture.Source{{ID: "display:0", Kind: "display", Name: "Display 1", Detail: "1920x1080"}}, windows...)
	a.sourceID = "display:0"
	a.source = a.sourceName()
	a.sourcePickerMode = "window"
	a.sourcePickerOpen = true

	tt := ui.NewTester(a.view, 1100, 900)
	tt.Frame()

	for _, src := range windows {
		a.sourcePickerMode = "window"
		a.sourcePickerOpen = true
		tt.Frame()

		occ := 0
		for _, other := range windows {
			if other.ID == src.ID {
				break
			}
			if other.Name == src.Name {
				occ++
			}
		}
		var nodes []ui.AccessInfo
		for _, n := range tt.AccessAll() {
			if n.Role == ui.RoleButton && n.Name == src.Name {
				nodes = append(nodes, n)
			}
		}
		sort.Slice(nodes, func(i, j int) bool {
			if nodes[i].Bounds.Y != nodes[j].Bounds.Y {
				return nodes[i].Bounds.Y < nodes[j].Bounds.Y
			}
			return nodes[i].Bounds.X < nodes[j].Bounds.X
		})
		if occ >= len(nodes) {
			t.Fatalf("card %q (occurrence %d) not found; buttons=%+v texts=%q", src.Name, occ, nodes, tt.Texts())
		}
		clickCenter(tt, nodes[occ])
		if a.sourcePickerOpen {
			t.Fatalf("clicking %s left source picker open", src.ID)
		}
		if a.sourceID != src.ID || a.source != src.Name {
			t.Fatalf("clicked %s, got sourceID=%q source=%q", src.ID, a.sourceID, a.source)
		}
	}
}

// TestRefreshSourcesKeepsWindowChoice verifies that Z-order reshuffles, focus
// refreshes, and transiently missing windows never revert a user's window
// choice to a display, while a genuinely closed window eventually falls back.
func TestRefreshSourcesKeepsWindowChoice(t *testing.T) {
	a := recorderBarApp(t)
	a.Preview = nil
	full := []capture.Source{
		{ID: "display:0", Kind: "display", Name: "Display 1"},
		{ID: "window:Alpha", Kind: "window", Name: "Alpha", Detail: "800x600"},
		{ID: "window:Beta", Kind: "window", Name: "Beta", Detail: "1024x768"},
	}
	backend := &dynamicSourcesBackend{sources: full}
	a.Rec.Backend = backend
	a.sources = full
	a.screenGranted = true
	a.chooseSource("window:Beta")
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()

	runRefresh := func() {
		t.Helper()
		a.sourcesRefreshedAt = time.Time{}
		a.refreshSources(true)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			a.drain()
			tt.Frame()
			if !a.sourcesRefreshing {
				a.drain()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("source refresh timed out")
	}

	// 1. Z-order reshuffle (and mixed display order) must not reshuffle cards
	// or touch the chosen source.
	backend.mu.Lock()
	backend.sources = []capture.Source{full[2], full[0], full[1]}
	backend.mu.Unlock()
	runRefresh()
	if a.sourceID != "window:Beta" {
		t.Fatalf("Z-order reorder changed sourceID to %q", a.sourceID)
	}
	if len(a.sources) != 3 || a.sources[0].Kind != "display" || a.sources[1].ID != "window:Alpha" || a.sources[2].ID != "window:Beta" {
		t.Fatalf("sources not deterministically ordered: %+v", a.sources)
	}

	// 2. Window briefly absent from one or two refreshes (picker open or closed).
	for _, pickerOpen := range []bool{true, false} {
		a.sourcePickerOpen = pickerOpen
		backend.mu.Lock()
		backend.sources = full[:1]
		backend.mu.Unlock()
		runRefresh()
		if a.sourceID != "window:Beta" {
			t.Fatalf("transient disappearance (pickerOpen=%v) reverted sourceID to %q", pickerOpen, a.sourceID)
		}
		a.sourcePickerOpen = false
	}

	// 3. Source returns: missing tracking resets and name stays fresh.
	backend.mu.Lock()
	backend.sources = full
	backend.mu.Unlock()
	runRefresh()
	if a.sourceID != "window:Beta" || a.missingSourceID != "" {
		t.Fatalf("reappeared source not clean: id=%q missing=%q", a.sourceID, a.missingSourceID)
	}

	// 4. Window closed for good (>5s continuously gone, picker closed): falls back
	// to an available display once, and never loops.
	backend.mu.Lock()
	backend.sources = full[:1]
	backend.mu.Unlock()
	a.missingSourceID = "window:Beta"
	a.missingSourceTime = time.Now().Add(-6 * time.Second)
	a.sourceChosenAt = time.Now().Add(-time.Minute)
	runRefresh()
	if a.sourceID == "window:Beta" || a.sourceID == "" {
		t.Fatalf("long-gone source did not fall back to a display: %q", a.sourceID)
	}
}

type thumbTestBackend struct {
	mu       sync.Mutex
	sources  []capture.Source
	attempts map[string]int
}

func (b *thumbTestBackend) Sources(context.Context) ([]capture.Source, error) { return b.sources, nil }
func (b *thumbTestBackend) Close() error                                      { return nil }
func (b *thumbTestBackend) Open(context.Context, capture.StreamConfig) (capture.Stream, error) {
	return nil, capture.ErrNoFrame // no stream fallback in this unit test
}
func (b *thumbTestBackend) Snapshot(id string, _ int) (*image.RGBA, error) {
	b.mu.Lock()
	b.attempts[id]++
	n := b.attempts[id]
	b.mu.Unlock()
	if id == "window:Beta" && n == 1 {
		// First pass fails (transparent bitmap); Refresh must retry it.
		return image.NewRGBA(image.Rect(0, 0, 64, 40)), nil
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 40))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+0], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 40, 120, 200, 255
	}
	return img, nil
}

func TestSourceThumbsQueueSurvivesRefreshAndRetriesFailure(t *testing.T) {
	a := recorderBarApp(t)
	tb := &thumbTestBackend{
		sources: []capture.Source{
			{ID: "window:Alpha", Kind: "window", Name: "Alpha"},
			{ID: "window:Beta", Kind: "window", Name: "Beta"},
		},
		attempts: make(map[string]int),
	}
	a.sources = tb.sources
	a.Preview = capture.NewPreviewer(tb)
	a.sourcePickerMode = "window"
	a.sourcePickerOpen = true
	tt := ui.NewTester(a.view, 1100, 900)
	tt.Frame()

	a.loadSourceThumbs(false)
	gen := a.sourceThumbGen
	queue := a.sourceThumbQueue
	// Simulate the periodic refreshSources callback firing mid-load.
	a.loadSourceThumbs(false)
	if a.sourceThumbGen != gen || a.sourceThumbQueue != queue {
		t.Fatal("non-forced loadSourceThumbs restarted and canceled in-flight thumbnail work")
	}

	pump := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			a.drain()
			tt.Frame()
			if done() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out waiting for thumbnails")
	}
	pump(func() bool { return len(a.sourceThumbLoading) == 0 })

	if a.sourceThumbs["window:Alpha"] == nil {
		t.Fatal("Alpha never got a thumbnail")
	}
	if a.sourceThumbs["window:Beta"] != nil || !a.sourceThumbFailed["window:Beta"] {
		t.Fatalf("failed Beta thumbnail should be marked failed, not cached: thumb=%v failed=%v",
			a.sourceThumbs["window:Beta"], a.sourceThumbFailed["window:Beta"])
	}

	// A later non-forced pass must not hammer the failed card on every refresh,
	// but explicit Refresh (force) retries it and succeeds.
	a.loadSourceThumbs(false)
	pump(func() bool { return len(a.sourceThumbLoading) == 0 })
	tb.mu.Lock()
	betaAttempts := tb.attempts["window:Beta"]
	tb.mu.Unlock()
	if betaAttempts != 1 {
		t.Fatalf("Beta was retried %d times without force", betaAttempts)
	}

	a.loadSourceThumbs(true)
	pump(func() bool { return len(a.sourceThumbLoading) == 0 && a.sourceThumbs["window:Beta"] != nil })
	if a.sourceThumbFailed["window:Beta"] {
		t.Fatal("Beta stayed marked failed after a successful retry")
	}
}
