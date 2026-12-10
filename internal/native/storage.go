package native

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/models"
	"ottr/internal/native/kit"
	"ottr/internal/settings"
)

// Where Ottr keeps things, as Settings changes it: the recordings, the
// subtitles saved as .srt, the database (General), and the models
// (Transcription). Each folder moves what it holds with it.

// storageGroup is General's Storage group: the recordings folder, subtitles
// saved with their video, and the database's folder, each with what changes
// it, then how far a move has come, or the restart a moved database waits
// for.
func (a *App) storageGroup(c *ui.Context, t *ui.Theme) {
	if !a.subtitlesLoaded {
		a.subtitlesLoaded = true
		if a.Prefs != nil {
			a.subtitlesOff = !settings.SubtitlesOn(a.Prefs.Get(settings.SubtitlesWithVideo))
		}
	}
	busy := a.storageBusy != ""
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		kit.Label(c, t, a.tr("Storage"))
		kit.Group(c, t, func() {
			if a.Rec != nil {
				kit.GroupPathRow(c, t, true, a.tr("Recordings"), a.tr("Recordings already there move with the folder."), func() {
					a.storagePath(c, t, a.Rec.Dir)
				}, func() {
					change := kit.Button(c, t, kit.Secondary, nil, a.tr("Change"), false).Label(a.tr("Change the recordings folder"))
					switch {
					case a.recording:
						change.Disabled(true).Tooltip(a.tr("Stop the recording first."))
					case busy:
						change.Disabled(true).Tooltip(a.tr("Another folder is moving."))
					}
					if change.Clicked() && !a.recording && !busy {
						a.pickFolder(a.tr("Choose the recordings folder"), a.Rec.Dir, a.moveRecordings)
					}
				})
			}
			kit.GroupRow(c, t, a.Rec == nil, a.tr("Save subtitles with the video"),
				a.tr("Finished transcripts and translations are saved as .srt files beside the video, with its name, so players load them. Export opens there too."), func() {
					on := !a.subtitlesOff
					kit.Switch(c, t, &on, a.tr("Save subtitles with the video"))
					if on == a.subtitlesOff {
						a.setSubtitlesWithVideo(on)
					}
				})
			if a.DataPath != "" {
				kit.GroupPathRow(c, t, false, a.tr("App data"), a.tr("Ottr uses the new folder as soon as the database moves."), func() {
					a.storagePath(c, t, filepath.Dir(a.DataPath))
				}, func() {
					move := kit.Button(c, t, kit.Secondary, nil, a.tr("Move"), false).Label(a.tr("Move the app data"))
					switch {
					case a.dataMovedTo != "":
						move.Disabled(true).Tooltip(a.tr("Restart Ottr before moving app data again."))
					case busy:
						move.Disabled(true).Tooltip(a.tr("Another folder is moving."))
					}
					if move.Clicked() && a.dataMovedTo == "" && !busy {
						a.pickFolder(a.tr("Choose the app data folder"), filepath.Dir(a.DataPath), a.moveData)
					}
				})
			}
			if busy && a.storageBusy != "models" {
				a.storageProgressRow(c, t)
			}
			if a.dataMovedTo != "" {
				kit.GroupRow(c, t, false, a.trf("App data moved to %s.", filepath.Dir(a.dataMovedTo)),
					a.tr("Ottr deletes the old copy on its next start."), func() {
						if kit.Button(c, t, kit.Primary, nil, a.tr("Restart now"), false).Clicked() && a.win != nil {
							mygo.App.Relaunch()
						}
					})
			}
		})
	})
}

// storagePath is a folder as a storage row shows it: as the system writes it
// (displayPath), cut short at the end where it is long, whole on hover.
func (a *App) storagePath(c *ui.Context, t *ui.Theme, dir string) {
	mono(ui.Text(c, displayPath(dir))).FontSize(12).TextColor(pal(t).Label2).SingleLine().MaxWidth(320).MinWidth(0).Shrink(1).
		Margin(0, 8, 0, 0).Tooltip(dir)
}

// storageProgressRow is how far the folder moving has come.
func (a *App) storageProgressRow(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	kit.GroupDivider(c, t, 14)
	ui.Row(c).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.tr("Moving…")).FontSize(13).TextColor(p.Label2).Grow(1)
		meter(c, t, float32(a.storageProgress), 160)
		mono(ui.Text(c, a.trf("%d%%", int(a.storageProgress*100)))).FontSize(12).TextColor(p.Label2).Width(36).
			TextAlign(ui.End)
	})
}

// pickFolder asks for a folder, starting at current, and gives it to then.
func (a *App) pickFolder(title, current string, then func(dir string)) {
	if a.win == nil {
		return // no dialogs under test
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: title, DefaultPath: current, Directory: true, CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() { then(paths[0]) })
	}()
}

// moving runs move off the UI thread, showing how far it has come; done runs
// on the UI thread when it succeeded.
func (a *App) moving(kind string, move func(progress func(float64)) error, done func()) {
	a.storageBusy, a.storageProgress = kind, 0
	go func() {
		err := move(func(f float64) { a.update(func() { a.storageProgress = f }) })
		a.update(func() {
			a.storageBusy = ""
			if err != nil {
				a.setError(err)
				return
			}
			done()
		})
	}()
}

// moveRecordings makes dir the recordings folder, moving the recordings
// there and pointing the library at them.
func (a *App) moveRecordings(dir string) {
	if a.Rec == nil || a.recording || a.storageBusy != "" {
		return
	}
	from := a.Rec.Dir
	a.moving("recordings", func(progress func(float64)) error {
		if err := a.Lib.MoveFolder(from, dir, progress); err != nil {
			return err
		}
		if a.Prefs != nil {
			return a.Prefs.Set(settings.RecordingsDir, dir)
		}
		return nil
	}, func() {
		a.Rec.Dir = dir
		a.reload()
	})
}

// setSubtitlesWithVideo saves finished subtitles beside their video from now
// on, or stops.
func (a *App) setSubtitlesWithVideo(on bool) {
	a.subtitlesOff, a.subtitlesLoaded = !on, true
	value := "on"
	if !on {
		value = "off"
	}
	if a.Prefs != nil {
		prefs := a.Prefs
		go func() {
			if err := prefs.Set(settings.SubtitlesWithVideo, value); err != nil {
				a.update(func() { a.setError(err) })
			}
		}()
	}
}

// moveData switches to the database in dir. Another move waits until the
// next start cleans up the old file.
func (a *App) moveData(dir string) {
	if a.MoveData == nil || a.storageBusy != "" || a.dataMovedTo != "" {
		return
	}
	var to string
	a.moving("data", func(progress func(float64)) error {
		var err error
		to, err = a.MoveData(dir)
		return err
	}, func() {
		if to != a.DataPath {
			a.DataPath, a.dataMovedTo = to, to
		}
	})
}

// moveModels makes dir the models folder, moving the models there.
func (a *App) moveModels(dir string) {
	if a.MM == nil || a.modelDLID != "" || a.storageBusy != "" {
		return
	}
	mm := a.MM
	a.moving("models", func(progress func(float64)) error { return mm.MoveTo(dir, progress) }, a.loadModels)
}

// deleteModel deletes a downloaded model from disk.
func (a *App) deleteModel(offer models.Offer) {
	a.modelDelete = ""
	mm := a.MM
	go func() {
		err := mm.Delete(offer.Path)
		a.update(func() {
			if err != nil {
				a.setError(err)
			}
			a.loadModels()
		})
	}()
}

// modelDeleteButton is the trash of a downloaded model's row, which asks in
// the row before it deletes; disabled while the model folder moves.
func (a *App) modelDeleteButton(c *ui.Context, t *ui.Theme, offer models.Offer) {
	del := kit.DeleteButton(c, t, iconTrash, a.trf("Delete %s", offer.Name), func() {
		if a.storageBusy == "" {
			a.modelDelete = offer.Path
		}
	})
	if a.storageBusy != "" {
		del.Disabled(true).Tooltip(a.tr("Another folder is moving."))
	}
}
