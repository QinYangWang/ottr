package native

import (
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
	"ottr/internal/providers"
	"ottr/internal/translate"
)

const onboardStepCount = 5

type onboardMicStatus uint8

const (
	onboardMicUnchecked onboardMicStatus = iota
	onboardMicChecking
	onboardMicReady
	onboardMicUnavailable
)

// onboardingPage takes over the main content area on first run (when no ASR
// model is installed yet). The background follows the active theme, the left
// card is a pure animated Ottr ASCII art showcase, and the right side holds
// the 5-step setup flow in Ottr's standard theme controls.
func (a *App) onboardingPage(c *ui.Context, t *ui.Theme) {
	if a.MM != nil && !a.modelLoaded && !a.modelLoading {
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

	p := pal(t)
	winW, _ := c.Size()
	if winW <= 0 {
		winW = 800
	}
	showArt := winW >= 740

	ui.Row(c).Fill().Background(p.Window).AlignItems(ui.Stretch).Children(func() {
		if showArt {
			artW := clampFloat32(winW*0.42, 310, 440)
			ui.Column(c).Width(artW).FillHeight().Shrink(0).Padding(16, 0, 16, 16).Children(func() {
				ui.Box(c).Fill().Radius(kit.RadiusPane).Border(1, p.Separator).Clip().
					Draw(func(painter *ui.Painter, r ui.Rect) {
						a.onboardASCII.drawOttrASCII(painter, r, kit.RadiusPane, asciiModeOnboarding, t.Dark)
					})
			})
		}

		// Right action area: default theme background and native kit controls.
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
			// Header: step indicator + compact interface language toggle.
			ui.Row(c).FillWidth().Padding(24, 32, 16, 32).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
					ui.Text(c, a.trf("Step %d of %d", a.onboardStep+1, onboardStepCount)).
						FontSize(12).FontWeight(500).TextColor(p.Label3)
					ui.Row(c).FillWidth().MaxWidth(220).Gap(6).Children(func() {
						for i := 0; i < onboardStepCount; i++ {
							col := p.Separator2
							if i <= a.onboardStep {
								col = p.Accent
							}
							ui.Box(c).Grow(1).Height(3).Radius(2).Background(col)
						}
					})
				})
				a.onboardLangSwitch(c, t)
			})

			// Scrollable step body.
			ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Padding(4, 32, 20, 32).Gap(18).Children(func() {
					switch a.onboardStep {
					case 0:
						a.onboardPermissionsStep(c, t)
					case 1:
						a.onboardStorageStep(c, t)
					case 2:
						a.onboardASRStep(c, t)
					case 3:
						a.onboardTranslateStep(c, t)
					default:
						a.onboardDoneStep(c, t)
					}
				})
			})

			// Footer navigation bar.
			a.onboardFooter(c, t)
		})
	})
}

func (a *App) onboardLangSwitch(c *ui.Context, t *ui.Theme) {
	lang := "en"
	if a.language == "zh" {
		lang = "zh"
	}
	kit.Select(c.Key("onboard-ui-lang"), t, &lang, []kit.SelectOption[string]{
		{Value: "en", Label: "English"},
		{Value: "zh", Label: "简体中文"},
	}, kit.SelectStyle{
		Name:   a.tr("Language"),
		Width:  124,
		Bare:   true,
		Shrink: true,
	}, func(choice string) {
		if choice != a.language && !(choice == "en" && a.language == "") {
			a.setInterfaceLanguage(choice)
		}
	})
}

func (a *App) onboardFooter(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Row(c).FillWidth().Padding(14, 32, 20, 32).Gap(10).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
		if a.onboardStep == 0 {
			if kit.Button(c.Key("onboard-later"), t, kit.Secondary, nil, a.tr("Later"), false).Clicked() {
				a.dismissOnboarding()
			}
		} else {
			if kit.Button(c.Key("onboard-back"), t, kit.Secondary, nil, a.tr("Back"), false).Clicked() {
				a.onboardStep--
			}
		}
		ui.Spacer(c)
		switch a.onboardStep {
		case 0:
			if kit.Button(c.Key("onboard-next"), t, kit.Primary, nil, a.tr("Continue"), false).Clicked() {
				a.onboardStep = 1
			}
		case 1:
			if kit.Button(c.Key("onboard-next"), t, kit.Primary, nil, a.tr("Continue"), false).Clicked() {
				a.onboardStep = 2
			}
		case 2:
			if kit.Button(c.Key("onboard-skip-asr"), t, kit.Secondary, nil, a.tr("Skip"), false).Clicked() {
				a.onboardStep = 3
			}
			if kit.Button(c.Key("onboard-next"), t, kit.Primary, nil, a.tr("Continue"), false).Clicked() {
				a.onboardStep = 3
			}
		case 3:
			if kit.Button(c.Key("onboard-skip-tr"), t, kit.Secondary, nil, a.tr("Skip"), false).Clicked() {
				a.onboardStep = 4
			}
			if kit.Button(c.Key("onboard-next"), t, kit.Primary, nil, a.tr("Continue"), false).Clicked() {
				a.onboardStep = 4
			}
		default:
			if kit.Button(c.Key("onboard-finish"), t, kit.Primary, nil, a.tr("Get started"), false).Clicked() {
				a.dismissOnboarding()
			}
		}
	})
}

func (a *App) dismissOnboarding() {
	a.onboarding = false
	a.onboardLater = true
	a.onboardStep = 0
}

// Step 1: System permissions (screen recording, system audio, microphone, camera).
func (a *App) onboardPermissionsStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("System permissions")).FontSize(22).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Allow only the permissions you need for recording. You can skip any item or change it later in System Settings.")).
			FontSize(13).TextColor(p.Label2)
	})

	speakerDetail := a.tr("Record audio played by meetings and apps")
	if a.speaker.Name != "" {
		speakerDetail = a.speaker.Name
	}
	micDetail := a.tr("Record your voice alongside system audio")
	if a.microphone.Name != "" {
		micDetail = a.microphone.Name
	}
	micSettings := permissionSettingsURL("mic")
	micReady := runtime.GOOS == "windows" && a.onboardMic == onboardMicReady
	if micReady {
		micSettings = ""
	} else if runtime.GOOS == "windows" && a.onboardMic == onboardMicUnavailable {
		micDetail = a.tr("Microphone unavailable")
	}

	kit.Group(c, t, func() {
		a.onboardScreenCaptureRow(c.Key("perm-screen"), t, true, iconScreen,
			a.tr("Screen recording"), a.tr("Capture your display or a specific meeting window"))
		// The ScreenCaptureKit loopback stream uses the same permission as screen capture.
		a.onboardScreenCaptureRow(c.Key("perm-audio"), t, false, iconSpeaker, a.tr("System audio"), speakerDetail)
		if runtime.GOOS == "windows" && a.Monitor != nil {
			var allow func()
			if a.onboardMic == onboardMicUnchecked || a.onboardMic == onboardMicChecking {
				allow = a.checkOnboardMicrophone
			}
			a.onboardPermRow(c.Key("perm-mic"), t, false, iconMic, a.tr("Microphone"), micDetail, micSettings, micReady, allow)
		} else {
			a.onboardDeviceRow(c.Key("perm-mic"), t, iconMic, capture.MicrophoneDevice,
				a.tr("Microphone"), micDetail, micSettings, micReady)
		}
		a.onboardCameraRow(c.Key("perm-camera"), t)
	})
	if runtime.GOOS == "windows" && a.Monitor != nil {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Windows may not list every desktop app in microphone settings.")).Grow(1).MinWidth(0).
				FontSize(12).TextColor(p.Label2)
			label := a.tr("Check microphone")
			checking := a.onboardMic == onboardMicChecking
			if checking {
				label = a.tr("Checking microphone…")
			}
			if kit.Button(c.Key("check-mic"), t, kit.Secondary, nil, label, false).Disabled(a.onboardRequesting || checking).Clicked() {
				a.checkOnboardMicrophone()
			}
		})
	}
}

func (a *App) checkOnboardMicrophone() {
	if a.onboardRequesting || a.onboardMic == onboardMicChecking {
		return
	}
	a.onboardMic = onboardMicChecking
	id := a.microphone.ID
	a.requestOnboardAccess(func() func() {
		stop, err := a.Monitor(false, id, func(float32) {})
		status := onboardMicUnavailable
		if err == nil {
			stop()
			status = onboardMicReady
		}
		return func() { a.onboardMic = status }
	})
}

func (a *App) onboardCameraRow(c *ui.Context, t *ui.Theme) {
	title, detail := a.tr("Camera"), a.tr("Optional · for future camera overlay recording")
	settingsURL := permissionSettingsURL("camera")
	if a.Rec != nil {
		if camera, ok := a.Rec.Backend.(interface{ ProbeCamera() error }); ok {
			var allow func()
			if !a.onboardCamChecked {
				allow = func() { a.checkOnboardCamera(camera.ProbeCamera) }
			} else if a.onboardCamErr != nil {
				detail = a.tr("Camera unavailable")
			}
			a.onboardPermRow(c, t, false, barCamera.outline, title, detail, settingsURL,
				a.onboardCamChecked && a.onboardCamErr == nil, allow)
			return
		}
	}
	a.onboardDeviceRow(c, t, barCamera.outline, capture.CameraDevice, title, detail, settingsURL, false)
}

func (a *App) checkOnboardCamera(probe func() error) {
	a.requestOnboardAccess(func() func() {
		err := probe()
		return func() { a.onboardCamChecked, a.onboardCamErr = true, err }
	})
}

func (a *App) onboardDeviceRow(c *ui.Context, t *ui.Theme, icon *ui.SVG, device capture.CaptureDevice, title, detail, settingsURL string, ready bool) {
	var allow func()
	if a.Rec != nil {
		if access, ok := a.Rec.Backend.(capture.DeviceAccessor); ok {
			switch access.DeviceAccess(device) {
			case capture.DeviceAccessGranted:
				ready = true
			case capture.DeviceAccessUndetermined:
				allow = func() {
					a.requestOnboardAccess(func() func() {
						access.RequestDeviceAccess(device)
						return nil
					})
				}
			}
		}
	}
	a.onboardPermRow(c, t, false, icon, title, detail, settingsURL, ready, allow)
}

func (a *App) onboardPermRow(c *ui.Context, t *ui.Theme, first bool, icon *ui.SVG, title, detail, settingsURL string, ready bool, allow func()) {
	p := pal(t)
	row := ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
	}
	row.Children(func() {
		ui.Row(c).Size(32, 32).Radius(8).Center().Background(p.Fill).Shrink(0).Children(func() {
			ui.Icon(c, icon).FontSize(15).TextColor(p.Label)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Label)
			ui.Text(c, detail).FontSize(12).TextColor(p.Label2).SingleLine()
		})
		switch {
		case ready:
			ui.Row(c).Height(24).Padding(0, 10).Radius(6).Background(p.GreenSoft).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.tr("Ready")).FontSize(11).FontWeight(600).TextColor(p.Green)
			})
		case allow != nil:
			if kit.Button(c.Key("allow"), t, kit.Primary, nil, a.tr("Allow"), false).Disabled(a.onboardRequesting).Clicked() {
				allow()
			}
		case settingsURL != "":
			if kit.Button(c.Key("open"), t, kit.Secondary, nil, a.tr("Open Settings"), false).Clicked() {
				_ = mygo.Shell.OpenExternal(settingsURL)
			}
		default:
			ui.Text(c, a.tr("Optional")).FontSize(12).TextColor(p.Label3)
		}
	})
}

func (a *App) onboardScreenCaptureRow(c *ui.Context, t *ui.Theme, first bool, icon *ui.SVG, title, detail string) {
	ready := true
	if a.Rec != nil {
		if _, ok := a.Rec.Backend.(capture.ScreenAccessor); ok {
			ready = a.screenGranted
		}
	}
	var allow func()
	var settingsURL string
	if !ready && a.screenRequested {
		detail = a.tr("Turn on Ottr in System Settings, then reopen Ottr.")
		settingsURL = permissionSettingsURL("screen")
	} else if !ready {
		allow = a.requestScreenAccess
	}
	a.onboardPermRow(c, t, first, icon, title, detail, settingsURL, ready, allow)
}

// requestScreenAccess shows the macOS Screen Recording prompt off the UI
// thread; when access is granted the source list loads right away.
func (a *App) requestScreenAccess() {
	rec := a.Rec
	a.requestOnboardAccess(func() func() {
		granted := rec.RequestScreenAccess()
		return func() {
			a.screenRequested = true
			a.screenGranted = granted
			if granted {
				a.setError(nil)
				a.refreshSources(true)
			}
		}
	})
}

func (a *App) requestOnboardAccess(request func() func()) {
	if a.onboardRequesting {
		return
	}
	a.onboardRequesting = true
	go func() {
		complete := request()
		a.update(func() {
			a.onboardRequesting = false
			if complete != nil {
				complete()
			}
		})
	}()
}

func permissionSettingsURL(kind string) string {
	switch runtime.GOOS {
	case "darwin":
		switch kind {
		case "screen":
			return "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"
		case "mic":
			return "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
		case "camera":
			return "x-apple.systempreferences:com.apple.preference.security?Privacy_Camera"
		}
	case "windows":
		switch kind {
		case "mic":
			return "ms-settings:privacy-microphone"
		case "camera":
			return "ms-settings:privacy-webcam"
		}
	}
	return ""
}

// Step 2: Storage locations for app data, recordings, and downloaded models.
func (a *App) onboardStorageStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Storage locations")).FontSize(22).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Choose where Ottr saves app data, recordings, and downloaded models. You can keep the defaults or change them anytime in Settings.")).
			FontSize(13).TextColor(p.Label2)
	})

	busy := a.storageBusy != ""
	first := true
	kit.Group(c, t, func() {
		if a.DataPath != "" {
			kit.GroupPathRow(c.Key("onboard-data-dir"), t, first, a.tr("App data"),
				a.tr("Ottr uses the new folder as soon as the database moves."),
				func() {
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
			first = false
		}
		if a.Rec != nil {
			kit.GroupPathRow(c.Key("onboard-rec-dir"), t, first, a.tr("Recordings"),
				a.tr("Recordings already there move with the folder."),
				func() {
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
			first = false
		}
		if a.MM != nil {
			kit.GroupPathRow(c.Key("onboard-models-dir"), t, first, a.tr("Models"),
				a.tr("Speech and translation models downloaded for offline use."),
				func() {
					a.storagePath(c, t, a.MM.ModelsDir())
				}, func() {
					change := kit.Button(c, t, kit.Secondary, nil, a.tr("Change"), false).Label(a.tr("Change the models folder"))
					switch {
					case a.modelDLID != "":
						change.Disabled(true).Tooltip(a.tr("Wait for the download to finish."))
					case busy:
						change.Disabled(true).Tooltip(a.tr("Another folder is moving."))
					default:
						change.Tooltip(a.tr("Downloaded models move with the folder."))
					}
					if change.Clicked() && a.modelDLID == "" && !busy {
						a.pickFolder(a.tr("Choose the models folder"), a.MM.ModelsDir(), a.moveModels)
					}
				})
		}
		if busy {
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
}

// Step 3: Download an initial transcription model and pick the spoken language.
func (a *App) onboardASRStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Speech recognition")).FontSize(22).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Choose your transcription language and download an initial on-device model.")).
			FontSize(13).TextColor(p.Label2)
	})

	// Spoken / transcription language selector.
	kit.Group(c, t, func() {
		kit.GroupRow(c, t, true, a.tr("Transcription language"), a.tr("Default spoken language for recordings and live captions"), func() {
			a.liveLanguageSelect(c, t)
		})
	})

	// Initial ASR model list.
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Transcription models")).FontSize(12).FontWeight(600).TextColor(p.Label2)
			ui.Spacer(c)
			if a.MM != nil && a.MM.ModelsDir() != "" {
				if kit.Button(c.Key("onboard-models-dir"), t, kit.Secondary, iconFolderOpen, a.tr("Open folder"), false).Clicked() {
					_ = mygo.Shell.OpenPath(a.MM.ModelsDir())
				}
			}
		})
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

// Step 3: Default translation model & target language (online or offline;
// Index-Translate by default, with inline AI provider configuration for online).
func (a *App) onboardTranslateStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("Translation")).FontSize(22).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Pick your target language and default translator. Index-Translate is ready out of the box, or connect an AI provider or offline model.")).
			FontSize(13).TextColor(p.Label2)
	})

	// Determine active mode (online by default, offline if local translator selected).
	if a.onboardTransMode == "" {
		if a.translatorInUse() == translate.ProviderLocal {
			a.onboardTransMode = "offline"
		} else {
			a.onboardTransMode = "online"
		}
	}

	// Target language + Online/Offline mode selector.
	kit.Group(c, t, func() {
		kit.GroupRow(c, t, true, a.tr("Target language"), a.tr("Language to translate subtitles and transcripts into"), func() {
			a.liveTargetSelect(c, t, 180)
		})
		kit.GroupRow(c, t, false, a.tr("Translation mode"), a.tr("Use free Index-Translate / AI providers online, or run an offline model locally"), func() {
			ui.Row(c).Gap(6).Children(func() {
				onlineStyle := kit.Secondary
				offlineStyle := kit.Secondary
				if a.onboardTransMode == "online" {
					onlineStyle = kit.Primary
				} else {
					offlineStyle = kit.Primary
				}
				if kit.Button(c.Key("onboard-mode-online"), t, onlineStyle, nil, a.tr("Online"), false).Clicked() {
					a.onboardTransMode = "online"
					if a.translatorInUse() == translate.ProviderLocal {
						a.transCfg.Provider = translate.ProviderIndex
						a.saveProvider()
					}
				}
				if kit.Button(c.Key("onboard-mode-offline"), t, offlineStyle, nil, a.tr("Offline"), false).Clicked() {
					a.onboardTransMode = "offline"
				}
			})
		})
	})

	if a.onboardTransMode == "offline" {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, a.tr("Local translation models (llama-server)")).FontSize(12).FontWeight(600).TextColor(p.Label2)
			if a.Trans != nil && len(a.localTransModels) > 0 {
				active, hasActive := a.activeLocalTransModel()
				kit.Group(c, t, func() {
					for i, offer := range a.localTransModels {
						a.localTransModelRow(c.Key("onboard-mt-"+offer.ID), t, offer, i == 0,
							hasActive && active.ID == offer.ID && a.translatorInUse() == translate.ProviderLocal)
					}
				})
			} else {
				kit.Group(c, t, func() {
					ui.Row(c).Padding(14, 16).Children(func() {
						ui.Text(c, a.tr("No local translation models available in this build.")).FontSize(13).TextColor(p.Label2)
					})
				})
			}
		})
		return
	}

	// Online mode: Index-Translate (default) + configured AI providers + Add AI provider.
	inUse := a.translatorInUse()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, a.tr("Default translator")).FontSize(12).FontWeight(600).TextColor(p.Label2)
		kit.Group(c, t, func() {
			a.onboardTranslatorOption(c.Key("onboard-tr-index"), t, true,
				"Index-Translate", a.tr("Free · the default"), inUse == translate.ProviderIndex,
				func() {
					a.transCfg.Provider = translate.ProviderIndex
					a.saveProvider()
				}, nil)
			for _, prov := range a.aiList {
				prov := prov
				a.onboardTranslatorOption(c.Key("onboard-tr-"+prov.ID), t, false,
					prov.Name, a.trf("AI · %s", providers.HostOf(prov.BaseURL)+" · "+prov.Model),
					inUse == prov.ID,
					func() {
						a.transCfg.Provider = prov.ID
						a.saveProvider()
					},
					func() { a.openProviderForm(prov) })
			}
		})
	})

	// Inline AI provider setup (presets + custom).
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Connect an AI provider")).FontSize(12).FontWeight(600).TextColor(p.Label2)
			ui.Spacer(c)
			if kit.Button(c.Key("onboard-add-custom-ai"), t, kit.Secondary, iconPlus, a.tr("Custom provider"), false).Clicked() {
				a.openCustomForm()
			}
		})
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			limit := min(len(providers.Catalog), 5)
			for _, preset := range providers.Catalog[:limit] {
				preset := preset
				if kit.Button(c.Key("onboard-preset-"+preset.ID), t, kit.Secondary, nil, preset.Name, false).Clicked() {
					a.openPresetForm(preset)
				}
			}
		})
	})
}

func (a *App) onboardTranslatorOption(c *ui.Context, t *ui.Theme, first bool, name, detail string, selected bool, onSelect, onEdit func()) {
	p := pal(t)
	row := ui.Row(c).FillWidth().Padding(11, 16).Gap(12).AlignItems(ui.Center).
		Label(name).OnClick(onSelect)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
	}
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.Children(func() {
		ring := ui.Row(c).Size(16, 16).Radius(8).Center().Border(1.5, p.Separator2)
		if selected {
			ring.Border(1.5, p.Accent).Background(p.Accent)
		}
		ring.Children(func() {
			if selected {
				ui.Box(c).Size(6, 6).Radius(3).Background(ui.Hex("#FFFFFF"))
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(500).TextColor(p.Label)
			ui.Text(c, detail).FontSize(12).TextColor(p.Label2).SingleLine()
		})
		if onEdit != nil {
			if kit.Button(c.Key("edit"), t, kit.Secondary, nil, a.tr("Edit"), false).Clicked() {
				onEdit()
			}
		}
	})
}

// Step 5: Setup complete.
func (a *App) onboardDoneStep(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, a.tr("You're all set")).FontSize(22).FontWeight(600).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Text(c, a.tr("Everything is configured and ready. You can adjust any of these settings later.")).
			FontSize(13).TextColor(p.Label2)
	})

	kit.Group(c, t, func() {
		first := true
		if a.Rec != nil {
			a.onboardSummaryRow(c.Key("sum-rec-dir"), t, first, a.tr("Recordings"), displayPath(a.Rec.Dir))
			first = false
		}
		if a.MM != nil {
			a.onboardSummaryRow(c.Key("sum-models-dir"), t, first, a.tr("Models"), displayPath(a.MM.ModelsDir()))
			first = false
		}
		a.onboardSummaryRow(c.Key("sum-spoken"), t, first, a.tr("Transcription language"), a.onboardSpokenLabel())
		a.onboardSummaryRow(c.Key("sum-asr"), t, false, a.tr("Speech recognition"), a.onboardInstalledASRName())
		a.onboardSummaryRow(c.Key("sum-translator"), t, false, a.tr("Default translator"), a.onboardTranslatorLabel())
		a.onboardSummaryRow(c.Key("sum-target"), t, false, a.tr("Target language"), a.onboardTargetLabel())
	})
}

func (a *App) onboardSummaryRow(c *ui.Context, t *ui.Theme, first bool, label, value string) {
	p := pal(t)
	row := ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(p.Separator)
	}
	row.Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(p.Label2)
		ui.Spacer(c)
		ui.Text(c, value).FontSize(13).FontWeight(500).TextColor(p.Label)
	})
}

func (a *App) onboardSpokenLabel() string {
	if a.defaultLanguage == "" || a.defaultLanguage == "auto" {
		return a.tr("Auto-detect")
	}
	return a.langLabel(a.defaultLanguage)
}

func (a *App) onboardTargetLabel() string {
	if a.trLang == "" {
		return a.tr("None")
	}
	return a.langLabel(a.trLang)
}

func (a *App) onboardInstalledASRName() string {
	for _, offer := range a.modelList {
		if offer.Installed {
			return offer.Name
		}
	}
	return a.tr("Not downloaded yet")
}

func (a *App) onboardTranslatorLabel() string {
	inUse := a.translatorInUse()
	for _, tr := range a.translators() {
		if tr.id == inUse {
			return tr.name
		}
	}
	return "Index-Translate"
}

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
