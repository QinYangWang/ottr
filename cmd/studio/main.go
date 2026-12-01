// Ottr: offline screen recording, transcription and summaries.
package main

import (
	"log"
	"path/filepath"

	"github.com/egoist/mygo"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/native"
	"ottr/internal/settings"
	"ottr/internal/storage"
	"ottr/internal/summary"
	"ottr/internal/translate"
)

func main() {
	mygo.App.SetName("Ottr")

	lib := &library.Service{}
	prefs := &settings.Service{}
	mm := models.NewManager("", "")
	js := &jobs.Service{}
	asrSvc := asr.NewService(lib, mm, js)
	trSvc := translate.NewService(lib, asrSvc, js)
	sumSvc := summary.NewService(lib, asrSvc, js)
	// One capture backend serves the three products: recording, the idle
	// preview and screenshots.
	backend := capture.NewBackend()
	rec := &capture.Recorder{Backend: backend, Lib: lib, ASR: asrSvc}
	rec.Live = func(rate, channels int) (capture.LiveWriter, error) {
		return asrSvc.StartLive(rate, channels, func(sub asr.LiveSubtitle) {
			// The window polls the recorder, so State carries the same
			// revision the event does.
			line := &capture.LiveLine{Utterance: sub.Utterance, StartMs: sub.StartMs, Text: sub.Text, Final: sub.Final}
			if sub.Warn != "" {
				line.Warn = sub.Warn
			}
			if sub.Error != "" {
				line.Text, line.Warn = "", sub.Error
			}
			rec.SetLiveText(line)
			asr.BroadcastLive(sub)
		})
	}

	listen := func(deviceID string, emit func(asr.LiveSubtitle)) (func(), error) {
		return capture.ListenSystem(deviceID, func(rate, channels int) (capture.LiveWriter, error) {
			return asrSvc.StartLive(rate, channels, emit)
		})
	}

	app := &native.App{
		Listen: listen,
		Lib: lib, Rec: rec, ASR: asrSvc, Trans: trSvc, Sum: sumSvc, Jobs: js, MM: mm,
		Preview: capture.NewPreviewer(backend), // the picture of a source, before recording
		Prefs:   prefs,
	}

	mygo.App.WhenReady(func() {
		dir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatalf("user data dir: %v", err)
		}
		mm.SetDirs(filepath.Join(dir, "models"), filepath.Join(dir, "bin"))
		db, err := storage.Open(filepath.Join(dir, "ottr.db"))
		if err != nil {
			log.Fatalf("open database: %v", err)
		}
		lib.Open(db)
		asrSvc.Open(db)
		trSvc.Open(db)
		sumSvc.Open(db)
		js.Open(db)
		mm.Open(db)
		prefs.Open(db)
		rec.Dir = filepath.Join(dir, "recordings")

		// The look chosen last, before the window exists, so that it starts in
		// it.
		mygo.Theme.SetSource(mygo.ThemeSource(prefs.Get(settings.Theme)))
		// The paper of the palette (kit.Palette), so that the first frame
		// does not flash a different ground.
		background := "#F3F4F5"
		if mygo.Theme.IsDark() {
			background = "#0E0F11"
		}

		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Ottr",
			// The view draws its own title bar in the strip the window
			// controls sit in (native.titleBar).
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  native.TitleBarHeight,
			Width:           native.WideWidth,
			Height:          native.WideHeight,
			MinWidth:        380,
			MinHeight:       560,
			BackgroundColor: background,
			Content:         native.View(app),
		})
		app.Begin(win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
