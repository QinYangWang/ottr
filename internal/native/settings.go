package native

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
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

// The pages of Settings, by settingsTab: General and Speech & translation are
// listed beside the page, and About; Speakers is reached from the sidebar.
const (
	tabGeneral  = 0
	tabSpeech   = 1
	tabSpeakers = 2
	tabAbout    = 3
	tabLogs     = 4
)

// settingsSections are the pages Settings offers, in the order they are shown,
// with the line under each page's title.
var settingsSections = []struct {
	label, detail string
}{
	{"General", "The window redraws at once, and remembers the choice."},
	{"Speech & translation", "Speech is recognized on this computer, with the model chosen here. Only text is sent to translate and summarize."},
	{"Speakers", "Voices Ottr has heard. A new name applies to every transcript."},
	{"About", "The app, its version, and what it is made with."},
	{"Logs", "Performance samples, click events and runtime messages."},
	{"Live Subtitles", "How the subtitle overlay looks and behaves."},
}

// closeSettings shows the library again.
func (a *App) closeSettings() {
	a.flushPrompts()
	a.settingsOpen = false
}

// settingsPage is Settings, macOS System Settings style: the sections in a
// list on the left (General, Transcription, Provider), and the section chosen
// beside it — its title, what it is for, then its groups — on the grouped
// ground. Speakers is a page of its own, reached from the sidebar, drawn here
// without the list.
func (a *App) settingsPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.settingsTab != tabSpeech {
		a.flushPrompts() // the Translate page was left with a prompt changed
	}
	section := settingsSections[a.settingsTab]
	width, _ := c.Size()
	narrow := layoutOf(width) == "narrow"
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
		a.toolbar(c, t, func() {
			// The title is the page open: a section, or Speakers.
			if a.settingsTab == tabSpeakers {
				toolbarTitle(c, t, a.tr("Speakers"))
				return
			}
			toolbarTitle(c, t, a.tr(section.label))
		}, func() {
			kit.IconButton(c, t, iconCloseCircle, a.tr("Close"), a.closeSettings)
		})
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Scroll(c).Grow(1).MinWidth(0).Children(func() {
				// The page starts where the title does, not centred under it;
				// its right edge is the Close icon's, not the button's.
				ui.Row(c).FillWidth().Padding(docPanelTop, toolbarRightIcon(c), 32, a.titleInset(c)).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(16).Children(func() {
						if a.settingsTab != tabSpeakers && narrow {
							a.settingsSectionSelect(c, t)
						}
						switch a.settingsTab {
						case tabSpeech:
							// Speech recognition first, then what translates and
							// summarizes the text it makes.
							a.transcriptionSettings(c, t)
							a.providerSettings(c, t)
						case tabLogs:
							a.logsSettings(c, t)
						case tabAbout:
							a.aboutSettings(c, t)
						case tabSpeakers:
							a.speakersSettings(c, t)
						default:
							a.appearanceSettings(c, t)
						}
					})
				})
			})
		})
	})
}

// --------------------------------------------------------------- appearance

// appearanceSettings picks the language, the look and the font.
func (a *App) appearanceSettings(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	kit.Group(c, t, func() {
		langLabel := a.tr("Language")
		if a.language == "zh" {
			langLabel = a.tr("Interface language")
		}
		kit.GroupRow(c, t, true, langLabel, "", func() {
			language := "English"
			if a.language == "zh" {
				language = "中文（中国）"
			}
			kit.Select(c, t, &language, []kit.SelectOption[string]{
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
	kit.Group(c, t, func() {
		ui.Column(c).FillWidth().Padding(14, 16, 16, 16).Gap(12).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, a.tr("Theme")).FontSize(13).FontWeight(500).TextColor(p.Label)
			})
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				for _, choice := range []struct{ source, label string }{
					{"system", a.tr("System")},
					{"light", a.tr("Light")},
					{"dark", a.tr("Dark")},
				} {
					a.themeCard(c, t, choice.source, choice.label)
				}
			})
		})
	})
	a.storageGroup(c, t)
	kit.Group(c, t, func() {
		on := a.perfMonitor
		kit.GroupRow(c, t, true, a.tr("Performance monitor"),
			a.tr("Show CPU and memory usage beside the logo in the top bar."), func() {
				kit.Switch(c, t, &on, a.tr("Show performance monitor"))
			})
		if on != a.perfMonitor {
			a.setPerfMonitor(on)
		}
	})
}

func (a *App) setPerfMonitor(on bool) {
	a.perfMonitor = on
	if !on {
		a.logEvent("perf", "monitor stopped")
		a.perfCPU, a.perfMem, a.perfAt, a.perfPrevCPU = 0, 0, time.Time{}, nil
		a.perfLoggedAt, a.perfLoggedCPU, a.perfLoggedMem = time.Time{}, 0, 0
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
func (a *App) themeCard(c *ui.Context, t *ui.Theme, source, label string) {
	p := pal(t)
	chosen := a.themeSource() == source
	card := ui.ButtonBase(c.Key(source)).Label(label).Role(ui.RoleRadio).Checked(chosen).Grow(1).Width(0).
		Padding(10).Gap(10).Radius(kit.RadiusCard).Cursor(ui.CursorPointer).Background(p.Window)
	if chosen {
		card.Border(1, p.Accent).InsetShadow(0, 0, 0, 2, p.Accent)
	} else {
		card.Border(1, p.Separator2)
		if card.Hovered() {
			card.Background(p.Grouped)
		}
	}
	card.Children(func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().Height(76).Radius(kit.RadiusControl).Clip().Border(1, p.Separator).Children(func() {
				switch source {
				case "system":
					themeMock(c, false)
					themeMock(c, true)
				case "dark":
					themeMock(c, true)
				default:
					themeMock(c, false)
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				radio(c, t, chosen)
				ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(p.Label)
			})
		})
	})
	if card.Clicked() && !chosen {
		a.setTheme(source)
	}
}

// themeMock draws a miniature window — a sidebar, an amber line and two grey
// ones — in the colours of one look.
func themeMock(c *ui.Context, dark bool) {
	q := kit.P(&ui.Theme{Dark: dark})
	ui.Row(c).Grow(1).FillHeight().AlignItems(ui.Stretch).Background(q.Window).Children(func() {
		ui.Box(c).Width(22).Shrink(0).FillHeight().Background(q.Sidebar).BorderWidth(0, 1, 0, 0).BorderColor(q.Separator)
		ui.Column(c).Grow(1).Padding(10, 8).Gap(5).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Height(4).Width(30).Radius(2).Background(q.Accent)
			ui.Box(c).Height(3).Width(46).Radius(2).Background(q.Separator2)
			ui.Box(c).Height(3).Width(34).Radius(2).Background(q.Separator2)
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
func (a *App) settingRow(c *ui.Context, t *ui.Theme, title, detail string, control func()) {
	kit.SettingRow(c, t, a.tr(title), a.tr(detail), control)
}

// ------------------------------------------------------------ transcription

func (a *App) transcriptionSettings(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.MM == nil {
		ui.Text(c, a.tr("No model manager is configured.")).FontSize(13).TextColor(p.Label3)
		return
	}
	if !a.modelLoaded {
		a.loadModels()
	}
	if a.modelLoaded && !a.modelLoading && a.modelInUse == "" {
		ui.Row(c).FillWidth().Padding(12, 14).Gap(10).AlignItems(ui.Start).
			Radius(kit.RadiusCard).Border(1, p.AccentLine).Background(p.AccentSoft).Children(func() {
			ui.Icon(c, iconDownload).FontSize(16).TextColor(p.AccentInk).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, a.tr("No speech recognition model yet")).FontSize(13).FontWeight(600).TextColor(p.Label)
				ui.Text(c, a.tr("Download one below to transcribe on this computer.")).FontSize(13).TextColor(p.Label2)
			})
		})
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		kit.Label(c, t, a.tr("Speech recognition model"))
		kit.Group(c, t, func() {
			if a.modelLoading {
				ui.Row(c).Padding(14, 16).Gap(8).AlignItems(ui.Center).Children(func() {
					spinner(c, t, a.tr("Looking for models"), 14)
					ui.Text(c, a.tr("Looking for models…")).FontSize(13).TextColor(p.Label3)
				})
			}
			for i, offer := range a.modelList {
				a.modelRow(c.Key(offer.ID), t, offer, i == 0 && !a.modelLoading)
			}
			ui.Row(c).FillWidth().Padding(10, 16).Gap(10).AlignItems(ui.Center).Background(p.Grouped).
				BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
				ui.Icon(c, iconFolderOpen).FontSize(16).TextColor(p.Label2)
				mono(ui.Text(c, displayPath(a.MM.ModelsDir()))).FontSize(12).TextColor(p.Label2).SingleLine().Grow(1).MinWidth(0).
					Tooltip(a.MM.ModelsDir())
				if kit.Button(c, t, kit.Ghost, nil, a.tr("Open folder"), false).
					Tooltip(a.tr("Open the folder models are installed in")).Clicked() {
					mygo.Shell.OpenPath(a.MM.ModelsDir())
				}
				if kit.Button(c, t, kit.Secondary, iconRefresh, a.tr("Rescan"), false).
					Tooltip(a.tr("Look for models again")).Clicked() {
					a.loadModels()
				}
				change := kit.Button(c, t, kit.Secondary, nil, a.tr("Change"), false).Label(a.tr("Change the models folder"))
				switch {
				case a.modelDLID != "":
					change.Disabled(true).Tooltip(a.tr("Wait for the download to finish."))
				case a.storageBusy != "":
					change.Disabled(true).Tooltip(a.tr("Another folder is moving."))
				default:
					change.Tooltip(a.tr("Downloaded models move with the folder."))
				}
				if change.Clicked() && a.modelDLID == "" && a.storageBusy == "" {
					a.pickFolder(a.tr("Choose the models folder"), a.MM.ModelsDir(), a.moveModels)
				}
			})
			if a.storageBusy == "models" {
				a.storageProgressRow(c, t)
			}
		})
	})
	kit.Group(c, t, func() {
		kit.GroupRow(c, t, true, a.tr("Spoken language"), a.tr("Auto reads the script of the recognized text."), func() {
			names, codes := a.langChoices()
			lang := a.langLabel(a.defaultLanguage)
			options := make([]kit.SelectOption[string], len(names))
			for i, name := range names {
				options[i] = kit.SelectOption[string]{Value: name, Label: name}
			}
			kit.Select(c, t, &lang, options, kit.SelectStyle{Name: a.tr("Default spoken language"), Width: 180}, func(choice string) {
				for i, name := range names {
					if name == choice && codes[i] != a.defaultLanguage {
						a.setDefaultLanguage(codes[i], nil)
					}
				}
			})
		})
	})
}

// modelRow is one supported model: In use, Use this model, Download, how far
// its download has come, or what the last attempt failed with.
func (a *App) modelRow(c *ui.Context, t *ui.Theme, offer models.Offer, first bool) {
	p := pal(t)
	row := ui.Row(c).FillWidth().MinHeight(58).Padding(10, 16).Gap(14).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
	}
	detail := a.modelDetail(offer)
	row.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, a.tr(offer.Name)).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine()
			mono(ui.Text(c, detail)).FontSize(11).TextColor(p.Label3).SingleLine().Tooltip(detail)
		})
		switch {
		case offer.Installed && a.modelDelete == offer.Path:
			// Deleting a downloaded model asks first, in its row.
			ui.Text(c, a.tr("Delete this model?")).FontSize(13).TextColor(p.Label2)
			if kit.Button(c, t, kit.Secondary, nil, a.tr("Cancel"), false).Clicked() {
				a.modelDelete = ""
			}
			if kit.Button(c, t, kit.Danger, nil, a.tr("Delete"), false).Label(a.trf("Delete %s", offer.Name)).Clicked() {
				a.deleteModel(offer)
			}
		case offer.Installed && offer.Path == a.modelInUse:
			ui.Row(c).Height(22).Padding(0, 8).Gap(4).Radius(9999).AlignItems(ui.Center).Background(p.GreenSoft).Children(func() {
				ui.Icon(c, iconCheck).FontSize(12).TextColor(p.Green)
				ui.Text(c, a.tr("In use")).FontSize(12).FontWeight(500).TextColor(p.Green)
			})
			a.modelDeleteButton(c, t, offer)
		case offer.Installed:
			if kit.Button(c, t, kit.Secondary, nil, a.tr("Use"), false).Label(a.trf("Use %s", a.tr(offer.Name))).Clicked() {
				a.useModel(offer)
			}
			a.modelDeleteButton(c, t, offer)
		case a.modelDLID == offer.ID:
			meter(c, t, float32(a.modelDLProgress), 150)
			mono(ui.Text(c, a.trf("%d%%", int(a.modelDLProgress*100)))).FontSize(12).
				TextColor(p.Label2).Width(36).TextAlign(ui.End)
		case a.modelDLErrID == offer.ID:
			kit.Chip(c, t, kit.ChipBad, a.tr("Download failed")).Tooltip(a.modelDLErr)
			if kit.Button(c, t, kit.Secondary, nil, a.tr("Try again"), false).Clicked() {
				a.downloadModel(offer)
			}
		default:
			button := kit.Button(c, t, kit.Secondary, iconDownload, a.tr("Download"), false)
			button.Disabled(a.modelDLID != "")
			if button.Clicked() && a.modelDLID == "" {
				a.downloadModel(offer)
			}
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
		a.update(func() {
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
			if inUse != "" {
				a.onboarding = false
			}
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
			}
			a.details.loaded = false // the download may be the model chosen now
			a.loadModels()
		})
	}()
}

// useModel makes transcription use this model from now on.
func (a *App) useModel(offer models.Offer) {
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
func (a *App) providerSettings(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.Trans == nil || a.Sum == nil {
		ui.Text(c, a.tr("No AI provider is configured.")).FontSize(13).TextColor(p.Label3)
		return
	}
	if !a.loadedTrans {
		a.loadTransSettings()
	}
	if !a.loadedProvider {
		a.loadProvider()
		ui.Text(c, a.tr("Loading…")).FontSize(13).TextColor(p.Label3)
		return
	}
	section := func(title string, body func()) {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			kit.Label(c, t, a.tr(title))
			body()
		})
	}
	section("Translation", func() { a.translatorList(c, t) })
	section("AI providers", func() { a.aiProviderCards(c, t) })
	section("Summaries", func() {
		kit.Group(c, t, func() {
			kit.GroupRow(c, t, true, a.tr("Summarize with"), a.tr("Summaries are written by one of the AI providers."),
				func() { a.summaryProviderSelect(c, t) })
			kit.GroupRow(c, t, false, a.tr("Summary language"), a.tr("Source language follows the transcript's language."),
				func() { a.summaryLanguageSelect(c, t) })
			kit.GroupRow(c, t, false, a.tr("Translate + summarize imports"),
				a.tr("Imported files are translated into the tab's language and summarized too, as one job. Off by default: it spends the provider's quota."),
				func() { kit.Switch(c, t, &a.importChain, a.tr("Translate and summarize imports")) })
		})
	})
	editing := false // a prompt's box has the focus
	section("AI prompts", func() {
		kit.Group(c, t, func() {
			kit.GroupRow(c, t, true, a.tr("Prompt templates"),
				a.tr("Only AI providers take them: Index-Translate translates without a prompt."), func() {
					label := a.tr("Edit")
					if a.promptsOpen {
						label = a.tr("Done")
					}
					if kit.Button(c, t, kit.Secondary, nil, label, false).Clicked() {
						a.promptsOpen = !a.promptsOpen
					}
				})
			if a.promptsOpen {
				ui.Column(c).FillWidth().Padding(0, 16, 16, 16).Gap(12).Children(func() {
					editing = a.promptCard(c, t, "Translate subtitles", &a.provider.TranslatePrompt,
						translate.DefaultPrompt, "{source} · {target}") || editing
					editing = a.promptCard(c, t, "Summarize transcript", &a.provider.SummaryPrompt,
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
func (a *App) fieldRow(c *ui.Context, t *ui.Theme, first bool, label string, field func()) {
	p := pal(t)
	row := ui.Row(c).FillWidth().Padding(10, 16).Gap(12).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
	}
	row.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(p.Label).Width(120).Shrink(0)
		field()
	})
}

// promptCard is one editable instruction, with the way back to the built-in
// text and the variables it fills in; it says whether its box has the focus.
func (a *App) promptCard(c *ui.Context, t *ui.Theme, title string, value *string, fallback, variables string) bool {
	p := pal(t)
	focused := false
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr(title)).FontSize(13).FontWeight(500).TextColor(p.Label).Grow(1)
			if kit.Button(c, t, kit.Ghost, nil, a.tr("Reset to default"), false).Clicked() {
				*value = fallback
			}
		})
		area := ui.TextArea(c, value).Height(72).Label(a.tr(title))
		mono(area).FontSize(12)
		focused = area.Focused()
		mono(ui.Text(c, a.trf("Variables: %s", variables))).FontSize(11).TextColor(p.Label3)
	})
	return focused
}

// loadTransSettings reads the translator, the AI providers and the one
// summaries use; loadedTrans set false again reads them anew.
func (a *App) loadTransSettings() {
	a.loadedTrans = true
	if a.Trans == nil {
		return
	}
	go func() {
		cfg := a.Trans.GetSettings()
		list, err := a.Trans.AI().List()
		var sum summary.Settings
		if a.Sum != nil {
			sum = a.Sum.GetSettings()
		}
		a.update(func() {
			if err != nil {
				a.setError(err)
			}
			a.transCfg, a.aiList, a.sumCfg = cfg, list, sum
		})
	}()
}

// loadProvider reads the two prompts into the page's fields.
func (a *App) loadProvider() {
	a.loadedProvider = true
	go func() {
		tr, sum := a.Trans.GetSettings(), a.Sum.GetSettings()
		p := providerSettings{TranslatePrompt: tr.Prompt, SummaryPrompt: sum.Prompt}
		a.update(func() { a.provider, a.providerSaved = p, p })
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
// the Translation dropdown list them: Index-Translate, the one offered of the
// translators that are not AI providers, then the AI providers.
func (a *App) translators() []translator {
	list := []translator{{id: translate.ProviderIndex, name: "Index-Translate", detail: a.tr("Free · the default")}}
	for _, p := range a.aiList {
		list = append(list, translator{id: p.ID, name: p.Name, detail: a.trf("AI · %s", providers.HostOf(p.BaseURL)+" · "+p.Model), ai: true})
	}
	return list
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
func (a *App) translatorList(c *ui.Context, t *ui.Theme) {
	inUse := a.translatorInUse()
	kit.Group(c, t, func() {
		for i, tr := range a.translators() {
			if i > 0 {
				kit.GroupDivider(c, t, 14)
			}
			a.translatorRow(c.Key(tr.id), t, tr, tr.id == inUse)
		}
	})
}

// translatorRow is one translator: its name and what it is, then In use, or
// Use. An AI provider also gets a settings button that opens its dialog.
func (a *App) translatorRow(c *ui.Context, t *ui.Theme, tr translator, inUse bool) {
	var ai providers.AI
	tile := func() { iconTile(c, t, iconLanguages) }
	if tr.ai {
		ai, _ = a.aiProvider(tr.id)
		tile = func() {
			if preset, ok := providers.PresetOf(ai.BaseURL); ok {
				providerTile(c, t, preset.ID, ai.Name, 32)
				return
			}
			iconTile(c, t, iconProvider)
		}
	}
	a.listRow(c, t, tile, tr.name, tr.detail, func() {
		if tr.ai {
			kit.IconButton(c, t, iconSliders, a.trf("Configure %s", tr.name), func() { a.openProviderForm(ai) })
		}
		if inUse {
			inUseChip(c, t, a.tr("In use"))
			return
		}
		if kit.Button(c, t, kit.Secondary, nil, a.tr("Use"), false).Label(a.trf("Use %s", tr.name)).Clicked() {
			a.useTranslator(tr.id)
		}
	})
}

// listRow is a row of a list group: a tile, a name with a mono line under
// it, and its controls on the right.
func (a *App) listRow(c *ui.Context, t *ui.Theme, tile func(), name, detail string, controls func()) {
	p := pal(t)
	ui.Row(c).FillWidth().MinHeight(56).Padding(10, 14).Gap(12).AlignItems(ui.Center).Children(func() {
		tile()
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine()
			mono(ui.Text(c, detail)).FontSize(11).TextColor(p.Label3).SingleLine().Tooltip(detail)
		})
		controls()
	})
}

// inUseChip is the green In use mark.
func inUseChip(c *ui.Context, t *ui.Theme, label string) {
	p := pal(t)
	ui.Row(c).Height(22).Padding(0, 8).Gap(4).Radius(9999).AlignItems(ui.Center).Background(p.GreenSoft).Shrink(0).Children(func() {
		ui.Icon(c, iconCheck).FontSize(12).TextColor(p.Green)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(p.Green)
	})
}

// iconTile is a list row's 32px tile of an icon in the secondary color.
func iconTile(c *ui.Context, t *ui.Theme, icon *ui.SVG) {
	p := pal(t)
	ui.Column(c).Size(32, 32).Radius(kit.RadiusControl).Center().Background(p.Hover).Shrink(0).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(p.Label2)
	})
}

// providerTile is a provider's tile: its Lobe Icons brand mark, or its initial
// for custom providers.
func providerTile(c *ui.Context, t *ui.Theme, id, name string, size float32) {
	p := pal(t)
	ui.Column(c).Size(size, size).Radius(kit.RadiusControl).Center().Background(p.Hover).Shrink(0).Children(func() {
		if mark, ok := brandMarks[id]; ok {
			if mark.color {
				ui.Image(c, mark.svg).Size(size/2, size/2)
			} else {
				ui.Icon(c, mark.svg).FontSize(size / 2).TextColor(p.Label2)
			}
			return
		}
		initial := "?"
		for _, r := range name {
			initial = strings.ToUpper(string(r))
			break
		}
		ui.Text(c, initial).FontSize(size * 0.42).FontWeight(600).TextColor(p.Label2)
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
func (a *App) aiProviderCards(c *ui.Context, t *ui.Theme) {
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

	width, _ := c.Size()
	cols := providerColumns(width)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		for start := 0; start < len(cards); start += cols {
			ui.Row(c.Key(start)).FillWidth().Gap(8).AlignItems(ui.Stretch).Children(func() {
				for i := start; i < start+cols; i++ {
					cell := ui.Column(c.Key(i)).Grow(1).Width(0).MinWidth(0)
					if i >= len(cards) {
						continue // an empty cell keeps the last row's cards as wide as the others
					}
					k := cards[i]
					cell.Children(func() {
						a.providerCard(c.Key(k.key), t, k.id, k.name, k.detail, k.warning, k.connected, k.open, k.remove)
					})
				}
			})
		}
	})
}

// providerCard is one provider's card: its tile and name on the left, with
// what it is or the model it translates with under it; on the right + to
// connect it, or, connected, Configure and Remove.
func (a *App) providerCard(c *ui.Context, t *ui.Theme, id, name, detail, warning string, connected bool, open, remove func()) {
	p := pal(t)
	kit.Group(c, t, func() {
		ui.Row(c).FillWidth().MinHeight(56).Padding(10, 14).Gap(12).AlignItems(ui.Center).Children(func() {
			providerTile(c, t, id, name, 32)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
					ui.Text(c, name).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine().MinWidth(0)
					if warning != "" {
						ui.Icon(c, iconAlertTriangle).FontSize(14).TextColor(p.Amber).Shrink(0).
							Label(warning).Tooltip(warning)
					}
				})
				if detail != "" {
					mono(ui.Text(c, detail)).FontSize(11).TextColor(p.Label3).SingleLine().Tooltip(detail)
				}
			})
			if !connected {
				kit.IconButton(c, t, iconPlus, a.trf("Connect %s", name), open).Tooltip(a.trf("Connect %s", name))
				return
			}
			kit.IconButton(c, t, iconSliders, a.trf("Configure %s", name), open)
			kit.DeleteButton(c, t, iconTrash, a.trf("Remove %s", name), remove)
		})
	})
}

// summaryProviderSelect chooses the AI provider summaries are written with.
func (a *App) summaryProviderSelect(c *ui.Context, t *ui.Theme) {
	if len(a.aiList) == 0 {
		ui.Text(c, a.tr("Add an AI provider first")).FontSize(13).TextColor(pal(t).Label3)
		return
	}
	selected := ""
	options := []kit.SelectOption[string]{{Value: "", Label: a.tr("None")}}
	for _, p := range a.aiList {
		options = append(options, kit.SelectOption[string]{Value: p.ID, Label: p.Name})
		if p.ID == a.sumCfg.Provider {
			selected = p.ID
		}
	}
	kit.Select(c, t, &selected, options, kit.SelectStyle{Name: a.tr("Summarize with"), Width: 200}, a.useSummaryProvider)
}

// summaryLanguageSelect chooses the target language summaries are written in,
// or Source language to follow the transcript's language.
func (a *App) summaryLanguageSelect(c *ui.Context, t *ui.Theme) {
	selected := a.sumCfg.Language
	options := make([]kit.SelectOption[string], 0, len(langs)+1)
	options = append(options, kit.SelectOption[string]{Value: "", Label: a.tr("Source language")})
	for _, l := range langs {
		options = append(options, kit.SelectOption[string]{Value: l.code, Label: l.name})
	}
	kit.Select(c, t, &selected, options, kit.SelectStyle{Name: a.tr("Summary language"), Width: 200}, a.setSummaryLanguage)
}

// summaryProvider is the AI provider summaries are written with, and whether
// there is one.
func (a *App) summaryProvider() (providers.AI, bool) {
	for _, p := range a.aiList {
		if p.ID == a.sumCfg.Provider && p.ID != "" {
			return p, true
		}
	}
	return providers.AI{}, false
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
	base, key := a.providerForm.BaseURL, a.providerForm.APIKey
	if strings.TrimSpace(base) == "" {
		a.providerModels, a.providerModelsErr = nil, ""
		return
	}
	a.providerModelsBusy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ids, err := providers.ListModels(ctx, base, key)
		a.update(func() {
			a.providerModelsBusy = false
			if a.providerForm.BaseURL != base || a.providerForm.APIKey != key {
				return // the form moved on; its next fetch decides
			}
			if err != nil {
				a.providerModels, a.providerModelsErr = nil, err.Error()
				return
			}
			a.providerModels, a.providerModelsErr = ids, ""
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
func (a *App) providerDialog(c *ui.Context, t *ui.Theme) {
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
	winW, _ := c.Size()
	a.modal(c, t, &a.providerFormOpen, min(460, winW-32), func() {
		ui.Row(c).FillWidth().AlignItems(ui.Start).Children(func() {
			providerTile(c, t, preset.ID, f.Name, 40)
			ui.Spacer(c)
			btn := kit.ButtonShell(c, "Close").Size(26, 26).Background(p.Fill).TextColor(p.Label2)
			btn.Children(func() { ui.Icon(c, iconClose).FontSize(13) })
			if btn.Clicked() {
				closeForm()
			}
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, title).FontSize(18).FontWeight(600).LetterSpacing(-0.2).TextColor(p.Label)
			switch {
			case isPreset && preset.NoKey:
				ui.Text(c, a.tr("It runs on this computer, so it needs no API key.")).FontSize(13).TextColor(p.Label3)
			case isPreset && keysURL != "":
				ui.Link(c, a.trf("Get a %s API key", preset.Name), keysURL).FontSize(13).TextColor(p.Label2).Underline()
			case !isPreset:
				ui.Text(c, a.tr("Any API that answers as OpenAI's does: chat completions and a model list.")).FontSize(13).TextColor(p.Label3)
			}
		})
		field := func(label string, build func()) {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(p.Label)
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
				ui.Row(c).Children(func() { picked = kit.Segmented(c, t, names, chosen, false) })
				if i := picked; i >= 0 && i != chosen {
					f.BaseURL = preset.Regions[i].BaseURL
					a.providerModels, a.providerModelsErr = nil, "" // the other station's list
				}
				mono(ui.Text(c, f.BaseURL)).FontSize(12).TextColor(p.Label3).SingleLine().Tooltip(f.BaseURL)
			})
		}
		if !isPreset {
			field(a.tr("Name"), func() {
				kit.Field(c, t, &f.Name, a.tr("Provider name"), nil).Placeholder(a.tr("Named for its address"))
			})
			field(a.tr("Address"), func() {
				mono(kit.Field(c, t, &f.BaseURL, a.tr("Provider address"), nil).
					Placeholder("https://api.example.com/v1")).FontSize(12)
			})
		}
		if !isPreset || !preset.NoKey {
			field(a.tr("API key"), func() {
				mono(kit.Field(c, t, &f.APIKey, a.tr("Provider API key"), iconKey).Password().
					Placeholder(a.tr("Paste your API key"))).FontSize(12)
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
			ui.Row(c).FillWidth().Gap(t.Space(2)).AlignItems(ui.Center).Children(func() {
				switch {
				case a.providerModelsErr != "":
					mono(kit.Field(c, t, &f.Model, a.tr("Provider model"), nil).
						Placeholder(a.tr("Or type the model's id"))).FontSize(12)
				case len(options) > 0:
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						kit.Select(c, t, &f.Model, options, kit.SelectStyle{Name: a.tr("Provider model")}, func(v string) { f.Model = v })
					})
				default:
					ui.Text(c, a.tr("Fetch the models to choose one.")).FontSize(12).TextColor(p.Label3).Grow(1).MinWidth(0)
				}
				fetch := kit.Button(c, t, kit.Secondary, iconRefresh, fetchLabel, false).Shrink(0).Disabled(why != "" || a.providerModelsBusy)
				if why != "" {
					fetch.Tooltip(why)
				}
				if fetch.Clicked() && why == "" && !a.providerModelsBusy {
					a.fetchProviderModels()
				}
			})
			if a.providerModelsErr != "" {
				mono(ui.Text(c, a.providerModelsErr)).FontSize(11).TextColor(p.RedInk).Selectable()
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
			if a.thinking.View(c, t, a.thinkingLabels(stops)) {
				f.Thinking = stops[a.thinking.Level()]
			}
			if warning := a.thinkingWarning(*f); warning != "" {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, iconAlertTriangle).FontSize(14).TextColor(p.Amber).Shrink(0)
					msg, _ := providers.RejectedThinking(f.BaseURL, f.Model, f.Thinking)
					ui.Text(c, warning).FontSize(12).TextColor(p.Label2).Grow(1).MinWidth(0).Tooltip(msg)
				})
			}
		})
		a.dialogFooter(c, t, nil, func() {
			if kit.Button(c, t, kit.Secondary, nil, a.tr("Cancel"), false).Clicked() {
				closeForm()
			}
			submit := a.tr("Connect")
			if f.ID != "" {
				submit = a.tr("Save provider")
			}
			complete := strings.TrimSpace(f.BaseURL) != "" && strings.TrimSpace(f.Model) != "" &&
				(!needsKey || strings.TrimSpace(f.APIKey) != "")
			save := kit.Button(c, t, kit.Primary, nil, submit, false).Disabled(!complete)
			if !complete {
				save.Tooltip(a.tr("Paste the API key and choose a model."))
			}
			if save.Clicked() && complete {
				a.saveProviderForm()
			}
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
		a.update(func() {
			if err != nil {
				a.setError(err)
				a.loadedTrans = false
				return
			}
			a.transCfg = cfg
		})
	}()
}

// useSummaryProvider writes summaries with an AI provider from now on, or,
// for "", with none.
func (a *App) useSummaryProvider(id string) {
	a.sumCfg.Provider = id
	go func() {
		cfg, err := a.Sum.UseProvider(id)
		a.update(func() {
			if err != nil {
				a.setError(err)
				a.loadedTrans = false
				return
			}
			a.sumCfg = cfg
		})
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
		a.update(func() {
			if err != nil {
				a.setError(err)
				a.loadedTrans = false
				return
			}
			a.sumCfg = cfg
		})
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

// ---------------------------------------------------------------- speakers

// speakersSettings is the library of voices heard across recordings.
func (a *App) speakersSettings(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.ASR == nil {
		ui.Text(c, a.tr("No speaker library is configured.")).FontSize(13).TextColor(p.Label3)
		return
	}
	if !a.loadedSpeakers {
		a.loadSpeakers()
		ui.Text(c, a.tr("Loading…")).FontSize(13).TextColor(p.Label3)
		return
	}
	if len(a.speakerLib) == 0 {
		kit.Group(c, t, func() {
			kit.GroupRow(c, t, true, a.tr("Speaker library"),
				a.tr("No speaker has been heard yet. Transcribe a recording with voices in it."), nil)
		})
		return
	}
	shown := 0
	kit.Group(c, t, func() {
		for _, sp := range a.speakerLib {
			if !strings.Contains(strings.ToLower(sp.Name), strings.ToLower(strings.TrimSpace(a.speakerQuery))) {
				continue
			}
			a.speakerLibraryRow(c.Key(speakerKey(sp)), t, sp, shown == 0)
			shown++
		}
		if shown == 0 {
			ui.Text(c, a.tr("Nothing matches that search.")).FontSize(13).TextColor(p.Label3).Padding(14, 16)
		}
	})
}

// speakerKey tells the library's rows apart: a voice by its id, a name given
// on recordings by the name.
func speakerKey(sp asr.Speaker) string {
	if sp.Named {
		return "name-" + sp.Name
	}
	return "voice-" + strconv.Itoa(sp.ID)
}

// speakerLibraryRow is one speaker: avatar, name, where they were heard, and
// what the library offers: rename (or name an unnamed voice) and forget. A
// name given on recordings says it has no voiceprint, so it names only those.
func (a *App) speakerLibraryRow(c *ui.Context, t *ui.Theme, sp asr.Speaker, first bool) {
	p := pal(t)
	row := ui.Row(c).FillWidth().MinHeight(58).Padding(10, 16).Gap(14).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
	}
	unnamed := !sp.Named && strings.HasPrefix(sp.Name, "Speaker ")
	row.Children(func() {
		kit.Avatar(c, speakerNumber(sp.Name, sp.ID), speakerLibraryInitials(sp.Name), 32)
		if a.speakerEditKey == speakerKey(sp) {
			input := ui.TextInput(c, &a.speakerEditText).Label(a.tr("Speaker name")).Grow(1).MinWidth(0)
			if input.Submitted() {
				a.saveLibrarySpeakerName(sp)
			}
			if kit.Button(c, t, kit.Primary, nil, a.tr("Save"), false).Clicked() {
				a.saveLibrarySpeakerName(sp)
			}
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, sp.Name).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine()
				switch {
				case unnamed:
					kit.Chip(c, t, kit.ChipNeutral, a.tr("Unnamed"))
				case sp.Named:
					kit.Chip(c, t, kit.ChipNeutral, a.tr("No voiceprint")).
						Tooltip(a.tr("Named on these recordings. Without the speaker models, new recordings can't recognise this voice."))
				}
			})
			ui.Text(c, a.speakerMeta(sp)).FontSize(12).TextColor(p.Label3).SingleLine()
		})
		var rename ui.Element
		if unnamed {
			rename = kit.Button(c, t, kit.Primary, nil, a.tr("Name it"), false)
		} else {
			rename = kit.Button(c, t, kit.Secondary, iconPencil, a.tr("Rename"), false)
		}
		if rename.Tooltip(a.tr("Rename this speaker everywhere")).Clicked() {
			a.speakerEditKey, a.speakerEditText = speakerKey(sp), sp.Name
			if unnamed {
				a.speakerEditText = ""
			}
		}
		forget := a.tr("Forget this voice")
		if sp.Named {
			forget = a.tr("Forget this name")
		}
		kit.DeleteButton(c, t, iconUserX, a.tr("Remove"), func() { a.removeSpeaker(sp) }).Tooltip(forget)
	})
}

// speakerMeta says how often and when a speaker was heard.
func (a *App) speakerMeta(sp asr.Speaker) string {
	if sp.Recordings == 0 {
		return a.tr("Not heard on a recording yet")
	}
	at := ""
	if parsed, err := time.Parse(time.RFC3339, sp.LastHeard); err == nil {
		at = a.date(parsed)
	}
	duration := speakerDuration(sp.DurationMs)
	if sp.Recordings == 1 {
		return a.trf("1 recording · %s · last heard %s", duration, at)
	}
	return a.trf("%d recordings · %s · last heard %s", sp.Recordings, duration, at)
}

// speakerDuration is a length as a person says it: hours and minutes.
func speakerDuration(ms int64) string {
	minutes := int(ms / 60000)
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%dh %02dm", minutes/60, minutes%60)
}

// speakerLibraryInitials is the avatar text: the first letters of a name, or
// the number an unnamed speaker goes by.
func speakerLibraryInitials(name string) string {
	if number, ok := strings.CutPrefix(name, "Speaker "); ok {
		return "S" + number
	}
	parts := strings.Fields(name)
	var initials strings.Builder
	for _, part := range parts[:min(2, len(parts))] {
		for _, r := range part {
			initials.WriteString(strings.ToUpper(string(r)))
			break
		}
	}
	return initials.String()
}

// loadSpeakers reads the library again.
func (a *App) loadSpeakers() {
	a.loadedSpeakers = true
	go func() {
		list, err := a.ASR.Speakers()
		a.update(func() {
			if err != nil {
				a.setError(err)
				return
			}
			a.speakerLib = list
		})
	}()
}

// saveLibrarySpeakerName renames one speaker everywhere: a voice wherever it
// was heard, a name given on recordings on each that carries it.
func (a *App) saveLibrarySpeakerName(sp asr.Speaker) {
	name := strings.TrimSpace(a.speakerEditText)
	if name == "" {
		a.setError(fmt.Errorf("speaker name cannot be empty"))
		return
	}
	go func() {
		rename := func() error { return a.ASR.RenameSpeaker(sp.ID, name) }
		if sp.Named {
			rename = func() error { return a.ASR.RenameNamed(sp.Name, name) }
		}
		if err := rename(); err != nil {
			a.update(func() { a.setError(err) })
			return
		}
		a.update(func() {
			for i := range a.speakerLib {
				if speakerKey(a.speakerLib[i]) == speakerKey(sp) {
					a.speakerLib[i].Name = name
				}
			}
			if sp.Named {
				a.trLoaded = false // the transcript shown may carry the name
			} else if a.transcript.SpeakerNames != nil {
				a.transcript.SpeakerNames[sp.ID] = name
			}
			a.speakerEditKey, a.speakerEditText = "", ""
		})
	}()
}

// removeSpeaker forgets a voice, or a name given on recordings; transcripts
// keep their lines.
func (a *App) removeSpeaker(sp asr.Speaker) {
	go func() {
		remove := func() error { return a.ASR.RemoveSpeaker(sp.ID) }
		if sp.Named {
			remove = func() error { return a.ASR.RemoveNamed(sp.Name) }
		}
		if err := remove(); err != nil {
			a.update(func() { a.setError(err) })
			return
		}
		a.update(func() {
			a.loadedSpeakers = false
			if sp.Named {
				a.trLoaded = false
			}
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
	{"Speech & translation", settingsTranslate, tabSpeech},
	{"Logs", settingsLogs, tabLogs},
	{"About", settingsAbout, tabAbout},
}

// settingsSectionSelect chooses the section where the window is too narrow for
// the list beside the page.
func (a *App) settingsSectionSelect(c *ui.Context, t *ui.Theme) {
	tab := a.settingsTab
	options := make([]kit.SelectOption[int], len(settingsPanes))
	for i, pane := range settingsPanes {
		options[i] = kit.SelectOption[int]{Value: pane.tab, Label: a.tr(pane.label)}
	}
	kit.Select(c, t, &tab, options, kit.SelectStyle{Name: a.tr("Settings"), Width: 0}, func(tab int) { a.settingsTab = tab })
}

// settingsSidebar fills the mode-list column while Settings is open: the
// sections as rows. Settings closes from its toolbar.
func (a *App) settingsSidebar(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).Width(sidebarWidth).Shrink(0).Padding(0, 10, 10, 10).
		Background(p.Window).BorderWidth(0, 1, 0, 0).BorderColor(p.Separator).Children(func() {
		ui.Row(c).Padding(16, 8, 6, 8).DragWindow().Children(func() {
			ui.Text(c, a.tr("Settings")).FontSize(20).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for _, pane := range settingsPanes {
				on := a.settingsTab == pane.tab
				row := ui.ButtonBase(c.Key("settings-"+pane.label)).Label(a.tr(pane.label)).Role(ui.RoleTab).Checked(on).
					FillWidth().Height(32).Padding(0, 8).Gap(10).Radius(kit.RadiusItem).AlignItems(ui.Center).
					Justify(ui.Start).Cursor(ui.CursorPointer)
				switch {
				case on:
					row.Background(p.Selected)
				case row.Hovered():
					row.Background(p.Hover)
				}
				row.Children(func() {
					// As the rail: the outline, the filled shape in blue when open, and
					// the same 22px as the coloured tiles were.
					shape, ink := pane.icon.outline, p.Label2
					if on {
						shape, ink = pane.icon.filled, p.Accent
					}
					ui.Column(c).Size(18, 18).Center().Shrink(0).Children(func() {
						ui.Icon(c, shape).FontSize(16).TextColor(ink)
					})
					text := ui.Text(c, a.tr(pane.label)).FontSize(13).TextColor(p.Label).SingleLine()
					if on {
						text.FontWeight(600)
					}
				})
				if row.Clicked() {
					a.settingsTab = pane.tab
				}
			}
		})
	})
}

// overlayGroup is the overlay's look and behaviour, on the Live Subtitles
// page and in Settings.
func (a *App) overlayGroup(c *ui.Context, t *ui.Theme) {
	kit.Group(c, t, func() {
		show := !a.subHideOriginal
		kit.GroupRow(c, t, true, a.tr("Show original line"), "", func() {
			kit.Switch(c, t, &show, a.tr("Show original line"))
		})
		a.subHideOriginal = !show
		locked := a.subLocked
		kit.GroupRow(c, t, false, a.tr("Lock in place"),
			a.tr("The subtitles never take the mouse. Rest the pointer on them to show Unlock."), func() {
				kit.Switch(c, t, &locked, a.tr("Lock in place"))
			})
		if locked != a.subLocked {
			a.setSubtitlesLocked(locked)
		}
		kit.GroupRow(c, t, false, a.tr("Position"),
			a.tr("Rest the pointer on the subtitles, then drag them to move them, or drag an edge to resize them."), func() {
				reset := kit.Button(c, t, kit.Secondary, nil, a.tr("Reset"), false).Label(a.tr("Reset the subtitles' position"))
				if a.ov.place == defaultOverlayPlace {
					reset.Disabled(true).Tooltip(a.tr("The subtitles are where they start."))
				}
				if reset.Clicked() && a.ov.place != defaultOverlayPlace {
					a.resetOverlayPlace()
				}
			})
	})
}
