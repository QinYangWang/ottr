package native

import (
	"github.com/egoist/mygo/ui"

	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
	"ottr/internal/settings"
	"ottr/internal/translate"
)

// transcriptionMenu is the transcript's dropdown: the speech recognition
// model and the language the file is transcribed in, each a submenu.
func (a *App) transcriptionMenu(c *ui.Context, t *ui.Theme, m library.Media) {
	if !a.modelLoaded {
		a.loadModels()
	}
	btn := kit.IconButton(c, t, iconWaveform, a.tr("Transcription"), nil)
	kit.MenuButton(btn, t, func(mn *ui.Menu) {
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
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			names, codes := a.langChoices()
			for i, name := range names {
				if kit.MenuChoice(sub, t, name, codes[i] == a.lang).Chosen() && codes[i] != a.lang {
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
		mn.Submenu(a.tr("Model"), func(sub *ui.Menu) {
			inUse := a.translatorInUse()
			for i, tr := range a.translators() {
				if i > 0 && tr.ai && !a.translators()[i-1].ai {
					sub.Separator()
				}
				if kit.MenuChoice(sub, t, tr.name, tr.id == inUse).Chosen() && tr.id != inUse {
					a.useTranslator(tr.id)
				}
			}
			sub.Separator()
			if sub.Item(a.tr("Add AI provider…")).Chosen() {
				a.settingsTab = tabSpeech
				a.openSettings()
			}
		})
		mn.Submenu(a.tr("Language"), func(sub *ui.Menu) {
			if kit.MenuChoice(sub, t, a.tr("Source language"), !a.showTranslation).Chosen() && a.showTranslation {
				a.setTranslationVisible(m, false)
			}
			sub.Separator()
			for _, l := range langs {
				on := a.showTranslation && l.code == a.trLang
				if kit.MenuChoice(sub, t, l.name, on).Chosen() && !on {
					if l.code != a.trLang {
						a.trLang = l.code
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

func (a *App) subtitleSize() float32 {
	if a.subtitleFontSize <= 0 {
		return 14
	}
	return a.subtitleFontSize
}

func (a *App) setDefaultLanguage(code string, m *library.Media) {
	a.defaultLanguage, a.lang = code, code
	if a.Prefs != nil {
		go a.Prefs.Set(settings.TranscriptionLanguage, code)
	}
	if m != nil {
		a.setLanguage(m.ID, code)
	}
}
