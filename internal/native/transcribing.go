package native

import (
	s "github.com/egoist/mygo/style"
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
		{"Saving the transcript", stepQueued},
	}
	bounds := []float64{asr.PhaseRecognizing, asr.PhaseSaving, 1}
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
		a.logEvent("error", "transcribe: "+a.trErr)
	}
}

// liveNote is the dashed band that says where the lines under it came from.
func (a *App) liveNote(t *ui.Theme, text string) {
	p := pal(t)
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center), s.Radius(kit.RadiusCard), s.BorderStyle(s.Dashed), s.BorderWidth(1), s.BorderColor(p.Separator2), s.Background(p.Grouped)).Children(func() {
		ui.Icon(iconCaptions).Style(s.FontSize(14), s.TextColor(p.Label3))
		ui.Text(text).Style(s.FontSize(12), s.TextColor(p.Label2))
	})
}

// provisionalLines are the lines the live pass heard while the recording was
// written, shown with their timestamps until the full pass finishes.
func (a *App) provisionalLines(t *ui.Theme, dimmed bool) {
	p := pal(t)
	for _, line := range a.provisional {
		if !line.final {
			continue
		}
		row := ui.Column().Key(line.utterance).Style(s.Width(s.Fill), s.Gap(3))
		if dimmed {
			row.Style(s.Opacity(0.75))
		}
		row.Children(func() {
			ui.Text(fmtDuration(line.at)).Style(s.FontFeatures("tnum"), s.FontSize(11), s.TextColor(p.Label3))
			ui.Text(line.text).Style(s.FontSize(13), s.TextColor(p.Label2))
		})
	}
}

// liveTranscriptTab is the transcript a recording already has when it stops:
// the lines heard live, with the full pass one click away.
func (a *App) liveTranscriptTab(t *ui.Theme, m library.Media) {
	p := pal(t)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		kit.ScrollView("transcribing/1").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Padding(12, 20, 16, 20), s.Gap(12)).Children(func() {
				a.liveNote(t, a.tr("Transcribed live while recording. The full pass refines the transcript."))
				a.provisionalLines(t, false)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 20), s.Gap(8), s.Align(s.Center), s.BorderColor(p.Separator), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Spacer()
			kit.Button(t, kit.Secondary, iconRefresh, a.tr("Transcribe again"), false).OnClick(func() {
				defer kit.Changed()

				a.startTranscribe(m.ID)
			})
		})
	})
}

// transcribeStage names the step a transcription is in, as its progress
// moves through them (asr.Phase*): extracting the audio, recognizing the
// speech with the model, then saving.
func (a *App) transcribeStage(job jobs.Job) string {
	stage := 3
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
	}
	return a.tr("Saving the transcript")
}

// transcribingPanel is the transcript tab while a recording is transcribed:
// the step it is in, how far it has come in all, and the bar under them;
// Cancel; then the live lines of the recording until the full pass replaces
// them.
func (a *App) transcribingPanel(t *ui.Theme, m library.Media) {
	p := pal(t)
	job := a.job
	kit.ScrollView("transcribing/2").Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(16, 20, 20, 20), s.Gap(14)).Children(func() {
			// The stage and the share done over the bar; Stop sits to the right of
			// all of it, an x.
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Label(a.tr("Transcription progress")).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(a.transcribeStage(job)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Label), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						ui.Text(a.trf("%d%%", int(job.Progress*100))).Style(s.FontFeatures("tnum"), s.FontSize(12), s.TextColor(p.Label2), s.NoShrink(true))
					})
					value := job.Progress
					if !job.Running() || value <= 0 {
						value = -1
					}
					progressBar(t, value, 0)
				})
				if job.Running() {
					kit.IconButton(t, iconClose, a.tr("Stop this job"), a.cancelJob)
				}
			})
			if a.provisionalID == m.ID && len(a.provisional) > 0 {
				a.liveNote(t, a.tr("Live transcript shown until the full pass replaces it."))
				a.provisionalLines(t, true)
			}
		})
	})
}
