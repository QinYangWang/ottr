package native

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// The icons are Hugeicons Free's Stroke Rounded set (https://hugeicons.com,
// MIT, @iconify-json/hugeicons 1.2.36): 24x24 outline icons in currentColor
// and their active twins, so that ui.Icon paints them in the color of the text
// around them. The AI providers' marks are Lobe Icons'
// (https://icons.lobehub.com, MIT, @lobehub/icons-static-svg 1.107.0, in
// icons/lobe). See icons/README.md.
//
//go:embed icons/hugeicons/outline/*.svg icons/hugeicons/active/*.svg icons/lobe/*.svg
var iconFiles embed.FS

func loadIcon(name string) *ui.SVG {
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("icons: " + err.Error())
	}
	return ui.MustParseSVG(data)
}

// outline is one icon of Hugeicons Free's stroke-rounded set.
func outline(name string) *ui.SVG { return loadIcon("hugeicons/outline/" + name) }

// solid is the active twin of an outline icon (heavier stroke, or filled for
// play/stop).
func solid(name string) *ui.SVG { return loadIcon("hugeicons/active/" + name) }

// brandMark is a provider's mark from Lobe Icons: color marks draw in their
// own brand colors with ui.Image; monochrome marks use currentColor with
// ui.Icon so they adapt to both light and dark themes.
type brandMark struct {
	svg   *ui.SVG
	color bool
}

func lobeColor(name string) brandMark { return brandMark{svg: loadIcon("lobe/" + name), color: true} }
func lobeMono(name string) brandMark  { return brandMark{svg: loadIcon("lobe/" + name)} }

// iconPair is an icon's pair: the outline drawn by default, and the solid
// shape drawn while what it stands for is current.
type iconPair struct{ outline, filled *ui.SVG }

func loadPair(name string) iconPair { return iconPair{outline(name), solid(name)} }

// The icon rail's entries and the recorder bar's menus, outline and solid.
var (
	railRecord    = loadPair("video-01")
	railSubtitles = loadPair("captions")
	railPractice  = loadPair("graduation-cap")
	railMic       = loadPair("mic-01")
	railLibrary   = loadPair("library")
	railSpeakers  = loadPair("users")
	railSettings  = loadPair("settings-01")

	barScreen     = loadPair("monitor")
	barWindow     = loadPair("app-window")
	barSpeaker    = loadPair("volume-high")
	barSpeakerOff = loadPair("volume-off")
	barMicOff     = loadPair("mic-off-01")
	barCamera     = loadPair("webcam")
	barPause      = loadPair("pause")
	barResume     = loadPair("play")

	// Settings' sections, drawn as the rail draws its entries.
	settingsGeneral   = loadPair("sliders-horizontal")
	settingsSpeech    = loadPair("mic-01")
	settingsTranslate = loadPair("translate")
	settingsLogs      = loadPair("file-text")
	settingsAbout     = loadPair("information-circle")

	// The record button's solid play and stop.
	iconStartSolid = solid("play")
	iconStopSolid  = solid("stop")
)

var (
	// monitor: a display, for the screen and each monitor.
	iconScreen = outline("monitor")
	// mic-01 and volume-high: the two sounds a recording can take.
	iconMic     = outline("mic-01")
	iconSpeaker = outline("volume-high")
	// sliders-horizontal and settings-01: settings.
	iconSliders  = outline("sliders-horizontal")
	iconSettings = outline("settings-01")
	// search-01 and cancel-01: searching, and closing.
	iconSearch = outline("search-01")
	iconClose  = outline("cancel-01")
	// cancel-circle: closing an item page.
	iconCloseCircle = outline("cancel-circle")
	// arrow-left-02 and tick-02: going back, and what is chosen.
	iconBack  = outline("arrow-left-02")
	iconCheck = outline("tick-02")
	// import: adding a file to the library.
	iconImport = outline("import")
	// delete-02: deleting a media.
	iconTrash = outline("delete-02")
	// download-04: the export menu of a tab.
	iconDownload = outline("download-04")
	// The player in the detail page.
	iconPlay        = outline("play")
	iconPause       = outline("pause")
	iconFullscreen  = outline("maximize-01")
	iconExitFull    = outline("minimize-01")
	iconVolumeX     = outline("volume-off")
	iconSkipBack    = outline("go-backward-10-sec")
	iconSkipForward = outline("go-forward-10-sec")
	// Library: its sidebar entry, its layout switch and the list toggle.
	iconLibrary   = outline("library")
	iconGrid      = outline("layout-grid")
	iconList      = outline("list-view")
	iconPanelLeft = outline("sidebar-left")
	// minus-sign and square: the window's minimize and maximize buttons.
	iconMinus  = outline("minus-sign")
	iconSquare = outline("square")
	// video-01: a recording, Record, and the Recordings filter.
	iconCircleDot = outline("video-01")
	iconVideo     = outline("video-01")
	// message-01: Practice in the sidebar.
	iconMessage = outline("message-01")
	// share-08: exporting a media.
	iconShare = outline("share-08")
	// translate: translation.
	iconLanguages = outline("translate")
	// language-circle: the spoken language.
	iconCaptionLang = outline("language-circle")
	// server and users: Settings' provider and speaker sections.
	iconProvider = outline("server")
	iconSpeakers = outline("users")
	// alert-circle: work that failed.
	iconAlert = outline("alert-circle")
	// copy-01, refresh-cw and sparkles: copying a summary, refreshing or
	// rescanning, and generating again with AI. Loading states use
	// ui.Spinner, not an icon.
	iconCopy       = outline("copy-01")
	iconRefresh    = outline("refresh-cw")
	iconRegenerate = outline("sparkles")

	iconArrowUp       = outline("arrow-up-02")
	iconArrowDown     = outline("arrow-down-02")
	iconWaveform      = outline("audio-waveform")
	iconCaptions      = outline("captions")
	iconFilm          = outline("film-01")
	iconFolderOpen    = outline("folder-open")
	iconImage         = outline("image-01")
	iconSparkles      = outline("sparkles")
	iconStop          = outline("stop")
	iconAlertTriangle = outline("alert-02")
	iconType          = outline("file-text")
	iconMoreH         = outline("more-horizontal")
	iconPencil        = outline("pencil-edit-01")
	iconUserX         = outline("user-x")
	iconKey           = outline("key-01")
	iconLock          = outline("lock")
	iconLockOpen      = outline("lock-open")
	iconCaptionsOff   = outline("captions-off")
	iconPlus          = outline("plus-sign")
)
