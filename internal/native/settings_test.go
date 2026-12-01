package native

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/models"
	"ottr/internal/providers"
	"ottr/internal/translate"
)

// Settings offers the design's pages. The Translate page offers
// Index-Translate and no key fields — not Google's, Bing's or Microsoft's —
// and a card for each AI provider of the catalog, then one to add a provider
// by its address; Save stores the prompts.
func TestTranslateSettingsPage(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, 2, WideWidth, 2400)
	tt.Frame()
	for _, section := range []string{"General", "Transcription", "Translate"} {
		if !tt.HasText(section) {
			t.Fatalf("Settings has no %q page: %q", section, tt.Texts())
		}
	}
	waitUntil(t, tt, "the page did not load", func() bool { return tt.HasText("Prompt templates") })
	for _, text := range []string{"Index-Translate", "AI providers", "Summarize with", "Add an AI provider first", "Custom provider"} {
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
	// Summaries and the prompts come first, the translators and the cards
	// after them, and there is no Save.
	summarize, _ := tt.Find("Summarize with")
	prompts, _ := tt.Find("Prompt templates")
	index, _ := tt.Find("Index-Translate")
	cards, _ := tt.Find("Connect OpenAI")
	if !(summarize.Y < prompts.Y && prompts.Y < index.Y && index.Y < cards.Y) {
		t.Errorf("the sections stand at %v, %v, %v, %v", summarize.Y, prompts.Y, index.Y, cards.Y)
	}
	if _, ok := tt.Find("Save"); ok {
		t.Error("the page still has Save")
	}

	// A prompt is saved once its box is left, not while it is typed in.
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	title, ok := tt.Find("Summarize transcript")
	if !ok {
		t.Fatalf("the prompts did not open: %q", tt.Texts())
	}
	tt.ClickAt(title.X+20, title.Y+title.H+40) // in its box, under the title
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
	tt := settingsTester(a, 2, WideWidth, 2400)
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
	tt := settingsTester(a, 2, WideWidth, 2400)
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
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, tt, "the provider was not listed", func() bool { return tt.HasText("Mine") && !a.providerFormOpen })
	host := strings.TrimPrefix(server.URL, "http://")
	if !tt.HasText(host+" · my-model") || !tt.HasText("AI · "+host+" · my-model") {
		t.Errorf("the card and the row do not say where and which model: %q", tt.Texts())
	}
	added, _ := a.Trans.AI().List()
	if len(added) != 1 || added[0].APIKey != "sk-mine" {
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
	if a.providerForm.ID != added[0].ID || !tt.HasText("Edit Mine") {
		t.Fatalf("Configure opened %+v", a.providerForm)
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
		return tt.ChooseMenuItem(path...)
	}
	if err := choose("Model", "Google"); err == nil {
		t.Error("the menu offers Google")
	}
	tt.CloseMenu()
	tt.Frame()
	if err := choose("Model", "Index-Translate"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	waitUntil(t, tt, "the menu did not choose Index-Translate", func() bool { return a.Trans.InUse() == translate.ProviderIndex })
	if err := choose("Model", "Mine"); err != nil {
		t.Fatalf("the menu does not list the AI provider: %v", err)
	}
	waitUntil(t, tt, "the menu did not choose Mine", func() bool { return a.Trans.InUse() == added[0].ID })
	if err := choose("Model", "Add AI provider…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != 2 {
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
	tt := settingsTester(a, 2, WideWidth, 1600)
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
	if tt.HasText("Generate") {
		t.Error("Generate is offered with no AI provider")
	}
	if err := tt.Click("Choose an AI provider"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsTab != 2 {
		t.Errorf("Choose an AI provider opened Settings %v at tab %d", a.settingsOpen, a.settingsTab)
	}
}

// The speaker library lists what the app knows and renames a speaker in place.
func TestSpeakerLibraryPage(t *testing.T) {
	a, _, db := newTestAppDB(t)
	if _, err := db.Exec(`INSERT INTO speaker (id, name, embedding, created_at) VALUES (1, ?, x'00', datetime('now'))`, "Ana Ruiz"); err != nil {
		t.Fatal(err)
	}
	a.speakerLib = []asr.Speaker{{
		ID: 1, Name: "Ana Ruiz", Recordings: 2, DurationMs: 41 * 60000,
		LastHeard: "2026-11-05T13:55:00Z",
	}}
	a.loadedSpeakers = true
	tt := settingsTester(a, 3, WideWidth, 1100)
	tt.Frame()
	if tt.HasText("Voices are matched on this computer.") {
		t.Error("the speaker page still says how voices are matched")
	}
	for _, text := range []string{"Speakers", "Ana Ruiz", "2 recordings · 41m · last heard Nov 5"} {
		if !tt.HasText(text) {
			t.Fatalf("the speaker page does not show %q: %q", text, tt.Texts())
		}
	}

	if err := tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.speakerEditText = "Ana R."
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for a.speakerLib[0].Name != "Ana R." {
		tt.Frame()
		if time.Now().After(deadline) {
			t.Fatalf("the renamed speaker is %q", a.speakerLib[0].Name)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if saved, err := a.ASR.Speakers(); err != nil || len(saved) != 1 || saved[0].Name != "Ana R." {
		t.Errorf("the library saved %+v, %v", saved, err)
	}
}

// settingsTester draws the main window with one Settings section open.
func settingsTester(a *App, tab, width, height int) *ui.Tester {
	a.settingsOpen, a.settingsTab = true, tab
	return ui.NewTester(a.view, width, height)
}

// With nothing installed, the transcription page says what to do and offers
// every supported model to download.
func TestTranscriptionPageWithoutAModel(t *testing.T) {
	a, _ := newTestApp(t)
	a.settingsOpen, a.settingsTab = true, 1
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
}

// Settings has no way back in its sidebar: Close, at the right of its
// toolbar, leaves it.
func TestSettingsClosesFromTheTopRight(t *testing.T) {
	a, _ := newTestApp(t)
	tt := settingsTester(a, 0, WideWidth, WideHeight)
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
	tt := settingsTester(a, 0, WideWidth, WideHeight)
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
	tt := settingsTester(a, 2, WideWidth, 2400)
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

	mid := settingsTester(a, 2, 900, 3000)
	waitUntil(t, mid, "the mid page did not load", func() bool { _, ok := mid.Find("Connect OpenAI"); return ok })
	m1, _ := mid.Find("Connect " + providers.Catalog[0].Name)
	m2, _ := mid.Find("Connect " + providers.Catalog[1].Name)
	m3, _ := mid.Find("Connect " + providers.Catalog[2].Name)
	if m1.Y != m2.Y || m3.Y <= m1.Y || m3.X != m1.X {
		t.Errorf("on a mid window the cards are at %v, %v, %v, not two to a row", m1, m2, m3)
	}

	narrow := settingsTester(a, 2, CompactWidth, 4000)
	waitUntil(t, narrow, "the narrow page did not load", func() bool { _, ok := narrow.Find("Connect OpenAI"); return ok })
	one, _ := narrow.Find("Connect " + providers.Catalog[0].Name)
	two, _ := narrow.Find("Connect " + providers.Catalog[1].Name)
	if two.Y <= one.Y || two.X != one.X {
		t.Errorf("on a narrow window the cards are at %v and %v", one, two)
	}
}

// Every Simple Icons mark is for a provider the catalog has.
func TestBrandIconsAreCatalogProviders(t *testing.T) {
	for id := range brandIcons {
		if !slices.ContainsFunc(providers.Catalog, func(p providers.Preset) bool { return p.ID == id }) {
			t.Errorf("a mark for %q, which the catalog does not have", id)
		}
	}
	for _, id := range []string{"xiaomi", "opencode-go", "openrouter"} {
		if brandIcons[id] == nil {
			t.Errorf("%s has no mark", id)
		}
	}
}

// A prompt changed in its box is saved when Settings closes, or another page
// of it opens, before the box is left.
func TestPromptSavedWhenSettingsIsLeft(t *testing.T) {
	for _, leave := range []string{"close", "another page"} {
		a, _ := newTestApp(t)
		tt := settingsTester(a, 2, WideWidth, 2400)
		waitUntil(t, tt, "the page did not load", func() bool { return tt.HasText("Prompt templates") })
		a.provider.TranslatePrompt = "Put {source} into {target}: " + leave
		if leave == "close" {
			a.closeSettings()
		} else {
			a.settingsTab = 0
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
			if rd, gn, bl := cr>>8, cg>>8, cb>>8; rd > 150 && rd > 3*gn && rd > 3*bl {
				return true
			}
		}
	}
	return false
}

// The delete buttons of the pages draw their icon red: forgetting a speaker
// and removing an AI provider.
func TestDeleteButtonsAreRed(t *testing.T) {
	a, _, db := newTestAppDB(t)
	if _, err := db.Exec(`INSERT INTO speaker (id, name, embedding, created_at) VALUES (1, 'Ana Ruiz', x'00', datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	speakers := settingsTester(a, 3, WideWidth, WideHeight)
	waitUntil(t, speakers, "the speakers did not load", func() bool { return speakers.HasText("Ana Ruiz") })
	speakers.Frame()
	if !redIn(speakers, "Remove") {
		t.Error("forgetting a speaker is not red")
	}

	if _, err := a.Trans.AI().Save(providers.AI{Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", APIKey: "k", Model: "deepseek-chat"}); err != nil {
		t.Fatal(err)
	}
	a.loadedTrans = false
	page := settingsTester(a, 2, WideWidth, 2400)
	waitUntil(t, page, "the provider did not load", func() bool { _, ok := page.Find("Remove DeepSeek"); return ok })
	page.Frame()
	if !redIn(page, "Remove DeepSeek") {
		t.Error("removing an AI provider is not red")
	}
}
