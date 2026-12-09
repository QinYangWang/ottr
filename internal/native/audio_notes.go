package native

import (
	"math"
	"strings"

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
			a.liveScroll.Y = 0
			a.resetLiveTranslation()
			a.err = ""
		})
	}()
}

// audioNotesPage is the split-pane audio-only recording & live transcription
// workspace: left column for live transcript, waveform and transport controls;
// right column for live summary and timestamped key-point notes.
func (a *App) audioNotesPage(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	if a.audioTitle == "" {
		a.audioTitle = a.tr("New recording")
	}
	if a.Trans != nil && !a.loadedTrans {
		a.loadTransSettings()
	}

	winW, _ := c.Size()
	narrow := winW > 0 && winW < 760

	if narrow {
		ui.Column(c).Fill().Background(p.Window).Children(func() {
			a.audioNotesLeft(c, t)
		})
		return
	}

	ui.Row(c).Fill().Background(p.Window).AlignItems(ui.Stretch).Children(func() {
		// Left pane: title, audio/language controls, live transcript, waveform & transport.
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Background(p.Window).
			BorderWidth(0, 1, 0, 0).BorderColor(p.Separator).Children(func() {
			a.audioNotesLeft(c, t)
		})
		// Right pane: live summary & timestamped key notes.
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Background(p.Window).Children(func() {
			a.audioNotesRight(c, t)
		})
	})
}

func (a *App) audioNotesLeft(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	isRec := a.recording && a.audioRecording

	// Top header: title + compact option strip (language, translation, audio source).
	ui.Column(c).FillWidth().Padding(22, 24, 12, 24).Gap(10).Children(func() {
		ui.Text(c, a.audioTitle).FontSize(22).FontWeight(700).LetterSpacing(-0.3).TextColor(p.Label)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			a.liveLanguageSelect(c, t)
			if a.canTranslateLive() {
				a.liveTargetSelect(c, t, 124)
			}
			a.audioSourceChip(c, t, isRec)
		})
	})

	// Scrolling live transcription feed.
	ui.Scroll(c).TrackScroll(&a.liveScroll).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(8, 24, 16, 24).Gap(16).Children(func() {
			if len(a.late) == 0 {
				ui.Column(c).FillWidth().Padding(32, 0).Gap(8).Children(func() {
					msg := a.tr("Press the record button below to start audio-only transcription.")
					if isRec {
						msg = a.tr("Listening… spoken sentences will appear here in real time.")
					}
					ui.Text(c, msg).FontSize(13).TextColor(p.Label3)
				})
				return
			}
			// Group utterances cleanly with speaker pill + timestamp headers.
			var lastGroupAt int64 = -60000
			for i, line := range a.late {
				showHeader := i == 0 || line.at-lastGroupAt >= 20000
				if showHeader {
					lastGroupAt = line.at
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
						ui.Row(c).Height(22).Padding(0, 8, 0, 6).Gap(6).Radius(11).
							Background(p.Fill).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(10, 10).Radius(5).Background(p.Accent.Alpha(0.75))
							ui.Text(c, a.tr("Speaker")).FontSize(12).FontWeight(500).TextColor(p.Label2)
						})
						mono(ui.Text(c, fmtDuration(line.at))).FontSize(11).TextColor(p.Label3)
					})
				}
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					if !line.final {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, line.text).FontSize(14).LineHeight(1.6).TextColor(p.Label2)
							ui.Box(c).Width(2).Height(15).Margin(0, 0, 0, 3).Radius(1).Background(p.Accent)
						})
					} else {
						ui.Text(c, line.text).FontSize(14).LineHeight(1.6).TextColor(p.Label)
					}
					if tr := a.liveTrans[line.utterance].translated; tr != "" {
						ui.Text(c, tr).FontSize(13).LineHeight(1.5).TextColor(p.Label2)
					}
				})
			}
		})
	})

	// Live dotted/capsule audio waveform bar.
	ui.Column(c).FillWidth().Padding(8, 24, 4, 24).Children(func() {
		a.audioWaveformStrip(c, t, isRec)
	})

	// Bottom transport controls: elapsed time | Start/Pause pill | Stop pill.
	ui.Row(c).FillWidth().Padding(10, 24, 20, 24).AlignItems(ui.Center).Children(func() {
		elapsed := int64(0)
		if isRec {
			elapsed = a.recordingElapsed().Milliseconds()
		}
		ui.Row(c).Width(76).AlignItems(ui.Center).Children(func() {
			mono(ui.Text(c, fmtDuration(elapsed))).FontSize(15).FontWeight(600).TextColor(p.Label)
		})
		ui.Spacer(c)

		// Center primary pill button: Start / Pause / Resume.
		if !isRec {
			startBtn := ui.ButtonBase(c.Key("audio-start")).Label(a.tr("Start audio recording")).
				Width(88).Height(44).Radius(22).Center().Background(p.Accent).Cursor(ui.CursorPointer)
			if startBtn.Hovered() {
				startBtn.Opacity(0.92)
			}
			startBtn.Children(func() {
				ui.Icon(c, iconMic).FontSize(18).TextColor(ui.Hex("#FFFFFF"))
			})
			if startBtn.Clicked() {
				a.startAudioOnlyRecording()
			}
		} else {
			pauseIcon := iconPause
			pauseLabel := a.tr("Pause")
			if a.recordingPaused {
				pauseIcon = iconPlay
				pauseLabel = a.tr("Resume")
			}
			pauseBtn := ui.ButtonBase(c.Key("audio-pause")).Label(pauseLabel).
				Width(88).Height(44).Radius(22).Center().Background(p.AccentSoft).Cursor(ui.CursorPointer)
			if pauseBtn.Hovered() {
				pauseBtn.Background(p.Accent.Alpha(0.22))
			}
			pauseBtn.Children(func() {
				ui.Icon(c, pauseIcon).FontSize(18).TextColor(p.Accent)
			})
			if pauseBtn.Clicked() {
				if a.Rec != nil && !a.busy {
					a.Rec.SetPaused(!a.recordingPaused)
				}
			}
		}

		ui.Spacer(c)

		// Right Stop button.
		stopBtn := ui.ButtonBase(c.Key("audio-stop")).Label(a.tr("Stop recording")).
			Width(68).Height(44).Radius(22).Center().Background(p.Fill).
			Disabled(!isRec).Cursor(ui.CursorPointer)
		if !isRec {
			stopBtn.Opacity(0.45).Cursor(ui.CursorDefault)
		} else if stopBtn.Hovered() {
			stopBtn.Background(p.Hover)
		}
		stopBtn.Children(func() {
			ui.Box(c).Size(12, 12).Radius(3).Background(p.Label)
		})
		if stopBtn.Clicked() && isRec {
			a.stopRecording(false)
		}
	})
}

func (a *App) audioSourceChip(c *ui.Context, t *ui.Theme, locked bool) {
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
	kit.Select(c.Key("audio-source-mode"), t, &mode, opts, kit.SelectStyle{
		Name:   a.tr("Audio source"),
		Width:  148,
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

func (a *App) audioWaveformStrip(c *ui.Context, t *ui.Theme, recording bool) {
	p := pal(t)
	level := max(a.speakerWave.latest(), a.micWave.latest())
	ui.Box(c).FillWidth().Height(34).Draw(func(pt *ui.Painter, r ui.Rect) {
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

func (a *App) audioNotesRight(c *ui.Context, t *ui.Theme) {
	p := pal(t)
	isRec := a.recording && a.audioRecording

	// Header: "Live summary"
	ui.Row(c).FillWidth().Padding(22, 24, 12, 24).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.tr("Live summary")).FontSize(15).FontWeight(600).TextColor(p.Label)
		ui.Spacer(c)
		if len(a.audioNotes) > 0 {
			if kit.Button(c.Key("audio-notes-clear"), t, kit.Secondary, nil, a.tr("Clear"), false).Clicked() {
				a.audioNotes = nil
			}
		}
	})

	// Body: timestamped key notes + live overview / AI summary status.
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(8, 24, 16, 24).Gap(12).Children(func() {
			if len(a.audioNotes) == 0 {
				ui.Column(c).FillWidth().Padding(48, 16).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Size(56, 56).Radius(28).Center().Background(p.AccentSoft).Children(func() {
						ui.Icon(c, iconSparkles).FontSize(24).TextColor(p.Accent)
					})
					ui.Text(c, a.tr("Live summary & key points")).FontSize(16).FontWeight(600).TextColor(p.Label)
					ui.Column(c).Gap(6).AlignItems(ui.Start).Children(func() {
						a.audioBenefitRow(c, t, a.tr("Jot timestamped key points below while recording"))
						a.audioBenefitRow(c, t, a.tr("Audio is saved cleanly to your Library when stopped"))
						a.audioBenefitRow(c, t, a.tr("Generate a full AI summary anytime from the saved note"))
					})
					if len(a.aiList) == 0 {
						ui.Box(c).Height(4)
						if kit.Button(c.Key("audio-setup-ai"), t, kit.Primary, nil, a.tr("Connect an AI provider"), false).Clicked() {
							a.openCustomForm()
						}
					}
				})
				return
			}
			for i, note := range a.audioNotes {
				ui.Row(c.Key(i)).FillWidth().Padding(10, 14).Gap(10).Radius(kit.RadiusCard).
					Border(1, p.Separator).Background(p.Cell).AlignItems(ui.Start).Children(func() {
					mono(ui.Text(c, fmtDuration(note.atMs))).FontSize(11).FontWeight(500).TextColor(p.Accent).Padding(2, 0, 0, 0)
					ui.Text(c, note.text).FontSize(13).LineHeight(1.5).TextColor(p.Label).Grow(1).MinWidth(0)
				})
			}
		})
	})

	// Bottom pinned key-point input box ("Jot a key point…").
	ui.Row(c).FillWidth().Padding(12, 24, 20, 24).Justify(ui.Center).Children(func() {
		ui.Row(c).FillWidth().MaxWidth(420).Height(42).Padding(0, 12).Gap(8).
			Radius(12).Border(1, p.Separator).Background(p.Cell).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconPencil).FontSize(14).TextColor(p.Label3)
			in := ui.TextInput(c.Key("audio-note-input"), &a.audioNoteDraft).
				Placeholder(a.tr("Jot a key point…")).Grow(1).MinWidth(0).FontSize(13).TextColor(p.Label)
			if in.Submitted() {
				if text := strings.TrimSpace(a.audioNoteDraft); text != "" {
					var atMs int64
					if isRec {
						atMs = a.recordingElapsed().Milliseconds()
					}
					a.audioNotes = append(a.audioNotes, audioKeyNote{atMs: atMs, text: text})
					a.audioNoteDraft = ""
				}
			}
		})
	})
}

func (a *App) audioBenefitRow(c *ui.Context, t *ui.Theme, text string) {
	p := pal(t)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconCheck).FontSize(13).TextColor(p.Accent)
		ui.Text(c, text).FontSize(13).TextColor(p.Label2)
	})
}
