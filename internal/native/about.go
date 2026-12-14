package native

import (
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// credits are what Ottr is made with and draws: what each is for, its
// license and where it lives. They are the ones the docs and icons/README.md
// record; module, when set, is the Go module its version is read from.
var credits = []struct{ name, what, license, url, module string }{
	{"MyGo", "The window and its controls", "MIT", "https://github.com/egoist/mygo", "github.com/egoist/mygo"},
	{"CrispASR", "Speech recognition on this computer", "MIT", "https://github.com/CrispStrobe/CrispASR", ""},
	{"Hugeicons", "The icons", "MIT", "https://hugeicons.com", ""},
	{"Geist Mono", "Numbers and timecodes", "OFL-1.1", "https://vercel.com/font", ""},
	{"Lobe Icons", "The AI providers' marks", "MIT", "https://icons.lobehub.com", ""},
}

// appVersion is the version of a packaged build, or "" for one run from
// source, which has none.
func appVersion() string { return mygo.App.Version() }

// moduleVersion is the version of a Go module this build was made with, or
// "".
func moduleVersion(path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, dep := range info.Deps {
		if dep.Path == path {
			return strings.TrimPrefix(dep.Version, "v")
		}
	}
	return ""
}

// aboutSettings is the About page: the app's icon, name and version, what
// this build runs on, and what Ottr is made with, a row each with its
// license and a link to it.
func (a *App) aboutSettings(t *ui.Theme) {
	p := pal(t)
	version := appVersion()
	versionText := a.trf("Version %s", version)
	if version == "" {
		versionText = a.tr("Development build")
	}
	kit.Group(t, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(16, 16), s.Gap(16), s.Align(s.Center)).Children(func() {
			if appIconBitmap != nil {
				ui.Image(appIconBitmap).Style(s.Width(64), s.Height(64), s.NoShrink(true)).Label("Ottr")
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("Ottr").Style(s.FontSize(kit.TextXL), s.FontWeight(600), s.TextColor(p.Label))
				ui.Text(versionText).Style(s.FontSize(kit.TextBase), s.TextColor(p.Label2)).Selectable()
				ui.Text(a.tr("A local-first screen recorder with live and offline transcription, translation and summaries.")).
					Style(s.FontSize(kit.TextBase), s.TextColor(p.Label3))
			})
		})
		kit.GroupRow(t, false, a.tr("This computer"), "", func() {
			mono(ui.Text(runtime.GOOS+"/"+runtime.GOARCH+" · "+runtime.Version())).Style(s.FontSize(kit.TextSM), s.TextColor(p.Label2)).Selectable()
		})
		if a.CheckUpdates != nil {
			kit.GroupRow(t, false, a.tr("Software updates"), a.tr("Checks GitHub Releases for signed updates automatically."), func() {
				kit.Button(t, kit.Secondary, nil, a.tr("Check for Updates"), false).OnClick(func() {
					defer kit.Changed()

					a.CheckUpdates()
				})
			})
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		kit.Label(t, a.tr("Made with"))
		kit.Group(t, func() {
			for i, credit := range credits {
				name := credit.name
				if v := moduleVersion(credit.module); credit.module != "" && v != "" {
					name += " " + v
				}
				kit.GroupRow(t, i == 0, name, a.tr(credit.what), func() {
					ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
						mono(ui.Text(credit.license)).Style(s.FontSize(kit.TextSM), s.TextColor(p.Label3))
						ui.Link(a.tr("Website"), credit.url).Style(s.FontSize(kit.TextBase), s.TextColor(p.Label2), s.Underline(true)).
							Label(a.trf("%s website", credit.name))
					})
				})
			}
		})
	})
}
