package native

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
	"ottr/internal/summary"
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
	a.leaveVoiceMode()
	a.closeSettings()
	a.closeDetail()
	a.subtitlesOpen = false
	a.recorderOpen = false
	a.audioNotesOpen = true
	if a.audioTitle == "" {
		a.audioTitle = a.tr("New recording")
	}
	// Ensure at least one audio source is selected by default.
	if a.speaker.ID == "" && len(a.speakers) > 0 {
		a.speaker = a.speakers[0]
	}
	if a.microphone.ID == "" && len(a.microphones) > 0 {
		a.microphone = a.microphones[0]
	}
	if !a.recording {
		a.syncAudioMonitors()
	}
}

// startAudioOnlyRecording begins a pure audio-only recording (WAV + live
// transcription, no screen/video capture).
func (a *App) startAudioOnlyRecording() {
	a.leaveVoiceMode()
	a.stopAudioMonitors()
	a.stopSubtitles()
	a.subtitlesOpen = false
	a.recorderOpen = false
	a.audioNotesOpen = true
	if a.busy || a.recording {
		return
	}
	if a.speaker.ID == "" && a.microphone.ID == "" {
		if len(a.microphones) > 0 {
			a.microphone = a.microphones[0]
		} else if len(a.speakers) > 0 {
			a.speaker = a.speakers[0]
		}
	}
	a.closePlayback()
	a.busy = true
	a.prepareLiveTranslation()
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
	a.runRecordingWork(func() {
		err := a.Rec.Start(cfg)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.setError(err)
				a.syncAudioMonitors()
				return
			}
			st := a.Rec.State()
			a.recording = st.Recording
			a.audioRecording = true
			a.startedAt = st.StartedAt
			a.late = nil
			a.clearLiveReveals()
			a.liveFollowDetached = false
			a.liveScroll().ScrollTo(0, 0)
			a.resetLiveTranslation()
			a.err = ""
		})
	})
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
	if a.Trans != nil && !a.localTransLoaded {
		a.loadLocalTransModels()
	}

	winW, _ := winSize()
	if winW > 0 && winW < 760 {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Window)).Children(func() {
			a.audioNotesLeft(t)
		})
		return
	}

	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Window), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Window), s.BorderColor(p.Separator), s.BorderWidth(0, 1, 0, 0)).Children(func() {
			a.audioNotesLeft(t)
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Background(p.Grouped)).Children(func() {
			a.audioNotesRight(t)
		})
	})
}

func (a *App) audioNotesLeft(t *ui.Theme) {
	p := pal(t)
	isRec := a.recording && a.audioRecording

	ui.Column().Style(s.Width(s.Fill), s.Padding(24, 28, 12, 28), s.Gap(14)).Children(func() {
		title := a.audioTitle
		if title == "New recording" {
			title = a.tr("New recording")
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(title).Style(s.FontSize(24), s.FontWeight(650), s.LetterSpacing(-0.5), s.TextColor(p.Label), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			status := a.tr("Ready")
			active := false
			if isRec {
				status, active = a.tr("Recording"), true
			}
			if a.recordingPaused && isRec {
				status = a.tr("Paused")
			}
			voiceStatusPill(t, status, active)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Padding(8, 10), s.Radius(kit.RadiusCard), s.Background(p.Grouped)).Children(func() {
			a.liveLanguageSelect(t)
			if a.canTranslateLive() {
				a.liveTargetSelect(t, 132)
			}
			a.audioSourceChip(t, isRec)
		})
	})

	live := a.liveScroll()
	a.liveFollow(live, &a.liveFollowDetached)
	ui.ScrollView().TrackScroll(live).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 28, 18, 28), s.Gap(16)).Children(func() {
			if len(a.late) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(36, 12), s.Gap(12), s.Align(s.Center), s.Justify(s.Center), s.Radius(kit.RadiusCard), s.Background(p.Grouped)).Children(func() {
					ui.Column().Style(s.Width(46), s.Height(46), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft)).Children(func() {
						ui.Icon(iconWaveform).Style(s.FontSize(22), s.TextColor(p.Accent))
					})
					msg := a.tr("Press the record button below to start audio-only transcription.")
					if isRec {
						msg = a.tr("Listening… spoken sentences will appear here in real time.")
					}
					ui.Text(msg).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.Label2), s.TextAlign(s.Center), s.MaxWidth(340))
				})
				return
			}
			var lastGroupAt int64 = -60000
			first := max(len(a.late)-liveRenderMax, 0)
			for i, line := range a.late[first:] {
				showHeader := i == 0 || line.at-lastGroupAt >= 20000
				if showHeader {
					lastGroupAt = line.at
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 0, 0, 0)).Children(func() {
						kit.Avatar(1, "", 22)
						ui.Text(a.tr("Speaker")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Label2))
						ui.Text(fmtDuration(line.at)).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(p.Label3))
					})
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(0, 0, 0, 30)).Children(func() {
					shown := a.liveShownText(line)
					if !line.final {
						ui.Text(shown).Style(s.FontSize(15), s.LineHeight(1.6), s.TextColor(p.Label2))
					} else {
						ui.Text(shown).Style(s.FontSize(15), s.LineHeight(1.6), s.TextColor(p.Label))
					}
					if tr := a.liveShownTranslated(line); tr != "" {
						ui.Text(tr).Style(s.FontSize(14), s.LineHeight(1.5), s.TextColor(p.Label2))
					}
				})
			}
		})
	})

	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 28, 4, 28)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 12), s.Radius(kit.RadiusCard), s.Background(p.Grouped)).Children(func() {
			a.audioWaveformStrip(t, isRec)
		})
	})

	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 28, 20, 28), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		elapsed := int64(0)
		if isRec {
			elapsed = a.recordingElapsed().Milliseconds()
		}
		ui.Row().Style(s.Width(64), s.Justify(s.Start)).Children(func() {
			ui.Text(fmtDuration(elapsed)).Style(s.FontSize(13), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.Label))
		})

		if !isRec {
			startBtn := ui.ButtonBase().Key("audio-start").Label(a.tr("Start audio recording")).
				Style(s.Height(42), s.Padding(0, 18), s.Gap(8), s.Radius(21), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Accent), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.9)))
			startBtn.Children(func() {
				ui.Icon(iconMic).Style(s.FontSize(16), s.TextColor(s.Hex("#FFFFFF")))
				ui.Text(a.tr("Start")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Hex("#FFFFFF")))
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
				Style(s.Height(42), s.Padding(0, 18), s.Gap(8), s.Radius(21), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft), s.Cursor(s.CursorPointer))
			pauseBtn.Style(s.Hover(s.Background(p.Accent.Alpha(0.18))))
			pauseBtn.Children(func() {
				ui.Icon(pauseIcon).Style(s.FontSize(16), s.TextColor(p.Accent))
				ui.Text(pauseLabel).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.Accent))
			})
			pauseBtn.OnClick(func() {
				defer kit.Changed()

				if a.Rec != nil && !a.busy {
					a.Rec.SetPaused(!a.recordingPaused)
				}
			})
		}

		stopBtn := ui.ButtonBase().Key("audio-stop").Label(a.tr("Stop recording")).
			Style(s.Height(42), s.Padding(0, 16), s.Gap(8), s.Radius(21), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Fill), s.Cursor(s.CursorPointer)).Disabled(!isRec)
		if !isRec {
			stopBtn.Style(s.Opacity(0.45), s.Cursor(s.CursorDefault))
		} else {
			stopBtn.Style(s.Hover(s.Background(p.RedSoft), s.TextColor(p.RedInk)))
		}
		stopBtn.Children(func() {
			ui.Box().Style(s.Width(10), s.Height(10), s.Radius(3), s.Background(p.Red))
			ui.Text(a.tr("Stop")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.Label))
		})
		stopBtn.OnClick(func() {
			defer kit.Changed()
			if isRec {
				a.stopRecording(false)
			}
		})
	})
}

func (a *App) audioSourceChip(t *ui.Theme, locked bool) {
	mode := "both"
	switch {
	case a.speaker.ID != "" && a.microphone.ID != "":
		mode = "both"
	case a.microphone.ID != "":
		mode = "mic"
	case a.speaker.ID != "":
		mode = "system"
	}
	opts := []kit.SelectOption[string]{
		{Value: "both", Label: a.tr("System + Mic")},
		{Value: "mic", Label: a.tr("Microphone only")},
		{Value: "system", Label: a.tr("System audio only")},
	}
	kit.Select(t, &mode, opts, kit.SelectStyle{
		Name:   a.tr("Audio source"),
		Width:  210,
		Icon:   iconMic,
		Bare:   true,
		Shrink: true,
	}, func(chosen string) {
		if locked {
			return
		}
		switch chosen {
		case "mic":
			a.speaker = capture.AudioDevice{}
			if a.microphone.ID == "" && len(a.microphones) > 0 {
				a.microphone = a.microphones[0]
			}
		case "system":
			a.microphone = capture.AudioDevice{}
			if a.speaker.ID == "" && len(a.speakers) > 0 {
				a.speaker = a.speakers[0]
			}
		default:
			if a.speaker.ID == "" && len(a.speakers) > 0 {
				a.speaker = a.speakers[0]
			}
			if a.microphone.ID == "" && len(a.microphones) > 0 {
				a.microphone = a.microphones[0]
			}
		}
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
			amp := 0.24
			if recording && !a.recordingPaused {
				wave := 0.5 + 0.5*math.Sin(float64(i)*0.55+now)
				amp = 0.16 + float64(max(level, 0.22))*env*(0.45+0.55*wave)
			} else if level > 0.02 {
				amp = 0.14 + float64(level)*env*0.5
			}
			h := max(4, float32(amp)*maxHalf*2)
			cx := r.X + (float32(i)+0.5)*step
			col := p.Label.Alpha(0.30)
			if recording && !a.recordingPaused && env > 0.35 {
				col = p.Accent.Alpha(0.8)
			}
			pt.Fill(ui.Rect{X: cx - barW/2, Y: midY - h/2, W: barW, H: h}, col, barW/2)
		}
	})
}

func (a *App) audioNotesRight(t *ui.Theme) {
	p := pal(t)
	isRec := a.recording && a.audioRecording

	ui.Row().Style(s.Width(s.Fill), s.Padding(24, 28, 14, 28), s.Align(s.Center)).Children(func() {
		ui.Text(a.tr("Live summary")).Style(s.FontSize(20), s.FontWeight(650), s.LetterSpacing(-0.3), s.TextColor(p.Label))
		ui.Spacer()
		if len(a.audioNotes) > 0 {
			kit.Button(t, kit.Secondary, nil, a.tr("Clear"), false).OnClick(func() {
				defer kit.Changed()

				a.audioNotes = nil
			})
		}
	})

	kit.ScrollView("audio_notes/1").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 28, 16, 28), s.Gap(10)).Children(func() {
			if len(a.audioNotes) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(34, 26), s.Gap(14), s.Align(s.Start), s.Radius(kit.RadiusCard), s.Background(p.Cell)).Children(func() {
					ui.Row().Style(s.Width(44), s.Height(44), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft)).Children(func() {
						ui.Icon(iconType).Style(s.FontSize(20), s.TextColor(p.Accent))
					})
					ui.Text(a.tr("Live summary & key points")).Style(s.FontSize(17), s.FontWeight(600), s.LetterSpacing(-0.2), s.TextColor(p.Label))
					ui.Column().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
						a.audioBenefitRow(t, a.tr("Jot timestamped key points below while recording"))
						a.audioBenefitRow(t, a.tr("Audio is saved cleanly to your Library when stopped"))
						a.audioBenefitRow(t, a.tr("Generate a full AI summary anytime from the saved note"))
					})
					if !a.summaryReady() {
						ui.Box().Style(s.Height(2))
						switch {
						case a.sumCfg.Provider == summary.ProviderLocal:
							kit.Button(t, kit.Primary, nil, a.tr("Download a local Qwen model"), false).OnClick(func() {
								defer kit.Changed()

								a.settingsTab = tabTranslate
								a.openSettings()
							})
						case len(a.aiList) == 0:
							if _, ok := a.activeLocalLLM(); ok {
								kit.Button(t, kit.Primary, nil, a.tr("Use local Qwen for summaries"), false).OnClick(func() {
									defer kit.Changed()

									a.useSummaryProvider(summary.ProviderLocal)
								})
							} else {
								ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
									kit.Button(t, kit.Primary, nil, a.tr("Connect an AI provider"), false).OnClick(func() {
										defer kit.Changed()

										a.openCustomForm()
									})
									kit.Button(t, kit.Secondary, nil, a.tr("Download a local Qwen model"), false).OnClick(func() {
										defer kit.Changed()

										a.settingsTab = tabTranslate
										a.openSettings()
									})
								})
							}
						}
					}
				})
				return
			}
			for i, note := range a.audioNotes {
				ui.Row().Key(i).Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12), s.Radius(kit.RadiusCard), s.Background(p.Cell), s.Align(s.Start)).Children(func() {
					ui.Row().Style(s.Padding(3, 7), s.Radius(6), s.Background(p.AccentSoft)).Children(func() {
						ui.Text(fmtDuration(note.atMs)).Style(s.FontSize(11), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(p.Accent))
					})
					ui.Text(note.text).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(p.Label), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	})

	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 28, 20, 28)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Padding(0, 14), s.Gap(10), s.Radius(kit.RadiusControl), s.BorderWidth(1), s.BorderColor(p.Separator2), s.Background(p.Cell), s.Align(s.Center)).Children(func() {
			ui.Icon(iconPencil).Style(s.FontSize(15), s.TextColor(p.Label3))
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
		ui.Icon(iconCheck).Style(s.FontSize(14), s.TextColor(p.Accent))
		ui.Text(text).Style(s.FontSize(13), s.TextColor(p.Label2))
	})
}
