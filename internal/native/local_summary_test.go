package native

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/providers"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

func installLocalModel(t *testing.T, a *App, id, file string) {
	t.Helper()
	dir := a.Trans.ModelsDir()
	if dir == "" {
		dir = t.TempDir()
		a.Trans.SetDirs(dir, t.TempDir())
	}
	modelDir := filepath.Join(dir, id)
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, file), []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.localTransLoaded = false
	a.loadLocalTransModels()
}

// Settings keeps local AI models (Qwen: proofreading, translation and
// summaries) apart from pure translation models, and summaries can choose the
// local Qwen model.
func TestLocalSummarySettingsAndProvider(t *testing.T) {
	a, _ := newTestApp(t)
	installLocalModel(t, a, "qwen3.5-2b-q4_k_m", "Qwen3.5-2B-Q4_K_M.gguf")
	installLocalModel(t, a, "hy-mt3-1.8b-q4_k_m", "Hy-MT3-1.8B-Q4_K_M.gguf")
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, tt, "the translation settings did not load", func() bool { return tt.HasText("Summarize with") })
	for _, text := range []string{"Local AI models (Qwen)", "Pure translation models (local)", "Summarize with"} {
		if !tt.HasText(text) {
			t.Errorf("settings lacks %q: %q", text, tt.Texts())
		}
	}
	if err := tt.Click("Summarize with"); err != nil {
		t.Fatalf("no Summarize with select: %v", err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Local Qwen · Qwen3.5 2B (Q4_K_M)"); err != nil {
		t.Fatalf("local Qwen is not a summary option: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "local Qwen was not chosen for summaries", func() bool {
		return a.Sum.GetSettings().Provider == summary.ProviderLocal && a.summaryReady()
	})
	if !a.summaryReady() {
		t.Fatal("local Qwen summary is installed but not ready")
	}
	if _, ok := a.Sum.InUse(); ok {
		t.Fatal("local summary was treated as a cloud provider")
	}

	// Selecting a local Qwen model for translation also selects local
	// summaries when no summary provider was chosen yet.
	cloud, err := a.Trans.AI().Save(providers.AI{Name: "Cloud", BaseURL: "https://api.example.com/v1", APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	a.useSummaryProvider(cloud.ID)
	waitUntil(t, tt, "cloud provider not chosen", func() bool { return a.Sum.GetSettings().Provider == cloud.ID })
	a.useSummaryProvider("")
	waitUntil(t, tt, "summary provider was not cleared", func() bool { return a.Sum.GetSettings().Provider == "" })
	var offer = a.localTransModels[0]
	for _, o := range a.localTransModels {
		if o.ID == "qwen3.5-2b-q4_k_m" {
			offer = o
		}
	}
	a.useLocalTransModel(offer)
	waitUntil(t, tt, "local Qwen did not become the summary provider", func() bool {
		return a.Trans.GetSettings().LocalModel == offer.ID && a.Sum.GetSettings().Provider == summary.ProviderLocal
	})
}

// The Translation Model menu expands Local to the installed model names and
// picks one directly.
func TestTranslationMenuListsLocalModels(t *testing.T) {
	a, id := newTestApp(t)
	installLocalModel(t, a, "qwen3.5-2b-q4_k_m", "Qwen3.5-2B-Q4_K_M.gguf")
	installLocalModel(t, a, "hy-mt3-1.8b-q4_k_m", "Hy-MT3-1.8B-Q4_K_M.gguf")
	a.openDetail(id)
	tt := ui.NewTester(a.view, WideWidth, 720)
	tt.Frame()
	if err := tt.Click("Translation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Model", "Local", "Qwen3.5 2B (Q4_K_M)"); err != nil {
		t.Fatalf("the Local model submenu does not list the installed models: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "the menu did not choose the local model", func() bool {
		cfg := a.Trans.GetSettings()
		return cfg.Provider == translate.ProviderLocal && cfg.LocalModel == "qwen3.5-2b-q4_k_m"
	})
	if err := tt.Click("Translation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Model", "Local", "HY-MT3 1.8B (Q4_K_M)"); err != nil {
		t.Fatalf("the pure translation model is not in the Local submenu: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "the menu did not choose the pure translation model", func() bool {
		cfg := a.Trans.GetSettings()
		return cfg.Provider == translate.ProviderLocal && cfg.LocalModel == "hy-mt3-1.8b-q4_k_m"
	})
}

// The summary Model menu expands Local to installed local Qwen LLMs (never
// pure translation models) and selects one by name.
func TestSummaryModelMenuListsLocalModels(t *testing.T) {
	a, id := newTestApp(t)
	installLocalModel(t, a, "qwen3.5-2b-q4_k_m", "Qwen3.5-2B-Q4_K_M.gguf")
	installLocalModel(t, a, "hy-mt3-1.8b-q4_k_m", "Hy-MT3-1.8B-Q4_K_M.gguf")
	a.openDetail(id)
	a.tab = tabSummary
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	waitUntil(t, tt, "Summary tab did not load", func() bool { return tt.HasText("No summary yet") })
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Local", "Qwen3.5 2B (Q4_K_M)"); err != nil {
		t.Fatalf("summary Local submenu does not list the Qwen model: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "summary did not choose the local Qwen model", func() bool {
		cfg := a.Sum.GetSettings()
		return cfg.Provider == summary.ProviderLocal && cfg.LocalModel == "qwen3.5-2b-q4_k_m"
	})
	if !a.summaryReady() {
		t.Fatal("local Qwen summary is selected but not ready")
	}
	// The pure translation model is not offered as a summarizer.
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := chooseMenu(tt, "Local", "HY-MT3 1.8B (Q4_K_M)"); err == nil {
		t.Fatal("summary Local submenu offered a pure translation model")
	}
}

// A local summary reaches the local llama-server endpoint and stores the
// finished summary.
func TestLocalSummaryGeneratesThroughLocalEndpoint(t *testing.T) {
	a, id := newTestApp(t)
	installLocalModel(t, a, "qwen3.5-2b-q4_k_m", "Qwen3.5-2B-Q4_K_M.gguf")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		content, _ := json.Marshal(map[string]any{
			"overview": "本地生成的摘要", "key_points": []string{"第一点"},
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(content)}}},
		})
	}))
	defer server.Close()
	a.Sum.SetLocalEndpoint(func(context.Context, string) (string, string, func(), error) {
		return server.URL + "/v1", "Qwen3.5 2B (Q4_K_M)", nil, nil
	})
	if _, err := a.Sum.UseProvider(summary.ProviderLocal); err != nil {
		t.Fatal(err)
	}
	a.sumCfg.Provider = summary.ProviderLocal
	sum, err := a.Sum.Generate(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Overview != "本地生成的摘要" || sum.Model != "Qwen3.5 2B (Q4_K_M)" {
		t.Fatalf("summary = %+v", sum)
	}

	// The Summary tab offers Generate with the local model ready.
	a.openDetail(id)
	a.tab = tabSummary
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	if !a.summaryReady() {
		t.Fatal("local summary is not ready after installing the model")
	}
}

// The Chinese audio source selector shows the full "系统声音 + 麦克风" label.
func TestAudioSourceSelectFitsChineseLabel(t *testing.T) {
	a, _ := newTestApp(t)
	a.language = "zh"
	a.showAudioNotes()
	tt := productionTester(a, WideWidth, 900)
	tt.Frame()
	for i := 0; i < 40 && !tt.HasText("系统声音 + 麦克风"); i++ {
		time.Sleep(5 * time.Millisecond)
		a.loadedTrans = false
		tt.Frame()
	}
	if !tt.HasText("系统声音 + 麦克风") {
		t.Fatalf("audio source label missing: %q", tt.Texts())
	}
	var found bool
	for _, n := range tt.AccessAll() {
		if n.Name == a.tr("Audio source") {
			found = true
			if n.Bounds.W < 160 {
				t.Errorf("audio source select is %v wide, too narrow for 系统声音 + 麦克风", n.Bounds.W)
			}
		}
	}
	if !found {
		t.Fatal("no Audio source control")
	}
}

// Clicking the OCR switch and then Cancel remakes the view once per action,
// not twice for the switch click, so the inspector does not report a rebuild
// loop.
func TestOCRSwitchCancelDoesNotBounceRebuilds(t *testing.T) {
	a, _, _ := newTestAppDB(t)
	a.settingsOpen, a.settingsTab = true, tabTranslate
	tt := productionTester(a, WideWidth, 2600)
	tt.Frame()
	waitProductionText(t, a, tt, "Prompt templates")
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	n := len(tt.Remakes())
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Use on-screen OCR context")
	if !ok {
		t.Fatalf("no OCR switch: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Enable on-screen OCR?") {
		t.Fatalf("warning did not open: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(16 * time.Millisecond)
	tt.Frame()
	if a.ocrWarn || a.Trans.GetSettings().ScreenOCR {
		t.Fatal("Cancel left OCR on")
	}
	runs := 0
	for _, r := range tt.Remakes()[n:] {
		if strings.Contains(r.At, "kit/changed.go") {
			runs += r.Runs
		}
	}
	if runs > 2 {
		t.Errorf("switch + Cancel remade the whole view %d times in two frames; want one remake per action", runs)
	}
}

// The warning context names the view and the clicked control, and recent
// app updates with their call sites.
func TestLogContextNamesViewAndControl(t *testing.T) {
	a, _ := newTestApp(t)
	tt := productionTester(a, WideWidth, WideHeight)
	tt.Frame()
	waitProductionText(t, a, tt, "Grid view")
	if err := tt.Click("Grid view"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ctx := a.LogContext()
	if !strings.Contains(ctx, "view=library") {
		t.Errorf("log context lacks view: %s", ctx)
	}
	if !strings.Contains(ctx, `last_control="Grid view"`) {
		t.Errorf("log context lacks the clicked control: %s", ctx)
	}
	if !strings.Contains(ctx, "recent=[") || !strings.Contains(ctx, "control Grid view") {
		t.Errorf("log context lacks recent actions: %s", ctx)
	}
}
