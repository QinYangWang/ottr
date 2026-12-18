// Ottr: offline screen recording, transcription and summaries.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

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
	log.SetOutput(contextLogWriter{dst: io.MultiWriter(os.Stderr, native.DefaultLogs.Writer("app"))})
	defer native.DefaultLogs.Close()
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(160 << 20)
	}
	mygo.App.SetName("Ottr")
	configureUpdater(mygo.App.Version())
	mygo.Use(updater.Plugin)

	lib := &library.Service{}
	prefs := &settings.Service{}
	mm := models.NewManager("", "")
	js := &jobs.Service{}
	asrSvc := asr.NewService(lib, mm, js)
	defer asrSvc.Close()
	crispTTS := asr.NewCrispTTSServer(asrSvc, englishTTSModel)
	defer crispTTS.Close()
	voiceDir, err := os.MkdirTemp("", "ottr-clone-voices-")
	voiceKey := rand.Text()
	if err == nil {
		defer os.RemoveAll(voiceDir)
	}
	crispJapaneseTTS := asr.NewCrispTTSVoiceServer(asrSvc, japaneseTTSModel, voiceDir, voiceKey)
	defer crispJapaneseTTS.Close()
	crispKokoroTTS := asr.NewCrispTTSServer(asrSvc, "kokoro")
	defer crispKokoroTTS.Close()
	trSvc := translate.NewService(lib, asrSvc, js)
	shutdown := func() {
		js.Close()
		trSvc.Close()
	}
	mygo.App.OnQuit(shutdown)
	sumSvc := summary.NewService(lib, asrSvc, js)
	sumSvc.SetLocalEndpoint(trSvc.LocalSummaryEndpoint)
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
	listenMicrophone := func(deviceID, language string, emit func(asr.LiveSubtitle)) (func(), error) {
		return capture.ListenMicrophone(deviceID, func(rate, channels int) (capture.LiveWriter, error) {
			w, err := asrSvc.StartLiveWithLanguage(rate, channels, language, emit)
			if err != nil {
				emit(asr.LiveSubtitle{Error: err.Error()})
			}
			return w, err
		})
	}

	translateSpeech := func(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
		out, err := trSvc.TranslateLive(ctx, []string{text}, sourceLang, targetLang)
		if err != nil {
			return "", err
		}
		if len(out) == 0 {
			return "", nil
		}
		return out[0], nil
	}

	app := &native.App{
		Listen:           listen,
		ListenMicrophone: listenMicrophone,
		VoiceTranslate:   translateSpeech,
		VoiceTTS: voiceTTSClient{
			local: crispTTS, japanese: crispJapaneseTTS, kokoro: crispKokoroTTS,
			voiceDir: voiceDir, voiceKey: voiceKey,
		},
		VoiceOutput:   defaultVoiceOutput{},
		OutputDevices: capture.ListOutputDevices,
		Monitor:       capture.MonitorAudio,
		Lib:           lib, Rec: rec, ASR: asrSvc, Trans: trSvc, Sum: sumSvc, Jobs: js, MM: mm,
		Preview:      capture.NewPreviewer(backend), // the picture of a source, before recording
		Prefs:        prefs,
		Logs:         native.DefaultLogs,
		CheckUpdates: updater.CheckForUpdates,
	}
	native.SetLogContext(app.LogContext)

	mygo.App.WhenReady(func() {
		dir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			log.Fatalf("user data dir: %v", err)
		}
		cacheDir, _ := mygo.App.Path(mygo.PathCache)
		videosDir, _ := mygo.App.Path(mygo.PathVideos)
		if err := native.DefaultLogs.SetDir(filepath.Join(dir, "logs")); err != nil {
			log.Printf("logs dir: %v", err)
		}
		mm.SetDirs(defaultModelsDir(runtime.GOOS, dir, cacheDir, "models"), filepath.Join(dir, "bin"))
		trSvc.SetDirs(defaultModelsDir(runtime.GOOS, dir, cacheDir, "translate-models"), filepath.Join(dir, "bin"))
		// The database is in dir unless it was moved (Settings ▸ General);
		// the start on a moved one deletes the file it was moved from.
		dbPath := storage.DatabasePath(dir)
		data, err := storage.OpenDatabase(dbPath)
		if err != nil {
			log.Fatalf("open database: %v", err)
		}
		db := data.DB
		if err := storage.AfterStart(dir, dbPath); err != nil {
			log.Printf("delete the database a move left behind: %v", err)
		}
		lib.Open(db)
		asrSvc.Open(db)
		trSvc.Open(db)
		sumSvc.Open(db)
		js.Open(db)
		mm.Open(db)
		prefs.Open(db)
		rec.Dir = defaultRecordingsDir(dir, videosDir)
		if chosen := prefs.Get(settings.RecordingsDir); chosen != "" {
			rec.Dir = chosen
		}
		app.DataPath = dbPath
		app.MoveData = func(to string) (string, error) { return data.MoveData(dir, to) }

		// The look chosen last, before the window exists, so that it starts in
		// it.
		// Dark is the designed look: it is the one used until another is chosen.
		source := prefs.Get(settings.Theme)
		if source == "" {
			source = "dark"
		}
		mygo.Theme.SetSource(mygo.ThemeSource(source))
		// The paper of the palette (kit.Palette), so that the first frame
		// does not flash a different ground.
		background := "#F6F6F6"
		if mygo.Theme.IsDark() {
			background = "#000000"
		}

		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Ottr",
			// The view draws its own title bar in the strip the window
			// controls sit in (native.titleBar).
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: native.TitleBarHeight,
			// macOS: center the 12px traffic lights vertically in the 40px top bar.
			TrafficLightPosition: &mygo.Point{X: 16, Y: 14},
			// Windows and Linux: Ottr draws its own window buttons in the toolbar.
			HideWindowButtons: runtime.GOOS != "darwin",
			Width:             native.WideWidth,
			Height:            native.WideHeight,
			MinWidth:          380,
			MinHeight:         560,
			BackgroundColor:   background,
			Content:           native.View(app),
		})
		// The exe built by mygo build carries the icon; a `go run` one does
		// not, so the window sets its own (title bar, taskbar).
		if err := win.SetIcon(native.AppIcon); err != nil {
			log.Printf("icon: %v", err)
		}
		app.Begin(win)
	})
	if err := mygo.App.Run(); err != nil {
		shutdown()
		log.Fatal(err)
	}
}

// contextLogWriter appends the app's current view, last clicked control and
// recent update call sites to MyGo inspector warnings, so the log says what
// screen and control caused them.
type contextLogWriter struct{ dst io.Writer }

func (w contextLogWriter) Write(p []byte) (int, error) {
	out := p
	if bytes.Contains(p, []byte("mygo: A Dynamic")) || bytes.Contains(p, []byte("mygo: A DynamicOn")) || bytes.Contains(p, []byte("made its elements anew")) {
		if ctx := native.LogContext(); ctx != "" {
			out = append(bytes.TrimRight(p, "\n"), []byte(" | ottr: "+ctx+"\n")...)
		}
	}
	if _, err := w.dst.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func configureUpdater(version string) {
	version, _, _ = strings.Cut(version, "+")
	_, prerelease, _ := strings.Cut(version, "-")
	mygo.Updater.SetPrereleases(strings.HasPrefix(prerelease, "nightly."))
}
