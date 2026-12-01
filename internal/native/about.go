package native

import (
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
)

// credits are what Ottr is made with and draws: what each is for, its
// license and where it lives. They are the ones the docs and icons/README.md
// record; module, when set, is the Go module its version is read from.
var credits = []struct{ name, what, license, url, module string }{
	{"MyGo", "The window and its controls", "MIT", "https://github.com/egoist/mygo", "github.com/egoist/mygo"},
	{"sherpa-onnx", "Speech recognition on this computer", "Apache-2.0", "https://github.com/k2-fsa/sherpa-onnx", ""},
	{"Vadivam", "The icons", "MIT", "https://vadivam.praveenjuge.com", ""},
	{"Geist Mono", "Numbers and timecodes", "OFL-1.1", "https://vercel.com/font", ""},
	{"svgl", "The AI providers' marks", "MIT", "https://svgl.app", ""},
	{"Simple Icons", "The marks svgl has none of", "CC0-1.0", "https://simpleicons.org", ""},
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
func (a *App) aboutSettings(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	version := appVersion()
	versionText := a.trf("Version %s", version)
	if version == "" {
		versionText = a.tr("Development build")
	}
	kit.Group(c, t, func() {
		ui.Row(c).FillWidth().Padding(16, 16).Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Image(c, appIconMark).Size(64, 64).Shrink(0).Label("Ottr")
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "Ottr").FontSize(kit.TextXL).FontWeight(600).TextColor(p.Label)
				ui.Text(c, versionText).FontSize(kit.TextBase).TextColor(p.Label2).Selectable()
				ui.Text(c, a.tr("A local-first screen recorder with live and offline transcription, translation and summaries.")).
					FontSize(kit.TextBase).TextColor(p.Label3)
			})
		})
		kit.GroupRow(c, t, false, a.tr("This computer"), "", func() {
			mono(ui.Text(c, runtime.GOOS+"/"+runtime.GOARCH+" · "+runtime.Version())).FontSize(kit.TextSM).
				TextColor(p.Label2).Selectable()
		})
	})
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		kit.Label(c, t, a.tr("Made with"))
		kit.Group(c, t, func() {
			for i, credit := range credits {
				name := credit.name
				if v := moduleVersion(credit.module); credit.module != "" && v != "" {
					name += " " + v
				}
				kit.GroupRow(c.Key(credit.name), t, i == 0, name, a.tr(credit.what), func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						mono(ui.Text(c, credit.license)).FontSize(kit.TextSM).TextColor(p.Label3)
						ui.Link(c, a.tr("Website"), credit.url).FontSize(kit.TextBase).TextColor(p.Label2).Underline().
							Label(a.trf("%s website", credit.name))
					})
				})
			}
		})
	})
}
