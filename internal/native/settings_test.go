package native

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/models"
	"ottr/internal/practice"
	"ottr/internal/providers"
	"ottr/internal/settings"
	"ottr/internal/translate"
)

func newTTSSettingsTestApp(t *testing.T) *App {
	t.Helper()
	a, _, db := newTestAppDB(t)
	a.Prefs = &settings.Service{}
	a.Prefs.Open(db)
	return a
}

func loadExternalTTSForTest(t *testing.T, a *App, endpoint, model, voice string) {
	t.Helper()
	for key, value := range map[string]string{
		ttsLegacyProvider: ttsOpenAI, ttsBaseURL: endpoint, ttsModel: model, ttsVoice: voice,
	} {
		if err := a.Prefs.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	a.loadTTSSettings()
}

func openTTSProviderPreset(t *testing.T, tt *ui.Tester, preset string) {
	t.Helper()
	clickTTSControl(t, tt, ui.RoleButton, "Add TTS provider")
	clickTTSControl(t, tt, ui.RolePopUpButton, "Presets")
	voiceClick(t, tt, preset)
}

func clickTTSControl(t *testing.T, tt *ui.Tester, role ui.AccessRole, name string) {
	t.Helper()
	field, ok := tt.AccessByRole(role, name)
	if !ok || field.Disabled {
		t.Fatalf("TTS control %q unavailable", name)
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Frame()
}

func typeTTSSetting(t *testing.T, tt *ui.Tester, name, value string) {
	t.Helper()
	clickTTSControl(t, tt, ui.RoleTextField, name)
	tt.Type(value)
	tt.Frame()
}

func TestTTSLegacyProviderAndProfiles(t *testing.T) {
	a := newTTSSettingsTestApp(t)
	loadExternalTTSForTest(t, a, "http://localhost:8080/v1", "legacy-model", "legacy-voice")
	if err := a.Prefs.Set(ttsLegacyProvider, ttsBuiltin); err != nil {
		t.Fatal(err)
	}
	a.loadTTSSettings()
	if len(a.tts.Providers) != 1 || a.tts.activeProvider().ID != ttsBuiltin {
		t.Fatal("inactive legacy settings should be available as a saved profile")
	}
	if !a.saveTTSProvider(ttsProvider{ID: "second", Name: "Second", BaseURL: "http://localhost:8081/v1", Model: "second-model"}) {
		t.Fatal(a.tts.saveError)
	}
	fresh := &App{Prefs: a.Prefs}
	fresh.loadTTSSettings()
	if len(fresh.tts.Providers) != 2 || fresh.tts.Providers[0].Model != "legacy-model" || fresh.tts.Providers[1].Model != "second-model" {
		t.Fatal("provider list did not retain both profiles")
	}
	fresh.deleteTTSProvider(ttsOpenAI)
	fresh.deleteTTSProvider("second")
	fresh.loadTTSSettings()
	if len(fresh.tts.Providers) != 0 || fresh.tts.activeProvider().ID != ttsBuiltin {
		t.Fatal("deleting all profiles should not resurrect the legacy configuration")
	}
}

func TestTTSBuiltinParametersAndPreviewCancellation(t *testing.T) {
	a := newTTSSettingsTestApp(t)
	t.Cleanup(a.stopVoiceTest)
	started, canceled := make(chan practice.Config, 1), make(chan struct{})
	a.VoiceTTS = virtualMicTestTTS(func(ctx context.Context, text string, cfg practice.Config) ([]byte, error) {
		if text != a.ttsSample("Chinese") {
			t.Errorf("preview got %q", text)
		}
		started <- cfg
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	})
	a.VoiceOutput = voiceTestSink(func(context.Context, []byte, string) error {
		t.Error("canceled speech was played")
		return nil
	})
	tt := ui.NewTester(a.view, 1100, 900)
	voiceClick(t, tt, "Settings")
	voiceClick(t, tt, "TTS")
	clickTTSControl(t, tt, ui.RolePopUpButton, "Local backend")
	voiceClick(t, tt, "Irodori")
	typeTTSSetting(t, tt, "Speed", "1.25")
	clickTTSControl(t, tt, ui.RoleSwitch, "Voice Clone")
	typeTTSSetting(t, tt, "Reference audio", "reference.wav")
	clickTTSControl(t, tt, ui.RolePopUpButton, "Language")
	voiceClick(t, tt, "中文")
	voiceClick(t, tt, "Test")
	waitFor(t, tt, "Testing voice…")
	select {
	case cfg := <-started:
		if cfg.TargetLanguage != "Chinese" || cfg.TTSBackend != "irodori-tts" || cfg.TTSSpeed != 1.25 ||
			!cfg.VoiceCloneAuthorized || cfg.VoiceCloneRefPath != "reference.wav" {
			t.Fatalf("preview config = %+v", cfg)
		}
	case <-time.After(time.Second):
		t.Fatal("preview did not start")
	}
	voiceClick(t, tt, "Cancel")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("preview did not cancel")
	}
	fresh := &App{Prefs: a.Prefs}
	fresh.loadTTSSettings()
	cfg, err := fresh.activeTTSConfig("Japanese")
	if err != nil || cfg.TTSBackend != "irodori-tts" || cfg.TTSSpeed != 1.25 ||
		!cfg.VoiceCloneAuthorized || cfg.VoiceCloneRefPath != "reference.wav" {
		t.Fatalf("reloaded built-in config = %+v, %v", cfg, err)
	}
}

// Settings offers the design's pages. The Translate page offers
// Index-Translate and no key fields — not Google's, Bing's or Microsoft's —
// and a card for each AI provider of the catalog, then one to add a provider
// by its address; Save stores the prompts.
func TestTranslateSettingsPage(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	tt.Frame()
	for _, section := range []string{"General", "Speech", "Translation & summary"} {
		if !tt.HasText(section) {
			t.Fatalf("Settings has no %q page: %q", section, tt.Texts())
		}
	}
	waitUntil(t, tt, "the page did not load", func() bool { return tt.HasText("Prompt templates") })
	for _, text := range []string{"Index-Translate", "Local AI models (Qwen)", "Pure translation models (local)", "Qwen3.5 2B (Q4_K_M)", "Qwen3.5 0.8B (Q4_K_M)", "Qwen3.5 4B (Q4_K_M)", "Qwen3 4B (Q4_K_M)", "HY-MT3 1.8B (Q4_K_M)", "Index-Translate 2B (Q4_K_M)", "AI providers", "Summarize with", "Add an AI provider or download a local Qwen model.", "Custom provider"} {
		if !tt.HasText(text) {
			t.Errorf("the page does not show %q", text)
		}
	}
	for _, text := range []string{"Bing", "MyMemory", "Google key", "Microsoft key", "Microsoft region"} {
		if tt.HasText(text) {
			t.Errorf("the page still shows %q", text)
		}
	}
	for _, label := range []string{"Use Google", "Use Bing"} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("the page still offers %q", label)
		}
	}
	for _, preset := range providers.Catalog {
		if _, ok := tt.Find("Connect " + preset.Name); !ok {
			t.Errorf("%s has no card with +", preset.Name)
		}
	}
	// Translators come first, then local translation models, AI provider cards,
	// summaries and prompts; and there is no Save.
	index, _ := tt.Find("Index-Translate")
	localAI, _ := tt.Find("Local AI models (Qwen)")
	localMT, _ := tt.Find("Pure translation models (local)")
	cards, _ := tt.Find("Connect OpenAI")
	summarize, _ := tt.Find("Summarize with")
	prompts, _ := tt.Find("Prompt templates")
	if !(index.Y < localAI.Y && localAI.Y < localMT.Y && localMT.Y < cards.Y && cards.Y < summarize.Y && summarize.Y < prompts.Y) {
		t.Errorf("the sections stand at %v, %v, %v, %v, %v, %v", index.Y, localAI.Y, localMT.Y, cards.Y, summarize.Y, prompts.Y)
	}
	if _, ok := tt.Find("Save"); ok {
		t.Error("the page still has Save")
	}

	// OpenCode Go dialog does not clutter the UI with a Custom headers box
	// (preset headers are injected automatically under the hood).
	if err := tt.Click("Connect OpenCode Go"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Custom headers") {
		t.Errorf("provider dialog should not show Custom headers UI: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// A prompt is saved once its box is left, not while it is typed in.
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	title, ok := tt.Find("Summarize transcript")
	if !ok {
		t.Fatalf("the prompts did not open: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: title.X + 20, Y: title.Y + title.H + 40}) // in its box, under the title
	tt.Frame()
	if !tt.Focused("Summarize transcript") {
		t.Fatal("the summary prompt box did not take the focus")
	}
	a.provider.SummaryPrompt = "Sum up {transcript}."
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	time.Sleep(30 * time.Millisecond)
	if got := a.Sum.GetSettings().Prompt; got == "Sum up {transcript}." {
		t.Error("the prompt was saved while it was typed in")
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the prompt was not saved once its box was left", func() bool { return a.Sum.GetSettings().Prompt == "Sum up {transcript}." })

	// A choice of Google saved before shows, as it translates, Index-Translate.
	a.transCfg.Provider = translate.ProviderGoogle
	if got := a.translatorInUse(); got != translate.ProviderIndex {
		t.Errorf("a saved choice of Google shows %q in use", got)
	}
}

// waitUntil draws frames until ok holds, failing the test with what the window
// shows when it does not.
func waitUntil(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: %q", what, tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
}

// A catalog provider is connected from its card: + opens its dialog, which
// says where its keys are got and waits for the key and a model; connected,
// the card shows the model with Configure and Remove, and the provider
// translates. Remove takes it off again.
func TestConnectACatalogProvider(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, tt, "the page did not load", func() bool { _, ok := tt.Find("Connect DeepSeek"); return ok })
	if err := tt.Click("Connect DeepSeek"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, text := range []string{"Connect with DeepSeek", "Get a DeepSeek API key", "Fetch models", "Fetch the models to choose one."} {
		if !tt.HasText(text) {
			t.Fatalf("the dialog does not show %q: %q", text, tt.Texts())
		}
	}
	if tt.HasText("Address") {
		t.Error("a catalog provider's dialog asks for its address")
	}
	_ = tt.Click("Connect") // disabled: no key or model yet
	tt.Frame()
	if list, _ := a.Trans.AI().List(); len(list) != 0 {
		t.Fatal("an empty dialog connected the provider")
	}
	a.providerForm.Model = "deepseek-chat"
	tt.Frame()
	_ = tt.Click("Connect") // disabled: a model, but no key
	tt.Frame()
	time.Sleep(20 * time.Millisecond)
	if list, _ := a.Trans.AI().List(); len(list) != 0 {
		t.Fatal("the provider was connected without its key")
	}
	a.providerForm.APIKey = "sk-d"
	tt.Frame()
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the provider was not connected", func() bool { return !a.providerFormOpen && tt.HasText("deepseek-chat") })
	saved, _ := a.Trans.AI().List()
	if len(saved) != 1 || saved[0].Name != "DeepSeek" || saved[0].BaseURL != "https://api.deepseek.com/v1" || saved[0].APIKey != "sk-d" {
		t.Fatalf("saved %+v", saved)
	}
	if _, ok := tt.Find("Connect DeepSeek"); ok {
		t.Error("the connected card still offers +")
	}
	for _, label := range []string{"Configure DeepSeek", "Remove DeepSeek", "Use DeepSeek"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("no %q", label)
		}
	}
	if err := tt.Click("Use DeepSeek"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "Use did not choose the provider", func() bool { return a.Trans.InUse() == saved[0].ID })
	if err := tt.Click("Remove DeepSeek"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the provider was not removed", func() bool { _, ok := tt.Find("Connect DeepSeek"); return ok })
	if got := a.Trans.InUse(); got != translate.ProviderIndex {
		t.Errorf("translation still uses the removed provider: %q", got)
	}
}

// A provider added by its address is named and addressed in the dialog,
// listed on a card and as a translator, translates and writes summaries, is
// edited and removed; the Translation dropdown's Model menu lists it with
// Index-Translate, and its Add AI provider… opens the cards.
func TestTranslateSettingsAIProviders(t *testing.T) {
	a, id := newTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "my-model"}, {"id": "other-model"}}})
	}))
	defer server.Close()
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, tt, "the page did not load", func() bool { _, ok := tt.Find("Connect Custom provider"); return ok })
	if err := tt.Click("Connect Custom provider"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Add a custom provider") || !tt.HasText("Address") {
		t.Fatalf("no custom dialog: %q", tt.Texts())
	}
	a.providerForm = providers.AI{Name: "Mine", BaseURL: server.URL + "/v1", APIKey: "sk-mine"}
	tt.Frame()
	if err := tt.Click("Fetch models"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the models were not fetched", func() bool { return len(a.providerModels) == 2 && a.providerForm.Model == "my-model" })
	tt.Frame()
	// A custom provider offers Default, Off, Low, Medium and High: the middle
	// of the track is Low, End is High.
	if err := tt.Click("Thinking level"); err != nil {
		t.Fatal(err)
	}
	if a.providerForm.Thinking != "low" {
		t.Errorf("a click mid-track chose thinking %q", a.providerForm.Thinking)
	}
	tt.Key(0, ui.KeyEnd)
	if a.providerForm.Thinking != "high" {
		t.Errorf("End chose thinking %q", a.providerForm.Thinking)
	}
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the provider was not listed", func() bool { return tt.HasText("Mine") && !a.providerFormOpen })
	host := strings.TrimPrefix(server.URL, "http://")
	if !tt.HasText(host+" · my-model") || !tt.HasText("AI · "+host+" · my-model") {
		t.Errorf("the card and the row do not say where and which model: %q", tt.Texts())
	}
	added, _ := a.Trans.AI().List()
	if len(added) != 1 || added[0].APIKey != "sk-mine" || added[0].Thinking != "high" {
		t.Fatalf("saved %+v", added)
	}
	if err := tt.Click("Use Mine"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "Use did not choose the provider", func() bool { return a.Trans.InUse() == added[0].ID })
	a.useSummaryProvider(added[0].ID)
	waitUntil(t, tt, "summaries do not use the provider", func() bool {
		p, ok := a.Sum.InUse()
		return ok && p.ID == added[0].ID
	})

	if err := tt.Click("Configure Mine"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "Configure did not fetch the models", func() bool { return len(a.providerModels) == 2 })
	if a.providerForm.ID != added[0].ID || !tt.HasText("Edit Mine") || a.thinking.Level() != 4 {
		t.Fatalf("Configure opened %+v at thinking level %d", a.providerForm, a.thinking.Level())
	}
	a.providerForm.Model = "other-model"
	tt.Frame()
	if err := tt.Click("Save provider"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the edit was not saved", func() bool { return tt.HasText(host + " · other-model") })

	// The Translation dropdown's Model menu lists the same translators.
	a.closeSettings()
	a.openDetail(id)
	waitUntil(t, tt, "the media did not open", func() bool { return tt.HasText("first line") })
	choose := func(path ...string) error {
		t.Helper()
		if err := tt.Click("Translation"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		return chooseMenu(tt, path...)
	}
	if err := choose("Model", "Google"); err == nil {
		t.Error("the menu offers Google")
	}
	closeMenu(tt)
	tt.Frame()
	if err := choose("Model", "Index-Translate"); err != nil {
		t.Fatalf("%v: %q", err, shownMenu(tt))
	}
	waitUntil(t, tt, "the menu did not choose Index-Translate", func() bool { return a.Trans.InUse() == translate.ProviderIndex })
	if err := choose("Model", "Mine", "Use Mine"); err != nil {
		t.Fatalf("the menu does not list the AI provider: %v", err)
	}
	waitUntil(t, tt, "the menu did not choose Mine", func() bool { return a.Trans.InUse() == added[0].ID })
	if err := choose("Model", "Mine", "Model", "my-model"); err != nil {
		t.Fatalf("the provider's models are not in the menu: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "the menu did not choose the provider's model", func() bool {
		p, _ := a.Trans.AI().Find(added[0].ID)
		return p.Model == "my-model"
	})
	if err := choose("Model", "Mine", "Thinking", "Low"); err != nil {
		t.Fatalf("the provider's thinking levels are not in the menu: %v (%q)", err, shownMenu(tt))
	}
	waitUntil(t, tt, "the menu did not choose the thinking level", func() bool {
		p, _ := a.Trans.AI().Find(added[0].ID)
		return p.Thinking == "low"
	})
	if err := choose("Model", "Add AI provider…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != tabTranslate {
		t.Fatalf("Add AI provider… did not open the cards: open %v tab %d", a.settingsOpen, a.settingsTab)
	}

	waitUntil(t, tt, "the page did not open", func() bool { _, ok := tt.Find("Remove Mine"); return ok })
	if err := tt.Click("Remove Mine"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the provider was not removed", func() bool { return !tt.HasText("Mine") })
	if got := a.Trans.InUse(); got != translate.ProviderIndex {
		t.Errorf("translation still uses the removed provider: %q", got)
	}
	if _, ok := a.Sum.InUse(); ok {
		t.Error("summaries still use the removed provider")
	}
}

// An AI provider's dialog opens from the settings button on its translator
// row, lists the models the endpoint serves — fetched with the key as the
// dialog opens — and one of them is saved as the provider's model.
func TestProviderDialogListsEndpointModels(t *testing.T) {
	a, _ := newTestApp(t)
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"id": "model-a"}, {"id": "model-b"}},
		})
	}))
	defer server.Close()
	if _, err := a.Trans.AI().Save(providers.AI{
		Name: "Mine", BaseURL: server.URL + "/v1", APIKey: "sk-x", Model: "model-a",
	}); err != nil {
		t.Fatal(err)
	}
	tt := settingsTester(a, tabTranslate, WideWidth, 1600)
	waitUntil(t, tt, "the page did not load", func() bool { return tt.HasText("Mine") })
	if err := tt.Click("Configure Mine"); err != nil {
		t.Fatalf("the translator row has no settings button: %v", err)
	}
	waitUntil(t, tt, "the model list was not fetched", func() bool { return len(a.providerModels) == 2 })
	if gotAuth != "Bearer sk-x" {
		t.Errorf("the list was fetched with %q", gotAuth)
	}
	tt.Frame()
	if err := tt.Click("Provider model"); err != nil {
		t.Fatalf("the fetched list is not the model field: %v", err)
	}
	tt.Frame()
	if err := tt.Click("model-b"); err != nil {
		t.Fatalf("the fetched models are not options: %v", err)
	}
	tt.Frame()
	if a.providerForm.Model != "model-b" {
		t.Fatalf("the choice is %q", a.providerForm.Model)
	}
	if err := tt.Click("Save provider"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the new model was not saved", func() bool { return tt.HasText(" · model-b") })
}

// A running download says how much has arrived until the archive is whole,
// then says the model is being unpacked — the part past the download share of
// the install.
func TestModelDetailSaysUnpacking(t *testing.T) {
	a, _ := newTestApp(t)
	offer := models.Offer{ID: "m", Name: "Mine", Detail: "en", DownloadSize: 100 << 20}
	a.modelDLID = "m"
	a.modelDLProgress = 0.5
	if got := a.modelDetail(offer); !strings.Contains(got, "Downloading") {
		t.Errorf("mid-download the row says %q", got)
	}
	a.modelDLProgress = models.InstallUnpacksAt + 0.05
	if got := a.modelDetail(offer); !strings.Contains(got, "Unpacking") || strings.Contains(got, "Downloading") {
		t.Errorf("past the download the row still says %q", got)
	}
}

// Without an AI provider for summaries the Summary tab offers the way to
// choose one, not a Generate that can only fail.
func TestSummaryTabWithoutAnAIProvider(t *testing.T) {
	a, id := newTestApp(t)
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	a.openDetail(id)
	tt.Frame()
	if err := tt.Click("Summary"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the tab does not offer an AI provider", func() bool { return tt.HasText("Choose an AI provider") })
	if tt.HasText("Summaries are written by an AI provider. Choose one in Settings › Speech & translation.") {
		t.Error("removed AI provider hint is still shown on the Summary tab")
	}
	if tt.HasText("Generate") {
		t.Error("Generate is offered with no AI provider")
	}
	if err := tt.Click("Choose an AI provider"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != tabTranslate {
		t.Errorf("Choose an AI provider opened Settings %v at tab %d", a.settingsOpen, a.settingsTab)
	}
}

// settingsTester draws the main window with one Settings section open.
func settingsTester(a *App, tab, width, height int) *ui.Tester {
	a.settingsOpen, a.settingsTab = true, tab
	return ui.NewTester(a.view, float32(width), float32(height))
}

// With nothing installed, the transcription page says what to do and offers
// every supported model to download.
func TestTranscriptionPageWithoutAModel(t *testing.T) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, tabSpeech
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	for i := 0; i < 40 && !tt.HasText("No speech recognition model yet"); i++ {
		tt.Frame()
	}
	if !tt.HasText("No speech recognition model yet") || !tt.HasText("Download one below to transcribe on this computer.") {
		t.Fatalf("no guidance: %q", tt.Texts())
	}
	if !tt.HasText("SenseVoice Small") || !tt.HasText("Download") {
		t.Errorf("the models to download are missing: %q", tt.Texts())
	}
	// Spoken language sits at the top of Settings › Speech, above the model list.
	spoken, okSpoken := tt.Find("Spoken language")
	modelsLbl, okModels := tt.Find("Speech recognition model")
	if !okSpoken || !okModels || spoken.Y >= modelsLbl.Y {
		t.Errorf("Spoken language (%+v) should sit above Speech recognition model (%+v)", spoken, modelsLbl)
	}
}

// Settings has no way back in its sidebar: Close, at the right of its
// toolbar, leaves it.
func TestSettingsClosesFromTheTopRight(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabGeneral, WideWidth, WideHeight)
	tt.Frame()
	if _, ok := tt.Find("Back to library"); ok || tt.HasText("Back to library") {
		t.Error("Settings still has a back button")
	}
	title, _ := tt.Find("Settings")
	closeButton, ok := tt.Find("Close")
	if !ok || closeButton.Y > float32(TitleBarHeight)+48 || closeButton.X < float32(WideWidth)-80 {
		t.Fatalf("Close is not at the top right: %+v (title %+v)", closeButton, title)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsOpen {
		t.Fatal("Close left Settings open")
	}
}

// A Settings page is titled by its section, not "Settings", and its content
// starts at the title's left edge rather than centred under it.
func TestSettingsPageTitleAndAlignment(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabGeneral, WideWidth, WideHeight)
	tt.SetDark(true) // Light's card and window are both white.
	tt.Frame()
	general := 0
	for _, text := range tt.Texts() {
		if text == "General" {
			general++
		}
	}
	if general < 2 {
		t.Errorf("the page is not titled General (the list and the title): %q", tt.Texts())
	}
	for _, gone := range []string{"The window redraws at once, and remembers the choice.", "Choose the language of the interface.", "Match the desktop, or pick a fixed look."} {
		if tt.HasText(gone) {
			t.Errorf("the page still has the description %q", gone)
		}
	}
	// The first group starts at the title: its row title is inside the card's
	// 1px border and 14px padding.
	lang, ok := tt.Find("Language")
	if !ok {
		t.Fatalf("the page has no Language row: %q", tt.Texts())
	}
	detail := ui.Rect{X: lang.X - 15}
	// The frame's 8px gutter, the rail, the Settings list, then the toolbar's
	// own 16px before its title.
	titleX := float32(8 + railWidth + sidebarWidth + 16)
	if d := detail.X - titleX; d < -1 || d > 1 {
		t.Errorf("the page starts at x=%v, the title at x=%v", detail.X, titleX)
	}
	// The right edge is the Close icon's, not its button's: past it the lane
	// to the window's edge is one colour — under the button's edge the card
	// would still be there.
	img := tt.Image()
	y := int(lang.Y) + 4
	if lane, card := img.RGBAAt(WideWidth-28, y), img.RGBAAt(WideWidth-20, y); lane != card {
		t.Errorf("the page runs to the Close button's edge: %v at x=%v, %v at x=%v, y=%v", lane, WideWidth-28, card, WideWidth-20, y)
	}
}

// The provider cards stand three to a row on a wide window, two on a mid one
// and one on a narrow one, the last row's as wide as the others.
func TestProviderCardsThreeToARow(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, tt, "the page did not load", func() bool { _, ok := tt.Find("Connect OpenAI"); return ok })
	at := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find("Connect " + name)
		if !ok {
			t.Fatalf("no card for %s", name)
		}
		return r
	}
	first, second, third, fourth := at(providers.Catalog[0].Name), at(providers.Catalog[1].Name), at(providers.Catalog[2].Name), at(providers.Catalog[3].Name)
	if first.Y != second.Y || second.Y != third.Y || !(first.X < second.X && second.X < third.X) {
		t.Errorf("the first row is %v, %v, %v", first, second, third)
	}
	if fourth.Y <= first.Y || fourth.X != first.X {
		t.Errorf("the fourth card is at %v, not under the first at %v", fourth, first)
	}
	if custom := at("Custom provider"); custom.X != first.X && custom.X != second.X && custom.X != third.X {
		t.Errorf("the last card is at %v, off the columns", custom)
	}

	mid := settingsTester(a, tabTranslate, 900, 3000)
	waitUntil(t, mid, "the mid page did not load", func() bool { _, ok := mid.Find("Connect OpenAI"); return ok })
	m1, _ := mid.Find("Connect " + providers.Catalog[0].Name)
	m2, _ := mid.Find("Connect " + providers.Catalog[1].Name)
	m3, _ := mid.Find("Connect " + providers.Catalog[2].Name)
	if m1.Y != m2.Y || m3.Y <= m1.Y || m3.X != m1.X {
		t.Errorf("on a mid window the cards are at %v, %v, %v, not two to a row", m1, m2, m3)
	}

	narrow := settingsTester(a, tabTranslate, CompactWidth, 4000)
	waitUntil(t, narrow, "the narrow page did not load", func() bool { _, ok := narrow.Find("Connect OpenAI"); return ok })
	one, _ := narrow.Find("Connect " + providers.Catalog[0].Name)
	two, _ := narrow.Find("Connect " + providers.Catalog[1].Name)
	if two.Y <= one.Y || two.X != one.X {
		t.Errorf("on a narrow window the cards are at %v and %v", one, two)
	}
}

// Every Lobe Icons brand mark is for a provider the catalog has, and every
// catalog provider has one.
func TestBrandIconsAreCatalogProviders(t *testing.T) {
	for id := range brandMarks {
		if !slices.ContainsFunc(providers.Catalog, func(p providers.Preset) bool { return p.ID == id }) {
			t.Errorf("a brand mark for %q, which the catalog does not have", id)
		}
	}
	for _, p := range providers.Catalog {
		if _, ok := brandMarks[p.ID]; !ok {
			t.Errorf("%s has no mark", p.ID)
		}
	}
}

// A prompt changed in its box is saved when Settings closes, or another page
// of it opens, before the box is left.
func TestPromptSavedWhenSettingsIsLeft(t *testing.T) {
	for _, leave := range []string{"close", "another page"} {
		a, _ := newTestApp(t)
		tt := settingsTester(a, tabTranslate, WideWidth, 2400)
		waitUntil(t, tt, "the page did not load", func() bool { return tt.HasText("Prompt templates") })
		a.provider.TranslatePrompt = "Put {source} into {target}: " + leave
		if leave == "close" {
			a.closeSettings()
		} else {
			a.settingsTab = tabGeneral
		}
		tt.Frame()
		waitUntil(t, tt, "the prompt was not saved on "+leave, func() bool {
			return a.Trans.GetSettings().Prompt == "Put {source} into {target}: "+leave
		})
	}
}

// redIn says whether something clearly red is drawn inside a button.
func redIn(tt *ui.Tester, label string) bool {
	r, ok := tt.Find(label)
	if !ok {
		return false
	}
	img := tt.Image()
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			if isRed(cr>>8, cg>>8, cb>>8) {
				return true
			}
		}
	}
	return false
}

// The delete button on Settings draws its icon red when removing an AI provider.
func TestDeleteButtonsAreRed(t *testing.T) {
	a, _ := newTestApp(t)
	if _, err := a.Trans.AI().Save(providers.AI{Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", APIKey: "k", Model: "deepseek-chat"}); err != nil {
		t.Fatal(err)
	}
	a.loadedTrans = false
	page := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, page, "the provider did not load", func() bool { _, ok := page.Find("Remove DeepSeek"); return ok })
	page.Frame()
	if !redIn(page, "Remove DeepSeek") {
		t.Error("removing an AI provider is not red")
	}
}

// isRed tells the danger red (#E54D2E) and its anti-aliased edge from the
// greys and blues around it.
func isRed(r, g, b uint32) bool { return r > 150 && 10*r > 22*g && 10*r > 25*b }

// A model that refused its thinking level is named on its card and in its
// dialog, which say it runs at its default.
func TestRefusedThinkingLevelIsShown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, asked := body["reasoning_effort"]; asked {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"reasoning_effort is not supported"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()
	mine := providers.AI{Name: "Mine", BaseURL: srv.URL + "/v1", APIKey: "k", Model: "plain-model", Thinking: providers.ThinkingLow}
	if _, err := providers.Post(t.Context(), providers.Chat{Client: srv.Client(), URL: srv.URL + "/v1/chat/completions",
		BaseURL: mine.BaseURL, Model: mine.Model, Thinking: mine.Thinking, Body: map[string]any{"model": mine.Model}}); err != nil {
		t.Fatal(err)
	}

	a, _ := newTestApp(t)
	saved, err := a.Trans.AI().Save(mine)
	if err != nil {
		t.Fatal(err)
	}
	warning := "plain-model doesn't take Low thinking, so it runs at its default."
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, tt, "the card does not warn", func() bool { _, ok := tt.Find(warning); return ok })
	a.openProviderForm(saved)
	tt.Frame()
	if !tt.HasText(warning) {
		t.Errorf("the dialog does not warn: %q", tt.Texts())
	}
}

// Live Subtitles' spoken language is the one Settings › Speech & translation
// shows: choosing English on one shows English on the other.
func TestSpokenLanguageIsOneSetting(t *testing.T) {
	a, _ := newTestApp(t)
	a.subtitlesOpen = true
	tt := ui.NewTester(a.view, WideWidth, WideHeight)
	tt.Frame()
	// The select shows its value, Auto; the row's title has the select's name.
	if err := tt.Click("Auto"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("English"); err != nil {
		t.Fatalf("the spoken languages are not options: %v", err)
	}
	tt.Frame()
	if a.defaultLanguage != "en" {
		t.Fatalf("choosing English left the spoken language %q", a.defaultLanguage)
	}
	a.subtitlesOpen = false
	settings := settingsTester(a, tabSpeech, WideWidth, WideHeight)
	waitUntil(t, settings, "Settings › Speech & translation did not load", func() bool { _, ok := settings.Find("Default spoken language"); return ok })
	if !settings.HasText("English") {
		t.Errorf("Settings › Speech & translation does not show English: %q", settings.Texts())
	}
}

// Kimi is one card whose dialog chooses its station: China switches the
// address and the key page, and drops the global station's model list.
func TestProviderDialogChoosesTheRegion(t *testing.T) {
	a, _ := newTestApp(t)
	preset, ok := providers.PresetOf("https://api.moonshot.ai/v1")
	if !ok || len(preset.Regions) != 2 {
		t.Fatalf("Kimi is %+v", preset)
	}
	tt := settingsTester(a, tabTranslate, WideWidth, 2400)
	waitUntil(t, tt, "the page did not load", func() bool { _, ok := tt.Find("Connect Kimi"); return ok })
	if tt.HasText("Kimi (China)") || tt.HasText("SiliconFlow") || tt.HasText("LM Studio") {
		t.Fatalf("a removed card is still offered: %q", tt.Texts())
	}
	a.openPresetForm(preset)
	a.providerModels = []string{"kimi-k3"}
	tt.Frame()
	if !tt.HasText("https://api.moonshot.ai/v1") {
		t.Fatalf("the dialog does not show the global address: %q", tt.Texts())
	}
	if err := tt.Click("China"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.providerForm.BaseURL != "https://api.moonshot.cn/v1" || a.providerModels != nil {
		t.Errorf("China left the address %q and the models %q", a.providerForm.BaseURL, a.providerModels)
	}
	if !tt.HasText("https://api.moonshot.cn/v1") {
		t.Errorf("the dialog does not show the China address: %q", tt.Texts())
	}
}

// Settings › Speech includes collapsible Advanced VAD & decoding controls with
// built-in preset templates and saving/deleting custom presets.
func TestASRAdvancedSettingsAndCustomPresets(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabSpeech, WideWidth, 2400)
	tt.Frame()
	if !tt.HasText("Advanced") || !tt.HasText("VAD & decoding") {
		t.Fatalf("Settings › Speech missing Advanced section: %q", tt.Texts())
	}
	if err := tt.Click("Configure"); err != nil {
		t.Fatalf("no Configure button for Advanced VAD & decoding: %v", err)
	}
	tt.Frame()
	for _, label := range []string{"Preset", "VAD threshold", "Min speech duration", "Silence to finalize", "Max utterance length", "Decoder sensitivity", "Suppress non-speech tokens", "Filter music hallucinations"} {
		if !tt.HasText(label) {
			t.Errorf("Advanced section missing %q", label)
		}
	}
	// Pick built-in "Strong BGM filter" preset.
	if err := tt.Click("ASR preset"); err != nil {
		t.Fatalf("no ASR preset select: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Strong BGM filter"); err != nil {
		t.Fatalf("no Strong BGM filter option: %v", err)
	}
	waitUntil(t, tt, "Strong BGM filter did not persist", func() bool {
		return a.ASR.GetTuning().VADThreshold == 0.78 && a.ASR.GetTuning().PresetID == "anti_bgm"
	})

	// Switch decoder sensitivity to Balanced and save as a custom preset.
	if err := tt.Click("Balanced"); err != nil {
		t.Fatalf("no Balanced sensitivity tab: %v", err)
	}
	waitUntil(t, tt, "sensitivity change did not persist", func() bool {
		return a.ASR.GetTuning().Sensitivity == "balanced"
	})
	a.asrPresetNameInput = "My Anime Preset"
	tt.Frame()
	if err := tt.Click("Save preset"); err != nil {
		t.Fatalf("no Save preset button: %v", err)
	}
	waitUntil(t, tt, "custom preset was not saved", func() bool {
		for _, p := range a.asrTuningPresets {
			if p.Name == "My Anime Preset" && !p.Builtin {
				return true
			}
		}
		return false
	})
	// Custom preset can be deleted via its trash button.
	if err := tt.Click("Delete preset My Anime Preset"); err != nil {
		t.Fatalf("no delete button for custom preset: %v", err)
	}
	waitUntil(t, tt, "custom preset was not deleted", func() bool {
		for _, p := range a.asrTuningPresets {
			if p.Name == "My Anime Preset" {
				return false
			}
		}
		return true
	})
}

// Settings lists About, which shows the app's name, its version (a build run
// from source has none), what it runs on, and each project it is made with,
// with its license and a link.
func TestAboutPage(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, tabGeneral, WideWidth, 1400)
	tt.Frame()
	if err := tt.Click("About"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settingsTab != tabAbout {
		t.Fatalf("About opened tab %d", a.settingsTab)
	}
	want := []string{"Ottr", "Development build", "This computer", "Made with", "CrispASR", "Hugeicons", "Geist Mono", "Lobe Icons", "MIT"}
	for _, text := range want {
		if !tt.HasText(text) {
			t.Errorf("About does not show %q: %q", text, tt.Texts())
		}
	}
	for _, credit := range credits {
		if _, ok := tt.Find(credit.name + " website"); !ok {
			t.Errorf("%s has no link", credit.name)
		}
	}
}
