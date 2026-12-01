package native

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// The icons are Vadivam's (https://vadivam.praveenjuge.com, MIT, vadivam
// 0.0.82): 24x24 with Lucide's names, the outline set stroked and the solid
// set filled, both in currentColor, so that ui.Icon paints them in the color of
// the text around them. The AI providers' marks are Simple Icons' (CC0, in
// icons/simple), which ui.Icon paints in the text's color too. See
// icons/README.md.
//
//go:embed icons/*.svg icons/vadivam/outline/*.svg icons/vadivam/solid/*.svg icons/simple/*.svg icons/svgl/*.svg
var iconFiles embed.FS

func loadIcon(name string) *ui.SVG {
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("icons: " + err.Error())
	}
	return ui.MustParseSVG(data)
}

// outline is one icon of Vadivam's outline set.
func outline(name string) *ui.SVG { return loadIcon("vadivam/outline/" + name) }

// solid is one icon of Vadivam's solid set, the outline's filled twin.
func solid(name string) *ui.SVG { return loadIcon("vadivam/solid/" + name) }

// simpleIcon is one brand mark of Simple Icons, by its slug.
func simpleIcon(slug string) *ui.SVG { return loadIcon("simple/" + slug) }

// brandMark is a provider's mark from svgl, drawn in its own colors: one for
// light grounds and one for dark, the same where the mark reads on both.
type brandMark struct{ light, dark *ui.SVG }

// svglMark loads a mark of svgl by its file names; dark is "" for a mark
// with one version.
func svglMark(light, dark string) brandMark {
	m := brandMark{light: loadIcon("svgl/" + light)}
	m.dark = m.light
	if dark != "" {
		m.dark = loadIcon("svgl/" + dark)
	}
	return m
}

// on is the version of the mark for the theme's ground.
func (m brandMark) on(t *ui.Theme) *ui.SVG {
	if t.Dark {
		return m.dark
	}
	return m.light
}

// iconPair is an icon's pair: the outline drawn by default, and the solid
// shape drawn while what it stands for is current.
type iconPair struct{ outline, filled *ui.SVG }

func loadPair(name string) iconPair { return iconPair{outline(name), solid(name)} }

// The icon rail's entries and the recorder bar's menus, outline and solid.
var (
	railRecord    = loadPair("video")
	railSubtitles = loadPair("captions")
	railPractice  = loadPair("graduation-cap")
	railMic       = loadPair("mic")
	railLibrary   = loadPair("library")
	railSpeakers  = loadPair("users")
	railSettings  = loadPair("settings")

	barScreen     = loadPair("monitor")
	barWindow     = loadPair("app-window")
	barSpeaker    = loadPair("volume-2")
	barSpeakerOff = loadPair("volume-x")
	barMicOff     = loadPair("mic-off")
	barCamera     = loadPair("webcam")
	barPause      = loadPair("pause")
	barResume     = loadPair("play")

	// Settings' sections, drawn as the rail draws its entries.
	settingsGeneral   = loadPair("sliders-horizontal")
	settingsTranslate = loadPair("languages")
	settingsAbout     = loadPair("info")

	// The record button's solid play and stop.
	iconStartSolid = solid("play")
	iconStopSolid  = solid("square")
)

var (
	// monitor: a display, for the screen and each monitor.
	iconScreen = outline("monitor")
	// mic and volume-2: the two sounds a recording can take.
	iconMic     = outline("mic")
	iconSpeaker = outline("volume-2")
	// sliders-horizontal and settings: settings.
	iconSliders  = outline("sliders-horizontal")
	iconSettings = outline("settings")
	// search and x: searching, and closing.
	iconSearch = outline("search")
	iconClose  = outline("x")
	// circle-x: closing an item page.
	iconCloseCircle = outline("circle-x")
	// arrow-left and check: going back, and what is chosen.
	iconBack  = outline("arrow-left")
	iconCheck = outline("check")
	// import: adding a file to the library.
	iconImport = outline("import")
	// trash: deleting a media.
	iconTrash = outline("trash")
	// download: the export menu of a tab.
	iconDownload = outline("download")
	// The player in the detail page.
	iconPlay        = outline("play")
	iconPause       = outline("pause")
	iconFullscreen  = outline("maximize")
	iconExitFull    = outline("minimize")
	iconVolumeX     = outline("volume-x")
	iconSkipBack    = outline("rewind")
	iconSkipForward = outline("fast-forward")
	// Library: its sidebar entry, its layout switch and the list toggle.
	iconLibrary   = outline("library")
	iconGrid      = outline("layout-grid")
	iconList      = outline("list")
	iconPanelLeft = outline("panel-left")
	// minus and square: the window's minimize and maximize buttons.
	iconMinus  = outline("minus")
	iconSquare = outline("square")
	// video: a recording, and starting a new one.
	iconCircleDot = outline("video")
	iconVideo     = outline("video")
	iconMessage   = outline("message-circle")
	// share: exporting a media.
	iconShare = outline("share")
	// languages: translation.
	iconLanguages = outline("languages")
	// message-square-text: the spoken language.
	iconCaptionLang = outline("message-square-text")
	// server and users: Settings' provider and speaker sections.
	iconProvider = outline("server")
	iconSpeakers = outline("users")
	// circle-exclamation-point: work that failed.
	iconAlert = outline("circle-exclamation-point")
	// copy and refresh-cw: copying a summary, and generating it again; the
	// turning refresh-cw is also every loading state (spinner).
	iconCopy    = outline("copy")
	iconRefresh = outline("refresh-cw")

	iconArrowUp       = outline("arrow-up")
	iconArrowDown     = outline("arrow-down")
	iconWaveform      = outline("audio-lines")
	iconCaptions      = outline("captions")
	iconFilm          = outline("film")
	iconFolderOpen    = outline("folder-open")
	iconImage         = outline("image")
	iconSparkles      = outline("sparkles")
	iconStop          = outline("square")
	iconAlertTriangle = outline("triangle-exclamation-point")
	iconType          = outline("file-text")
	iconMoreH         = outline("ellipsis")
	iconPencil        = outline("pencil")
	iconUserX         = outline("user-x")
	iconKey           = outline("key-round")
	iconLock          = outline("lock")
	iconLockOpen      = outline("lock-open")
	iconCaptionsOff   = outline("captions-off")
	iconPlus          = outline("plus")
)
