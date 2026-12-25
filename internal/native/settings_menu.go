package native

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/providers"
	"ottr/internal/settings"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

// asrModelSubmenu lists the installed speech recognition models under a Model
// submenu, shared by playback's transcription menu and the recorder's captions.
func (a *App) asrModelSubmenu(mn *ui.Menu, t *ui.Theme) {
	mn.Submenu(a.tr("Model"), func(sub *ui.Menu) {
		installed := 0
		for _, info := range a.modelList {
			if !info.Installed {
				continue
			}
			installed++
			kit.MenuChoice(sub, t, info.Name, info.Path == a.modelInUse).OnClick(func() {
				defer kit.Changed()
				if info.Path != a.modelInUse {
					a.modelInUse = info.Path
					a.useModel(info)
					a.redrawMain()
				}
			})
		}
		if installed == 0 {
			label := a.tr("No model installed")
			if a.modelLoading {
				label = a.tr("Looking for models…")
			}
			sub.Item(label).Disabled(true)
		}
	})
}

// translatorModelSubmenu lists the translators under a Model submenu, shared
// by playback's translation menu and the recorder's live translation menu.
// Local models expand to the installed model names, and each AI provider
// expands to its use action, model list and thinking level, so the menu picks
// the real model rather than only the provider.
func (a *App) translatorModelSubmenu(mn *ui.Menu, t *ui.Theme, onChange func()) {
	mn.Submenu(a.tr("Model"), func(sub *ui.Menu) {
		inUse := a.translatorInUse()
		if a.Trans != nil {
			if !a.localTransLoaded {
				a.loadLocalTransModels()
			}
			installed := 0
			for _, o := range a.localTransModels {
				if o.Installed {
					installed++
				}
			}
			sub.Submenu(a.tr("Local"), func(local *ui.Menu) {
				if installed == 0 {
					local.Item(a.tr("No local models installed")).Disabled(true)
				} else {
					active, hasActive := a.activeLocalTransModel()
					for _, offer := range a.localTransModels {
						if !offer.Installed {
							continue
						}
						on := inUse == translate.ProviderLocal && hasActive && active.ID == offer.ID
						offer := offer
						kit.MenuChoice(local, t, offer.Name, on).OnClick(func() {
							defer kit.Changed()
							if inUse != translate.ProviderLocal || !hasActive || active.ID != offer.ID {
								a.useLocalTransModel(offer)
								if onChange != nil {
									onChange()
								}
							}
						})
					}
				}
				local.Separator()
				local.Item(a.tr("Manage local models…")).OnClick(func() {
					defer kit.Changed()

					a.settingsTab = tabTranslate
					a.openSettings()
				})
			})
		}
		kit.MenuChoice(sub, t, "Index-Translate", inUse == translate.ProviderIndex).OnClick(func() {
			defer kit.Changed()
			if inUse != translate.ProviderIndex {
				a.useTranslator(translate.ProviderIndex)
				if onChange != nil {
					onChange()
				}
			}
		})
		if len(a.aiList) > 0 {
			sub.Separator()
		}
		for _, p := range a.aiList {
			p := p
			sub.Submenu(p.Name, func(pm *ui.Menu) {
				a.providerChoiceSubmenu(pm, t, p, inUse == p.ID, false, onChange)
			})
		}
		sub.Separator()
		sub.Item(a.tr("Add AI provider…")).OnClick(func() {
			defer kit.Changed()

			a.settingsTab = tabTranslate
			a.openSettings()
		})
	})
}

// providerChoiceSubmenu is one AI provider's submenu in a model menu: use it,
// pick one of its models, pick its thinking level, or open its settings. It
// serves both translation and summaries; choosing a model or level also makes
// the provider the current one for that feature.
func (a *App) providerChoiceSubmenu(pm *ui.Menu, t *ui.Theme, p providers.AI, active, forSummary bool, onChange func()) {
	kit.MenuChoice(pm, t, a.trf("Use %s", p.Name), active).OnClick(func() {
		defer kit.Changed()
		if !active {
			if forSummary {
				a.useSummaryProvider(p.ID)
			} else {
				a.useTranslator(p.ID)
			}
			if onChange != nil {
				onChange()
			}
		}
	})
	pm.Separator()
	models, busy, errText := a.providerMenuModelList(p)
	pm.Submenu(a.tr("Model"), func(mm *ui.Menu) {
		seen := map[string]bool{}
		add := func(name string) {
			if strings.TrimSpace(name) == "" || seen[name] {
				return
			}
			seen[name] = true
			chosen := active && p.Model == name
			kit.MenuChoice(mm, t, name, chosen).OnClick(func() {
				defer kit.Changed()
				if p.Model == name && active {
					return
				}
				a.chooseProviderModel(p, name, forSummary)
				if onChange != nil {
					onChange()
				}
			})
		}
		// The saved model is always available, even before the endpoint's
		// list arrives or when it cannot be fetched.
		add(p.Model)
		for _, m := range models {
			add(m)
		}
		if busy {
			mm.Separator()
			mm.Item(a.tr("Fetching models…")).Disabled(true)
		} else if errText != "" {
			mm.Separator()
			mm.Item(a.tr("Could not fetch models")).Disabled(true)
		} else if len(models) == 0 {
			mm.Separator()
			mm.Item(a.tr("Fetch models")).OnClick(func() {
				defer kit.Changed()
				a.clearProviderMenuModels(p)
				a.providerMenuModelList(p)
			})
		}
		mm.Separator()
		mm.Item(a.trf("Configure %s", p.Name)).OnClick(func() {
			defer kit.Changed()
			a.settingsTab = tabTranslate
			a.openSettings()
		})
	})
	stops := providers.ThinkingStops(p.BaseURL)
	if len(stops) > 1 {
		pm.Submenu(a.tr("Thinking"), func(tm *ui.Menu) {
			for _, level := range stops {
				level := level
				name := a.tr(thinkingNames[level])
				kit.MenuChoice(tm, t, name, active && p.Thinking == level).OnClick(func() {
					defer kit.Changed()
					if p.Thinking == level && active {
						return
					}
					a.chooseProviderThinking(p, level, forSummary)
					if onChange != nil {
						onChange()
					}
				})
			}
		})
	}
	pm.Separator()
	pm.Item(a.trf("Configure %s", p.Name)).OnClick(func() {
		defer kit.Changed()
		a.settingsTab = tabTranslate
		a.openSettings()
	})
}

// providerMenuKey identifies a provider's endpoint and key, so model lists
// fetched for one are shared with the same provider in the menu.
func providerMenuKey(base, key string) string {
	return strings.TrimRight(strings.TrimSpace(base), "/") + "\x00" + strings.TrimSpace(key)
}

// providerMenuModelList returns the provider's fetched model list, starting a
// fetch in the background when none is cached yet.
func (a *App) providerMenuModelList(p providers.AI) (models []string, busy bool, errText string) {
	key := providerMenuKey(p.BaseURL, p.APIKey)
	a.providerMenuMu.Lock()
	if a.providerMenuModels == nil {
		a.providerMenuModels = map[string][]string{}
		a.providerMenuBusy = map[string]bool{}
		a.providerMenuErr = map[string]string{}
	}
	if ids, ok := a.providerMenuModels[key]; ok {
		out := append([]string(nil), ids...)
		a.providerMenuMu.Unlock()
		return out, false, ""
	}
	if e := a.providerMenuErr[key]; e != "" {
		a.providerMenuMu.Unlock()
		return nil, false, e
	}
	if a.providerMenuBusy[key] {
		a.providerMenuMu.Unlock()
		return nil, true, ""
	}
	a.providerMenuBusy[key] = true
	a.providerMenuMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ids, err := providers.ListModelsWithHeaders(ctx, p.BaseURL, p.APIKey, p.Headers)
		a.providerMenuMu.Lock()
		defer a.providerMenuMu.Unlock()
		delete(a.providerMenuBusy, key)
		if err != nil {
			a.providerMenuErr[key] = err.Error()
			return
		}
		if ids == nil {
			ids = []string{}
		}
		slices.Sort(ids)
		a.providerMenuModels[key] = ids
		delete(a.providerMenuErr, key)
	}()
	return nil, true, ""
}

func (a *App) clearProviderMenuModels(p providers.AI) {
	key := providerMenuKey(p.BaseURL, p.APIKey)
	a.providerMenuMu.Lock()
	delete(a.providerMenuModels, key)
	delete(a.providerMenuErr, key)
	a.providerMenuMu.Unlock()
}

// rememberProviderModels keeps the model list the provider dialog fetched, so
// the Translation menu already has it.
func (a *App) rememberProviderModels(base, key string, ids []string) {
	cacheKey := providerMenuKey(base, key)
	cp := append([]string(nil), ids...)
	slices.Sort(cp)
	a.providerMenuMu.Lock()
	if a.providerMenuModels == nil {
		a.providerMenuModels = map[string][]string{}
		a.providerMenuBusy = map[string]bool{}
		a.providerMenuErr = map[string]string{}
	}
	a.providerMenuModels[cacheKey] = cp
	delete(a.providerMenuErr, cacheKey)
	a.providerMenuMu.Unlock()
}

// chooseProviderModel saves a provider with model and makes that provider the
// translator (or summarizer when forSummary), so choosing a model in the menu
// takes effect at once.
func (a *App) chooseProviderModel(p providers.AI, model string, forSummary bool) {
	if a.Trans == nil {
		return
	}
	p.Model = model
	a.activateProviderConfig(p, forSummary)
}

// chooseProviderThinking saves a provider with a thinking level and makes it
// the translator (or summarizer when forSummary), so a chosen level applies at
// once.
func (a *App) chooseProviderThinking(p providers.AI, level string, forSummary bool) {
	if a.Trans == nil {
		return
	}
	p.Thinking = level
	a.activateProviderConfig(p, forSummary)
}

func (a *App) activateProviderConfig(p providers.AI, forSummary bool) {
	if forSummary {
		a.sumCfg.Provider = p.ID
	} else {
		a.transCfg.Provider = p.ID
	}
	for i := range a.aiList {
		if a.aiList[i].ID == p.ID {
			a.aiList[i] = p
		}
	}
	go func() {
		saved, err := a.Trans.AI().Save(p)
		var cfg translate.Settings
		var scfg summary.Settings
		if err == nil {
			if forSummary {
				scfg, err = a.Sum.UseProvider(saved.ID)
			} else {
				cfg, err = a.Trans.UseProvider(saved.ID)
			}
		}
		if err != nil {
			a.update(func() {
				a.setError(err)
				a.loadedTrans = false
			})
			return
		}
		a.updateQuiet(func() {
			if forSummary {
				a.sumCfg = scfg
			} else {
				a.transCfg = cfg
			}
			for i := range a.aiList {
				if a.aiList[i].ID == saved.ID {
					a.aiList[i] = saved
				}
			}
		})
	}()
}

// transcriptionMenu is the transcript's dropdown: the speech recognition
// model and the language the file is transcribed in, each a submenu.
func (a *App) transcriptionMenu(t *ui.Theme, m library.Media) {
	if !a.modelLoaded {
		a.loadModels()
	}
	btn := kit.IconButton(t, iconWaveform, a.tr("Transcription"), nil)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		a.asrModelSubmenu(mn, t)
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			names, codes := a.langChoices()
			cur := langCode(a.lang)
			for i, name := range names {
				kit.MenuChoice(sub, t, name, codes[i] == cur).OnClick(func() {
					defer kit.Changed()
					if codes[i] != cur {
						a.setLanguage(m.ID, codes[i])
					}
				})
			}
		})
	})
}

// translationMenu is the translation's dropdown: the model that translates
// and the language translated into, Source language keeping only the
// transcript. It is in the accent while the translation shows.
func (a *App) translationMenu(t *ui.Theme, m library.Media) {
	if !a.loadedTrans {
		a.loadTransSettings()
	}
	btn := kit.IconButton(t, iconLanguages, a.tr("Translation"), nil)
	if a.showTranslation {
		btn.Style(s.TextColor(pal(t).Accent))
	}
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		// The translators of Settings › Speech & translation, then the way to connect an
		// AI provider: the page's cards.
		a.translatorModelSubmenu(mn, t, nil)
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			kit.MenuChoice(sub, t, a.tr("Source language"), !a.showTranslation).OnClick(func() {
				defer kit.Changed()
				if a.showTranslation {
					a.setTranslationVisible(m, false)
				}
			})
			sub.Separator()
			for _, l := range langs {
				on := a.showTranslation && l.code == a.transLang
				kit.MenuChoice(sub, t, l.name, on).OnClick(func() {
					defer kit.Changed()
					if !on {
						a.trLang = l.code
						if l.code != a.transLang {
							a.transLang = ""
							a.trans = translate.Translation{}
						}
						a.setTranslationVisible(m, true)
					}
				})
			}
		})
	})
	if a.transLoading || a.jobRunning(jobs.KindTranslate) {
		spinner(t, a.tr("Translating"), 12)
	}
}

// summaryModelMenu is the summary tab's model dropdown, with the same
// expandable Local and AI-provider submenus as the translation menu: local
// Qwen models by name, and each provider's model list and thinking levels.
func (a *App) summaryModelMenu(t *ui.Theme) {
	if !a.loadedTrans {
		a.loadTransSettings()
	}
	if !a.localTransLoaded {
		a.loadLocalTransModels()
	}
	btn := kit.IconButton(t, iconProvider, a.tr("Model"), nil)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		var llms []translate.LocalModelOffer
		for _, o := range a.localTransModels {
			if o.Installed && o.LLM {
				llms = append(llms, o)
			}
		}
		mn.Submenu(a.tr("Local"), func(local *ui.Menu) {
			selected, hasSelected := a.summaryLocalLLM()
			if len(llms) == 0 {
				local.Item(a.tr("No local models installed")).Disabled(true)
			} else {
				for _, offer := range llms {
					offer := offer
					on := a.sumCfg.Provider == summary.ProviderLocal && hasSelected && selected.ID == offer.ID
					kit.MenuChoice(local, t, offer.Name, on).OnClick(func() {
						defer kit.Changed()
						if a.sumCfg.Provider == summary.ProviderLocal && hasSelected && selected.ID == offer.ID {
							return
						}
						a.useSummaryLocalModel(offer)
					})
				}
			}
			local.Separator()
			local.Item(a.tr("Manage local models…")).OnClick(func() {
				defer kit.Changed()
				a.settingsTab = tabTranslate
				a.openSettings()
			})
		})
		if len(a.aiList) > 0 {
			mn.Separator()
			for _, p := range a.aiList {
				p := p
				mn.Submenu(p.Name, func(pm *ui.Menu) {
					a.providerChoiceSubmenu(pm, t, p, a.sumCfg.Provider == p.ID, true, nil)
				})
			}
		} else if len(llms) == 0 {
			mn.Separator()
			mn.Item(a.tr("Add an AI provider first")).Disabled(true)
		}
		mn.Separator()
		mn.Item(a.tr("Add AI provider…")).OnClick(func() {
			defer kit.Changed()

			a.settingsTab = tabTranslate
			a.openSettings()
		})
	})
}

// summaryLanguageMenu is the summary tab's output language dropdown.
func (a *App) summaryLanguageMenu(t *ui.Theme) {
	current := a.tr("Source language")
	if a.sumCfg.Language != "" {
		if name := langName(a.sumCfg.Language); name != "" {
			current = name
		}
	}
	btn := kit.IconButton(t, iconLanguages, a.tr("Language"), nil).
		Tooltip(a.tr("Summary language") + " · " + current)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		kit.MenuChoice(mn, t, a.tr("Source language"), a.sumCfg.Language == "").OnClick(func() {
			defer kit.Changed()
			if a.sumCfg.Language != "" {
				a.setSummaryLanguage("")
			}
		})
		mn.Separator()
		for _, l := range langs {
			kit.MenuChoice(mn, t, l.name, l.code == a.sumCfg.Language).OnClick(func() {
				defer kit.Changed()
				if l.code != a.sumCfg.Language {
					a.setSummaryLanguage(l.code)
				}
			})
		}
	})
}

func (a *App) subtitleSize() float32 {
	if a.subtitleFontSize <= 0 {
		return 14
	}
	return a.subtitleFontSize
}

func (a *App) setDefaultLanguage(code string, m *library.Media) {
	a.defaultLanguage = code
	if a.sel == 0 {
		a.lang = langCode(code)
	}
	if a.Prefs != nil {
		go a.Prefs.Set(settings.TranscriptionLanguage, code)
	}
	if m != nil {
		a.setLanguage(m.ID, code)
	}
}
