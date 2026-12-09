package native

import (
	"image"
	"image/color"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/native/kit"
	"ottr/internal/translate"
)

const (
	onboardStepWelcome = iota
	onboardStepAudio
	onboardStepASR
	onboardStepTranslate
	onboardStepTry
	onboardStepReady
	onboardStepCount
)

var (
	kobbeGrainOnce  sync.Once
	kobbeGrainLight *ui.Bitmap
	kobbeGrainDark  *ui.Bitmap
)

// kobbeGrain returns a deterministic, tileable monochrome noise bitmap used to
// give the onboarding backdrop and left frosted card a subtle tactile grain
// inspired by kobbe.io.
func kobbeGrain(lightParticles bool) *ui.Bitmap {
	kobbeGrainOnce.Do(func() {
		const size = 128
		lightImg := image.NewNRGBA(image.Rect(0, 0, size, size))
		darkImg := image.NewNRGBA(image.Rect(0, 0, size, size))
		var seed uint32 = 0x51f2c9a3
		next := func() uint32 {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			return seed
		}
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				v := next() & 0xff
				// Sparse, fine-grained speckle: most pixels transparent, some
				// carrying low alpha for an organic frosted-matte finish.
				a := uint8(0)
				if v > 140 {
					a = uint8((v - 140) / 8) // 0..14
				}
				lightImg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: a})
				darkImg.SetNRGBA(x, y, color.NRGBA{R: 12, G: 12, B: 16, A: a})
			}
		}
		kobbeGrainLight = ui.NewBitmap(lightImg)
		kobbeGrainDark = ui.NewBitmap(darkImg)
	})
	if lightParticles {
		return kobbeGrainLight
	}
	return kobbeGrainDark
}

func tileGrain(p *ui.Painter, bmp *ui.Bitmap, r ui.Rect, radius float32) {
	if bmp == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	bw, bh := bmp.Size()
	if bw <= 0 || bh <= 0 {
		return
	}
	src := ui.Rect{W: float32(bw), H: float32(bh)}
	p.Clip(r, radius, func() {
		for y := r.Y; y < r.Y+r.H; y += float32(bh) {
			for x := r.X; x < r.X+r.W; x += float32(bw) {
				dst := ui.Rect{X: x, Y: y, W: float32(bw), H: float32(bh)}
				p.ImageRegion(bmp, src, dst, ui.ImageOptions{})
			}
		}
	})
}

// drawKobbeCanvas paints the full-area onboarding backdrop:
//   - Light theme: matte black with subtle monochrome ambient glow & fine grain.
//   - Dark theme: matte white with subtle soft-silver ambient glow & fine grain.
func drawKobbeCanvas(p *ui.Painter, r ui.Rect, darkTheme bool) {
	if !darkTheme {
		p.Fill(r, ui.Hex("#0B0B0E"), 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.78, Y: 0.22},
			Stops: []ui.GradientStop{
				{Color: ui.RGBA(255, 255, 255, 0.09), At: 0},
				{Color: ui.RGBA(210, 214, 224, 0.035), At: 0.45},
				{Color: ui.Transparent, At: 1},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.25, Y: 0.85},
			Stops: []ui.GradientStop{
				{Color: ui.RGBA(230, 220, 210, 0.055), At: 0},
				{Color: ui.Transparent, At: 0.85},
			},
		}, 0)
		tileGrain(p, kobbeGrain(true), r, 0)
		return
	}
	p.Fill(r, ui.Hex("#F2F2F5"), 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.78, Y: 0.20},
		Stops: []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.90), At: 0},
			{Color: ui.RGBA(235, 236, 242, 0.45), At: 0.50},
			{Color: ui.Transparent, At: 1},
		},
	}, 0)
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.22, Y: 0.86},
		Stops: []ui.GradientStop{
			{Color: ui.RGBA(185, 190, 202, 0.16), At: 0},
			{Color: ui.Transparent, At: 0.85},
		},
	}, 0)
	tileGrain(p, kobbeGrain(false), r, 0)
}

// drawKobbeCard paints the large frosted card on the left.
func drawKobbeCard(p *ui.Painter, r ui.Rect, radius float32, darkTheme bool) {
	if !darkTheme {
		p.Shadow(r, radius, 0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.48))
		p.Fill(r, ui.RGBA(250, 250, 252, 0.94), radius)
		p.FillGradient(r, ui.LinearGradient{
			Angle: 180,
			Stops: []ui.GradientStop{
				{Color: ui.RGBA(255, 255, 255, 0.45), At: 0},
				{Color: ui.RGBA(255, 255, 255, 0), At: 0.40},
			},
		}, radius)
		tileGrain(p, kobbeGrain(false), r, radius)
		p.Stroke(r, ui.RGBA(255, 255, 255, 0.72), radius, 1)
		return
	}
	p.Shadow(r, radius, 0, 16, 36, 0, ui.RGBA(0, 0, 0, 0.22))
	p.Fill(r, ui.RGBA(22, 22, 26, 0.94), radius)
	p.FillGradient(r, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: ui.RGBA(255, 255, 255, 0.07), At: 0},
			{Color: ui.RGBA(255, 255, 255, 0), At: 0.40},
		},
	}, radius)
	tileGrain(p, kobbeGrain(true), r, radius)
	p.Stroke(r, ui.RGBA(255, 255, 255, 0.14), radius, 1)
}

// stagePalette holds high-contrast ink & frosted-glass tones for the right-hand
// stage floating over the inverted backdrop (black in light mode, white in dark).
type stagePalette struct {
	ink        ui.Color
	ink2       ui.Color
	ink3       ui.Color
	glass      ui.Color
	glassHi    ui.Color
	border     ui.Color
	borderHi   ui.Color
	accent     ui.Color
	accentSoft ui.Color
	track      ui.Color
}

func onboardStagePalette(t *ui.Theme) stagePalette {
	p := pal(t)
	if !t.Dark {
		return stagePalette{
			ink:        ui.RGBA(255, 255, 255, 0.96),
			ink2:       ui.RGBA(255, 255, 255, 0.70),
			ink3:       ui.RGBA(255, 255, 255, 0.46),
			glass:      ui.RGBA(255, 255, 255, 0.06),
			glassHi:    ui.RGBA(255, 255, 255, 0.11),
			border:     ui.RGBA(255, 255, 255, 0.14),
			borderHi:   ui.RGBA(255, 255, 255, 0.36),
			accent:     p.Accent,
			accentSoft: ui.RGBA(255, 255, 255, 0.10),
			track:      ui.RGBA(255, 255, 255, 0.18),
		}
	}
	return stagePalette{
		ink:        ui.RGBA(18, 18, 22, 0.95),
		ink2:       ui.RGBA(18, 18, 22, 0.65),
		ink3:       ui.RGBA(18, 18, 22, 0.42),
		glass:      ui.RGBA(15, 15, 22, 0.045),
		glassHi:    ui.RGBA(15, 15, 22, 0.085),
		border:     ui.RGBA(15, 15, 22, 0.12),
		borderHi:   ui.RGBA(15, 15, 22, 0.30),
		accent:     p.Accent,
		accentSoft: ui.RGBA(15, 15, 22, 0.07),
		track:      ui.RGBA(15, 15, 22, 0.14),
	}
}

// onboardingPage is the full-area first-run guide: one large frosted card on
// the left over a kobbe.io-inspired frosted-grain backdrop (black in light
// theme, white in dark theme), with a contextual preview stage on the right.
func (a *App) onboardingPage(c *ui.Context, t *ui.Theme) {
	if !a.modelLoaded {
		a.loadModels()
	}
	if a.Trans != nil && !a.loadedTrans {
		a.loadTransSettings()
	}
	if a.Trans != nil && !a.localTransLoaded {
		a.loadLocalTransModels()
	}
	if a.onboardStep < 0 {
		a.onboardStep = 0
	}
	if a.onboardStep >= onboardStepCount {
		a.onboardStep = onboardStepCount - 1
	}

	width, _ := c.Size()
	showStage := width >= 820
	pad := float32(20)
	if !showStage {
		pad = 12
	}

	root := ui.Row(c).Grow(1).FillWidth().FillHeight().Clip().Padding(pad, pad).Gap(24).AlignItems(ui.Stretch)
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		drawKobbeCanvas(p, r, t.Dark)
	})
	root.Children(func() {
		// Left: one large frosted card.
		card := ui.Column(c).FillHeight().Radius(22).Clip().Padding(24, 28)
		switch {
		case width >= 1040:
			card.Width(520).Shrink(0)
		case showStage:
			card.Width(450).Shrink(0)
		default:
			card.Grow(1).FillWidth()
		}
		card.Draw(func(p *ui.Painter, r ui.Rect) {
			drawKobbeCard(p, r, 22, t.Dark)
		})
		card.Children(func() {
			a.onboardingHeader(c, t)
			ui.Scroll(c.Key("onboard-body")).Grow(1).FillWidth().MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Padding(20, 0, 16, 0).Gap(18).Children(func() {
					switch a.onboardStep {
					case onboardStepWelcome:
						a.onboardWelcomeStep(c, t)
					case onboardStepAudio:
						a.onboardAudioStep(c, t)
					case onboardStepASR:
						a.onboardASRStep(c, t)
					case onboardStepTranslate:
						a.onboardTranslateStep(c, t)
					case onboardStepTry:
						a.onboardTryStep(c, t)
					case onboardStepReady:
						a.onboardReadyStep(c, t)
					}
				})
			})
			a.onboardingFooter(c, t)
		})

		// Right: live contextual preview directly on the frosted-grain canvas.
		if showStage {
			ui.Column(c).Grow(1).FillHeight().MinWidth(0).Center().Padding(24, 24).Children(func() {
				a.onboardingStage(c, t)
			})
		}
	})
}

func (a *App) onboardingHeader(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	phase := 0
	if a.onboardStep == onboardStepTry {
		phase = 1
	} else if a.onboardStep >= onboardStepReady {
		phase = 2
	}
	phases := []string{a.tr("Setup"), a.tr("Try it"), a.tr("Ready")}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			for i, label := range phases {
				if i > 0 {
					ui.Text(c, "›").FontSize(12).TextColor(p.Label3)
				}
				ink := p.Label3
				weight := 400
				if i == phase {
					ink = p.Label
					weight = 600
				}
				ui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(ink)
			}
			ui.Spacer(c)
			mono(ui.Text(c, a.trf("%d / %d", a.onboardStep+1, onboardStepCount))).FontSize(11).TextColor(p.Label3)
		})
		progress := float32(a.onboardStep+1) / float32(onboardStepCount)
		ui.Box(c).FillWidth().Height(3).Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(r, p.Separator, 2)
			painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * progress, H: r.H}, p.Accent, 2)
		})
	})
}

func (a *App) onboardingFooter(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).FillWidth().Padding(14, 0, 0, 0).Gap(10).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
		if a.onboardStep == onboardStepWelcome {
			if kit.Button(c, t, kit.Ghost, nil, a.tr("Later"), false).
				Tooltip(a.tr("Record without a transcript for now")).Clicked() {
				a.onboarding, a.onboardLater = false, true
			}
		} else {
			if kit.Button(c, t, kit.Secondary, nil, a.tr("Back"), false).Clicked() {
				a.onboardStep--
			}
		}
		ui.Spacer(c)
		if a.onboardStep == onboardStepASR && a.MM != nil {
			if kit.Button(c, t, kit.Ghost, iconFolderOpen, a.tr("Open folder"), false).
				Tooltip(a.tr("Open the folder models are installed in")).Clicked() {
				mygo.Shell.OpenPath(a.MM.ModelsDir())
			}
		}
		switch a.onboardStep {
		case onboardStepTry:
			label := a.tr("Skip")
			kind := kit.Secondary
			if a.onboardSampleOn {
				label = a.tr("Continue")
				kind = kit.Primary
			}
			if kit.Button(c, t, kind, nil, label, false).Clicked() {
				a.onboardStep++
			}
		case onboardStepReady:
			if kit.Button(c, t, kit.Primary, nil, a.tr("Get started"), false).Clicked() {
				a.onboarding, a.onboardLater = false, true
			}
		default:
			if kit.Button(c, t, kit.Primary, nil, a.tr("Continue"), false).Clicked() {
				a.onboardStep++
			}
		}
	})
}

// Step 0: Welcome & language pair selection.
func (a *App) onboardWelcomeStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).Size(44, 44).Radius(12).Center().Background(p.AccentSoft).Border(1, p.Separator).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(1).Children(func() {
				ui.Text(c, "ot").FontSize(17).FontWeight(700).LetterSpacing(-0.5).TextColor(p.Label)
				ui.Box(c).Size(5, 5).Radius(3).Background(p.Accent).Margin(4, 0, 0, 0)
			})
		})
		ui.Text(c, a.tr("Welcome to Ottr")).FontSize(22).FontWeight(600).LetterSpacing(-0.4).TextColor(p.Label)
		ui.Text(c, a.tr("Turn your screen and computer audio into local transcripts and bilingual subtitles.")).
			FontSize(13).TextColor(p.Label2)
	})

	names, codes := a.langChoices()
	spoken := a.langLabel(a.defaultLanguage)
	spokenOpts := make([]kit.SelectOption[string], len(names))
	for i, name := range names {
		spokenOpts[i] = kit.SelectOption[string]{Value: name, Label: name}
	}

	target := ""
	if a.liveTranslate {
		target = a.trLang
	}
	targetOpts := make([]kit.SelectOption[string], 0, len(langs)+1)
	targetOpts = append(targetOpts, kit.SelectOption[string]{Value: "", Label: a.tr("Off")})
	for _, l := range langs {
		targetOpts = append(targetOpts, kit.SelectOption[string]{Value: l.code, Label: l.name})
	}

	ui.Column(c).FillWidth().Gap(14).Padding(6, 0, 0, 0).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, a.tr("Spoken language")).FontSize(12).FontWeight(500).TextColor(p.Label2)
			kit.Select(c.Key("onboard-spoken"), t, &spoken, spokenOpts, kit.SelectStyle{
				Name:  a.tr("Spoken language"),
				Width: 320,
				Icon:  iconCaptionLang,
			}, func(choice string) {
				for i, name := range names {
					if name == choice && codes[i] != a.defaultLanguage {
						a.setDefaultLanguage(codes[i], nil)
					}
				}
			})
		})

		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, a.tr("Translate into")).FontSize(12).FontWeight(500).TextColor(p.Label2)
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Width(320).Shrink(0).Children(func() {
					kit.Select(c.Key("onboard-target"), t, &target, targetOpts, kit.SelectStyle{
						Name:  a.tr("Translate into"),
						Width: 320,
						Icon:  iconLanguages,
					}, a.setLiveTarget)
				})
				canSwap := a.defaultLanguage != "" && a.defaultLanguage != "auto" && a.liveTranslate && a.trLang != ""
				if canSwap && kit.Button(c.Key("onboard-swap"), t, kit.Ghost, iconRefresh, "", false).Tooltip(a.tr("Swap languages")).Clicked() {
					prevSpoken := a.defaultLanguage
					prevTarget := a.trLang
					a.setDefaultLanguage(prevTarget, nil)
					a.setLiveTarget(prevSpoken)
				}
			})
		})
	})
}

// Step 1: System audio & privacy.
func (a *App) onboardAudioStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Allow Ottr to hear your computer")).FontSize(20).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Choose the system audio output Ottr listens to for recordings and live subtitles.")).
			FontSize(13).TextColor(p.Label2)
	})

	kit.Group(c, t, func() {
		ui.Row(c).FillWidth().Padding(14, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Size(36, 36).Radius(18).Center().Background(p.AccentSoft).Children(func() {
				ui.Icon(c, iconSpeaker).FontSize(18).TextColor(p.Accent)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, a.tr("System audio only")).FontSize(14).FontWeight(600).TextColor(p.Label)
				subtitle := a.tr("Listens to audio played on this computer")
				if a.speaker.Name != "" {
					subtitle = a.speaker.Name
				}
				ui.Text(c, subtitle).FontSize(12).TextColor(p.Label2).SingleLine()
			})
			if a.speaker.ID != "" {
				ui.Row(c).Size(22, 22).Radius(11).Center().Background(p.GreenSoft).Children(func() {
					ui.Icon(c, iconCheck).FontSize(12).TextColor(p.Green)
				})
			}
		})
		if len(a.speakers) > 1 {
			options := make([]kit.SelectOption[string], 0, len(a.speakers))
			for _, dev := range a.speakers {
				options = append(options, kit.SelectOption[string]{Value: dev.ID, Label: dev.Name})
			}
			id := a.speaker.ID
			kit.GroupRow(c, t, false, a.tr("Output device"), "", func() {
				kit.Select(c.Key("onboard-speaker"), t, &id, options, kit.SelectStyle{
					Name:   a.tr("Output device"),
					Width:  240,
					Icon:   iconSpeaker,
					Bare:   true,
					Shrink: true,
				}, func(chosen string) {
					for _, dev := range a.speakers {
						if dev.ID == chosen {
							a.speaker = dev
						}
					}
				})
			})
		}
	})

	ui.Column(c).FillWidth().Gap(10).Padding(4, 0, 0, 0).Children(func() {
		ui.Text(c, a.tr("Your privacy")).FontSize(12).FontWeight(600).TextColor(p.Label2)
		a.onboardTipRow(c, t, iconWaveform, a.tr("On-device recognition"), a.tr("Speech recognition runs locally on this computer."))
		a.onboardTipRow(c, t, iconScreen, a.tr("Only what you choose"), a.tr("Ottr captures only the screen or window you pick."))
		a.onboardTipRow(c, t, iconLock, a.tr("Stored locally"), a.tr("Recordings and transcripts stay in your local folder."))
	})
}

// Step 2: Speech recognition models.
func (a *App) onboardASRStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Speech recognition")).FontSize(20).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Ottr transcribes on this computer. Download one model once; you can change it anytime in Settings.")).
			FontSize(13).TextColor(p.Label2)
	})
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, a.tr("On-device")).FontSize(12).FontWeight(500).TextColor(p.Label2)
		kit.Group(c, t, func() {
			if a.modelLoading {
				ui.Row(c).Padding(14, 16).Gap(8).AlignItems(ui.Center).Children(func() {
					spinner(c, t, a.tr("Looking for models"), 14)
					ui.Text(c, a.tr("Looking for models…")).FontSize(13).TextColor(p.Label3)
				})
				return
			}
			for i, offer := range a.modelList {
				a.modelRow(c.Key("onboard-asr-"+offer.ID), t, offer, i == 0)
			}
		})
	})
}

// Step 3: Translation model / provider selection.
func (a *App) onboardTranslateStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Translation")).FontSize(20).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Start with cloud translation right away, or download a local model in the background.")).
			FontSize(13).TextColor(p.Label2)
	})

	if a.Trans != nil && len(a.localTransModels) > 0 {
		active, hasActive := a.activeLocalTransModel()
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, a.tr("On-device")).FontSize(12).FontWeight(500).TextColor(p.Label2)
			kit.Group(c, t, func() {
				for i, offer := range a.localTransModels {
					a.localTransModelRow(c.Key("onboard-mt-"+offer.ID), t, offer, i == 0,
						hasActive && active.ID == offer.ID && a.translatorInUse() == translate.ProviderLocal)
				}
			})
		})
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, a.tr("Cloud")).FontSize(12).FontWeight(500).TextColor(p.Label2)
		inUse := a.translatorInUse()
		kit.Group(c, t, func() {
			first := true
			for _, tr := range a.translators() {
				if tr.id == translate.ProviderLocal {
					continue
				}
				chosen := tr.id == inUse
				btn := ui.ButtonBase(c.Key("onboard-tr-"+tr.id)).FillWidth().Padding(12, 16).Gap(12).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Role(ui.RoleRadio).Checked(chosen)
				if !first {
					btn.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
				}
				if chosen {
					btn.Background(p.AccentSoft)
				} else if btn.Hovered() {
					btn.Background(p.Fill)
				}
				first = false
				btn.Children(func() {
					a.radioDot(c, t, chosen)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, tr.name).FontSize(13).FontWeight(500).TextColor(p.Label).SingleLine()
						ui.Text(c, tr.detail).FontSize(11).TextColor(p.Label2).SingleLine()
					})
				})
				if btn.Clicked() && !chosen {
					a.useTranslator(tr.id)
				}
			}
		})
		ui.Text(c, a.tr("Only the recognized text is sent to the selected cloud service.")).
			FontSize(11).TextColor(p.Label3)
	})
}

// Step 4: Try it checklist & sample walkthrough.
func (a *App) onboardTryStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Try it out")).FontSize(20).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Play a sample preview or check that audio, recognition, and translation are ready.")).
			FontSize(13).TextColor(p.Label2)
	})

	sampleLabel := a.tr("Play sample")
	sampleIcon := iconPlay
	if a.onboardSampleOn {
		sampleLabel = a.tr("Stop sample")
		sampleIcon = iconStop
	}
	if kit.Button(c, t, kit.Secondary, sampleIcon, sampleLabel, false).Clicked() {
		a.onboardSampleOn = !a.onboardSampleOn
	}

	audioReady := a.speaker.ID != "" || a.onboardSampleOn
	asrReady := a.modelInUse != "" || a.onboardSampleOn
	transReady := a.liveTranslate || a.onboardSampleOn

	asrDetail := a.onboardASRName()
	if a.modelInUse == "" && !a.onboardSampleOn {
		asrDetail = a.tr("Download a model in the previous step")
	}
	transDetail := a.onboardTranslatorName()

	ui.Column(c).FillWidth().Gap(12).Padding(6, 0, 0, 0).Children(func() {
		a.onboardCheckRow(c, t, audioReady, a.tr("Receive computer audio"), a.tr("System audio output is ready"))
		a.onboardCheckRow(c, t, asrReady, a.tr("Recognize speech"), asrDetail)
		a.onboardCheckRow(c, t, transReady, a.tr("Translate subtitles"), transDetail)
	})
}

// Step 5: Ready summary.
func (a *App) onboardReadyStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("You're all set")).FontSize(22).FontWeight(600).LetterSpacing(-0.4).TextColor(p.Label)
		ui.Text(c, a.tr("Everything is configured and ready for your first recording or live subtitle session.")).
			FontSize(13).TextColor(p.Label2)
	})

	ui.Column(c).FillWidth().Gap(14).Padding(8, 0, 0, 0).Children(func() {
		a.onboardTipRow(c, t, iconScreen, a.tr("Record screen or window"),
			a.tr("Pick any display or meeting window from the recorder bar to capture with live subtitles."))
		a.onboardTipRow(c, t, iconCaptions, a.tr("Float bilingual subtitles"),
			a.tr("Open Live Subtitles anytime to overlay translated captions over videos or meetings."))
	})
}

func (a *App) onboardTipRow(c *ui.Context, t *ui.Theme, icon *ui.SVG, title, body string) {
	p := pal(t)
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Row(c).Size(32, 32).Radius(10).Center().Background(p.Fill).Shrink(0).Children(func() {
			ui.Icon(c, icon).FontSize(16).TextColor(p.Accent)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Label)
			ui.Text(c, body).FontSize(12).TextColor(p.Label2)
		})
	})
}

func (a *App) onboardCheckRow(c *ui.Context, t *ui.Theme, done bool, title, detail string) {
	p := pal(t)
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		if done {
			ui.Row(c).Size(22, 22).Radius(11).Center().Background(p.GreenSoft).Shrink(0).Children(func() {
				ui.Icon(c, iconCheck).FontSize(12).TextColor(p.Green)
			})
		} else {
			ui.Box(c).Size(22, 22).Radius(11).Border(1.5, p.Separator2).Shrink(0)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Label)
			ui.Text(c, detail).FontSize(12).TextColor(p.Label2).SingleLine()
		})
	})
}

func (a *App) radioDot(c *ui.Context, t *ui.Theme, on bool) {
	p := pal(t)
	if on {
		ui.Row(c).Size(18, 18).Radius(9).Center().Background(p.Accent).Shrink(0).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(ui.Hex("#FFFFFF"))
		})
		return
	}
	ui.Box(c).Size(18, 18).Radius(9).Border(1.5, p.Separator2).Shrink(0)
}

func (a *App) onboardASRName() string {
	for _, offer := range a.modelList {
		if offer.Installed && offer.Path == a.modelInUse {
			return a.tr(offer.Name)
		}
	}
	if len(a.modelList) > 0 {
		return a.tr(a.modelList[0].Name)
	}
	return "SenseVoice"
}

func (a *App) onboardTranslatorName() string {
	id := a.translatorInUse()
	for _, tr := range a.translators() {
		if tr.id == id {
			return tr.name
		}
	}
	return "Index-Translate"
}

// onboardingStage renders the right-hand contextual preview directly over the
// inverted frosted-grain backdrop.
func (a *App) onboardingStage(c *ui.Context, t *ui.Theme) {
	sp := onboardStagePalette(t)
	switch a.onboardStep {
	case onboardStepWelcome:
		a.stageSubtitlePreview(c, sp,
			"Today I want to beat this new game.",
			"今天我想把这个新游戏通关。",
			"Oh, here comes the boss!",
			"啊，Boss 出来了！")
	case onboardStepAudio:
		a.stagePrivacyPreview(c, sp)
	case onboardStepASR:
		a.stagePipelinePreview(c, sp, 1, "Oh, here comes the boss!", "啊，Boss 出来了！")
	case onboardStepTranslate:
		a.stagePipelinePreview(c, sp, 2, "Let's check the comments first.", "先看一下评论吧。")
	case onboardStepTry:
		active := 0
		orig := a.tr("Listening…")
		trans := ""
		if a.onboardSampleOn {
			active = 2
			orig = "Let's check the comments first."
			trans = "先看一下评论吧。"
		}
		a.stagePipelinePreview(c, sp, active, orig, trans)
	case onboardStepReady:
		a.stageReadyPreview(c, sp)
	}
}

func (a *App) stageSubtitlePreview(c *ui.Context, sp stagePalette, l1, t1, l2, t2 string) {
	ui.Column(c).FillWidth().MaxWidth(440).FillHeight().Children(func() {
		ui.Spacer(c)
		ui.Column(c).FillWidth().Gap(14).Padding(22, 24).Radius(18).
			Background(sp.glass).Border(1, sp.border).Children(func() {
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, l1).FontSize(13).FontWeight(500).TextColor(sp.ink2)
				ui.Text(c, t1).FontSize(16).FontWeight(600).TextColor(sp.ink)
			})
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, l2).FontSize(13).FontWeight(500).TextColor(sp.ink2)
				ui.Text(c, t2).FontSize(17).FontWeight(700).TextColor(sp.accent)
			})
			ui.Box(c).FillWidth().Height(3).Margin(6, 0, 0, 0).Draw(func(painter *ui.Painter, r ui.Rect) {
				painter.Fill(r, sp.track, 2)
				painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * 0.42, H: r.H}, sp.ink, 2)
			})
		})
	})
}

func (a *App) stagePrivacyPreview(c *ui.Context, sp stagePalette) {
	ui.Column(c).FillWidth().MaxWidth(420).Gap(16).Children(func() {
		ui.Column(c).FillWidth().Gap(12).Padding(18, 20).Radius(16).
			Background(sp.glass).Border(1, sp.border).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconSpeaker).FontSize(15).TextColor(sp.ink2)
				ui.Text(c, a.tr("System audio only")).FontSize(12).FontWeight(500).TextColor(sp.ink2)
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "ottr").FontSize(15).FontWeight(700).LetterSpacing(-0.4).TextColor(sp.ink)
				ui.Box(c).Size(5, 5).Radius(3).Background(sp.accent).Margin(4, 0, 0, 2)
				ui.Spacer(c)
				ui.Row(c).Size(40, 22).Radius(11).Padding(2, 2).Background(sp.accent).AlignItems(ui.Center).Children(func() {
					ui.Spacer(c)
					ui.Box(c).Size(18, 18).Radius(9).Background(ui.Hex("#FFFFFF"))
				})
			})
		})

		ui.Column(c).FillWidth().Gap(14).Padding(20, 22).Radius(16).
			Background(sp.glass).Border(1, sp.border).Children(func() {
			ui.Text(c, a.tr("Your privacy")).FontSize(14).FontWeight(600).TextColor(sp.ink)
			a.stagePrivacyRow(c, sp, iconWaveform, a.tr("On-device recognition"), a.tr("Speech recognition runs locally on this computer."))
			a.stagePrivacyRow(c, sp, iconScreen, a.tr("Only what you choose"), a.tr("Ottr captures only the screen or window you pick."))
			a.stagePrivacyRow(c, sp, iconLock, a.tr("Stored locally"), a.tr("Recordings and transcripts stay in your local folder."))
		})
	})
}

func (a *App) stagePrivacyRow(c *ui.Context, sp stagePalette, icon *ui.SVG, title, body string) {
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(sp.accent).Margin(2, 0, 0, 0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(sp.ink)
			ui.Text(c, body).FontSize(12).TextColor(sp.ink2)
		})
	})
}

func (a *App) stagePipelinePreview(c *ui.Context, sp stagePalette, active int, orig, trans string) {
	bars := []float32{6, 12, 8, 16, 14, 18, 10, 14, 8, 12, 6, 10}
	ui.Column(c).FillWidth().MaxWidth(420).Gap(0).Children(func() {
		a.stagePipelineNode(c, sp, active == 0, iconSpeaker, a.tr("System audio only"), "", func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Height(20).Children(func() {
				for _, h := range bars {
					if active == 0 && !a.onboardSampleOn {
						h = 5
					}
					ui.Box(c).Size(3, h).Radius(2).Background(sp.ink2)
				}
			})
		})
		ui.Box(c).Size(1, 18).Background(sp.border).Margin(0, 0, 0, 32)
		a.stagePipelineNode(c, sp, active == 1, iconWaveform, a.onboardASRName(), a.tr("On-device"), func() {
			if orig != "" {
				ui.Text(c, orig).FontSize(13).FontWeight(500).TextColor(sp.ink)
			}
		})
		ui.Box(c).Size(1, 18).Background(sp.border).Margin(0, 0, 0, 32)
		a.stagePipelineNode(c, sp, active == 2, iconProvider, a.onboardTranslatorName(), "", func() {
			if trans != "" {
				ui.Text(c, trans).FontSize(14).FontWeight(600).TextColor(sp.accent)
			}
		})
	})
}

func (a *App) stagePipelineNode(c *ui.Context, sp stagePalette, focused bool, icon *ui.SVG, title, badge string, body func()) {
	bg := sp.glass
	border := sp.border
	if focused {
		bg = sp.glassHi
		border = sp.borderHi
	}
	ui.Row(c).FillWidth().Padding(16, 18).Gap(14).Radius(16).AlignItems(ui.Center).
		Background(bg).Border(1, border).Children(func() {
		ui.Row(c).Size(34, 34).Radius(10).Center().Background(sp.accentSoft).Shrink(0).Children(func() {
			ui.Icon(c, icon).FontSize(16).TextColor(sp.accent)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(sp.ink2)
				if badge != "" {
					ui.Row(c).Padding(2, 7).Radius(9999).Background(sp.glassHi).Children(func() {
						ui.Text(c, badge).FontSize(10).FontWeight(500).TextColor(sp.ink2)
					})
				}
			})
			if body != nil {
				body()
			}
		})
	})
}

func (a *App) stageReadyPreview(c *ui.Context, sp stagePalette) {
	ui.Column(c).FillWidth().MaxWidth(440).FillHeight().AlignItems(ui.Center).Children(func() {
		ui.Spacer(c)
		ui.Column(c).Size(96, 96).Radius(24).Center().Background(sp.glassHi).Border(1, sp.borderHi).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(2).Children(func() {
				ui.Text(c, "ottr").FontSize(26).FontWeight(700).LetterSpacing(-0.8).TextColor(sp.ink)
				ui.Box(c).Size(7, 7).Radius(4).Background(sp.accent).Margin(7, 0, 0, 0)
			})
		})
		ui.Spacer(c)
		ui.Column(c).FillWidth().Gap(4).Padding(18, 22).Radius(16).Background(sp.glass).Border(1, sp.border).Children(func() {
			ui.Text(c, "This boss's second phase is really tough.").FontSize(13).FontWeight(500).TextColor(sp.ink2)
			ui.Text(c, "这个 Boss 的第二阶段超强的。").FontSize(16).FontWeight(700).TextColor(sp.accent)
		})
	})
}
