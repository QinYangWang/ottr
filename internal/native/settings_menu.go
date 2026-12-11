package native

import (
	"github.com/egoist/mygo/ui"

	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/settings"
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
			if kit.MenuChoice(sub, t, info.Name, info.Path == a.modelInUse).Chosen() && info.Path != a.modelInUse {
				a.modelInUse = info.Path
				a.useModel(info)
				a.redrawMain()
			}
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
			if kit.MenuChoice(sub, t, tr.name, tr.id == inUse).Chosen() && tr.id != inUse {
				a.useTranslator(tr.id)
				if onChange != nil {
					onChange()
				}
			}
		}
		sub.Separator()
		if sub.Item(a.tr("Add AI provider…")).Chosen() {
			a.settingsTab = tabTranslate
			a.openSettings()
		}
	})
}

// transcriptionMenu is the transcript's dropdown: the speech recognition
// model and the language the file is transcribed in, each a submenu.
func (a *App) transcriptionMenu(c *ui.Context, t *ui.Theme, m library.Media) {
	if !a.modelLoaded {
		a.loadModels()
	}
	btn := kit.IconButton(c, t, iconWaveform, a.tr("Transcription"), nil)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		a.asrModelSubmenu(mn, t)
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			names, codes := a.langChoices()
			cur := langCode(a.lang)
			for i, name := range names {
				if kit.MenuChoice(sub, t, name, codes[i] == cur).Chosen() && codes[i] != cur {
					a.setLanguage(m.ID, codes[i])
				}
			}
		})
	})
}

// translationMenu is the translation's dropdown: the model that translates
// and the language translated into, Source language keeping only the
// transcript. It is in the accent while the translation shows.
func (a *App) translationMenu(c *ui.Context, t *ui.Theme, m library.Media) {
	btn := kit.IconButton(c, t, iconLanguages, a.tr("Translation"), nil)
	if a.showTranslation {
		btn.TextColor(pal(t).Accent)
	}
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		// The translators of Settings › Speech & translation, then the way to connect an
		// AI provider: the page's cards.
		a.translatorModelSubmenu(mn, t, nil)
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			if kit.MenuChoice(sub, t, a.tr("Source language"), !a.showTranslation).Chosen() && a.showTranslation {
				a.setTranslationVisible(m, false)
			}
			sub.Separator()
			for _, l := range langs {
				on := a.showTranslation && l.code == a.transLang
				if kit.MenuChoice(sub, t, l.name, on).Chosen() && !on {
					a.trLang = l.code
					if l.code != a.transLang {
						a.transLang = ""
						a.trans = translate.Translation{}
					}
					a.setTranslationVisible(m, true)
				}
			}
		})
	})
	if a.transLoading || a.jobRunning(jobs.KindTranslate) {
		spinner(c, t, a.tr("Translating"), 12)
	}
}

// summaryModelMenu is the summary tab's AI model dropdown.
func (a *App) summaryModelMenu(c *ui.Context, t *ui.Theme) {
	btn := kit.IconButton(c, t, iconSparkles, a.tr("Model"), nil)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		for _, p := range a.aiList {
			if kit.MenuChoice(mn, t, p.Name, p.ID == a.sumCfg.Provider).Chosen() && p.ID != a.sumCfg.Provider {
				a.useSummaryProvider(p.ID)
			}
		}
		if len(a.aiList) == 0 {
			mn.Item(a.tr("Add an AI provider first")).Disabled(true)
		}
		mn.Separator()
		if mn.Item(a.tr("Add AI provider…")).Chosen() {
			a.settingsTab = tabTranslate
			a.openSettings()
		}
	})
}

// summaryLanguageMenu is the summary tab's output language dropdown.
func (a *App) summaryLanguageMenu(c *ui.Context, t *ui.Theme) {
	current := a.tr("Source language")
	if a.sumCfg.Language != "" {
		if name := langName(a.sumCfg.Language); name != "" {
			current = name
		}
	}
	btn := kit.IconButton(c, t, iconLanguages, a.tr("Language"), nil).
		Tooltip(a.tr("Summary language") + " · " + current)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
		if !a.loadedTrans {
			a.loadTransSettings()
		}
		if kit.MenuChoice(mn, t, a.tr("Source language"), a.sumCfg.Language == "").Chosen() && a.sumCfg.Language != "" {
			a.setSummaryLanguage("")
		}
		mn.Separator()
		for _, l := range langs {
			if kit.MenuChoice(mn, t, l.name, l.code == a.sumCfg.Language).Chosen() && l.code != a.sumCfg.Language {
				a.setSummaryLanguage(l.code)
			}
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
