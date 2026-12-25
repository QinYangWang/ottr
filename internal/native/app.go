// Package native draws Ottr's recording, Library and Settings windows with
// MyGo's own toolkit: no web page, no HTML.
package native

import (
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/capture"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/models"
	"ottr/internal/native/kit"
	"ottr/internal/native/kit/effort"
	"ottr/internal/practice"
	"ottr/internal/providers"
	"ottr/internal/settings"
	"ottr/internal/summary"
	"ottr/internal/sysres"
	"ottr/internal/translate"
)

// App is the app's state, which the view reads, and the window it draws.
type App struct {
	Lib *library.Service
	Rec *capture.Recorder
	// Listen streams system audio to live recognition with nothing recorded:
	// Live Subtitles. emit is called off the UI thread.
	Listen           func(deviceID string, emit func(asr.LiveSubtitle)) (stop func(), err error)
	ListenMicrophone func(deviceID, language string, emit func(asr.LiveSubtitle)) (stop func(), err error)
	VoiceTranslate   practice.TextTranslator
	VoiceTTS         practice.TTSClient
	VoiceOutput      practice.AudioSink
	OutputDevices    func() []capture.OutputDevice
	// Monitor reports an endpoint's live RMS without recording its audio.
	Monitor func(loopback bool, deviceID string, emit func(float32)) (stop func(), err error)
	ASR     *asr.Service
	Trans   *translate.Service
	Sum     *summary.Service
	Jobs    *jobs.Service
	MM      *models.Manager
	Preview *capture.Previewer // the picture of the source, before recording
	Prefs   *settings.Service  // what the window itself remembers
	// DataPath is the database file in use, and MoveData switches it to a
	// new folder, returning its path.
	DataPath     string
	MoveData     func(dir string) (string, error)
	CheckUpdates func() // opens the MyGo updater check dialog when built with updates

	win        *mygo.Window
	nowFn      func() time.Time // fixed clock for deterministic previews and tests; nil is time.Now
	ocrCancel  context.CancelFunc
	ocrWarn    bool
	liveOCR    string
	voiceMode  voiceMode
	practice   practicePageState
	virtualMic virtualMicState
	tts        ttsSettingsState
	// sidebarToggled flips the sidebar from what the layout shows by default:
	// hidden in the wide window, shown in the mid one.
	sidebarToggled bool

	// Live Subtitles: the page is open, it listens (subStop ends it), the
	// overlay window shows the lines, and its two options.
	subtitlesOpen  bool
	audioNotesOpen bool
	audioRecording bool
	audioTitle     string
	audioNoteDraft string
	audioNotes     []audioKeyNote
	subtitling     bool
	subStop        func()
	// subGen counts Live Subtitles sessions: what a stopped one still sends
	// (closing its listener decodes the last of its audio) is dropped.
	subGen          int64
	subErr          string
	subHideOriginal bool
	subLocked       bool
	overlay         *mygo.Window
	ov              overlayState // the overlay: where its lines are, and the pointer over them
	livePopout      *mygo.Window
	livePoppedOut   bool
	// The overlay's text, saved in Prefs: its size, and the original's and
	// the translation's colours as #RRGGBB, with their hex fields as typed.
	// subStyleReady says they hold the saved values or the defaults.
	subStyleReady       bool
	subSize             float32
	subOriginalColor    string
	subTranslationColor string
	subOriginalHex      string
	subTranslationHex   string
	// subPrefPending holds the style values not written yet; subPrefWrite
	// lets one write run at a time (saveSubtitlePref).
	subPrefMu      sync.Mutex
	subPrefWrite   sync.Mutex
	subPrefPending map[string]string
	// Storage (Settings ▸ General and ▸ Transcription): the folder being
	// moved and how far, where the database was moved to,
	// whether subtitles are saved with their video, and the model whose
	// Delete awaits its confirm.
	storageBusy     string // "recordings", "models" or "data" while one moves
	storageProgress float64
	dataMovedTo     string
	subtitlesOff    bool // finished subtitles are not saved beside their video
	subtitlesLoaded bool
	modelDelete     string
	settingsOpen    bool
	settingsTab     int

	theme    string // system | light | dark
	language string // en | zh

	// Top-bar performance monitor (enabled via Settings › Performance & logs).
	Logs                 *LogStore
	perfMonitor          bool
	perfCPU              float64
	perfMem              uint64
	perfASRCPU           float64
	perfASRMem           uint64
	perfASRProcs         int
	perfLlamaCPU         float64
	perfLlamaMem         uint64
	perfLlamaProcs       int
	perfAt               time.Time
	perfPrevCPU          map[int]uint64
	perfLoggedAt         time.Time
	perfLoggedCPU        float64
	perfLoggedMem        uint64
	perfLoggedProcs      int
	perfLoggedLlamaProcs int

	// recorderOpen shows the recorder (New Recording, or the live page) instead
	// of the library, which is the home page.
	recorderOpen    bool
	libraryGridView bool
	cardClickID     int64
	cardClickAt     time.Time
	inspectID       int64 // media selected in the library's right-hand inspector
	// captionsOpen shows the recorder's live captions panel beside the
	// picture; the captions button in the recorder bar flips it.
	captionsOpen bool
	// filter is the library view the sidebar or a filter chip chose.
	filter string
	// rowFacts are what a library row says beyond its record: the first
	// line of the transcript and how many voices it has, read once.
	rowFacts     map[int64]rowFacts
	rowFactsBusy map[int64]bool
	// liveOff turns live text off for the next recording; liveStarter keeps
	// what the recorder had, to put back.
	liveOff      bool
	liveStarter  capture.LiveStarter
	thumbs       map[int64]*ui.Bitmap
	thumbLoading map[int64]bool

	// The library.
	media []library.Media
	query string
	sel   int64
	tab   int
	err   string
	// editKey names the text being edited in place (editable): editText
	// holds it, and editFocused says the field has had the focus, so that
	// losing it saves.
	editKey     string
	editText    string
	editFocused bool

	// The recording pane.
	sources            []capture.Source
	sourcesRefreshing  bool
	sourcesRefreshedAt time.Time
	// sourceChosenAt and missingSource* protect a user's window choice from
	// being reverted to a display by a transient refresh or focus change.
	sourceChosenAt    time.Time
	missingSourceID   string
	missingSourceTime time.Time
	// screenGranted caches the OS screen capture permission (macOS TCC) so a
	// denied app never enumerates sources, which would only fail or re-prompt.
	screenGranted   bool
	screenRequested bool
	sourceID        string
	source          string // the label of sourceID
	speakers        []capture.AudioDevice
	microphones     []capture.AudioDevice
	speaker         capture.AudioDevice // zero ID records no system audio
	microphone      capture.AudioDevice // zero ID records no microphone
	speakerWave     audioMonitor
	micWave         audioMonitor
	busy            bool
	recordingWork   <-chan struct{}
	previewErr      string

	// What importing does beyond probing: transcription always, translation
	// into trLang and a summary only when asked for.
	importChain bool
	discard     bool

	// The recording in progress, mirrored from the recorder each frame.
	recording                bool
	recordingPaused          bool
	recName                  string // the file being written, while it is being written
	startedAt                time.Time
	pauseStarted             time.Time
	pausedTotal              time.Duration
	liveWarn                 string // why live text is behind, when it is
	late                     []liveLine
	liveFollowDetached       bool
	livePopoutFollowDetached bool
	liveFollowWheel          map[*ui.ScrollState]bool   // per captions view: an upward wheel awaiting its presented position
	liveFollowSigAt          map[*ui.ScrollState]string // per captions view: content last pinned to the end
	playerStageW             float32                    // the player's width as last laid out
	// provisional keeps the live lines of the recording that just stopped,
	// shown dimmed while its full pass runs.
	provisional   []liveLine
	provisionalID int64

	// Translation of the provisional transcript: what each finalized line
	// became in trLang, the requests in flight, and a generation that drops
	// results a switch or a language change made stale.
	liveTranslate     bool
	liveTrans         map[int64]liveTranslation
	liveTransBusy     map[int64]bool
	liveTransFailed   map[int64]string
	liveTransDraftAt  map[int64]time.Time // last draft of the open line sent, per utterance
	liveReveals       map[int64]*liveReveal
	liveTransReveals  map[int64]*liveReveal
	liveTransInFlight int
	liveTransCtx      context.Context
	liveTransCancel   context.CancelFunc
	liveTransErr      string
	liveTransGen      int64
	liveTransPaused   bool // the translator asked to slow down; final lines wait
	liveTranslator    func(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error)
	preview           *ui.Bitmap
	previewW          int
	previewH          int
	previewImg        *image.RGBA // the picture preview shows, to skip one shown already

	// The level meters' samples arrive off the UI thread up to twenty times
	// a second per endpoint; they are applied together in one frame, at most
	// once per audioMeterFrame, so the record page is not rebuilt and its
	// whole window re-presented for every sample.
	meterMu      sync.Mutex
	meterPending []func()
	meterNext    time.Time

	// Playback belongs to the selected media and is closed before switching.
	playback    playback
	playbackGen int64
	muted       bool
	// volume is the player's level, 0 to 1, once the slider has set it
	// (volumeSet); muting keeps it for Unmute.
	volume    float64
	volumeSet bool
	// videoFull shows the open media's player alone, filling the screen.
	videoFull bool
	// poster is the open media's still at its own size, for the player
	// before it plays; posterID is the media it belongs to.
	poster      *ui.Bitmap
	posterID    int64
	waveID      int64
	wavePeaks   []float32
	waveLoading bool

	// The session shown, and its three tabs.
	transcript       asr.Transcript
	segs             []asr.Segment
	trLoaded         bool
	lang             string // the language the transcript says it is in
	mediaLang        map[int64]string
	mediaLangGen     map[int64]int
	retranscribing   map[int64]int
	importJobs       map[int64]importConfig
	trLang           string
	trans            translate.Translation
	transLang        string
	transLoading     bool
	transLookupGen   int
	showTranslation  bool
	segSearchOpen    bool
	defaultLanguage  string
	subtitleFontSize float32
	sum              summary.Summary
	sumLoaded        bool
	segQuery         string
	segHit           int   // the search match shown, of those the query finds
	scrollToSegID    int64 // one-shot target segment to scroll into view in transcriptTab
	sumLoading       bool  // a read of the summary is in flight

	// job is background work over the media shown: what it does, how far it
	// has come, and what became of it.
	job jobs.Job

	// The main window shows the recorder, its library, or one media's details.
	page string

	// The Settings section and what it loaded.
	modelList    []models.Offer
	modelInUse   string
	modelLoaded  bool
	modelLoading bool
	// The download under way, if any: the model, how much of it has arrived,
	// and what the last attempt failed with.
	// The display fonts installed on this machine, read once.

	modelDLID       string
	modelDLProgress float64
	modelDLErrID    string
	modelDLErr      string

	// The first-run guide: the window asks for a model until one is installed
	// or the user says later.
	onboarding        bool
	onboardLater      bool
	onboardStep       int
	onboardMic        onboardMicStatus
	onboardCamChecked bool
	onboardCamErr     error
	onboardRequesting bool
	onboardTransMode  string // "", "offline", or "online" in onboarding step 3
	onboardASCII      asciiArtState
	subtitleASCII     asciiArtState

	// Translate settings, read when Settings or the Translation dropdown opens
	// them: the translator (transCfg), the AI providers and the one summaries
	// use, which the page and the dropdown both choose from, and the
	// keys and prompts the page saves (provider).
	transCfg             translate.Settings
	aiList               []providers.AI   // the AI providers, read with transCfg
	sumCfg               summary.Settings // the AI provider summaries use, and their prompt
	loadedTrans          bool
	transSettingsLoading bool // an async settings read is still on its way to the UI
	provider             providerSettings
	providerSaved        providerSettings // the prompts as last read or saved
	loadedProvider       bool
	promptsOpen          bool // the prompt templates are unfolded
	// providerForm is the AI provider being added (no ID) or
	// edited, while providerFormOpen shows its dialog. providerModels is the
	// list its endpoint returned, providerModelsErr why it could not be
	// listed, providerModelsBusy while it is being fetched. providerCustom is
	// a provider added by its address, which the dialog asks the address of.
	providerForm       providers.AI
	providerCustom     bool
	providerFormOpen   bool
	providerModels     []string
	providerModelsErr  string
	providerModelsBusy bool
	thinking           effort.Slider // providerForm's thinking level

	// Provider model lists fetched for the Translation menu, keyed by endpoint
	// and key, and the state of their fetch. A provider's Model submenu shows
	// these names so the menu chooses real models, not only the provider.
	providerMenuMu     sync.Mutex
	providerMenuModels map[string][]string
	providerMenuBusy   map[string]bool
	providerMenuErr    map[string]string

	// Local translation models (llama-server GGUF).
	localTransModels     []translate.LocalModelOffer
	localTransLoaded     bool
	localTransDLID       string
	localTransDLProgress float64
	localTransDLErrID    string
	localTransDLErr      string
	localTransDelete     string

	// Recent UI/update activity, included in MyGo inspector warnings in logs.
	uiMu          sync.Mutex
	uiView        string
	uiLastControl string
	uiActions     []string
	// lastInput is the last pointer/key input on the main window; ambient and
	// performance-monitor redraws pause after a few idle seconds so MyGo can
	// trim its Metal drawables and return memory to the OS.
	lastInput       time.Time
	perfTicking     bool
	perfIdleSampled bool
	visualMu        sync.Mutex
	visualFns       []func()
	visualTimer     *time.Timer
	visualLast      time.Time

	// Advanced speech recognition (VAD gating & decoder tuning).
	asrTuning          asr.Tuning
	asrTuningPresets   []asr.TuningPreset
	asrTuningLoaded    bool
	asrAdvancedOpen    bool
	asrPresetNameInput string

	confirmDel bool
	delID      int64
	keepText   bool // keep the transcript as a .txt beside where the video was

	// The export dialog and what it is set to.
	exportOpen        bool
	exportFormat      string
	exportSpeakers    bool
	exportTimestamps  bool
	exportKind        int    // 0 transcript, 1 translation, 2 summary
	exportTransFormat string // the translation's format
	exportTranslation bool

	// failedJob is the transcription that just failed on the media shown, and
	// failedOpen the dialog that says so.
	failedJob  jobs.Job
	failedOpen bool

	// Visual source-picker modal (displays & windows with live thumbnails).
	sourcePickerOpen   bool
	sourcePickerMode   string
	sourceThumbs       map[string]*ui.Bitmap
	sourceThumbLoading map[string]bool
	sourceThumbFailed  map[string]bool
	sourceThumbQueue   chan string
	sourceThumbMode    string
	sourceThumbCancel  context.CancelFunc
	sourceThumbGen     int64

	// trErr is why the transcription that follows a recording did not start.
	trErr string
	// details is what the card under the recorder says.
	details recorderDetails
	// lastJobs is the latest job of each media whose transcript failed.
	lastJobs map[int64]jobs.Job

	// orphans are files in the recordings folder that no record holds.
	orphans        []string
	confirmOrphans bool

	// queued functions run on the next frame, for work done elsewhere: the
	// window's own Update does that for a window, and a test has none.
	queueMu sync.Mutex
	queue   []func()

	tickAt     time.Time // when after next remakes the windows
	tickCancel func()
}

// liveLine is one line of live text the recording pane shows: a finalized
// utterance, or the one still being spoken.
type liveLine struct {
	at        int64 // ms into the recording where the line starts
	utterance int64 // which utterance it belongs to
	text      string
	final     bool
}

// liveTranslation is a translated live line and the text it was made from, so
// that a revised final line is translated again instead of kept stale.
type liveTranslation struct {
	text       string
	corrected  string // AI proofread source, empty when correction is off
	translated string
}

// View returns the window's content. It runs before the window opens, which
// is when the thinking levels' letters can be rasterized.
func View(a *App) *ui.Content {
	effort.Prepare(thinkingWords()...)
	kit.SetInputLogger(func(label string) { a.noteUI("control", label) })
	return ui.View(a.view)
}

// Begin loads what the window shows.
func (a *App) Begin(win *mygo.Window) {
	a.win = win
	a.wirePreview()
	if win != nil {
		// The system can end full screen itself (a gesture, another app):
		// the page comes back with it.
		win.OnLeaveFullScreen(func() { a.update(func() { a.videoFull = false }) })
		// Minimizing or hiding the window pauses live preview capture and
		// audio monitors so background idle stays near 0% CPU and low RAM.
		pause := func() {
			a.update(func() {
				if a.practice.mic != nil {
					a.cancelPractice()
				}
				a.syncPreview()
				a.syncAudioMonitors()
			})
		}
		resume := func() {
			a.updateQuiet(func() {
				if !a.recording {
					a.refreshSources(false)
				}
			})
		}
		win.OnMinimize(pause)
		win.OnHide(pause)
		win.OnShow(resume)
		win.OnFocus(resume)
		win.OnClosed(a.closeMainWindow)
	}
	a.trLang = "en"
	if a.Prefs != nil {
		if source := a.Prefs.Get(settings.Theme); source != "" {
			a.theme = source
		}
		a.language = a.Prefs.Get(settings.Language)
		a.defaultLanguage = a.Prefs.Get(settings.TranscriptionLanguage)
		a.perfMonitor = a.Prefs.Get(settings.PerfMonitor) == "on"
		a.subtitleFontSize = 14
		if size, err := strconv.ParseFloat(a.Prefs.Get(settings.SubtitleFontSize), 32); err == nil && size >= 10 && size <= 24 {
			a.subtitleFontSize = float32(size)
		}
	}
	a.lang = langCode(a.defaultLanguage)
	// Return one-shot startup allocations (fonts, SVG, view trees) after the
	// first idle moment, without scheduling a UI frame.
	sysres.ScheduleReclaim(3 * time.Second)
	a.loadTTSSettings()
	a.loadSubtitleStyle()
	a.libraryGridView = true // the library opens as the thumbnail grid
	a.reload()
	a.loadAudioDevices()
	a.guideToModels()
	a.screenGranted = a.Rec.ScreenAccess()
	if !a.screenGranted {
		// Onboarding asks for Screen Recording; enumerating now would fail.
	} else if srcs, err := a.Rec.Sources(); err != nil {
		a.setError(err)
	} else {
		a.sources = srcs
		a.sourcesRefreshedAt = time.Now()
		a.pickSource()
		a.syncPreview()
	}
}

// previewVisible reports whether the live capture preview is currently drawn
// on screen. Capture only runs while it is visible: other pages (All Media,
// media details, Settings, Live Subtitles) and a minimized window hold zero
// capture streams and zero periodic preview timers.
func (a *App) previewVisible() bool {
	if a.recording || a.busy {
		return false
	}
	if a.win != nil && (a.win.IsMinimized() || !a.win.IsVisible()) {
		return false
	}
	_, detail := a.current()
	return a.recorderOpen && !a.onboarding && !a.settingsOpen && !a.subtitlesOpen && !detail
}

// syncPreview starts or stops background desktop capture so it runs only while
// New Recording is visible. Stopping releases the capture stream and drops the
// cached preview bitmap so OS memory is returned promptly.
func (a *App) syncPreview() {
	if a.Preview == nil {
		return
	}
	if !a.previewVisible() || a.sourceID == "" {
		wasActive := a.Preview.Active()
		if wasActive {
			a.Preview.Stop()
		}
		if !a.recording && (a.preview != nil || a.previewImg != nil) {
			a.preview, a.previewImg, a.previewW, a.previewH = nil, nil, 0, 0
		}
		if wasActive {
			sysres.ScheduleReclaim(400 * time.Millisecond)
		}
		return
	}
	a.previewErr = ""
	a.Preview.Show(a.sourceID)
}

// showPreview draws the source chosen when New Recording is visible.
func (a *App) showPreview() {
	a.syncPreview()
}

// wirePreview makes the previewer ask for a frame whenever a new picture
// lands or its stream fails, off the UI thread.
func (a *App) wirePreview() {
	if a.Preview == nil {
		return
	}
	a.Preview.SetOnChange(func() {
		a.update(func() { a.refreshPreview() })
	})
}

// refreshPreview picks up the preview's newest frame or error, logging a
// change of error. It is called when the previewer reports a change and while
// a frame is made, and does nothing when nothing changed.
func (a *App) refreshPreview() {
	if a.Preview == nil {
		return
	}
	prevErr := a.previewErr
	a.previewErr = ""
	if err := a.Preview.Err(); err != nil {
		a.previewErr = err.Error()
		if a.previewErr != prevErr {
			a.logEvent("error", "preview: "+a.previewErr)
		}
	}
	a.grabPreview()
}

// Window sizes and the breakpoints of the layout (docs/design/README.md).
// From wideMinWidth the window shows the sidebar, the library and the capture
// panel together; from narrowMaxWidth to there a rail and one page; below it,
// a single column.
const (
	WideWidth      = 1280
	WideHeight     = 800
	CompactWidth   = 420
	CompactHeight  = 800
	wideMinWidth   = 1100
	narrowMaxWidth = 560

	sidebarWidth     = 240
	railWidth        = 60
	captureWidth     = 360
	docWidthMin      = 356 // room for the document tabs and their four tools
	stackPlayerBelow = 800
)

// layoutOf names the layout a width gets.
func layoutOf(width float32) string {
	switch {
	case width >= wideMinWidth:
		return "wide"
	case width >= narrowMaxWidth:
		return "mid"
	}
	return "narrow"
}

// toggleLibrary switches between the recorder and the library where only one
// of them fits.
func (a *App) toggleLibrary(float32) {
	a.leaveVoiceMode()
	a.recorderOpen = !a.recorderOpen
	if !a.recorderOpen {
		a.closeDetail()
		a.reload()
	}
}

// ---------------------------------------------------------------- the view

// TitleBarHeight is the desktop window's full-width brand and window-control
// strip. The window is created with a hidden native title bar of this height.
const TitleBarHeight = 40

// remakeEveryFrame makes the windows' views anew in every frame, as tests
// expect of the state they set between frames.
var remakeEveryFrame bool

// view is the main window: what build makes, made anew as the app's state
// changes (kit.Changed in handlers, update from goroutines, after).
func (a *App) view() { kit.Root(a, remakeEveryFrame, a.build) }

func (a *App) build() {
	kit.SetInputLogger(func(label string) { a.noteUI("control", label) })
	kit.SetChangeLogger(func(site string) { a.noteUI("changed", site) })
	t := a.applyTheme()
	a.drain()
	a.mirror()
	a.poll()
	a.frame(t)
	a.setUIView(a.currentViewName())
}

// after makes the app's windows anew once d has passed, as the earlier
// view asked for a frame then: to show what goroutines and the clock
// change without telling.
func (a *App) after(d time.Duration) {
	c := ui.Current()
	at := c.Now().Add(d)
	if a.tickCancel != nil && !a.tickAt.After(at) {
		return
	}
	if a.tickCancel != nil {
		a.tickCancel()
	}
	a.tickAt = at
	a.tickCancel = c.After(d, func() {
		a.tickCancel = nil
		kit.ChangedIn(a)
	})
}

// frame lays out QQ's desktop shell: a full-width title strip in the frame's
// colour, then one inset white section holding the icon rail, an optional
// mode list, and the page.
// The narrow window keeps one pane and its bottom tab bar.
func (a *App) frame(t *ui.Theme) {
	p := pal(t)
	width, _ := winSize()
	layout := layoutOf(width)
	inlineError := false
	a.syncAudioMonitors()
	a.syncPreview()
	if m, detail := a.current(); a.videoFull && detail {
		a.fullScreenPlayer(t, m)
		a.dialogs(t)
		return
	} else if a.videoFull {
		a.exitFullScreen() // the media it showed is gone
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(kit.Chrome(t))).ObserveInput(a.observeInput).Children(func() {
		if layout != "narrow" {
			a.appTopBar(t)
		}
		// Below the top bar the rail and the page share one white section,
		// inset from the window's edges, rounded, and floating over the frame.
		// The inset is the frame's padding: a margin beside a full width would
		// push the section past the window's right edge.
		inset := ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
		lower := func(children func()) {
			if layout == "narrow" {
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(children)
				return
			}
			kit.Floating(ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Align(style.Stretch), style.Radius(kit.RadiusPane), style.Overflow(style.Clip), style.Background(p.Window)), t).Children(children)
		}
		if layout != "narrow" {
			inset.Style(style.Padding(0, 8, 8, 8))
		}
		inset.Children(func() {
			lower(func() {
				if a.onboarding && !a.recording {
					a.onboardingPage(t)
					return
				}
				if layout != "narrow" {
					a.railSidebar(t)
					if a.settingsOpen {
						a.settingsSidebar(t)
					}
				}
				pane := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Background(p.Window))
				if layout == "narrow" {
					pane.Style(style.Margin(8), style.Radius(kit.RadiusPane), style.BorderWidth(1), style.BorderColor(p.Separator))
				}
				pane.Children(func() {
					m, detail := a.current()
					switch {
					case a.settingsOpen:
						// Settings takes the pane even while a recording runs:
						// the recording page's live area otherwise stayed beside
						// the settings sidebar and the page was cut in two.
						a.settingsPage(t)
					case a.recording && a.audioRecording:
						a.audioNotesPage(t)
					case a.recording:
						a.recorderPage(t)
					case a.subtitlesOpen:
						a.subtitlesPage(t)
					case a.audioNotesOpen:
						a.audioNotesPage(t)
					case a.voiceMode == modePractice:
						a.practicePage(t)
					case a.voiceMode == modeVirtualMic:
						a.virtualMicPage(t)
					case detail && !a.recording:
						a.sessionPage(t, m)
					case !a.recorderOpen:
						inlineError = true
						a.libraryPage(t)
					default:
						a.recorderPage(t)
					}
					if layout == "narrow" {
						a.tabBar(t)
					}
				})
			})
		})
	})
	a.recordShortcut()
	if a.settingsOpen && kit.Shortcut(0, ui.KeyEscape, "settings-escape") {
		a.closeSettings()
	}
	if a.err != "" && !inlineError {
		a.banner(t)
	}
	a.dialogs(t)
}

// wordmark is the lowercase name with its dot: blue at rest, red while a
// recording is running (capture or audio only), as the rail's live row is.
func (a *App) wordmark(t *ui.Theme) {
	p := pal(t)
	dot := p.Accent
	if a.recording {
		dot = p.Red
	}
	ui.Row().Label("Ottr").Style(style.Height(22), style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text("ottr").Style(style.FontSize(18), style.LineHeight(1), style.FontWeight(700), style.LetterSpacing(-0.5), style.TextColor(p.Label))
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.Margin(5, 0, 0, 0))
	})
}

// fmtClock is a running clock, always with hours: 00:12:48.
func fmtClock(ms int64) string {
	s := max(ms, 0) / 1000
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, (s%3600)/60, s%60)
}

// update runs fn in a frame, from any goroutine: through the window when
// there is one, else on the next frame the view builds. The overlay draws
// what changed too: it is otherwise redrawn with the window's frames, which a
// minimized window does not draw, and the subtitles over a video stopped while
// Ottr was minimized, then jumped to a whole sentence.
func (a *App) update(fn func()) {
	a.noteUI("update", callerSite())
	if a.win != nil {
		a.win.Update(func() {
			fn()
			kit.ChangedIn(a)
		})
		return
	}
	a.queueMu.Lock()
	a.queue = append(a.queue, fn)
	a.queueMu.Unlock()
}

// updateQuiet runs fn as update does but does not remake the window: for a
// result that was already applied optimistically in the handler, so saving it
// does not add a second whole-window remake right after the click.
func (a *App) updateQuiet(fn func()) {
	a.noteUI("quiet", callerSite())
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	a.queueMu.Lock()
	a.queue = append(a.queue, fn)
	a.queueMu.Unlock()
}

// drain runs what other goroutines queued for this frame.
func (a *App) drain() {
	for {
		a.queueMu.Lock()
		if len(a.queue) == 0 {
			a.queueMu.Unlock()
			return
		}
		fn := a.queue[0]
		a.queue = a.queue[1:]
		a.queueMu.Unlock()
		fn()
	}
}

// mirror copies what the recorder and the services did elsewhere into the
// view's state, and keeps frames coming while something moves.
func (a *App) mirror() {
	st := a.Rec.State()
	switch {
	case a.recording && st.Gone && !a.busy:
		// The window being recorded closed. Nothing more will be written, so
		// stop the way the Stop button does: the file is finished, saved, and
		// opened with the lines the live pass already heard.
		a.stopRecording(false)
	case a.recording && !st.Recording && !a.busy:
		// Stopped by something other than this window's Stop button.
		a.recording, a.late, a.preview = false, nil, nil
		a.clearLiveReveals()
		a.recName = ""
		a.closeLivePopout(true)
		a.resetLiveTranslation()
		a.reload()
		a.showLatest()
		a.showPreview()
	case st.Recording && !a.recording:
		a.recording, a.startedAt, a.late, a.preview = true, st.StartedAt, nil, nil
		a.clearLiveReveals()
		a.recName = st.Name
		a.resetLiveTranslation()
		a.recordingPaused, a.pauseStarted, a.pausedTotal = false, time.Time{}, 0
	}
	if !a.recording {
		// The source is live only while New Recording is visible; other pages
		// and a minimized window schedule no periodic redraws. The preview
		// asks for a frame when a picture lands (wirePreview), so no poll is
		// needed here: the window used to rebuild five times a second even
		// while the preview stood still.
		if a.Preview != nil && a.previewVisible() {
			a.refreshPreview()
		}
		return
	}
	a.startedAt = st.StartedAt
	if st.Paused && !a.recordingPaused {
		a.pauseStarted = time.Now()
	} else if !st.Paused && a.recordingPaused {
		a.pausedTotal += time.Since(a.pauseStarted)
	}
	a.recordingPaused = st.Paused
	if st.Live != nil {
		a.reviseLive(asr.LiveSubtitle{
			Utterance: st.Live.Utterance, StartMs: st.Live.StartMs,
			Text: st.Live.Text, Final: st.Live.Final, Warn: st.Live.Warn,
		})
	}
	a.grabPreview()
	// The recording's clock shows whole seconds; a quarter-second tick keeps
	// it current without rebuilding every window of the app five times a
	// second, which showed up as the popped-out captions window stuttering.
	a.after(250 * time.Millisecond)
}

// reviseLive puts a live subtitle revision on the pane: a revision of the same
// utterance updates that line in place, a final one freezes it, and the next
// utterance becomes a new line. Every line is kept, and the next translation
// request is scheduled when the line it belongs to actually changed.
// now is the app's clock: the wall clock unless a preview or test fixes it.
func (a *App) now() time.Time {
	if a.nowFn != nil {
		return a.nowFn()
	}
	return time.Now()
}

func (a *App) recordingElapsed() time.Duration {
	now := a.now()
	elapsed := now.Sub(a.startedAt) - a.pausedTotal
	if a.recordingPaused {
		elapsed -= now.Sub(a.pauseStarted)
	}
	return max(elapsed, 0)
}

func (a *App) reviseLive(sub asr.LiveSubtitle) {
	switch {
	case sub.Text == "" && sub.Warn != "":
		a.liveWarn = sub.Warn
		return
	case sub.Error != "":
		if sub.Error != a.liveWarn {
			a.logEvent("error", "asr: "+sub.Error)
		}
		a.liveWarn = sub.Error
		return
	case sub.Text == "":
		return
	}
	a.liveWarn = ""
	at := sub.StartMs
	changed := false
	if i := a.liveIndex(sub.Utterance); i >= 0 {
		if a.late[i].text != sub.Text {
			delete(a.liveTransFailed, sub.Utterance)
			changed = true
		}
		if a.late[i].final != sub.Final {
			changed = true
		}
		a.late[i].text, a.late[i].at, a.late[i].final = sub.Text, at, sub.Final
	} else {
		a.late = append(a.late, liveLine{at: at, utterance: sub.Utterance, text: sub.Text, final: sub.Final})
		if a.subtitling && !a.recording {
			if excess := len(a.late) - liveRenderMax; excess > 0 {
				for _, old := range a.late[:excess] {
					a.forgetLiveUtterance(old.utterance)
				}
				a.late = slices.Delete(a.late, 0, excess)
			}
		}
		changed = true
	}
	if changed && a.liveTranslate {
		a.pumpLiveTranslation()
	}
}

// liveIndex finds the line of an utterance, or -1.
func (a *App) liveIndex(utterance int64) int {
	for i := len(a.late) - 1; i >= 0; i-- {
		if a.late[i].utterance == utterance {
			return i
		}
	}
	return -1
}

// poll keeps frames coming while something the window shows is still moving,
// and reads what a job did: the services announce theirs to pages, and a
// window of native UI has none.
func (a *App) poll() {
	prev := a.job
	a.refreshJob()
	if prev.State != a.job.State && (prev.Running() || a.job.Running()) {
		a.reload()
		if !a.job.Running() {
			a.afterJob(a.job)
		}
	}
	if !a.recording && a.pending() {
		a.after(250 * time.Millisecond)
	}
}

// refreshJob reads the newest job over the media shown.
func (a *App) refreshJob() {
	if a.Jobs == nil || a.sel == 0 {
		a.job = jobs.Job{}
		return
	}
	job, ok := a.Jobs.Latest(a.sel)
	if !ok {
		job = jobs.Job{}
	}
	a.job = job
}

// jobRunning reports whether work of this kind is running over the media shown.
func (a *App) jobRunning(kind string) bool {
	return a.job.Kind == kind && a.job.Running()
}

// afterJob reads what a job that ended left behind, and says why it failed.
func (a *App) afterJob(job jobs.Job) {
	switch job.Kind {
	case jobs.KindTranscribe, jobs.KindImport:
		a.trLoaded = false // the lines may be new ones
	case jobs.KindTranslate:
		a.loadTranslation()
	case jobs.KindSummarize:
		a.sumLoaded = false
		a.loadSummary()
	}
	if job.Kind == jobs.KindTranscribe && job.State == jobs.StateFailed && job.MediaID == a.sel {
		if job.Error != "" {
			a.logEvent("error", fmt.Sprintf("%s: %s", job.Kind, job.Error))
		}
		// A failed transcript gets its own dialog: what stopped, and what
		// to do about it.
		a.failedJob, a.failedOpen = job, true
		return
	}
	if job.State == jobs.StateFailed && job.Error != "" {
		a.setError(fmt.Errorf("%s: %s", job.Kind, job.Error))
	}
}

// cancelJob stops the job over the media shown.
func (a *App) cancelJob() {
	if a.Jobs == nil {
		return
	}
	if err := a.Jobs.Cancel(a.job.ID); err != nil {
		a.setError(err)
	}
}

// showLatest shows the newest recording once the recorder stopped.
func (a *App) showLatest() {
	if len(a.media) > 0 {
		a.selectMedia(a.media[0].ID)
	}
}

func (a *App) current() (library.Media, bool) { return a.byID(a.sel) }

func (a *App) byID(id int64) (library.Media, bool) {
	for _, m := range a.media {
		if m.ID == id {
			return m, true
		}
	}
	return library.Media{}, false
}

func (a *App) setError(err error) {
	if err == nil {
		a.err = ""
		return
	}
	if errors.Is(err, capture.ErrPermission) {
		a.screenGranted = false
		a.err = a.tr("Screen recording is not allowed. Turn on Ottr in System Settings › Privacy & Security › Screen Recording, then reopen Ottr.")
		a.logEvent("error", err.Error())
		return
	}
	a.err = err.Error()
	a.logEvent("error", a.err)
}

// reload reads the library as the search asks, and follows the media shown:
// a transcript that finished, a summary that changed.
func (a *App) reload() {
	if a.Lib == nil {
		return
	}
	items, err := a.Lib.List(a.query)
	if err != nil {
		a.setError(err)
		return
	}
	a.media = items
	a.loadLastJobs()
	a.ensureThumbnails()
	if a.Rec != nil && a.Rec.Dir != "" {
		if orphans, err := a.Lib.Orphans(a.Rec.Dir); err == nil {
			a.orphans = orphans
		}
	}
	if _, ok := a.current(); !ok && a.sel != 0 {
		// The media shown is gone: back to the grid.
		a.forget()
	}
	if m, ok := a.current(); ok {
		if m.TranscriptStatus == "done" && a.trLoaded && len(a.segs) == 0 {
			a.trLoaded = false // a transcript arrived: read it again
		}
		if m.SummaryStatus == "done" && a.sumLoaded && a.sum.ContentMarkdown == "" {
			a.sumLoaded = false
		}
	}
}

// selectMedia shows one media's page; the same one again keeps it as it is.
func (a *App) selectMedia(id int64) {
	if a.sel == id {
		return
	}
	a.leaveVoiceMode()
	a.forget()
	a.sel = id
	a.inspectID = id
	if lang, ok := a.mediaLang[id]; ok {
		a.lang = lang
	}
	if a.Trans != nil && id != 0 {
		a.loadSavedTranslation(id)
	}
}

// closeDetail goes back to the grid, and drops what was loaded for the media.
func (a *App) closeDetail() {
	a.forget()
}

// openDetail shows one media's page in the main window.
func (a *App) openDetail(id int64) {
	a.selectMedia(id)
}

// forget drops what was loaded for the media shown.
func (a *App) forget() {
	a.closePlayback()
	a.sel = 0
	a.cardClickID, a.cardClickAt = 0, time.Time{}
	a.editKey, a.editText, a.editFocused = "", "", false
	a.poster, a.posterID = nil, 0
	a.waveID, a.wavePeaks, a.waveLoading = 0, nil, false
	a.transcript, a.segs = asr.Transcript{}, nil
	a.trLoaded, a.sumLoaded = false, false
	a.trans, a.sum = translate.Translation{}, summary.Summary{}
	a.transLang, a.segQuery, a.segSearchOpen, a.segHit, a.scrollToSegID = "", "", false, 0, 0
	a.sumLoading = false
	a.transLoading = false
	a.transLookupGen++
	a.showTranslation = false
	a.lang = langCode(a.defaultLanguage)
	a.exportOpen, a.failedOpen, a.trErr = false, false, ""
	sysres.ScheduleReclaim(400 * time.Millisecond)
}

// pending reports whether something the window shows is still being worked
// on, so that the window asks for frames until it settles.
func (a *App) pending() bool {
	if a.recording || a.busy || a.job.Running() || a.playbackPlaying() || a.retranscribing[a.sel] > 0 {
		return true
	}
	m, ok := a.current()
	if !ok {
		return false
	}
	if m.TranscriptStatus == "pending" || m.SummaryStatus == "pending" {
		return true
	}
	if a.tab == 0 && !a.trLoaded && m.TranscriptStatus == "done" {
		return true
	}
	if a.tab == 1 && !a.sumLoaded && m.SummaryStatus == "done" {
		return true
	}
	return false
}

func (a *App) dialogs(t *ui.Theme) {
	if a.discard {
		a.modal(t, &a.discard, 440, func() {
			dialogHead(t, iconTrash, true, a.tr("Delete this recording?"),
				a.tr("The file is deleted from disk, and the library keeps nothing."), &a.discard)
			a.dialogFooter(t, nil, func() {
				kit.Button(t, kit.Secondary, nil, a.tr("Keep recording"), false).OnClick(func() {
					defer kit.Changed()

					a.discard = false
				})
				kit.Button(t, kit.Danger, iconTrash, a.tr("Delete"), false).OnClick(func() {
					defer kit.Changed()

					a.discard = false
					a.stopRecording(true)
				})
			})
		})
	}
	if a.confirmOrphans {
		a.modal(t, &a.confirmOrphans, 440, func() {
			dialogHead(t, iconTrash, true, a.trf("Delete %d recording files?", len(a.orphans)),
				a.tr("They were recorded here but no record in the library holds them. Deleting them cannot be undone."), &a.confirmOrphans)
			a.dialogFooter(t, nil, func() {
				kit.Button(t, kit.Secondary, nil, a.tr("Keep files"), false).OnClick(func() {
					defer kit.Changed()

					a.confirmOrphans = false
				})
				kit.Button(t, kit.Danger, iconTrash, a.tr("Delete"), false).OnClick(func() {
					defer kit.Changed()

					a.confirmOrphans = false
					a.deleteOrphans()
				})
			})
		})
	}
	if a.ocrWarn {
		a.modal(t, &a.ocrWarn, 480, func() {
			dialogHead(t, iconAlertTriangle, true, a.tr("Enable on-screen OCR?"),
				a.tr("Ottr will read text visible on screen locally and send the recognized text as context to the selected translation model. No screenshot is uploaded, but with a cloud AI provider that screen text leaves this computer."), &a.ocrWarn)
			a.dialogFooter(t, nil, func() {
				kit.Button(t, kit.Secondary, nil, a.tr("Cancel"), false).OnClick(func() {
					defer kit.Changed()

					a.ocrWarn = false
				})
				kit.Button(t, kit.Primary, nil, a.tr("Enable OCR"), false).OnClick(func() {
					defer kit.Changed()

					a.ocrWarn = false
					a.setScreenOCR(true)
				})
			})
		})
	}
	a.deleteDialog(t)
	a.exportDialog(t)
	a.failedDialog(t)
	a.providerDialog(t)
	a.sourcePickerDialog(t)
}

func (a *App) banner(t *ui.Theme) {
	top := max(ui.Current().TitleBar().Get().Height, float32(TitleBarHeight)) + 8
	ui.Overlay(func() {
		row := a.errorRow(t).Style(style.Attach(style.AnchorTop, style.AnchorTop), style.Top(top), style.MaxWidth(680))
		popoverShadow(row, t)
	})
}

func (a *App) errorRow(t *ui.Theme) ui.Element {
	p := pal(t)
	row := ui.Row().Style(style.Padding(8, 8, 8, 14), style.Radius(kit.RadiusCard), style.Gap(12), style.Align(style.Center), style.Background(p.Menu), style.BorderWidth(1), style.BorderColor(p.Separator), style.TextColor(p.Label))
	row.Children(func() {
		ui.Icon(iconAlert).Style(style.FontSize(16), style.TextColor(p.Red), style.NoShrink(true))
		ui.Text(a.err).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0)).Selectable()
		kit.Button(t, kit.Ghost, nil, a.tr("Dismiss"), false).OnClick(kit.Then(func() { a.err = "" }))
	})
	return row
}

func fmtDuration(ms int64) string {
	if ms <= 0 {
		return "0:00"
	}
	s := int(ms / 1000)
	h, m, sec := s/3600, (s%3600)/60, s%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%d:%02d", m, sec)
}

// winSize is the window's width and height; read in a view, a resize remakes it.
func winSize() (float32, float32) {
	c := ui.Current()
	sz := c.Size().Get()
	return sz.Width, sz.Height
}
