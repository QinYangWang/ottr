package native

import (
	"math"

	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
)

// audioWaveSamples is how many levels a history keeps: 0.4 s at 20 a second,
// of which the meter shows the newest peak.
const audioWaveSamples = 8

// audioMonitor is one endpoint's live level history on the recording page.
type audioMonitor struct {
	id     string
	stop   func()
	gen    uint64
	levels []float32
	err    string
}

// push adds the newest level, dropping the oldest once the history is full.
func (m *audioMonitor) push(level float32) {
	if len(m.levels) == audioWaveSamples {
		copy(m.levels, m.levels[1:])
		m.levels = m.levels[:audioWaveSamples-1]
	}
	m.levels = append(m.levels, level)
}

func (m *audioMonitor) latest() float32 {
	if len(m.levels) == 0 {
		return 0
	}
	return m.levels[len(m.levels)-1]
}

const silentLevelThreshold = 1e-4

func (m *audioMonitor) allSilent() bool {
	for _, v := range m.levels {
		if v >= silentLevelThreshold {
			return false
		}
	}
	return true
}

// syncAudioMonitors listens only while New Recording is visible. Selection
// changes restart the affected endpoint; every other page is silent. While a
// recording starts, runs or stops, the recording reports its own levels
// (recordingLevels) and no monitor is opened beside it.
func (a *App) syncAudioMonitors() {
	if a.recording || a.busy {
		return
	}
	if a.win != nil && (a.win.IsMinimized() || !a.win.IsVisible()) {
		a.stopAudioMonitors()
		return
	}
	_, detail := a.current()
	active := (a.recorderOpen || a.audioNotesOpen) && !a.onboarding && !a.settingsOpen && !a.subtitlesOpen && !detail
	if !active || a.Monitor == nil {
		a.stopAudioMonitors()
		return
	}
	a.syncAudioMonitor(&a.micWave, false, a.microphone.ID)
	a.syncAudioMonitor(&a.speakerWave, true, a.speaker.ID)
}

func (a *App) syncAudioMonitor(m *audioMonitor, loopback bool, id string) {
	if m.id == id {
		return
	}
	a.stopAudioMonitor(m)
	m.id = id
	if id == "" {
		return
	}
	gen := m.gen
	var silentStreak int
	stop, err := a.Monitor(loopback, id, func(level float32) {
		if level < silentLevelThreshold {
			silentStreak++
			if silentStreak > audioWaveSamples {
				return
			}
		} else {
			silentStreak = 0
		}
		a.update(func() {
			if m.gen != gen || m.id != id {
				return
			}
			if level < silentLevelThreshold && m.allSilent() && len(m.levels) == audioWaveSamples {
				return
			}
			m.push(level)
		})
	})
	if err != nil {
		m.err = err.Error()
		return
	}
	m.stop = stop
}

// recordingLevels hands the two histories to the recording about to start:
// the monitors close, and the recorder reports the levels of the streams it
// records (capture.Config.Levels), off the UI thread.
func (a *App) recordingLevels() func(name string, level float32) {
	a.stopAudioMonitors()
	a.micWave.id, a.speakerWave.id = a.microphone.ID, a.speaker.ID
	micGen, systemGen := a.micWave.gen, a.speakerWave.gen
	return func(name string, level float32) {
		a.update(func() {
			m, gen := &a.micWave, micGen
			if name == "system" {
				m, gen = &a.speakerWave, systemGen
			}
			if m.gen == gen {
				m.push(level)
			}
		})
	}
}

func (a *App) stopAudioMonitors() {
	a.stopAudioMonitor(&a.micWave)
	a.stopAudioMonitor(&a.speakerWave)
}

func (a *App) stopAudioMonitor(m *audioMonitor) {
	if m.id == "" && m.stop == nil && len(m.levels) == 0 && m.err == "" {
		return
	}
	m.gen++
	if m.stop != nil {
		m.stop()
	}
	*m = audioMonitor{gen: m.gen}
}

// audioWaveforms shows what the selected endpoints are actually capturing,
// before and while recording: side by side under the picture, stacked in the
// narrow window. Empty histories and disabled endpoints stay flat; no motion
// is invented.
func (a *App) audioWaveforms(c *ui.Context, t *ui.Theme, stacked bool) {
	group := ui.Row(c).FillWidth().Gap(24).Shrink(0)
	if stacked {
		group = ui.Column(c).FillWidth().Gap(8).Shrink(0)
	}
	group.Children(func() {
		a.audioWaveform(c, t, "Microphone", a.microphone, iconMic, &a.micWave, stacked)
		a.audioWaveform(c, t, "System audio", a.speaker, iconSpeaker, &a.speakerWave, stacked)
	})
}

// audioWaveform is one endpoint as a level meter: its icon, and a bar that
// rises and falls with what it captures, the newest levels' peak so that it
// moves without flickering. The endpoint and its device are the meter's name
// and tooltip. A disabled endpoint keeps an empty track; no motion is
// invented.
func (a *App) audioWaveform(c *ui.Context, t *ui.Theme, label string, device capture.AudioDevice, icon *ui.SVG,
	m *audioMonitor, stacked bool) {
	p := pal(t)
	name := device.Name
	if device.ID == "" {
		name = a.tr("Disabled")
	}
	tip := a.tr(label) + " · " + name
	if m.err != "" {
		tip = a.tr(label) + " · " + m.err
	}
	meter := ui.Row(c).Height(28).Padding(0, 4).Gap(14).AlignItems(ui.Center).Label(a.tr(label)).Tooltip(tip)
	if stacked {
		meter.FillWidth()
	} else {
		meter.Grow(1).Basis(0).MinWidth(0)
	}
	meter.Children(func() {
		ink := p.Label2
		switch {
		case m.err != "":
			ink = p.RedInk
		case device.ID == "":
			ink = p.Label4
		}
		ui.Icon(c, icon).FontSize(20).TextColor(ink).Shrink(0)
		level := float32(0)
		for i := max(len(m.levels)-3, 0); i < len(m.levels); i++ {
			level = max(level, min(max(m.levels[i], 0), 1))
		}
		// Square-root scaling, with headroom taken out, keeps quiet speech
		// visible without changing the measurement.
		shown := min(1, 1.6*float32(math.Sqrt(float64(level))))
		track := p.Fill
		ui.Box(c).Grow(1).MinWidth(0).Height(16).Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(r, track, r.H/2)
			if shown > 0.005 && device.ID != "" {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: max(r.W*shown, r.H), H: r.H}, p.Accent, r.H/2)
			}
		})
	})
}
