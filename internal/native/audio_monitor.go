package native

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ottr/internal/capture"
	"ottr/internal/native/kit"
)

// audioMeterFrame is the shortest gap between two frames the level meters ask
// for. The endpoints report up to twenty levels a second each; a bar 16 pixels
// tall shows nothing at that rate, while rebuilding and re-presenting the
// whole window for every sample is what made the recorder page stutter on
// Windows, where each frame is rasterised in software and uploaded whole.
// Variables so tests can control the coalescing window and step its clock.
var (
	audioMeterFrame = 80 * time.Millisecond
	meterNow        = time.Now
)

// updateMeter applies fn in a frame at most once per audioMeterFrame across
// every endpoint: the samples that arrived since the last frame are applied
// together in the next one.
func (a *App) updateMeter(fn func()) {
	now := meterNow()
	a.meterMu.Lock()
	a.meterPending = append(a.meterPending, fn)
	due := now.After(a.meterNext)
	if due {
		a.meterNext = now.Add(audioMeterFrame)
	}
	a.meterMu.Unlock()
	if due {
		a.update(a.flushMeters)
	}
}

// flushMeters applies the meter updates queued so far, in one frame.
func (a *App) flushMeters() {
	a.meterMu.Lock()
	fns := a.meterPending
	a.meterPending = nil
	a.meterMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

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
		a.updateMeter(func() {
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
func (a *App) audioWaveforms(t *ui.Theme, stacked bool) {
	group := ui.Row().Style(s.Width(s.Fill), s.Gap(20), s.NoShrink(true), s.Padding(6, 14), s.Radius(kit.RadiusCard), s.Background(pal(t).Grouped), s.Align(s.Center))
	if stacked {
		group = ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.NoShrink(true))
	}
	group.Children(func() {
		a.audioWaveform(t, "Microphone", a.microphone, iconMic, &a.micWave, stacked)
		a.audioWaveform(t, "System audio", a.speaker, iconSpeaker, &a.speakerWave, stacked)
	})
}

// audioWaveform is one endpoint as a level meter: its icon, and a bar that
// rises and falls with what it captures, the newest levels' peak so that it
// moves without flickering. The endpoint and its device are the meter's name
// and tooltip. A disabled endpoint keeps an empty track; no motion is
// invented.
func (a *App) audioWaveform(t *ui.Theme, label string, device capture.AudioDevice, icon *ui.SVG,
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
	meter := ui.Row().Style(s.Height(28), s.Padding(0, 4), s.Gap(14), s.Align(s.Center)).Label(a.tr(label)).Tooltip(tip)
	if stacked {
		meter.Style(s.Width(s.Fill))
	} else {
		meter.Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
	}
	meter.Children(func() {
		ink := p.Label2
		switch {
		case m.err != "":
			ink = p.RedInk
		case device.ID == "":
			ink = p.Label4
		}
		ui.Icon(icon).Style(s.FontSize(20), s.TextColor(ink), s.NoShrink(true))
		ui.Text(a.tr(label)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.Label2), s.NoShrink(true), s.SingleLine(true))
		level := float32(0)
		for i := max(len(m.levels)-3, 0); i < len(m.levels); i++ {
			level = max(level, min(max(m.levels[i], 0), 1))
		}
		// Square-root scaling, with headroom taken out, keeps quiet speech
		// visible without changing the measurement.
		shown := min(1, 1.6*float32(math.Sqrt(float64(level))))
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(14)).Draw(func(pt *ui.Painter, r ui.Rect) {
			bar := ui.Rect{X: r.X, Y: r.Y + 4, W: r.W, H: 6}
			pt.Fill(bar, p.Label.Alpha(0.10), 3)
			if shown > 0.005 && device.ID != "" {
				pt.Fill(ui.Rect{X: bar.X, Y: bar.Y, W: max(bar.W*shown, bar.H), H: bar.H}, p.Accent, 3)
			}
		})
	})
}
