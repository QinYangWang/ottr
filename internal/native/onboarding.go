package native

import (
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	s "github.com/egoist/mygo/style"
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
// card is a pure animated block-pixel Ottr showcase, and the right side holds
// the 5-step setup flow in Ottr's standard theme controls.
func (a *App) onboardingPage(t *ui.Theme) {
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
	winW, _ := winSize()
	if winW <= 0 {
		winW = 800
	}
	showArt := winW >= 740

	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Window), s.Align(s.Stretch)).Children(func() {
		if showArt {
			artW := clampFloat32(winW*0.42, 310, 440)
			ui.Column().Style(s.Width(artW), s.Height(s.Fill), s.NoShrink(true), s.Padding(16, 0, 16, 16)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(kit.RadiusPane), s.Overflow(s.Clip)).
					Draw(func(painter *ui.Painter, r ui.Rect) {
						a.onboardASCII.drawOttrASCII(painter, r, kit.RadiusPane, asciiModeOnboarding, t.Dark)
					})
			})
		}

		// Right action area: default theme background and native kit controls.
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Window)).Children(func() {
			// Header: step indicator + compact interface language toggle.
			ui.Row().Style(s.Width(s.Fill), s.Padding(24, 32, 16, 32), s.Justify(s.Center)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.MaxWidth(760), s.Gap(16), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(9)).Children(func() {
						ui.Text(a.trf("Step %d of %d", a.onboardStep+1, onboardStepCount)).
							Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.Label3))
						ui.Row().Style(s.Width(s.Fill), s.MaxWidth(220), s.Gap(6)).Children(func() {
							for i := 0; i < onboardStepCount; i++ {
								col := p.Separator2
								if i <= a.onboardStep {
									col = p.Accent
								}
								ui.Box().Style(s.Grow(1), s.Height(3), s.Radius(2), s.Background(col))
							}
						})
					})
					a.onboardLangSwitch(t)
				})
			})

			kit.ScrollView("onboarding/1").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Padding(4, 24, 20, 24), s.Gap(18)).Children(func() {
						switch a.onboardStep {
						case 0:
							a.onboardPermissionsStep(t)
						case 1:
							a.onboardStorageStep(t)
						case 2:
							a.onboardASRStep(t)
						case 3:
							a.onboardTranslateStep(t)
						default:
							a.onboardDoneStep(t)
						}
					})
				})
			})

			// Footer navigation bar.
			a.onboardFooter(t)
		})
	})
}

func (a *App) onboardLangSwitch(t *ui.Theme) {
	lang := "en"
	if a.language == "zh" {
		lang = "zh"
	}
	kit.Select(t, &lang, []kit.SelectOption[string]{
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

func (a *App) onboardFooter(t *ui.Theme) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.Padding(14, 32, 20, 32), s.Justify(s.Center), s.Align(s.Center), s.Background(p.Window), s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(760), s.Padding(0, 24, 0, 24), s.Gap(10), s.Align(s.Center)).Children(func() {
			if a.onboardStep == 0 {
				kit.Button(t, kit.Secondary, nil, a.tr("Later"), false).OnClick(func() {
					defer kit.Changed()

					a.dismissOnboarding()
				})
			} else {
				kit.Button(t, kit.Secondary, nil, a.tr("Back"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep--
				})
			}
			ui.Spacer()
			switch a.onboardStep {
			case 0:
				kit.Button(t, kit.Primary, nil, a.tr("Continue"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep = 1
				})
			case 1:
				kit.Button(t, kit.Primary, nil, a.tr("Continue"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep = 2
				})
			case 2:
				kit.Button(t, kit.Secondary, nil, a.tr("Skip"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep = 3
				})
				kit.Button(t, kit.Primary, nil, a.tr("Continue"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep = 3
				})
			case 3:
				kit.Button(t, kit.Secondary, nil, a.tr("Skip"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep = 4
				})
				kit.Button(t, kit.Primary, nil, a.tr("Continue"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardStep = 4
				})
			default:
				kit.Button(t, kit.Primary, nil, a.tr("Get started"), false).OnClick(func() {
					defer kit.Changed()

					a.dismissOnboarding()
				})
			}
		})
	})
}

func (a *App) dismissOnboarding() {
	a.onboarding = false
	a.onboardLater = true
	a.onboardStep = 0
}

// Step 1: System permissions (screen recording, system audio, microphone, camera).
func (a *App) onboardPermissionsStep(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(a.tr("System permissions")).Style(s.FontSize(22), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		ui.Text(a.tr("Allow only the permissions you need for recording. You can skip any item or change it later in System Settings.")).
			Style(s.FontSize(13), s.TextColor(p.Label2))
	})

	speakerDetail := a.tr("Record audio played by meetings and apps")
	if a.speaker.Name != "" {
		speakerDetail = a.speaker.Name
	}
	micDetail := a.tr("Record your voice alongside system audio")
	if a.microphone.Name != "" {
		micDetail = a.microphone.Name
	}
	micSettings := onboardSettingsPermission(permissionflow.Microphone)
	micReady := runtime.GOOS == "windows" && a.onboardMic == onboardMicReady
	if micReady {
		micSettings = ""
	} else if runtime.GOOS == "windows" && a.onboardMic == onboardMicUnavailable {
		micDetail = a.tr("Microphone unavailable")
	}

	kit.Group(t, func() {
		a.onboardScreenCaptureRow(t, true, iconScreen,
			a.tr("Screen recording"), a.tr("Capture your display or a specific meeting window"))
		// The ScreenCaptureKit loopback stream uses the same permission as screen capture.
		a.onboardScreenCaptureRow(t, false, iconSpeaker, a.tr("System audio"), speakerDetail)
		if runtime.GOOS == "windows" && a.Monitor != nil {
			var allow func()
			if a.onboardMic == onboardMicUnchecked || a.onboardMic == onboardMicChecking {
				allow = a.checkOnboardMicrophone
			}
			a.onboardPermRow(t, false, iconMic, a.tr("Microphone"), micDetail, micSettings, micReady, allow)
		} else {
			a.onboardDeviceRow(t, iconMic, permissionflow.Microphone,
				a.tr("Microphone"), micDetail)
		}
		a.onboardCameraRow(t)
	})
	if runtime.GOOS == "windows" && a.Monitor != nil {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(a.tr("Windows may not list every desktop app in microphone settings.")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(p.Label2))
			label := a.tr("Check microphone")
			checking := a.onboardMic == onboardMicChecking
			if checking {
				label = a.tr("Checking microphone…")
			}
			kit.Button(t, kit.Secondary, nil, label, false).Disabled(a.onboardRequesting || checking).OnClick(func() {
				defer kit.Changed()

				a.checkOnboardMicrophone()
			})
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

func (a *App) onboardCameraRow(t *ui.Theme) {
	title, detail := a.tr("Camera"), a.tr("Optional · for future camera overlay recording")
	settings := onboardSettingsPermission(permissionflow.Camera)
	if a.Rec != nil {
		if camera, ok := a.Rec.Backend.(interface{ ProbeCamera() error }); ok {
			var allow func()
			if !a.onboardCamChecked {
				allow = func() { a.checkOnboardCamera(camera.ProbeCamera) }
			} else if a.onboardCamErr != nil {
				detail = a.tr("Camera unavailable")
			}
			a.onboardPermRow(t, false, barCamera.outline, title, detail, settings,
				a.onboardCamChecked && a.onboardCamErr == nil, allow)
			return
		}
	}
	a.onboardDeviceRow(t, barCamera.outline, permissionflow.Camera, title, detail)
}

func (a *App) checkOnboardCamera(probe func() error) {
	a.requestOnboardAccess(func() func() {
		err := probe()
		return func() { a.onboardCamChecked, a.onboardCamErr = true, err }
	})
}

func (a *App) onboardDeviceRow(t *ui.Theme, icon *ui.SVG, device permissionflow.Permission, title, detail string) {
	ready := false
	var allow func()
	if a.Rec != nil {
		if access, ok := a.Rec.Backend.(capture.DeviceAccessor); ok {
			switch access.DeviceAccess(device) {
			case permissionflow.Granted:
				ready = true
			case permissionflow.NotDetermined:
				allow = func() {
					a.requestOnboardAccess(func() func() {
						err := access.RequestDeviceAccess(device)
						return func() {
							if err != nil {
								a.setError(err)
							}
						}
					})
				}
			}
		}
	}
	a.onboardPermRow(t, false, icon, title, detail, onboardSettingsPermission(device), ready, allow)
}

func (a *App) onboardPermRow(t *ui.Theme, first bool, icon *ui.SVG, title, detail string, settings permissionflow.Permission, ready bool, allow func()) {
	p := pal(t)
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Align(s.Center))
	if !first {
		row.Style(s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0))
	}
	row.Children(func() {
		ui.Row().Style(s.Width(32), s.Height(32), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Fill), s.NoShrink(true)).Children(func() {
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(p.Label))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label))
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(p.Label2), s.SingleLine(true))
		})
		switch {
		case ready:
			ui.Row().Style(s.Height(24), s.Padding(0, 10), s.Radius(6), s.Background(p.GreenSoft), s.Align(s.Center)).Children(func() {
				ui.Text(a.tr("Ready")).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(p.Green))
			})
		case allow != nil:
			kit.Button(t, kit.Primary, nil, a.tr("Allow"), false).Disabled(a.onboardRequesting).OnClick(func() {
				defer kit.Changed()

				allow()
			})
		case settings != "":
			kit.Button(t, kit.Secondary, nil, a.tr("Open Settings"), false).OnClick(func() {
				defer kit.Changed()

				if err := permissionflow.OpenSettings(settings); err != nil {
					a.setError(err)
				}
			})
		default:
			ui.Text(a.tr("Optional")).Style(s.FontSize(12), s.TextColor(p.Label3))
		}
	})
}

func (a *App) onboardScreenCaptureRow(t *ui.Theme, first bool, icon *ui.SVG, title, detail string) {
	ready := true
	if a.Rec != nil {
		if _, ok := a.Rec.Backend.(capture.ScreenAccessor); ok {
			ready = a.screenGranted
		}
	}
	var allow func()
	var settings permissionflow.Permission
	if !ready && a.screenRequested {
		detail = a.tr("Turn on Ottr in System Settings, then reopen Ottr.")
		settings = onboardSettingsPermission(permissionflow.ScreenRecording)
	} else if !ready {
		allow = a.requestScreenAccess
	}
	a.onboardPermRow(t, first, icon, title, detail, settings, ready, allow)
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

func onboardSettingsPermission(p permissionflow.Permission) permissionflow.Permission {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" && p != permissionflow.ScreenRecording {
		return p
	}
	return ""
}

// Step 2: Storage locations for app data, recordings, and downloaded models.
func (a *App) onboardStorageStep(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(a.tr("Storage locations")).Style(s.FontSize(22), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		ui.Text(a.tr("Choose where Ottr saves app data, recordings, and downloaded models. You can keep the defaults or change them anytime in Settings.")).
			Style(s.FontSize(13), s.TextColor(p.Label2))
	})

	busy := a.storageBusy != ""
	first := true
	kit.Group(t, func() {
		if a.DataPath != "" {
			kit.GroupPathRow(t, first, a.tr("App data"),
				a.tr("Ottr uses the new folder as soon as the database moves."),
				func() {
					a.storagePath(t, filepath.Dir(a.DataPath))
				}, func() {
					move := kit.Button(t, kit.Secondary, nil, a.tr("Move"), false).Label(a.tr("Move the app data"))
					switch {
					case a.dataMovedTo != "":
						move.Disabled(true).Tooltip(a.tr("Restart Ottr before moving app data again."))
					case busy:
						move.Disabled(true).Tooltip(a.tr("Another folder is moving."))
					}
					if kit.Clicked(move, "onboarding-move-449") && a.dataMovedTo == "" && !busy {
						a.pickFolder(a.tr("Choose the app data folder"), filepath.Dir(a.DataPath), a.moveData)
					}
				})
			first = false
		}
		if a.Rec != nil {
			kit.GroupPathRow(t, first, a.tr("Recordings"),
				a.tr("Recordings already there move with the folder."),
				func() {
					a.storagePath(t, a.Rec.Dir)
				}, func() {
					change := kit.Button(t, kit.Secondary, nil, a.tr("Change"), false).Label(a.tr("Change the recordings folder"))
					switch {
					case a.recording:
						change.Disabled(true).Tooltip(a.tr("Stop the recording first."))
					case busy:
						change.Disabled(true).Tooltip(a.tr("Another folder is moving."))
					}
					if kit.Clicked(change, "onboarding-change-468") && !a.recording && !busy {
						a.pickFolder(a.tr("Choose the recordings folder"), a.Rec.Dir, a.moveRecordings)
					}
				})
			first = false
		}
		if a.MM != nil {
			kit.GroupPathRow(t, first, a.tr("Models"),
				a.tr("Speech and translation models downloaded for offline use."),
				func() {
					a.storagePath(t, a.MM.ModelsDir())
				}, func() {
					change := kit.Button(t, kit.Secondary, nil, a.tr("Change"), false).Label(a.tr("Change the models folder"))
					switch {
					case a.modelDLID != "":
						change.Disabled(true).Tooltip(a.tr("Wait for the download to finish."))
					case busy:
						change.Disabled(true).Tooltip(a.tr("Another folder is moving."))
					default:
						change.Tooltip(a.tr("Downloaded models move with the folder."))
					}
					if kit.Clicked(change, "onboarding-change-489") && a.modelDLID == "" && !busy {
						a.pickFolder(a.tr("Choose the models folder"), a.MM.ModelsDir(), a.moveModels)
					}
				})
		}
		if busy {
			a.storageProgressRow(t)
		}
		if a.dataMovedTo != "" {
			kit.GroupRow(t, false, a.trf("App data moved to %s.", filepath.Dir(a.dataMovedTo)),
				a.tr("Ottr deletes the old copy on its next start."), func() {
					kit.Button(t, kit.Primary, nil, a.tr("Restart now"), false).OnClick(func() {
						defer kit.Changed()
						if a.win != nil {
							mygo.App.Relaunch()
						}
					})
				})
		}
	})
}

// Step 3: Download an initial transcription model and pick the spoken language.
func (a *App) onboardASRStep(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(a.tr("Speech recognition")).Style(s.FontSize(22), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		ui.Text(a.tr("Choose your transcription language and download an initial on-device model.")).
			Style(s.FontSize(13), s.TextColor(p.Label2))
	})

	// Spoken / transcription language selector.
	kit.Group(t, func() {
		kit.GroupRow(t, true, a.tr("Transcription language"), a.tr("Default spoken language for recordings and live captions"), func() {
			a.liveLanguageSelect(t)
		})
	})

	// Initial ASR model list.
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(a.tr("Transcription models")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Label2))
			ui.Spacer()
			if a.MM != nil && a.MM.ModelsDir() != "" {
				kit.Button(t, kit.Secondary, iconFolderOpen, a.tr("Open folder"), false).OnClick(func() {
					defer kit.Changed()

					_ = mygo.Shell.OpenPath(a.MM.ModelsDir())
				})
			}
		})
		kit.Group(t, func() {
			if a.modelLoading {
				ui.Row().Style(s.Padding(14, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
					spinner(t, a.tr("Looking for models"), 14)
					ui.Text(a.tr("Looking for models…")).Style(s.FontSize(13), s.TextColor(p.Label3))
				})
				return
			}
			for i, offer := range a.modelList {
				a.modelRow(t, offer, i == 0)
			}
		})
	})
}

// Step 3: Default translation model & target language (online or offline;
// Index-Translate by default, with inline AI provider configuration for online).
func (a *App) onboardTranslateStep(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(a.tr("Translation")).Style(s.FontSize(22), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		ui.Text(a.tr("Pick your target language and default translator. Index-Translate is ready out of the box, or connect an AI provider or offline model.")).
			Style(s.FontSize(13), s.TextColor(p.Label2))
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
	kit.Group(t, func() {
		kit.GroupRow(t, true, a.tr("Target language"), a.tr("Language to translate subtitles and transcripts into"), func() {
			a.liveTargetSelect(t, 180)
		})
		kit.GroupRow(t, false, a.tr("Translation mode"), a.tr("Use free Index-Translate / AI providers online, or run an offline model locally"), func() {
			ui.Row().Style(s.Gap(6)).Children(func() {
				onlineStyle := kit.Secondary
				offlineStyle := kit.Secondary
				if a.onboardTransMode == "online" {
					onlineStyle = kit.Primary
				} else {
					offlineStyle = kit.Primary
				}
				kit.Button(t, onlineStyle, nil, a.tr("Online"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardTransMode = "online"
					if a.translatorInUse() == translate.ProviderLocal {
						a.transCfg.Provider = translate.ProviderIndex
						a.saveProvider()
					}
				})
				kit.Button(t, offlineStyle, nil, a.tr("Offline"), false).OnClick(func() {
					defer kit.Changed()

					a.onboardTransMode = "offline"
				})
			})
		})
	})

	if a.onboardTransMode == "offline" {
		if a.Trans != nil && len(a.localTransModels) > 0 {
			active, hasActive := a.activeLocalTransModel()
			for _, group := range []struct {
				title string
				llm   bool
			}{{"Local AI models (Qwen)", true}, {"Pure translation models (local)", false}} {
				var offers []translate.LocalModelOffer
				for _, offer := range a.localTransModels {
					if offer.LLM == group.llm {
						offers = append(offers, offer)
					}
				}
				if len(offers) == 0 {
					continue
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Text(a.tr(group.title)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Label2))
					kit.Group(t, func() {
						for i, offer := range offers {
							a.localTransModelRow(t, offer, i == 0,
								hasActive && active.ID == offer.ID && a.translatorInUse() == translate.ProviderLocal)
						}
					})
				})
			}
		} else {
			kit.Group(t, func() {
				ui.Row().Style(s.Padding(14, 16)).Children(func() {
					ui.Text(a.tr("No local Qwen models available in this build.")).Style(s.FontSize(13), s.TextColor(p.Label2))
				})
			})
		}
		return
	}

	// Online mode: Index-Translate (default) + configured AI providers + Add AI provider.
	inUse := a.translatorInUse()
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(a.tr("Default translator")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Label2))
		kit.Group(t, func() {
			a.onboardTranslatorOption(t, true,
				"Index-Translate", a.tr("Free · the default"), inUse == translate.ProviderIndex,
				func() {
					a.transCfg.Provider = translate.ProviderIndex
					a.saveProvider()
				}, nil)
			for _, prov := range a.aiList {
				prov := prov
				a.onboardTranslatorOption(t, false,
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
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(a.tr("Connect an AI provider")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Label2))
			ui.Spacer()
			kit.Button(t, kit.Secondary, iconPlus, a.tr("Custom provider"), false).OnClick(func() {
				defer kit.Changed()

				a.openCustomForm()
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
			limit := min(len(providers.Catalog), 5)
			for _, preset := range providers.Catalog[:limit] {
				preset := preset
				kit.Button(t, kit.Secondary, nil, preset.Name, false).OnClick(func() {
					defer kit.Changed()

					a.openPresetForm(preset)
				})
			}
		})
	})
}

func (a *App) onboardTranslatorOption(t *ui.Theme, first bool, name, detail string, selected bool, onSelect, onEdit func()) {
	p := pal(t)
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(12), s.Align(s.Center)).
		Label(name).OnClick(onSelect)
	if !first {
		row.Style(s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0))
	}
	row.Style(s.Hover(s.Background(p.Hover)))
	row.Children(func() {
		ring := ui.Row().Style(s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(1.5), s.BorderColor(p.Separator2))
		if selected {
			ring.Style(s.BorderWidth(1.5), s.BorderColor(p.Accent), s.Background(p.Accent))
		}
		ring.Children(func() {
			if selected {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Hex("#FFFFFF")))
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label))
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(p.Label2), s.SingleLine(true))
		})
		if onEdit != nil {
			kit.Button(t, kit.Secondary, nil, a.tr("Edit"), false).OnClick(func() {
				defer kit.Changed()

				onEdit()
			})
		}
	})
}

// Step 5: Setup complete.
func (a *App) onboardDoneStep(t *ui.Theme) {
	p := pal(t)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(a.tr("You're all set")).Style(s.FontSize(22), s.FontWeight(600), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		ui.Text(a.tr("Everything is configured and ready. You can adjust any of these settings later.")).
			Style(s.FontSize(13), s.TextColor(p.Label2))
	})

	kit.Group(t, func() {
		first := true
		if a.Rec != nil {
			a.onboardSummaryRow(t, first, a.tr("Recordings"), displayPath(a.Rec.Dir))
			first = false
		}
		if a.MM != nil {
			a.onboardSummaryRow(t, first, a.tr("Models"), displayPath(a.MM.ModelsDir()))
			first = false
		}
		a.onboardSummaryRow(t, first, a.tr("Transcription language"), a.onboardSpokenLabel())
		a.onboardSummaryRow(t, false, a.tr("Speech recognition"), a.onboardInstalledASRName())
		a.onboardSummaryRow(t, false, a.tr("Default translator"), a.onboardTranslatorLabel())
		a.onboardSummaryRow(t, false, a.tr("Target language"), a.onboardTargetLabel())
	})
}

func (a *App) onboardSummaryRow(t *ui.Theme, first bool, label, value string) {
	p := pal(t)
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Align(s.Center))
	if !first {
		row.Style(s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0))
	}
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.TextColor(p.Label2))
		ui.Spacer()
		ui.Text(value).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label))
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
