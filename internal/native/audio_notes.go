package native

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
)

// audioKeyNote is a timestamped key point jotted by the user during an
// audio-only recording & live transcription session.
type audioKeyNote struct {
	atMs int64
	text string
}

// showAudioNotes switches the main pane to the audio-only recording & live
// transcription page.
func (a *App) showAudioNotes() {
	if a.recording && !a.audioRecording {
		return
	}
	docking := a.audioNotesFloating
	a.closeAudioNotesFloat()
	a.closeSettings()
	a.closeDetail()
	a.subtitlesOpen = false
	a.recorderOpen = false
	a.audioNotesOpen = true
	if a.audioTitle == "" {
		a.audioTitle = a.tr("New recording")
	}
	// Ensure at least one audio source is selected by default.
	if !docking && !a.recording && a.speaker.ID == "" && len(a.speakers) > 0 {
		a.speaker = a.speakers[0]
	}
	if !docking && !a.recording && a.microphone.ID == "" && len(a.microphones) > 0 {
		a.microphone = a.microphones[0]
	}
	if !a.recording {
		a.syncAudioMonitors()
	}
}

// startAudioOnlyRecording begins a pure audio-only recording (WAV + live
// transcription, no screen/video capture).
func (a *App) startAudioOnlyRecording() {
	if !a.canStartAudioNotes() {
		return
	}
	a.stopAudioMonitors()
	a.stopSubtitles()
	a.subtitlesOpen = false
	a.recorderOpen = false
	a.audioNotesOpen = !a.audioNotesFloating
	a.closePlayback()
	a.busy = true
	a.closeDetail()
	if a.Preview != nil {
		a.Preview.Stop()
	}
	cfg := capture.Config{
		AudioOnly:    true,
		SystemAudio:  a.speaker.ID != "",
		Mic:          a.microphone.ID != "",
		SpeakerID:    a.speaker.ID,
		MicrophoneID: a.microphone.ID,
		SkipLive:     a.liveOff,
		Levels:       a.recordingLevels(),
	}
	go func() {
		err := a.Rec.Start(cfg)
		a.update(func() {
			a.busy = false
			if err != nil {
				if a.audioNotesFloating {
					a.dockAudioNotes()
				}
				a.setError(err)
				a.syncAudioMonitors()
				return
			}
			st := a.Rec.State()
			a.recording = st.Recording
			a.audioRecording = true
			a.startedAt = st.StartedAt
			a.late = nil
			a.liveFollowDetached = false
			a.liveScroll().ScrollTo(0, 0)
			a.resetLiveTranslation()
			a.err = ""
		})
	}()
}

func (a *App) canStartAudioNotes() bool {
	return !a.busy && !a.recording && (a.speaker.ID != "" || a.microphone.ID != "")
}

// audioNotesPage is the split-pane audio-only recording & live transcription
// workspace: left column for live transcript, waveform and transport controls;
// right column for live summary and timestamped key-point notes.
func (a *App) audioNotesPage(t *ui.Theme) {
	p := pal(t)
	if a.audioTitle == "" {
		a.audioTitle = a.tr("New recording")
	}
	if a.Trans != nil && !a.loadedTrans {
		a.loadTransSettings()
	}

	winW, _ := winSize()
	narrow := winW > 0 && winW < 760

	if narrow {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Window)).Children(func() {
			a.audioNotesLeft(t)
		})
		return
	}

	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Window), s.Align(s.Stretch)).Children(func() {
		// Left pane: title, audio/language controls, live transcript, waveform & transport.
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Window), s.BorderColor(p.Separator), s.BorderWidth(0, 1, 0, 0)).Children(func() {
			a.audioNotesLeft(t)
		})
		// Right pane: live summary & timestamped key notes.
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Window)).Children(func() {
			a.audioNotesRight(t)
		})
	})
}

func (a *App) audioNotesLeft(t *ui.Theme) {
	p := pal(t)
	isRec := a.recording && a.audioRecording

	// Top header: title and language controls.
	ui.Column().Style(s.Width(s.Fill), s.Padding(22, 24, 12, 24), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(a.audioTitle).Style(s.FontSize(22), s.FontWeight(700), s.LetterSpacing(-0.3), s.TextColor(p.Label))
			ui.Spacer()
			kit.Button(t, kit.Secondary, nil, a.tr("Floating window"), false).OnClick(kit.Then(func() { a.floatAudioNotes(true) }))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			a.liveLanguageSelect(t)
			if a.canTranslateLive() {
				a.liveTargetSelect(t, 124)
			}
			if isRec {
				for _, device := range []capture.AudioDevice{a.speaker, a.microphone} {
					if device.ID != "" {
						ui.Text(device.Name).Style(s.MinWidth(0), s.FontSize(12), s.TextColor(p.Label2))
					}
				}
			}
		})
	})

	// Scrolling live transcription feed.
	ui.ScrollView().TrackScroll(a.liveScroll()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 24, 16, 24), s.Gap(16)).Children(func() {
			if !isRec {
				a.audioNotesSetup(t)
			}
			if len(a.late) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(32, 0), s.Gap(8)).Children(func() {
					msg := a.tr("Press the record button below to start audio-only transcription.")
					if isRec {
						msg = a.tr("Listening… spoken sentences will appear here in real time.")
					}
					ui.Text(msg).Style(s.FontSize(13), s.TextColor(p.Label3))
				})
				return
			}
			// Group utterances cleanly with speaker pill + timestamp headers.
			var lastGroupAt int64 = -60000
			for i, line := range a.late {
				showHeader := i == 0 || line.at-lastGroupAt >= 20000
				if showHeader {
					lastGroupAt = line.at
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
						ui.Row().Style(s.Height(22), s.Padding(0, 8, 0, 6), s.Gap(6), s.Radius(11), s.Background(p.Fill), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.Background(p.Accent.Alpha(0.75)))
							ui.Text(a.tr("Speaker")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.Label2))
						})
						mono(ui.Text(fmtDuration(line.at))).Style(s.FontSize(11), s.TextColor(p.Label3))
					})
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					if !line.final {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
							ui.Text(line.text).Style(s.FontSize(14), s.LineHeight(1.6), s.TextColor(p.Label2))
							ui.Box().Style(s.Width(2), s.Height(15), s.Margin(0, 0, 0, 3), s.Radius(1), s.Background(p.Accent))
						})
					} else {
						ui.Text(line.text).Style(s.FontSize(14), s.LineHeight(1.6), s.TextColor(p.Label))
					}
					if tr := a.liveTrans[line.utterance].translated; tr != "" {
						ui.Text(tr).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.Label2))
					}
				})
			}
		})
	})

	// Live dotted/capsule audio waveform bar.
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 24, 4, 24)).Children(func() {
		a.audioWaveformStrip(t, isRec)
	})

	// Bottom transport controls: elapsed time | Start/Pause pill | Stop pill.
	ui.Row().Style(s.Width(s.Fill), s.Padding(10, 24, 20, 24), s.Align(s.Center)).Children(func() {
		elapsed := int64(0)
		if isRec {
			elapsed = a.recordingElapsed().Milliseconds()
		}
		ui.Row().Style(s.Width(76), s.Align(s.Center)).Children(func() {
			mono(ui.Text(fmtDuration(elapsed))).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Label))
		})
		ui.Spacer()

		// Center primary pill button: Start / Pause / Resume.
		if !isRec {
			startBtn := ui.ButtonBase().Key("audio-start").Label(a.tr("Start audio recording")).
				Style(s.Width(88), s.Height(44), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Accent), s.Cursor(s.CursorPointer)).
				Disabled(!a.canStartAudioNotes())
			if !a.canStartAudioNotes() {
				startBtn.Style(s.Opacity(0.45), s.Cursor(s.CursorDefault))
			}
			startBtn.Style(s.Hover(s.Opacity(0.92)))
			startBtn.Children(func() {
				ui.Icon(iconMic).Style(s.FontSize(18), s.TextColor(s.Hex("#FFFFFF")))
			})
			startBtn.OnClick(func() {
				defer kit.Changed()

				a.startAudioOnlyRecording()
			})
		} else {
			pauseIcon := iconPause
			pauseLabel := a.tr("Pause")
			if a.recordingPaused {
				pauseIcon = iconPlay
				pauseLabel = a.tr("Resume")
			}
			pauseBtn := ui.ButtonBase().Key("audio-pause").Label(pauseLabel).
				Style(s.Width(88), s.Height(44), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft), s.Cursor(s.CursorPointer))
			pauseBtn.Style(s.Hover(s.Background(p.Accent.Alpha(0.22))))
			pauseBtn.Children(func() {
				ui.Icon(pauseIcon).Style(s.FontSize(18), s.TextColor(p.Accent))
			})
			pauseBtn.OnClick(func() {
				defer kit.Changed()

				if a.Rec != nil && !a.busy {
					a.Rec.SetPaused(!a.recordingPaused)
				}
			})
		}

		ui.Spacer()

		// Right Stop button.
		stopBtn := ui.ButtonBase().Key("audio-stop").Label(a.tr("Stop recording")).
			Style(s.Width(68), s.Height(44), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Fill), s.Cursor(s.CursorPointer)).Disabled(!isRec)
		if !isRec {
			stopBtn.Style(s.Opacity(0.45), s.Cursor(s.CursorDefault))
		} else {
			stopBtn.Style(s.Hover(s.Background(p.Hover)))
		}
		stopBtn.Children(func() {
			ui.Box().Style(s.Width(12), s.Height(12), s.Radius(3), s.Background(p.Label))
		})
		stopBtn.OnClick(func() {
			defer kit.Changed()
			if isRec {
				a.stopRecording(false)
			}
		})
	})
}

func (a *App) audioNotesSetup(t *ui.Theme) {
	p := pal(t)
	kit.Group(t, func() {
		on := a.speaker.ID != ""
		kit.GroupRow(t, true, a.tr("System audio"), "", func() {
			kit.Switch(t, &on, a.tr("Record system audio")).Disabled(a.busy || len(a.speakers) == 0)
		})
		if on != (a.speaker.ID != "") {
			if on && len(a.speakers) > 0 {
				a.speaker = a.speakers[0]
			} else {
				a.speaker = capture.AudioDevice{}
			}
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(a.tr("Microphone device")).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Label))
		kit.Group(t, func() {
			option := func(device capture.AudioDevice, label string, first bool) {
				if !first {
					kit.GroupDivider(t, 12)
				}
				selected := a.microphone.ID == device.ID
				ui.ButtonBase().Label(label).Role(ui.RoleRadio).Checked(selected).
					Style(s.Width(s.Fill), s.Padding(9, 12), s.Align(s.Center), s.Gap(10), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.Hover))).
					Disabled(a.busy).
					Children(func() {
						mark := ui.Box().Style(s.Width(14), s.Height(14), s.Radius(7), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(p.Label3))
						if selected {
							mark.Style(s.Background(p.Accent), s.BorderColor(p.Accent))
						}
						ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(p.Label))
					}).OnClick(kit.Then(func() { a.microphone = device }))
			}
			option(capture.AudioDevice{}, a.tr("Disabled"), true)
			for _, device := range a.microphones {
				option(device, device.Name, false)
			}
		}).Role(ui.RoleRadioGroup).Label(a.tr("Microphone device"))
		ui.Text(a.tr("Manage microphone permissions in Settings › General.")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.Label2))
		ui.Row().Children(func() {
			kit.Button(t, kit.Secondary, nil, a.tr("Open General settings"), false).OnClick(kit.Then(func() {
				a.settingsTab = tabGeneral
				a.openSettings()
				a.permissionsExpanded = true
			}))
		})
	})
}

func (a *App) audioWaveformStrip(t *ui.Theme, recording bool) {
	p := pal(t)
	level := max(a.speakerWave.latest(), a.micWave.latest())
	ui.Box().Style(s.Width(s.Fill), s.Height(34)).Draw(func(pt *ui.Painter, r ui.Rect) {
		if recording && !a.recordingPaused {
			pt.AnimationFrameRate(20)
		}
		const bars = 48
		step := r.W / float32(bars)
		barW := max(2, min(3.2, step*0.48))
		midY := r.Y + r.H/2
		maxHalf := (r.H - 6) / 2
		now := float64(pt.Now().UnixMilli()) * 0.008
		for i := 0; i < bars; i++ {
			// Taper gracefully toward both ends so the center pulses most, matching the design.
			norm := (float64(i) + 0.5) / float64(bars)
			env := math.Sin(norm * math.Pi)
			amp := 0.14
			if recording && !a.recordingPaused {
				wave := 0.5 + 0.5*math.Sin(float64(i)*0.55+now)
				amp = 0.16 + float64(max(level, 0.22))*env*(0.45+0.55*wave)
			} else if level > 0.02 {
				amp = 0.14 + float64(level)*env*0.5
			}
			h := max(4, float32(amp)*maxHalf*2)
			cx := r.X + (float32(i)+0.5)*step
			col := p.Label.Alpha(0.24)
			if recording && !a.recordingPaused && env > 0.35 {
				col = p.Label.Alpha(0.55)
			}
			pt.Fill(ui.Rect{X: cx - barW/2, Y: midY - h/2, W: barW, H: h}, col, barW/2)
		}
	})
}

func (a *App) audioNotesRight(t *ui.Theme) {
	p := pal(t)
	isRec := a.recording && a.audioRecording

	// Header: "Live summary"
	ui.Row().Style(s.Width(s.Fill), s.Padding(22, 24, 12, 24), s.Align(s.Center)).Children(func() {
		ui.Text(a.tr("Live summary")).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Label))
		ui.Spacer()
		if len(a.audioNotes) > 0 {
			kit.Button(t, kit.Secondary, nil, a.tr("Clear"), false).OnClick(func() {
				defer kit.Changed()

				a.audioNotes = nil
			})
		}
	})

	// Body: timestamped key notes + live overview / AI summary status.
	kit.ScrollView("audio_notes/1").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 24, 16, 24), s.Gap(12)).Children(func() {
			if len(a.audioNotes) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(48, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Width(56), s.Height(56), s.Radius(28), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft)).Children(func() {
						ui.Icon(iconSparkles).Style(s.FontSize(24), s.TextColor(p.Accent))
					})
					ui.Text(a.tr("Live summary & key points")).Style(s.FontSize(16), s.FontWeight(600), s.TextColor(p.Label))
					ui.Column().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
						a.audioBenefitRow(t, a.tr("Jot timestamped key points below while recording"))
						a.audioBenefitRow(t, a.tr("Audio is saved cleanly to your Library when stopped"))
						a.audioBenefitRow(t, a.tr("Generate a full AI summary anytime from the saved note"))
					})
					if len(a.aiList) == 0 {
						ui.Box().Style(s.Height(4))
						kit.Button(t, kit.Primary, nil, a.tr("Connect an AI provider"), false).OnClick(func() {
							defer kit.Changed()

							a.openCustomForm()
						})
					}
				})
				return
			}
			for i, note := range a.audioNotes {
				ui.Row().Key(i).Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Radius(kit.RadiusCard), s.BorderWidth(1), s.BorderColor(p.Separator), s.Background(p.Cell), s.Align(s.Start)).Children(func() {
					mono(ui.Text(fmtDuration(note.atMs))).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(p.Accent), s.Padding(2, 0, 0, 0))
					ui.Text(note.text).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.Label), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	})

	// Bottom pinned key-point input box ("Jot a key point…").
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 24, 20, 24), s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(420), s.Height(42), s.Padding(0, 12), s.Gap(8), s.Radius(12), s.BorderWidth(1), s.BorderColor(p.Separator), s.Background(p.Cell), s.Align(s.Center)).Children(func() {
			ui.Icon(iconPencil).Style(s.FontSize(14), s.TextColor(p.Label3))
			in := ui.TextInput(kit.Bound(&a.audioNoteDraft, nil))
			in.
				Placeholder(a.tr("Jot a key point…")).Key("audio-note-input").
				Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(p.Label))
			in.OnSubmit(func() {
				defer kit.Changed()

				if text := strings.TrimSpace(a.audioNoteDraft); text != "" {
					var atMs int64
					if isRec {
						atMs = a.recordingElapsed().Milliseconds()
					}
					a.audioNotes = append(a.audioNotes, audioKeyNote{atMs: atMs, text: text})
					a.audioNoteDraft = ""
				}
			})
		})
	})
}

func (a *App) audioBenefitRow(t *ui.Theme, text string) {
	p := pal(t)
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(p.Accent))
		ui.Text(text).Style(s.FontSize(13), s.TextColor(p.Label2))
	})
}
