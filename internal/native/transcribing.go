package native

import (
	"github.com/egoist/mygo/ui"

	"ottr/internal/asr"
	"ottr/internal/jobs"
	"ottr/internal/library"
	"ottr/internal/native/kit"
)

// stepState is where one step of a transcription stands.
type stepState int

const (
	stepQueued stepState = iota
	stepActive
	stepDone
)

// transcribeStep is one line of the steps card: what happens, and where it
// stands.
type transcribeStep struct {
	label string
	state stepState
}

// transcribeSteps reads the phases of a transcription out of the progress its
// job reported (asr.Phase*). The recording is on disk before the job starts.
func transcribeSteps(p float64) []transcribeStep {
	steps := []transcribeStep{
		{"Saved to disk", stepDone},
		{"Audio extracted", stepQueued},
		{"Speech to text", stepQueued},
		{"Matching speakers", stepQueued},
		{"Saving the transcript", stepQueued},
	}
	bounds := []float64{asr.PhaseRecognizing, asr.PhaseSpeakers, asr.PhaseSaving, 1}
	active := false
	for i, bound := range bounds {
		switch {
		case p >= bound:
			steps[i+1].state = stepDone
		case !active:
			steps[i+1].state = stepActive
			active = true
		}
	}
	return steps
}

// stoppedAt is where in the recording a failed transcription stopped, when it
// stopped inside recognition.
func stoppedAt(job jobs.Job, m library.Media) (int64, bool) {
	if job.Kind != jobs.KindTranscribe || job.State != jobs.StateFailed || m.DurationMs <= 0 {
		return 0, false
	}
	share := asr.RecognizedShare(job.Progress)
	if share <= 0 || share >= 1 {
		return 0, false
	}
	return int64(share * float64(m.DurationMs)), true
}

// modelInUseName is the transcription model's display name, read once and
// kept for the window: finding it walks the models folder.
func (a *App) modelInUseName() string {
	if !a.details.loaded {
		a.loadDetails()
	}
	return a.details.model
}

// autoTranscribe starts the offline transcription of a recording that just
// stopped, so the window can move from recording to its transcript. What
// keeps it from starting is said in the transcript tab, not as an error.
func (a *App) autoTranscribe(m library.Media) {
	a.trErr = ""
	if a.ASR == nil || !m.HasAudio {
		return
	}
	if _, err := a.ASR.Transcribe(m.ID); err != nil {
		a.trErr = err.Error()
	}
}

// liveNote is the dashed band that says where the lines under it came from.
func (a *App) liveNote(c *ui.Context, t *ui.Theme, text string) {
	p := pal(t)
	ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).Radius(kit.RadiusCard).
		BorderStyle(ui.BorderDashed).Border(1, p.Separator2).Background(p.Grouped).Children(func() {
		ui.Icon(c, iconCaptions).FontSize(14).TextColor(p.Label3)
		ui.Text(c, text).FontSize(12).TextColor(p.Label2)
	})
}

// provisionalLines are the lines the live pass heard while the recording was
// written. They carry no speaker until the full pass runs.
func (a *App) provisionalLines(c *ui.Context, t *ui.Theme, dimmed bool) {
	p := pal(t)
	for _, line := range a.provisional {
		if !line.final {
			continue
		}
		row := ui.Row(c.Key(line.utterance)).FillWidth().Gap(12).AlignItems(ui.Start)
		if dimmed {
			row.Opacity(0.75)
		}
		row.Children(func() {
			kit.UnknownAvatar(c, t, 24)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, a.tr("Unknown speaker")).FontSize(12).FontWeight(600).TextColor(p.Label3)
					mono(ui.Text(c, fmtDuration(line.at))).FontSize(11.5).TextColor(p.Label3)
				})
				ui.Text(c, line.text).FontSize(13).TextColor(p.Label2)
			})
		})
	}
}

// liveTranscriptTab is the transcript a recording already has when it stops:
// the lines heard live, with the full pass one click away.
func (a *App) liveTranscriptTab(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	ui.Column(c).Fill().MinHeight(0).Children(func() {
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(12, 20, 16, 20).Gap(12).Children(func() {
				a.liveNote(c, t, a.tr("Transcribed live while recording. The full pass adds speakers and fixes mistakes."))
				a.provisionalLines(c, t, false)
			})
		})
		ui.Row(c).FillWidth().Shrink(0).Padding(12, 20).Gap(8).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Separator).Children(func() {
			ui.Text(c, a.tr("No speakers yet.")).FontSize(11.5).TextColor(p.Label3).Grow(1)
			if kit.Button(c, t, kit.Secondary, iconRefresh, a.tr("Transcribe again"), false).Clicked() {
				a.startTranscribe(m.ID)
			}
		})
	})
}

// transcribeStage names the step a transcription is in, as its progress
// moves through them (asr.Phase*): extracting the audio, recognizing the
// speech with the model, matching speakers, then saving.
func (a *App) transcribeStage(job jobs.Job) string {
	stage := 4
	for i, step := range transcribeSteps(job.Progress) {
		if step.state == stepActive {
			stage = i
			break
		}
	}
	switch stage {
	case 1:
		return a.tr("Extracting audio")
	case 2:
		if model := a.modelInUseName(); model != "" {
			return a.trf("Transcribing with %s", shortModel(model))
		}
		return a.tr("Transcribing")
	case 3:
		return a.tr("Matching speakers")
	}
	return a.tr("Saving the transcript")
}

// transcribingPanel is the transcript tab while a recording is transcribed:
// the step it is in, how far it has come in all, and the bar under them;
// Cancel; then the live lines of the recording until the full pass replaces
// them.
func (a *App) transcribingPanel(c *ui.Context, t *ui.Theme, m library.Media) {
	p := pal(t)
	job := a.job
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(16, 20, 20, 20).Gap(14).Children(func() {
			// The stage and the share done over the bar; Stop sits to the right of
			// all of it, an x.
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(8).Label(a.tr("Transcription progress")).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.transcribeStage(job)).FontSize(13).FontWeight(500).TextColor(p.Label).
							SingleLine().Grow(1).MinWidth(0)
						mono(ui.Text(c, a.trf("%d%%", int(job.Progress*100)))).FontSize(12).TextColor(p.Label2).Shrink(0)
					})
					value := job.Progress
					if !job.Running() || value <= 0 {
						value = -1
					}
					progressBar(c, t, value, 0)
				})
				if job.Running() {
					kit.IconButton(c, t, iconClose, a.tr("Stop this job"), a.cancelJob)
				}
			})
			if a.provisionalID == m.ID && len(a.provisional) > 0 {
				a.liveNote(c, t, a.tr("Live transcript shown until the full pass replaces it."))
				a.provisionalLines(c, t, true)
			}
		})
	})
}
