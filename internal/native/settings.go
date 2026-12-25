package native

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/models"
	"ottr/internal/native/kit"
	"ottr/internal/native/kit/effort"
	"ottr/internal/providers"
	"ottr/internal/settings"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

// openSettings shows the Settings section in this window.
func (a *App) openSettings() {
	a.leaveVoiceMode()
	a.settingsOpen = true
}

// themeBackground is the window background of the look chosen: the shell
// (kit.Palette.Shell), which the frame paints first.
func themeBackground() string {
	if mygo.Theme.IsDark() {
		return "#000000"
	}
	return "#F6F6F6"
}

// The pages of Settings, by settingsTab: General, Speech, TTS, Translation,
// Performance & logs and About.
const (
	tabGeneral = iota
	tabSpeech
	tabTTS
	tabTranslate
	tabLogs
	tabAbout
)

// settingsSections are the pages Settings offers, in the order they are shown,
// with the line under each page's title.
var settingsSections = []struct {
	label, detail string
}{
	{"General", "The window redraws at once, and remembers the choice."},
	{"Speech", "Speech is recognized on this computer, with the model chosen here."},
	{"TTS", "Manage voice providers and preview speech for Practice and Virtual Mic."},
	{"Translation & summary", "Translate locally with llama-server, or connect an online or AI provider for translation and summaries."},
	{"Performance & logs", "Top-bar resource monitor, daily logs, errors and issue reporting."},
	{"About", "The app, its version, and what it is made with."},
}

// closeSettings shows the library again.
func (a *App) closeSettings() {
	a.flushPrompts()
	a.stopVoiceTest()
	a.settingsOpen = false
}

// settingsPage is Settings, macOS System Settings style: the sections in a
// list on the left, and the section chosen beside it — its title, what it is
// for, then its groups — on the grouped ground.
func (a *App) settingsPage(t *ui.Theme) {
	p := pal(t)
	if a.settingsTab != tabTranslate {
		a.flushPrompts() // the Translation page was left with a prompt changed
	}
	if a.settingsTab != tabTTS {
		a.stopVoiceTest()
	}
	section := settingsSections[a.settingsTab]
	width, _ := winSize()
	narrow := layoutOf(width) == "narrow"
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Grouped)).Children(func() {
		a.toolbar(t, func() {
			toolbarTitle(t, a.tr(section.label))
		}, func() {
			kit.IconButton(t, iconCloseCircle, a.tr("Close"), a.closeSettings)
		})
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			kit.ScrollView("settings/1").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				// The page starts where the title does, not centred under it;
				// its right edge is the Close icon's, not the button's.
				ui.Row().Style(s.Width(s.Fill), s.Padding(docPanelTop, toolbarRightIcon(), 32, a.titleInset())).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(980), s.Gap(18)).Children(func() {
						if narrow {
							a.settingsSectionSelect(t)
						}
						switch a.settingsTab {
						case tabSpeech:
							a.transcriptionSettings(t)
						case tabTTS:
							a.ttsSettings(t)
						case tabTranslate:
							a.providerSettings(t)
						case tabLogs:
							a.logsSettings(t)
						case tabAbout:
							a.aboutSettings(t)
						default:
							a.appearanceSettings(t)
						}
					})
				})
			})
		})
	})
}

// --------------------------------------------------------------- appearance

// appearanceSettings picks the language, the look and the font.
func (a *App) appearanceSettings(t *ui.Theme) {
	p := pal(t)
	kit.Group(t, func() {
		langLabel := a.tr("Language")
		if a.language == "zh" {
			langLabel = a.tr("Interface language")
		}
		kit.GroupRow(t, true, langLabel, "", func() {
			language := "English"
			if a.language == "zh" {
				language = "中文（中国）"
			}
			kit.Select(t, &language, []kit.SelectOption[string]{
				{Value: "English", Label: "English"},
				{Value: "中文（中国）", Label: "中文（中国）"},
			}, kit.SelectStyle{Name: langLabel, Width: 220}, func(choice string) {
				locale := "en"
				if choice == "中文（中国）" {
					locale = "zh"
				}
				if locale != a.language && !(locale == "en" && a.language == "") {
					a.setInterfaceLanguage(locale)
				}
			})
		})
	})
	kit.Group(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16, 16, 16), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(a.tr("Theme")).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				for _, choice := range []struct{ source, label string }{
					{"system", a.tr("System")},
					{"light", a.tr("Light")},
					{"dark", a.tr("Dark")},
				} {
					a.themeCard(t, choice.source, choice.label)
				}
			})
		})
	})
	a.storageGroup(t)
}

func (a *App) setPerfMonitor(on bool) {
	a.perfMonitor = on
	if !on {
		a.logEvent("perf", "monitor stopped")
		a.perfCPU, a.perfMem, a.perfAt, a.perfPrevCPU = 0, 0, time.Time{}, nil
		a.perfASRCPU, a.perfASRMem, a.perfASRProcs = 0, 0, 0
		a.perfLlamaCPU, a.perfLlamaMem, a.perfLlamaProcs = 0, 0, 0
		a.perfLoggedAt, a.perfLoggedCPU, a.perfLoggedMem, a.perfLoggedProcs, a.perfLoggedLlamaProcs = time.Time{}, 0, 0, 0, 0
	} else {
		a.perfLoggedAt = time.Time{}
		a.samplePerfNow()
	}
	if a.Prefs != nil {
		val := "off"
		if on {
			val = "on"
		}
		go a.Prefs.Set(settings.PerfMonitor, val)
	}
}

// themeCard is one look to pick, drawn as a small window in it.
func (a *App) themeCard(t *ui.Theme, source, label string) {
	p := pal(t)
	chosen := a.themeSource() == source
	card := ui.ButtonBase().Key(source).Label(label).Role(ui.RoleRadio).Checked(chosen).Style(s.Grow(1), s.Width(0), s.Padding(10), s.Gap(10), s.Radius(kit.RadiusCard), s.Cursor(s.CursorPointer), s.Background(p.Window))
	if chosen {
		card.Style(s.BorderWidth(1), s.BorderColor(p.Accent), s.Shadow(s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 2, Color: p.Accent, Inset: true}))
	} else {
		card.Style(s.BorderWidth(1), s.BorderColor(p.Separator2))
		card.Style(s.Hover(s.Background(p.Grouped)))
	}
	card.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(76), s.Radius(kit.RadiusControl), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(p.Separator)).Children(func() {
				switch source {
				case "system":
					themeMock(false)
					themeMock(true)
				case "dark":
					themeMock(true)
				default:
					themeMock(false)
				}
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				radio(t, chosen)
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label))
			})
		})
	})
	card.OnClick(func() {
		defer kit.Changed()
		if !chosen {
			a.setTheme(source)
		}
	})
}

// themeMock draws a miniature window — a sidebar, an amber line and two grey
// ones — in the colours of one look.
func themeMock(dark bool) {
	q := kit.P(&ui.Theme{Dark: dark})
	ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Stretch), s.Background(q.Window)).Children(func() {
		ui.Box().Style(s.Width(22), s.NoShrink(true), s.Height(s.Fill), s.Background(q.Sidebar), s.BorderColor(q.Separator), s.BorderWidth(0, 1, 0, 0))
		ui.Column().Style(s.Grow(1), s.Padding(10, 8), s.Gap(5), s.Align(s.Start)).Children(func() {
			ui.Box().Style(s.Height(4), s.Width(30), s.Radius(2), s.Background(q.Accent))
			ui.Box().Style(s.Height(3), s.Width(46), s.Radius(2), s.Background(q.Separator2))
			ui.Box().Style(s.Height(3), s.Width(34), s.Radius(2), s.Background(q.Separator2))
		})
	})
}

// themeSource is the look chosen: dark, the designed one, when nothing was.
func (a *App) themeSource() string {
	if a.theme == "" {
		return "dark"
	}
	return a.theme
}

// setTheme picks a look, applies it at once and remembers it.
func (a *App) setTheme(source string) {
	a.theme = source
	if a.win != nil {
		mygo.Theme.SetSource(mygo.ThemeSource(source))
		a.win.SetBackgroundColor(themeBackground())
	}
	if a.Prefs != nil {
		prefs := a.Prefs
		go prefs.Set(settings.Theme, source)
	}
}

func (a *App) setInterfaceLanguage(language string) {
	a.language = language
	if a.Prefs != nil {
		prefs := a.Prefs
		go prefs.Set(settings.Language, language)
	}
}

// settingRow is one setting: what it is, what it does, and its control on the
// right.
func (a *App) settingRow(t *ui.Theme, title, detail string, control func()) {
	kit.SettingRow(t, a.tr(title), a.tr(detail), control)
}

// ------------------------------------------------------------ transcription

func (a *App) transcriptionSettings(t *ui.Theme) {
	p := pal(t)
	if a.MM == nil {
		ui.Text(a.tr("No model manager is configured.")).Style(s.FontSize(13), s.TextColor(p.Label3))
		return
	}
	if !a.modelLoaded {
		a.loadModels()
	}
	if a.modelLoaded && !a.modelLoading && a.modelInUse == "" {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(10), s.Align(s.Start), s.Radius(kit.RadiusCard), s.BorderWidth(1), s.BorderColor(p.AccentLine), s.Background(p.AccentSoft)).Children(func() {
			ui.Icon(iconDownload).Style(s.FontSize(16), s.TextColor(p.AccentInk), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(a.tr("No speech recognition model yet")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.Label))
				ui.Text(a.tr("Download one below to transcribe on this computer.")).Style(s.FontSize(13), s.TextColor(p.Label2))
			})
		})
	}
	kit.Group(t, func() {
		kit.GroupRow(t, true, a.tr("Spoken language"), a.tr("Auto reads the script of the recognized text."), func() {
			names, codes := a.langChoices()
			lang := a.langLabel(a.defaultLanguage)
			options := make([]kit.SelectOption[string], len(names))
			for i, name := range names {
				options[i] = kit.SelectOption[string]{Value: name, Label: name}
			}
			kit.Select(t, &lang, options, kit.SelectStyle{Name: a.tr("Default spoken language"), Width: 180}, func(choice string) {
				for i, name := range names {
					if name == choice && codes[i] != a.defaultLanguage {
						a.setDefaultLanguage(codes[i], nil)
					}
				}
			})
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		kit.Label(t, a.tr("Speech recognition model"))
		kit.Group(t, func() {
			if a.modelLoading {
				ui.Row().Style(s.Padding(14, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
					spinner(t, a.tr("Looking for models"), 14)
					ui.Text(a.tr("Looking for models…")).Style(s.FontSize(13), s.TextColor(p.Label3))
				})
			}
			for i, offer := range a.modelList {
				a.modelRow(t, offer, i == 0 && !a.modelLoading)
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(10), s.Align(s.Center), s.Background(p.Grouped), s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Icon(iconFolderOpen).Style(s.FontSize(16), s.TextColor(p.Label2))
				mono(ui.Text(displayPath(a.MM.ModelsDir()))).Style(s.FontSize(12), s.TextColor(p.Label2), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).
					Tooltip(a.MM.ModelsDir())
				kit.Button(t, kit.Ghost, nil, a.tr("Open folder"), false).
					Tooltip(a.tr("Open the folder models are installed in")).OnClick(func() {
					defer kit.Changed()

					mygo.Shell.OpenPath(a.MM.ModelsDir())
				})
				kit.Button(t, kit.Secondary, iconRefresh, a.tr("Rescan"), false).
					Tooltip(a.tr("Look for models again")).OnClick(func() {
					defer kit.Changed()

					a.loadModels()
				})
				change := kit.Button(t, kit.Secondary, nil, a.tr("Change"), false).Label(a.tr("Change the models folder"))
				switch {
				case a.modelDLID != "":
					change.Disabled(true).Tooltip(a.tr("Wait for the download to finish."))
				case a.storageBusy != "":
					change.Disabled(true).Tooltip(a.tr("Another folder is moving."))
				default:
					change.Tooltip(a.tr("Downloaded models move with the folder."))
				}
				if kit.Clicked(change, "settings-change-341") && a.modelDLID == "" && a.storageBusy == "" {
					a.pickFolder(a.tr("Choose the models folder"), a.MM.ModelsDir(), a.moveModels)
				}
			})
			if a.storageBusy == "models" {
				a.storageProgressRow(t)
			}
		})
	})
	a.asrAdvancedSettings(t)
}

// modelRow is one supported model: In use, Use this model, Download, how far
// its download has come, or what the last attempt failed with.
func (a *App) modelRow(t *ui.Theme, offer models.Offer, first bool) {
	p := pal(t)
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(58), s.Padding(10, 16), s.Gap(14), s.Align(s.Center))
	if !first {
		row.Style(s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0))
	}
	detail := a.modelDetail(offer)
	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(a.tr(offer.Name)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true))
			ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true)).Tooltip(detail)
		})
		switch {
		case offer.Installed && a.modelDelete == offer.ID:
			// Deleting a downloaded model asks first, in its row.
			ui.Text(a.tr("Delete this model?")).Style(s.FontSize(13), s.TextColor(p.Label2))
			kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(func() {
				defer kit.Changed()

				a.modelDelete = ""
			})
			kit.Button(t, kit.Danger, nil, a.tr("Delete"), false).Label(a.trf("Delete %s", offer.Name)).OnClick(func() {
				defer kit.Changed()

				a.deleteModel(offer)
			})
		case offer.Installed && offer.Path == a.modelInUse:
			ui.Row().Style(s.Height(22), s.Padding(0, 8), s.Gap(4), s.Radius(9999), s.Align(s.Center), s.Background(p.GreenSoft)).Children(func() {
				ui.Icon(iconCheck).Style(s.FontSize(14), s.TextColor(p.Green))
				ui.Text(a.tr("In use")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.Green))
			})
			a.modelDeleteButton(t, offer)
		case offer.Installed:
			kit.Button(t, kit.Secondary, nil, a.tr("Use"), false).Label(a.trf("Use %s", a.tr(offer.Name))).OnClick(func() {
				defer kit.Changed()

				a.useModel(offer)
			})
			a.modelDeleteButton(t, offer)
		case a.modelDLID == offer.ID:
			meter(t, float32(a.modelDLProgress), 150)
			ui.Text(a.trf("%d%%", int(a.modelDLProgress*100))).Style(s.FontFeatures("tnum"), s.FontSize(12), s.TextColor(p.Label2), s.Width(36), s.TextAlign(s.End))
		case a.modelDLErrID == offer.ID:
			kit.Chip(t, kit.ChipBad, a.tr("Download failed")).Tooltip(a.modelDLErr)
			kit.Button(t, kit.Secondary, nil, a.tr("Try again"), false).OnClick(func() {
				defer kit.Changed()

				a.downloadModel(offer)
			})
		default:
			button := kit.Button(t, kit.Secondary, iconDownload, a.tr("Download"), false)
			button.Disabled(a.modelDLID != "")
			button.OnClick(func() {
				defer kit.Changed()
				if a.modelDLID == "" {
					a.downloadModel(offer)
				}
			})
		}
	})
}

// modelDetail is the line under a model's name: what it hears, how big it is,
// and what a running download has fetched so far.
func (a *App) modelDetail(offer models.Offer) string {
	size := offer.SizeBytes
	if !offer.Installed {
		size = offer.DownloadSize
	}
	parts := []string{a.tr(offer.Detail), fmtSize(size)}
	if a.modelDLID == offer.ID {
		if a.modelDLProgress >= models.InstallUnpacksAt {
			parts[1] = a.tr("Unpacking…")
		} else {
			parts[1] = a.trf("Downloading %s of %s", fmtSize(int64(a.modelDLProgress*float64(size))), fmtSize(size))
		}
	}
	if a.modelDLErrID == offer.ID && a.modelDLErr != "" {
		parts = append(parts, a.modelDLErr)
	}
	return strings.Join(parts, " · ")
}

// guideToModels shows the first-run page when nothing can transcribe yet: on a
// launch without a model, downloading one is the one thing the window can ask
// for. "Later" is remembered for the session, so the page does not come back.
func (a *App) guideToModels() {
	if a.MM == nil {
		return
	}
	go func() {
		if mdl, _ := a.MM.FindASRModel(); mdl != nil {
			return
		}
		a.queueVisualUpdate(func() {
			if !a.onboardLater {
				a.onboarding = true
			}
		})
	}()
}

// loadModels reads the models Ottr supports and which one it would use.
func (a *App) loadModels() {
	a.modelLoaded, a.modelLoading = true, true
	if a.MM == nil {
		return
	}
	go func() {
		list := a.MM.Available()
		mdl, _ := a.MM.FindASRModel() // nil when none is usable
		inUse := ""
		if mdl != nil {
			inUse = mdl.Dir
		}
		a.update(func() {
			a.modelList, a.modelInUse, a.modelLoading = list, inUse, false
		})
	}()
}

// downloadModel fetches one model in the background, showing how far it has
// come and using it when it is the first one installed.
func (a *App) downloadModel(offer models.Offer) {
	if a.MM == nil || a.modelDLID != "" {
		return
	}
	mm, id := a.MM, offer.ID
	inUse := a.modelInUse
	a.modelDLID, a.modelDLProgress, a.modelDLErrID, a.modelDLErr = id, 0, "", ""
	go func() {
		last := -1
		err := mm.Download(context.Background(), id, func(p float64) {
			if pct := int(p * 100); pct != last {
				last = pct
				a.update(func() { a.modelDLProgress = p })
			}
		})
		if err == nil && inUse == "" {
			_ = mm.Select(filepath.Join(mm.ModelsDir(), id))
		}
		a.update(func() {
			a.modelDLID = ""
			if err != nil {
				a.modelDLErrID, a.modelDLErr = id, err.Error()
				a.logEvent("error", fmt.Sprintf("model %s: %v", id, err))
			}
			a.details.loaded = false // the download may be the model chosen now
			a.loadModels()
		})
	}()
}

// useModel makes transcription use this model from now on.
func (a *App) useModel(offer models.Offer) {
	if a.MM == nil {
		return
	}
	go func() {
		err := a.MM.Select(offer.Path)
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.modelLoaded = false // read the list again with the choice applied
			// The model named in "Transcribing with" and the details card is
			// read once; read it again, or it names the model chosen before.
			a.details.loaded = false
			if a.subtitling {
				a.restartSubtitles()
			}
		})
	}()
}

func fmtSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	size, exp := float64(bytes), 0
	for size >= unit && exp < 3 {
		size /= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", size, "KMGT"[exp-1])
}

// ---------------------------------------------------------------- provider

// providerSettings is the two prompts the AI providers start from, saved
// when they change (flushPrompts). The translator, the AI providers and the
// one summaries use are saved as they are chosen.
type providerSettings struct {
	TranslatePrompt, SummaryPrompt string
}

// brandMarks are the providers' marks from Lobe Icons (icons.lobehub.com),
// by catalog ID.
var brandMarks = map[string]brandMark{
	"openai":      lobeMono("openai"),
	"google":      lobeColor("gemini-color"),
	"deepseek":    lobeColor("deepseek-color"),
	"openrouter":  lobeMono("openrouter"),
	"opencode-go": lobeMono("opencode"),
	"moonshot":    lobeMono("kimi"),
	"zhipu":       lobeColor("zhipu-color"),
	"qwen":        lobeColor("qwen-color"),
	"xiaomi":      lobeMono("xiaomimimo"),
	"xai":         lobeMono("xai"),
	"mistral":     lobeColor("mistral-color"),
	"groq":        lobeMono("groq"),
	"ollama":      lobeMono("ollama"),
}

// providerSettings is the Translate page: the AI provider summaries use and
// the prompts only the AI providers take; the translator — Index-Translate or
// an AI provider; and the AI providers, a card each, which translate and
// summarize. Nothing waits for a Save: a prompt is saved once its box is
// left.
func (a *App) providerSettings(t *ui.Theme) {
	p := pal(t)
	if a.Trans == nil || a.Sum == nil {
		ui.Text(a.tr("No AI provider is configured.")).Style(s.FontSize(13), s.TextColor(p.Label3))
		return
	}
	if !a.loadedTrans {
		a.loadTransSettings()
	}
	if !a.loadedProvider {
		a.loadProvider()
	}
	if !a.loadedProvider || a.transSettingsLoading {
		ui.Text(a.tr("Loading…")).Style(s.FontSize(13), s.TextColor(p.Label3))
		return
	}
	section := func(title string, body func()) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			kit.Label(t, a.tr(title))
			body()
		})
	}
	section("Translation", func() { a.translatorList(t) })
	section("Local AI models (Qwen)", func() { a.localAIModels(t) })
	section("Pure translation models (local)", func() { a.localTranslationModels(t) })
	section("AI providers", func() { a.aiProviderCards(t) })
	section("Summaries", func() {
		kit.Group(t, func() {
			kit.GroupRow(t, true, a.tr("Summarize with"), a.tr("Summaries run with an AI provider or a local Qwen model."),
				func() { a.summaryProviderSelect(t) })
			kit.GroupRow(t, false, a.tr("Summary language"), a.tr("Source language follows the transcript's language."),
				func() { a.summaryLanguageSelect(t) })
			kit.GroupRow(t, false, a.tr("Translate + summarize imports"),
				a.tr("Imported files are translated into the tab's language and summarized too, as one job. Off by default: it spends the provider's quota."),
				func() {
					kit.ToggleSwitch(t, a.importChain, a.tr("Translate and summarize imports"), func(on bool) {
						a.importChain = on
					})
				})
		})
	})
	section("AI translation", func() {
		kit.Group(t, func() {
			correct := a.transCfg.CorrectSource
			kit.GroupRow(t, true, a.tr("Correct speech recognition errors"),
				a.tr("AI and local Qwen providers fix obvious transcription mistakes before translating, and the corrected line replaces the original in live captions. Index-Translate and dedicated translation models are unaffected."), func() {
					kit.ToggleSwitch(t, correct, a.tr("Correct speech recognition errors"), a.setCorrectSource)
				})
			kit.GroupDivider(t, 0)
			screenOCR := a.transCfg.ScreenOCR || a.ocrWarn
			kit.GroupRow(t, false, a.tr("Use on-screen OCR context"),
				a.tr("Recognize text visible on screen locally and send it to AI providers and local Qwen as context. A warning asks before OCR starts; with a cloud AI provider that text leaves this computer."), func() {
					// This switch opens a confirmation instead of writing
					// a bound value back through kit.Switch's pending
					// report: that extra remake made a switch click followed
					// by Cancel look like a rebuilding loop to the UI.
					sw := kit.SwitchOf(t, ui.NewSignal(screenOCR), a.tr("Use on-screen OCR context"))
					sw.OnClick(func() {
						if a.transCfg.ScreenOCR || a.ocrWarn {
							a.setScreenOCR(false)
						} else {
							a.ocrWarn = true
						}
						kit.Changed()
					})
				})
		})
	})
	editing := false // a prompt's box has the focus
	section("AI prompts", func() {
		kit.Group(t, func() {
			kit.GroupRow(t, true, a.tr("Prompt templates"),
				a.tr("Cloud AI providers and local Qwen models use them; Index-Translate and pure translation models translate without a prompt."), func() {
					label := a.tr("Edit")
					if a.promptsOpen {
						label = a.tr("Done")
					}
					kit.Button(t, kit.Secondary, nil, label, false).OnClick(func() {
						defer kit.Changed()

						a.promptsOpen = !a.promptsOpen
					})
				})
			if a.promptsOpen {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(12)).Children(func() {
					editing = a.promptCard(t, "Translate subtitles", &a.provider.TranslatePrompt,
						translate.DefaultPrompt, "{source} · {target}") || editing
					editing = a.promptCard(t, "Summarize transcript", &a.provider.SummaryPrompt,
						summary.DefaultPrompt, "{transcript} · {language}") || editing
				})
			}
		})
	})
	if !editing {
		a.flushPrompts()
	}
}

// fieldRow is a label and a field, as one row of a group.
func (a *App) fieldRow(t *ui.Theme, first bool, label string, field func()) {
	p := pal(t)
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(12), s.Align(s.Center))
	if !first {
		row.Style(s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0))
	}
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.Width(120), s.NoShrink(true))
		field()
	})
}

// promptCard is one editable instruction, with the way back to the built-in
// text and the variables it fills in; it says whether its box has the focus.
func (a *App) promptCard(t *ui.Theme, title string, value *string, fallback, variables string) bool {
	p := pal(t)
	focused := false
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(a.tr(title)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.Grow(1))
			kit.Button(t, kit.Ghost, nil, a.tr("Reset to default"), false).OnClick(func() {
				defer kit.Changed()

				*value = fallback
			})
		})
		area := ui.TextArea(kit.Bound(value, nil)).Style(s.Height(72)).Label(a.tr(title)).OnFocus(func(bool) { kit.Changed() })
		kit.KeepFocus(area, "prompt:"+title)
		mono(area).Style(s.FontSize(12))
		focused = ui.Untrack(area.Focused)
		mono(ui.Text(a.trf("Variables: %s", variables))).Style(s.FontSize(11), s.TextColor(p.Label3))
	})
	return focused
}

// loadTransSettings reads the translator, the AI providers and the one
// summaries use; loadedTrans set false again reads them anew.
func (a *App) loadTransSettings() {
	a.loadedTrans, a.transSettingsLoading = true, true
	if a.Trans == nil {
		a.transSettingsLoading = false
		return
	}
	go func() {
		cfg := a.Trans.GetSettings()
		list, err := a.Trans.AI().List()
		var sum summary.Settings
		if a.Sum != nil {
			sum = a.Sum.GetSettings()
		}
		// Warm the model lists for the Translation menu in the background so
		// its provider submenus have real model names when opened.
		for _, p := range list {
			if strings.TrimSpace(p.BaseURL) != "" {
				a.providerMenuModelList(p)
			}
		}
		a.update(func() {
			if err != nil {
				a.setError(err)
			}
			a.transCfg, a.aiList, a.sumCfg = cfg, list, sum
			a.transSettingsLoading = false
		})
	}()
}

// loadProvider reads the two prompts into the page's fields.
func (a *App) loadProvider() {
	a.loadedProvider = true
	go func() {
		tr, sum := a.Trans.GetSettings(), a.Sum.GetSettings()
		p := providerSettings{TranslatePrompt: tr.Prompt, SummaryPrompt: sum.Prompt}
		a.update(func() {
			if a.provider == a.providerSaved { // a prompt changed meanwhile is kept, to be saved
				a.provider = p
			}
			a.providerSaved = p
		})
	}()
}

// flushPrompts saves the prompts when they differ from what was read or last
// saved: once a prompt's box is left, on Reset to default, and when the page
// or Settings is left with one changed.
func (a *App) flushPrompts() {
	if a.loadedProvider && a.Trans != nil && a.Sum != nil && a.provider != a.providerSaved {
		a.saveProvider()
	}
}

// setCorrectSource turns AI source proofreading on or off and saves it.
func (a *App) setCorrectSource(on bool) {
	a.transCfg.CorrectSource = on
	if a.Trans == nil {
		return
	}
	go func() {
		cfg, err := a.Trans.SetCorrectSource(on)
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() {
			a.transCfg = cfg
			if a.liveTranslate && (a.recording || a.subtitling) {
				a.restartLiveTranslation()
			}
		})
	}()
}

// setScreenOCR turns local on-screen OCR context on or off and saves it.
func (a *App) setScreenOCR(on bool) {
	a.transCfg.ScreenOCR = on
	if a.Trans == nil {
		return
	}
	go func() {
		cfg, err := a.Trans.SetScreenOCR(on)
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() {
			a.transCfg = cfg
			if on {
				if a.recording && !a.audioRecording {
					a.startLiveOCR()
				}
			} else {
				a.stopLiveOCR()
			}
		})
	}()
}

// saveProvider stores the two prompts.
func (a *App) saveProvider() {
	p := a.provider
	a.providerSaved = p
	go func() {
		_, err := a.Trans.SetPrompt(p.TranslatePrompt)
		if err == nil {
			_, err = a.Sum.SetPrompt(p.SummaryPrompt)
		}
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.loadedTrans = false
		})
	}()
}

// translator is one translator to choose: Index-Translate or an AI provider.
type translator struct {
	id, name, detail string
	ai               bool
}

// translators are the translators to choose from, in the order the page and
// the Translation dropdown list them: Local when a local model is installed,
// Index-Translate, then the AI providers.
func (a *App) translators() []translator {
	var list []translator
	if offer, ok := a.activeLocalTransModel(); ok {
		list = append(list, translator{
			id:     translate.ProviderLocal,
			name:   a.tr("Local"),
			detail: a.trf("On-device · %s", offer.Name),
		})
	}
	list = append(list, translator{id: translate.ProviderIndex, name: "Index-Translate", detail: a.tr("Free · the default")})
	for _, p := range a.aiList {
		list = append(list, translator{id: p.ID, name: p.Name, detail: a.trf("AI · %s", providers.HostOf(p.BaseURL)+" · "+p.Model), ai: true})
	}
	return list
}

func (a *App) loadLocalTransModels() {
	a.localTransLoaded = true
	if a.Trans == nil {
		return
	}
	a.localTransModels = a.Trans.LocalModels()
}

func (a *App) activeLocalTransModel() (translate.LocalModelOffer, bool) {
	if !a.localTransLoaded && a.Trans != nil {
		a.loadLocalTransModels()
	}
	if a.transCfg.LocalModel != "" {
		for _, o := range a.localTransModels {
			if o.Installed && o.ID == a.transCfg.LocalModel {
				return o, true
			}
		}
	}
	for _, o := range a.localTransModels {
		if o.Installed {
			return o, true
		}
	}
	return translate.LocalModelOffer{}, false
}

// activeLocalLLM is the installed local Qwen LLM summaries use: the one chosen
// for translation when it is a Qwen LLM, else the first installed Qwen LLM.
// Pure translation models are never returned.
func (a *App) activeLocalLLM() (translate.LocalModelOffer, bool) {
	if !a.localTransLoaded && a.Trans != nil {
		a.loadLocalTransModels()
	}
	if a.transCfg.LocalModel != "" {
		for _, o := range a.localTransModels {
			if o.Installed && o.LLM && o.ID == a.transCfg.LocalModel {
				return o, true
			}
		}
	}
	for _, o := range a.localTransModels {
		if o.Installed && o.LLM {
			return o, true
		}
	}
	return translate.LocalModelOffer{}, false
}

// summaryLocalLLM is the installed local Qwen LLM a local summary would use:
// the summary's chosen local model, or the active/first installed Qwen LLM.
func (a *App) summaryLocalLLM() (translate.LocalModelOffer, bool) {
	if !a.localTransLoaded && a.Trans != nil {
		a.loadLocalTransModels()
	}
	if a.sumCfg.LocalModel != "" {
		for _, o := range a.localTransModels {
			if o.Installed && o.LLM && o.ID == a.sumCfg.LocalModel {
				return o, true
			}
		}
		return translate.LocalModelOffer{}, false
	}
	return a.activeLocalLLM()
}

func (a *App) localAIModels(t *ui.Theme) {
	a.localModels(t, true, false)
}

func (a *App) localTranslationModels(t *ui.Theme) {
	a.localModels(t, false, true)
}

// localModels lists local models of one kind: the Qwen AI models that also
// proofread and summarize, or the pure translation models for existing
// customers. They stay separate so it is clear which can summarize.
func (a *App) localModels(t *ui.Theme, llm, footer bool) {
	p := pal(t)
	if !a.localTransLoaded {
		a.loadLocalTransModels()
	}
	active, hasActive := a.activeLocalTransModel()
	var offers []translate.LocalModelOffer
	for _, offer := range a.localTransModels {
		if offer.LLM == llm {
			offers = append(offers, offer)
		}
	}
	kit.Group(t, func() {
		for i, offer := range offers {
			a.localTransModelRow(t, offer, i == 0, hasActive && active.ID == offer.ID && a.translatorInUse() == translate.ProviderLocal)
		}
		if footer {
			if dir := a.Trans.ModelsDir(); dir != "" {
				ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(10), s.Align(s.Center), s.Background(p.Grouped), s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Icon(iconFolderOpen).Style(s.FontSize(16), s.TextColor(p.Label2))
					mono(ui.Text(displayPath(dir))).Style(s.FontSize(12), s.TextColor(p.Label2), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).
						Tooltip(dir)
					kit.Button(t, kit.Ghost, nil, a.tr("Open folder"), false).
						Tooltip(a.tr("Open the folder local models are stored in")).OnClick(func() {
						defer kit.Changed()

						mygo.Shell.OpenPath(dir)
					})
					kit.Button(t, kit.Secondary, iconRefresh, a.tr("Rescan"), false).
						Tooltip(a.tr("Look for models again")).OnClick(func() {
						defer kit.Changed()

						a.loadLocalTransModels()
					})
				})
			}
		}
	})
}

func (a *App) localTransModelRow(t *ui.Theme, offer translate.LocalModelOffer, first, inUse bool) {
	p := pal(t)
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(58), s.Padding(10, 16), s.Gap(14), s.Align(s.Center))
	if !first {
		row.Style(s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0))
	}
	size := offer.SizeBytes
	if !offer.Installed {
		size = offer.DownloadSize
	}
	parts := []string{a.tr(offer.Detail), fmtSize(size)}
	if a.localTransDLID == offer.ID {
		parts[1] = a.trf("Downloading %s of %s", fmtSize(int64(a.localTransDLProgress*float64(size))), fmtSize(size))
	}
	if a.localTransDLErrID == offer.ID && a.localTransDLErr != "" {
		parts = append(parts, a.localTransDLErr)
	}
	detail := strings.Join(parts, " · ")

	row.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(offer.Name).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true))
			ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true)).Tooltip(detail)
		})
		switch {
		case offer.Installed && a.localTransDelete == offer.ID:
			ui.Text(a.tr("Delete this model?")).Style(s.FontSize(13), s.TextColor(p.Label2))
			kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(func() {
				defer kit.Changed()

				a.localTransDelete = ""
			})
			kit.Button(t, kit.Danger, nil, a.tr("Delete"), false).Label(a.trf("Delete %s", offer.Name)).OnClick(func() {
				defer kit.Changed()

				a.deleteLocalTransModel(offer)
			})
		case offer.Installed && inUse:
			inUseChip(t, a.tr("In use"))
			kit.DeleteButton(t, iconTrash, a.trf("Delete %s", offer.Name), func() { a.localTransDelete = offer.ID })
		case offer.Installed:
			kit.Button(t, kit.Secondary, nil, a.tr("Use"), false).Label(a.trf("Use %s", offer.Name)).OnClick(func() {
				defer kit.Changed()

				a.useLocalTransModel(offer)
			})
			kit.DeleteButton(t, iconTrash, a.trf("Delete %s", offer.Name), func() { a.localTransDelete = offer.ID })
		case a.localTransDLID == offer.ID:
			meter(t, float32(a.localTransDLProgress), 150)
			ui.Text(a.trf("%d%%", int(a.localTransDLProgress*100))).Style(s.FontFeatures("tnum"), s.FontSize(12), s.TextColor(p.Label2), s.Width(36), s.TextAlign(s.End))
		case a.localTransDLErrID == offer.ID:
			kit.Chip(t, kit.ChipBad, a.tr("Download failed")).Tooltip(a.localTransDLErr)
			kit.Button(t, kit.Secondary, nil, a.tr("Try again"), false).OnClick(func() {
				defer kit.Changed()

				a.downloadLocalTransModel(offer)
			})
		default:
			btn := kit.Button(t, kit.Secondary, iconDownload, a.tr("Download"), false).Disabled(a.localTransDLID != "")
			btn.OnClick(func() {
				defer kit.Changed()
				if a.localTransDLID == "" {
					a.downloadLocalTransModel(offer)
				}
			})
		}
	})
}

func (a *App) downloadLocalTransModel(offer translate.LocalModelOffer) {
	if a.Trans == nil || a.localTransDLID != "" {
		return
	}
	id := offer.ID
	a.localTransDLID, a.localTransDLProgress, a.localTransDLErrID, a.localTransDLErr = id, 0, "", ""
	go func() {
		last := -1
		err := a.Trans.DownloadLocalModel(context.Background(), id, func(p float64) {
			if pct := int(p * 100); pct != last {
				last = pct
				a.update(func() { a.localTransDLProgress = p })
			}
		})
		var cfg translate.Settings
		if err == nil {
			cfg, _ = a.Trans.UseLocalModel(id)
		}
		a.update(func() {
			a.localTransDLID = ""
			if err != nil {
				a.localTransDLErrID, a.localTransDLErr = id, err.Error()
				a.logEvent("error", fmt.Sprintf("local translate model %s: %v", id, err))
			} else if cfg.Provider != "" {
				a.transCfg = cfg
				a.maybeUseLocalSummary(offer)
			}
			a.localTransLoaded = false
			a.loadLocalTransModels()
		})
	}()
}

func (a *App) useLocalTransModel(offer translate.LocalModelOffer) {
	if a.Trans == nil {
		return
	}
	a.transCfg.Provider = translate.ProviderLocal
	a.transCfg.LocalModel = offer.ID
	a.maybeUseLocalSummary(offer)
	go func() {
		cfg, err := a.Trans.UseLocalModel(offer.ID)
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() {
			a.transCfg = cfg
			if a.liveTranslate {
				a.restartLiveTranslation()
			}
		})
	}()
}

// maybeUseLocalSummary makes a freshly chosen local Qwen LLM the summarizer
// when no summary provider was chosen yet. A chosen cloud provider stays.
func (a *App) maybeUseLocalSummary(offer translate.LocalModelOffer) {
	if !offer.LLM || a.Sum == nil {
		return
	}
	if a.sumCfg.Provider != "" {
		return
	}
	if cfg, err := a.Sum.UseLocalModel(offer.ID); err == nil {
		a.sumCfg = cfg
	}
}

func (a *App) deleteLocalTransModel(offer translate.LocalModelOffer) {
	a.localTransDelete = ""
	if a.Trans == nil {
		return
	}
	go func() {
		err := a.Trans.DeleteLocalModel(offer.ID)
		cfg := a.Trans.GetSettings()
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.transCfg = cfg
			a.localTransLoaded = false
			a.loadLocalTransModels()
			if offer.LLM && (a.sumCfg.Provider == summary.ProviderLocal || a.sumCfg.LocalModel == offer.ID) {
				if fallback, ok := a.activeLocalLLM(); ok {
					if a.sumCfg.Provider == summary.ProviderLocal && a.sumCfg.LocalModel == offer.ID {
						if scfg, err := a.Sum.SetLocalModel(fallback.ID); err == nil {
							a.sumCfg = scfg
						}
					}
				} else if a.sumCfg.Provider == summary.ProviderLocal {
					if scfg, err := a.Sum.UseProvider(""); err == nil {
						a.sumCfg = scfg
					}
				}
			}
		})
	}()
}

// translatorInUse is the translator that translates, as the service decides
// it: an AI provider since removed, or Google or Bing (not offered), leaves
// Index-Translate.
func (a *App) translatorInUse() string {
	id := a.transCfg.Provider
	if translate.Offered(id) || slices.ContainsFunc(a.aiList, func(p providers.AI) bool { return p.ID == id }) {
		return id
	}
	return translate.ProviderIndex
}

// translatorList is the translators as rows of a group, the one in use marked
// so.
func (a *App) translatorList(t *ui.Theme) {
	inUse := a.translatorInUse()
	kit.Group(t, func() {
		for i, tr := range a.translators() {
			if i > 0 {
				kit.GroupDivider(t, 14)
			}
			a.translatorRow(t, tr, tr.id == inUse)
		}
	})
}

// translatorRow is one translator: its name and what it is, then In use, or
// Use. An AI provider also gets a settings button that opens its dialog.
func (a *App) translatorRow(t *ui.Theme, tr translator, inUse bool) {
	var ai providers.AI
	tile := func() { iconTile(t, iconLanguages) }
	if tr.ai {
		ai, _ = a.aiProvider(tr.id)
		tile = func() {
			if preset, ok := providers.PresetOf(ai.BaseURL); ok {
				providerTile(t, preset.ID, ai.Name, 32)
				return
			}
			iconTile(t, iconProvider)
		}
	}
	a.listRow(t, tile, tr.name, tr.detail, func() {
		if tr.ai {
			kit.IconButton(t, iconSliders, a.trf("Configure %s", tr.name), func() { a.openProviderForm(ai) })
		}
		if inUse {
			inUseChip(t, a.tr("In use"))
			return
		}
		kit.Button(t, kit.Secondary, nil, a.tr("Use"), false).Label(a.trf("Use %s", tr.name)).OnClick(func() {
			defer kit.Changed()

			a.useTranslator(tr.id)
		})
	})
}

// listRow is a row of a list group: a tile, a name with a mono line under
// it, and its controls on the right.
func (a *App) listRow(t *ui.Theme, tile func(), name, detail string, controls func()) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(56), s.Padding(10, 14), s.Gap(12), s.Align(s.Center)).Children(func() {
		tile()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true))
			ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true)).Tooltip(detail)
		})
		controls()
	})
}

// inUseChip is the green In use mark.
func inUseChip(t *ui.Theme, label string) {
	p := pal(t)
	ui.Row().Style(s.Height(22), s.Padding(0, 8), s.Gap(4), s.Radius(9999), s.Align(s.Center), s.Background(p.GreenSoft), s.NoShrink(true)).Children(func() {
		ui.Icon(iconCheck).Style(s.FontSize(14), s.TextColor(p.Green))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.Green))
	})
}

// iconTile is a list row's 32px tile of an icon in the secondary color.
func iconTile(t *ui.Theme, icon *ui.SVG) {
	p := pal(t)
	ui.Column().Style(s.Width(32), s.Height(32), s.Radius(kit.RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Hover), s.NoShrink(true)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(16), s.TextColor(p.Label2))
	})
}

// providerTile is a provider's tile: its Lobe Icons brand mark, or its initial
// for custom providers.
func providerTile(t *ui.Theme, id, name string, size float32) {
	p := pal(t)
	ui.Column().Style(s.Width(size), s.Height(size), s.Radius(kit.RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Hover), s.NoShrink(true)).Children(func() {
		if mark, ok := brandMarks[id]; ok {
			if mark.color {
				ui.Image(mark.svg).Style(s.Width(size/2), s.Height(size/2))
			} else {
				ui.Icon(mark.svg).Style(s.FontSize(size/2), s.TextColor(p.Label2))
			}
			return
		}
		initial := "?"
		for _, r := range name {
			initial = strings.ToUpper(string(r))
			break
		}
		ui.Text(initial).Style(s.FontSize(size*0.42), s.FontWeight(600), s.TextColor(p.Label2))
	})
}

// providerColumns is how many provider cards stand in a row: three on a wide
// window, two on a mid one and one on a narrow one, where three would leave a
// connected card no room for its name beside Configure and Remove.
func providerColumns(width float32) int {
	switch layoutOf(width) {
	case "wide":
		return 3
	case "mid":
		return 2
	}
	return 1
}

// aiProviderCards are the AI providers as cards, one each and three to a row:
// every provider of the catalog — connected, with its model, Configure and
// Remove, or not yet, with + to connect it — then the providers added by
// their address, and a card to add one more that way.
func (a *App) aiProviderCards(t *ui.Theme) {
	type card struct {
		key, id, name, detail, warning string
		connected                      bool
		open, remove                   func()
	}
	var cards []card
	placed := map[string]bool{}
	for _, preset := range providers.Catalog {
		saved, connected := providers.AI{}, false
		for _, p := range a.aiList {
			if pre, ok := providers.PresetOf(p.BaseURL); ok && pre.ID == preset.ID && !placed[p.ID] {
				saved, connected, placed[p.ID] = p, true, true
				break
			}
		}
		detail := preset.Note
		if detail == "" {
			detail = providers.HostOf(preset.BaseURL)
		}
		open := func() { a.openPresetForm(preset) }
		if connected {
			detail, open = saved.Model, func() { a.openProviderForm(saved) }
		}
		cards = append(cards, card{"preset-" + preset.ID, preset.ID, preset.Name, detail, a.thinkingWarning(saved), connected, open,
			func() { a.removeAIProvider(saved.ID) }})
	}
	for _, p := range a.aiList {
		if !placed[p.ID] {
			cards = append(cards, card{"custom-" + p.ID, "", p.Name, providers.HostOf(p.BaseURL) + " · " + p.Model, a.thinkingWarning(p), true,
				func() { a.openProviderForm(p) }, func() { a.removeAIProvider(p.ID) }})
		}
	}
	cards = append(cards, card{"custom-new", "", a.tr("Custom provider"), a.tr("Any OpenAI-compatible API, by its address"), "", false,
		a.openCustomForm, nil})

	width, _ := winSize()
	cols := providerColumns(width)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for start := 0; start < len(cards); start += cols {
			ui.Row().Key(start).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)).Children(func() {
				for i := start; i < start+cols; i++ {
					cell := ui.Column().Key(i).Style(s.Grow(1), s.Width(0), s.MinWidth(0))
					if i >= len(cards) {
						continue // an empty cell keeps the last row's cards as wide as the others
					}
					k := cards[i]
					cell.Children(func() {
						a.providerCard(t, k.id, k.name, k.detail, k.warning, k.connected, k.open, k.remove)
					})
				}
			})
		}
	})
}

// providerCard is one provider's card: its tile and name on the left, with
// what it is or the model it translates with under it; on the right + to
// connect it, or, connected, Configure and Remove.
func (a *App) providerCard(t *ui.Theme, id, name, detail, warning string, connected bool, open, remove func()) {
	p := pal(t)
	kit.Group(t, func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(56), s.Padding(10, 14), s.Gap(12), s.Align(s.Center)).Children(func() {
			providerTile(t, id, name, 32)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(name).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true), s.MinWidth(0))
					if warning != "" {
						ui.Icon(iconAlertTriangle).Style(s.FontSize(14), s.TextColor(p.Amber), s.NoShrink(true)).
							Label(warning).Tooltip(warning)
					}
				})
				if detail != "" {
					ui.Text(detail).Style(s.FontSize(11), s.TextColor(p.Label3), s.SingleLine(true)).Tooltip(detail)
				}
			})
			if !connected {
				kit.IconButton(t, iconPlus, a.trf("Connect %s", name), open).Tooltip(a.trf("Connect %s", name))
				return
			}
			kit.IconButton(t, iconSliders, a.trf("Configure %s", name), open)
			kit.DeleteButton(t, iconTrash, a.trf("Remove %s", name), remove)
		})
	})
}

// summaryProviderSelect chooses the AI provider or local Qwen model summaries
// are written with.
func (a *App) summaryProviderSelect(t *ui.Theme) {
	selected := ""
	localLLM, hasLocal := a.summaryLocalLLM()
	options := []kit.SelectOption[string]{{Value: "", Label: a.tr("None")}}
	localLabel := a.tr("Local Qwen model")
	if hasLocal {
		localLabel = a.trf("Local Qwen · %s", localLLM.Name)
	}
	options = append(options, kit.SelectOption[string]{Value: summary.ProviderLocal, Label: localLabel})
	if a.sumCfg.Provider == summary.ProviderLocal {
		selected = summary.ProviderLocal
	}
	for _, p := range a.aiList {
		options = append(options, kit.SelectOption[string]{Value: p.ID, Label: p.Name})
		if p.ID == a.sumCfg.Provider {
			selected = p.ID
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		kit.Select(t, &selected, options, kit.SelectStyle{Name: a.tr("Summarize with"), Width: 240}, a.useSummaryProvider)
		switch {
		case len(a.aiList) == 0 && !hasLocal:
			ui.Text(a.tr("Add an AI provider or download a local Qwen model.")).Style(s.FontSize(12), s.TextColor(pal(t).Label3))
		case a.sumCfg.Provider == summary.ProviderLocal && !hasLocal:
			ui.Text(a.tr("Download a local Qwen model in Local AI models above to use it for summaries.")).Style(s.FontSize(12), s.TextColor(pal(t).Label3))
		}
	})
}

// summaryLanguageSelect chooses the target language summaries are written in,
// or Source language to follow the transcript's language.
func (a *App) summaryLanguageSelect(t *ui.Theme) {
	selected := a.sumCfg.Language
	options := make([]kit.SelectOption[string], 0, len(langs)+1)
	options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Source language")})
	for _, l := range langs {
		options = append(options, kit.SelectOption[string]{Value: l.code, Label: l.name})
	}
	kit.Select(t, &selected, options, kit.SelectStyle{Name: a.tr("Summary language"), Width: 200}, a.setSummaryLanguage)
}

// summaryProvider is the cloud AI provider summaries are written with, and
// whether there is one.
func (a *App) summaryProvider() (providers.AI, bool) {
	for _, p := range a.aiList {
		if p.ID == a.sumCfg.Provider && p.ID != "" {
			return p, true
		}
	}
	return providers.AI{}, false
}

// summaryReady says whether a summary provider is chosen and available: a
// cloud AI provider, or an installed local Qwen LLM.
func (a *App) summaryReady() bool {
	if a.Sum == nil {
		return false
	}
	if a.sumCfg.Provider == summary.ProviderLocal {
		_, ok := a.summaryLocalLLM()
		return ok
	}
	_, ok := a.summaryProvider()
	return ok
}

// aiProvider is the AI provider with the ID, and whether there is one.
func (a *App) aiProvider(id string) (providers.AI, bool) {
	for _, p := range a.aiList {
		if p.ID == id {
			return p, true
		}
	}
	return providers.AI{}, false
}

// openProviderForm opens the dialog of a saved AI provider — a catalog
// entry's, or one added by its address — and fetches its model list.
func (a *App) openProviderForm(p providers.AI) {
	_, preset := providers.PresetOf(p.BaseURL)
	a.openForm(p, !preset)
	if strings.TrimSpace(p.BaseURL) != "" && strings.TrimSpace(p.Model) != "" {
		a.fetchProviderModels()
	}
}

// openPresetForm opens the dialog to connect a catalog entry: its name and
// address are the entry's, and the key and model are asked for.
func (a *App) openPresetForm(preset providers.Preset) {
	a.openForm(providers.AI{Name: preset.Name, BaseURL: preset.BaseURL}, false)
}

// openCustomForm opens the dialog to add a provider by its address.
func (a *App) openCustomForm() { a.openForm(providers.AI{}, true) }

func (a *App) openForm(p providers.AI, custom bool) {
	a.providerForm, a.providerFormOpen, a.providerCustom = p, true, custom
	a.providerModels, a.providerModelsErr, a.providerModelsBusy = nil, "", false
	a.thinking.Set(max(slices.Index(providers.ThinkingStops(p.BaseURL), p.Thinking), 0))
}

// thinkingNames name the levels of providers.ThinkingLevels.
var thinkingNames = map[string]string{
	providers.ThinkingDefault: "Default", providers.ThinkingOff: "Off", providers.ThinkingLow: "Low",
	providers.ThinkingMedium: "Medium", providers.ThinkingHigh: "High", providers.ThinkingMax: "Max",
}

// thinkingLabels is what the thinking-level card says, its stops the levels
// the provider takes.
func (a *App) thinkingLabels(stops []string) effort.Labels {
	levels := make([]string, len(stops))
	for i, l := range stops {
		levels[i] = a.tr(thinkingNames[l])
	}
	return effort.Labels{Name: a.tr("Thinking level"), Help: a.tr("How hard the model thinks first"), Levels: levels}
}

// thinkingWords are the level names in every language the window shows, for
// effort.Prepare.
func thinkingWords() []string {
	var words []string
	for _, l := range providers.ThinkingLevels {
		words = append(words, thinkingNames[l], zhCN[thinkingNames[l]])
	}
	return words
}

// thinkingWarning says that the provider's model refused its thinking level
// and runs at its default instead, or is "".
func (a *App) thinkingWarning(p providers.AI) string {
	if _, refused := providers.RejectedThinking(p.BaseURL, p.Model, p.Thinking); !refused || p.Thinking == "" {
		return ""
	}
	return a.trf("%s doesn't take %s thinking, so it runs at its default.", p.Model, a.tr(thinkingNames[p.Thinking]))
}

// fetchProviderModels asks the form's endpoint for the models it serves. The
// answer is used only if the address and key it was fetched with are still
// the form's when it arrives.
func (a *App) fetchProviderModels() {
	base, key, hdrs := a.providerForm.BaseURL, a.providerForm.APIKey, a.providerForm.Headers
	if strings.TrimSpace(base) == "" {
		a.providerModels, a.providerModelsErr = nil, ""
		return
	}
	a.providerModelsBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ids, err := providers.ListModelsWithHeaders(ctx, base, key, hdrs)
		a.update(func() {
			a.providerModelsBusy = false
			if a.providerForm.BaseURL != base || a.providerForm.APIKey != key {
				return // the form moved on; its next fetch decides
			}
			if err != nil {
				a.providerModels, a.providerModelsErr = nil, err.Error()
				a.logEvent("error", "provider models: "+err.Error())
				return
			}
			a.providerModels, a.providerModelsErr = ids, ""
			a.rememberProviderModels(base, key, ids)
			if a.providerForm.Model == "" && len(ids) > 0 {
				a.providerForm.Model = ids[0] // the list's first stands until picked
			}
		})
	}()
}

// providerDialog connects or edits an AI provider: the API key (with where a
// catalog entry's are got), Fetch models, which asks the provider for the
// models it serves, and the model chosen from them. One added by its address
// also takes a name and the address; a local server takes no key. A model
// list that cannot be fetched leaves a field to type the model in.
func (a *App) providerDialog(t *ui.Theme) {
	if !a.providerFormOpen {
		return
	}
	p := pal(t)
	f := &a.providerForm
	preset, isPreset := providers.PresetOf(f.BaseURL)
	isPreset = isPreset && !a.providerCustom
	needsKey := !a.providerCustom && !preset.NoKey
	keysURL := preset.KeysURL
	if region, ok := preset.RegionOf(f.BaseURL); ok {
		keysURL = region.KeysURL // each station has its own keys
	}
	title := a.trf("Connect with %s", f.Name)
	switch {
	case f.ID != "":
		title = a.trf("Edit %s", f.Name)
	case !isPreset:
		title = a.tr("Add a custom provider")
	}
	closeForm := func() { a.providerForm, a.providerFormOpen = providers.AI{}, false }
	winW, _ := winSize()
	a.modal(t, &a.providerFormOpen, min(460, winW-32), func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(14)).Children(func() {
			ui.Column().Style(s.Margin(2, 0, 0, 0)).Children(func() { providerTile(t, preset.ID, f.Name, 42) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Text(title).Style(s.FontSize(18), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
				switch {
				case isPreset && preset.NoKey:
					ui.Text(a.tr("It runs on this computer, so it needs no API key.")).Style(s.FontSize(12), s.TextColor(p.Label2))
				case isPreset && keysURL != "":
					ui.Link(a.trf("Get a %s API key", preset.Name), keysURL).Style(s.FontSize(12), s.TextColor(p.Accent), s.Underline(false))
				case !isPreset:
					ui.Text(a.tr("Any API that answers as OpenAI's does: chat completions and a model list.")).Style(s.FontSize(12), s.TextColor(p.Label2))
				}
			})
			btn := kit.ButtonShell("Close").Style(s.Width(28), s.Height(28)).Style(s.Background(s.Transparent)).Style(s.TextColor(p.Label2), s.Hover(s.Background(p.Fill)))
			btn.Children(func() { ui.Icon(iconClose).Style(s.FontSize(14)) })
			btn.OnClick(func() {
				defer kit.Changed()

				closeForm()
			})
		})
		field := func(label string, build func()) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.Label))
				build()
			})
		}
		if isPreset && len(preset.Regions) > 1 {
			// A vendor whose China station is a service of its own: the
			// station chosen is the address, and its key is that station's.
			field(a.tr("Region"), func() {
				names := make([]string, len(preset.Regions))
				chosen := 0
				for i, r := range preset.Regions {
					names[i] = a.tr(r.Name)
					if r.BaseURL == f.BaseURL {
						chosen = i
					}
				}
				picked := -1 // in a row of its own, the track is as wide as its tabs
				ui.Row().Children(func() { picked = kit.Segmented(t, names, chosen, false) })
				if i := picked; i >= 0 && i != chosen {
					f.BaseURL = preset.Regions[i].BaseURL
					a.providerModels, a.providerModelsErr = nil, "" // the other station's list
				}
				mono(ui.Text(f.BaseURL)).Style(s.FontSize(12), s.TextColor(p.Label3), s.SingleLine(true)).Tooltip(f.BaseURL)
			})
		}
		if !isPreset {
			field(a.tr("Name"), func() {
				kit.Field(t, &f.Name, a.tr("Provider name"), nil).Placeholder(a.tr("Named for its address"))
			})
			field(a.tr("Address"), func() {
				mono(kit.Field(t, &f.BaseURL, a.tr("Provider address"), nil).
					Placeholder("https://api.example.com/v1").Element).Style(s.FontSize(12))
			})
		}
		if !isPreset || !preset.NoKey {
			field(a.tr("API key"), func() {
				mono(kit.Field(t, &f.APIKey, a.tr("Provider API key"), iconKey).Password(true).
					Placeholder(a.tr("Paste your API key")).Element).Style(s.FontSize(12))
			})
		}
		field(a.tr("Model"), func() {
			why := ""
			switch {
			case strings.TrimSpace(f.BaseURL) == "":
				why = a.tr("Fill in the address first.")
			case needsKey && strings.TrimSpace(f.APIKey) == "":
				why = a.tr("Paste the API key first.")
			}
			fetchLabel := a.tr("Fetch models")
			if a.providerModelsBusy {
				fetchLabel = a.tr("Fetching models…")
			}
			options := make([]kit.SelectOption[string], 0, len(a.providerModels)+1)
			listed := false
			for _, m := range a.providerModels {
				options = append(options, kit.SelectOption[string]{Value: m, Label: m})
				listed = listed || m == f.Model
			}
			if f.Model != "" && !listed {
				options = append([]kit.SelectOption[string]{{Value: f.Model, Label: f.Model}}, options...)
			}
			// The model, and Fetch models at its end.
			ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
				switch {
				case a.providerModelsErr != "":
					mono(kit.Field(t, &f.Model, a.tr("Provider model"), nil).
						Placeholder(a.tr("Or type the model's id")).Element).Style(s.FontSize(12))
				case len(options) > 0:
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						kit.Select(t, &f.Model, options, kit.SelectStyle{Name: a.tr("Provider model")}, func(v string) { f.Model = v })
					})
				default:
					ui.Text(a.tr("Fetch the models to choose one.")).Style(s.FontSize(12), s.TextColor(p.Label3), s.Grow(1), s.MinWidth(0))
				}
				fetch := kit.Button(t, kit.Secondary, iconRefresh, fetchLabel, false).Style(s.Shrink(0)).Disabled(why != "" || a.providerModelsBusy)
				if why != "" {
					fetch.Tooltip(why)
				}
				if kit.Clicked(fetch, "settings-fetch-1447") && why == "" && !a.providerModelsBusy {
					a.fetchProviderModels()
				}
			})
			if a.providerModelsErr != "" {
				mono(ui.Text(a.providerModelsErr)).Style(s.FontSize(11), s.TextColor(p.RedInk)).Selectable()
			}
		})
		// The stops are the levels this provider takes; an address typed
		// since the dialog opened may take others, and a level it does not
		// take falls back to Default.
		stops := providers.ThinkingStops(f.BaseURL)
		if !slices.Contains(stops, f.Thinking) {
			f.Thinking = providers.ThinkingDefault
		}
		if at := slices.Index(stops, f.Thinking); a.thinking.Level() != at {
			a.thinking.Set(at)
		}
		field(a.tr("Thinking"), func() {
			a.thinking.View(t, a.thinkingLabels(stops), func(level int) {
				f.Thinking = stops[level]
				kit.Changed()
			})
			if warning := a.thinkingWarning(*f); warning != "" {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Start)).Children(func() {
					ui.Icon(iconAlertTriangle).Style(s.FontSize(14), s.TextColor(p.Amber), s.NoShrink(true))
					msg, _ := providers.RejectedThinking(f.BaseURL, f.Model, f.Thinking)
					ui.Text(warning).Style(s.FontSize(12), s.TextColor(p.Label2), s.Grow(1), s.MinWidth(0)).Tooltip(msg)
				})
			}
		})
		a.dialogFooter(t, nil, func() {
			kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(func() {
				defer kit.Changed()

				closeForm()
			})
			submit := a.tr("Connect")
			if f.ID != "" {
				submit = a.tr("Save provider")
			}
			complete := strings.TrimSpace(f.BaseURL) != "" && strings.TrimSpace(f.Model) != "" &&
				(!needsKey || strings.TrimSpace(f.APIKey) != "")
			save := kit.Button(t, kit.Primary, nil, submit, false).Disabled(!complete)
			if !complete {
				save.Tooltip(a.tr("Paste the API key and choose a model."))
			}
			save.OnClick(func() {
				defer kit.Changed()
				if complete {
					a.saveProviderForm()
				}
			})
		})
	})
}

// saveProviderForm adds or updates the AI provider of the dialog, and closes
// it.
func (a *App) saveProviderForm() {
	p := a.providerForm
	go func() {
		_, err := a.Trans.AI().Save(p)
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.providerForm, a.providerFormOpen = providers.AI{}, false
			a.loadTransSettings()
		})
	}()
}

// useTranslator translates with a translator from now on, marking it in use
// at once.
func (a *App) useTranslator(id string) {
	a.transCfg.Provider = id
	go func() {
		cfg, err := a.Trans.UseProvider(id)
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() { a.transCfg = cfg })
	}()
}

// useSummaryProvider writes summaries with an AI provider or the local Qwen
// model from now on, or, for "", with none.
func (a *App) useSummaryProvider(id string) {
	a.sumCfg.Provider = id
	localID := ""
	if id == summary.ProviderLocal {
		localID = a.sumCfg.LocalModel
		if localID == "" {
			if local, ok := a.activeLocalLLM(); ok {
				localID = local.ID
			}
		}
		a.sumCfg.LocalModel = localID
	}
	go func() {
		var cfg summary.Settings
		var err error
		if id == summary.ProviderLocal {
			cfg, err = a.Sum.UseLocalModel(localID)
		} else {
			cfg, err = a.Sum.UseProvider(id)
		}
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() { a.sumCfg = cfg })
	}()
}

// useSummaryLocalModel writes summaries with the chosen installed local Qwen
// LLM.
func (a *App) useSummaryLocalModel(offer translate.LocalModelOffer) {
	if a.Sum == nil {
		return
	}
	a.sumCfg.Provider = summary.ProviderLocal
	a.sumCfg.LocalModel = offer.ID
	go func() {
		cfg, err := a.Sum.UseLocalModel(offer.ID)
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() { a.sumCfg = cfg })
	}()
}

// setSummaryLanguage sets the target language summaries are written in, or ""
// to follow the transcript's language.
func (a *App) setSummaryLanguage(code string) {
	a.sumCfg.Language = code
	if a.Sum == nil {
		return
	}
	go func() {
		cfg, err := a.Sum.SetLanguage(code)
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() { a.sumCfg = cfg })
	}()
}

// removeAIProvider takes an AI provider off the list; translation and
// summaries stop using it.
func (a *App) removeAIProvider(id string) {
	go func() {
		err := a.Trans.AI().Remove(id)
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			if a.providerForm.ID == id {
				a.providerForm, a.providerFormOpen = providers.AI{}, false
			}
			a.loadTransSettings()
		})
	}()
}

// ---------------------------------------------------------------- settings

// settingsPanes are the sections of the Settings list, each with its icon
// pair: the outline, and the filled shape while it is the one open.
var settingsPanes = []struct {
	label string
	icon  iconPair
	tab   int // the settingsSections entry it opens
}{
	{"General", settingsGeneral, tabGeneral},
	{"Speech", settingsSpeech, tabSpeech},
	{"TTS", iconPair{outline: iconSpeaker, filled: iconSpeaker}, tabTTS},
	{"Translation & summary", settingsTranslate, tabTranslate},
	{"Performance & logs", settingsLogs, tabLogs},
	{"About", settingsAbout, tabAbout},
}

// settingsSectionSelect chooses the section where the window is too narrow for
// the list beside the page.
func (a *App) settingsSectionSelect(t *ui.Theme) {
	tab := a.settingsTab
	options := make([]kit.SelectOption[int], len(settingsPanes))
	for i, pane := range settingsPanes {
		options[i] = kit.SelectOption[int]{Value: pane.tab, Label: a.tr(pane.label)}
	}
	kit.Select(t, &tab, options, kit.SelectStyle{Name: a.tr("Settings"), Width: 0}, func(tab int) { a.settingsTab = tab })
}

// settingsSidebar fills the mode-list column while Settings is open: the
// sections as rows. Settings closes from its toolbar.
func (a *App) settingsSidebar(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(sidebarWidth), s.NoShrink(true), s.Padding(0, 10, 10, 10), s.Background(p.Sidebar), s.BorderColor(p.Separator), s.BorderWidth(0, 1, 0, 0)).Children(func() {
		ui.Row().Style(s.Padding(20, 8, 10, 8)).DragWindow().Children(func() {
			ui.Text(a.tr("Settings")).Style(s.FontSize(20), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, pane := range settingsPanes {
				on := a.settingsTab == pane.tab
				row := ui.ButtonBase().Key("settings-"+pane.label).Label(a.tr(pane.label)).Role(ui.RoleTab).Checked(on).
					Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Gap(10), s.Radius(kit.RadiusItem), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer))
				switch {
				case on:
					row.Style(s.Background(p.Selected))
				default:
					row.Style(s.Hover(s.Background(p.Hover)))
				}
				row.Children(func() {
					// As the rail: the outline, the filled shape in blue when open, and
					// the same 22px as the coloured tiles were.
					shape, ink := pane.icon.outline, p.Label2
					if on {
						shape, ink = pane.icon.filled, p.Accent
					}
					ui.Column().Style(s.Width(18), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						ui.Icon(shape).Style(s.FontSize(16), s.TextColor(ink))
					})
					text := ui.Text(a.tr(pane.label)).Style(s.FontSize(13), s.TextColor(p.Label), s.SingleLine(true))
					if on {
						text.Style(s.FontWeight(600))
					}
				})
				row.OnClick(func() {
					defer kit.Changed()

					a.settingsTab = pane.tab
				})
			}
		})
	})
}

// overlayGroup is the overlay's look and behaviour, on the Live Subtitles
// page and in Settings.
func (a *App) overlayGroup(t *ui.Theme) {
	kit.Group(t, func() {
		show := !a.subHideOriginal
		kit.GroupRow(t, true, a.tr("Show original line"), "", func() {
			kit.ToggleSwitch(t, show, a.tr("Show original line"), func(on bool) {
				a.subHideOriginal = !on
			})
		})
		kit.GroupRow(t, false, a.tr("Lock in place"),
			a.tr("The subtitles never take the mouse. Rest the pointer on them to show Unlock."), func() {
				kit.ToggleSwitch(t, a.subLocked, a.tr("Lock in place"), a.setSubtitlesLocked)
			})
		kit.GroupRow(t, false, a.tr("Position"),
			a.tr("Rest the pointer on the subtitles, then drag them to move them, or drag an edge to resize them."), func() {
				reset := kit.Button(t, kit.Secondary, nil, a.tr("Reset"), false).Label(a.tr("Reset the subtitles' position"))
				if a.ov.place == defaultOverlayPlace {
					reset.Disabled(true).Tooltip(a.tr("The subtitles are where they start."))
				}
				reset.OnClick(func() {
					defer kit.Changed()
					if a.ov.place != defaultOverlayPlace {
						a.resetOverlayPlace()
					}
				})
			})
	})
}
