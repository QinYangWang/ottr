package native

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/settings"
	"ottr/internal/translate"

	"ottr/internal/summary"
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
func (a *App) translatorModelSubmenu(mn *ui.Menu, t *ui.Theme, onChange func()) {
	mn.Submenu(a.tr("Model"), func(sub *ui.Menu) {
		inUse := a.translatorInUse()
		for i, tr := range a.translators() {
			if i > 0 && tr.ai && !a.translators()[i-1].ai {
				sub.Separator()
			}
			kit.MenuChoice(sub, t, tr.name, tr.id == inUse).OnClick(func() {
				defer kit.Changed()
				if tr.id != inUse {
					a.useTranslator(tr.id)
					if onChange != nil {
						onChange()
					}
				}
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

// summaryModelMenu is the summary tab's AI model dropdown.
func (a *App) summaryModelMenu(t *ui.Theme) {
	if !a.loadedTrans {
		a.loadTransSettings()
	}
	btn := kit.IconButton(t, iconSparkles, a.tr("Model"), nil)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if local, ok := a.activeLocalLLM(); ok {
			kit.MenuChoice(mn, t, a.trf("Local Qwen · %s", local.Name), a.sumCfg.Provider == summary.ProviderLocal).OnClick(func() {
				defer kit.Changed()
				if a.sumCfg.Provider != summary.ProviderLocal {
					a.useSummaryProvider(summary.ProviderLocal)
				}
			})
			if len(a.aiList) > 0 {
				mn.Separator()
			}
		}
		for _, p := range a.aiList {
			kit.MenuChoice(mn, t, p.Name, p.ID == a.sumCfg.Provider).OnClick(func() {
				defer kit.Changed()
				if p.ID != a.sumCfg.Provider {
					a.useSummaryProvider(p.ID)
				}
			})
		}
		if len(a.aiList) == 0 {
			if _, ok := a.activeLocalLLM(); !ok {
				mn.Item(a.tr("Add an AI provider first")).Disabled(true)
			}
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
