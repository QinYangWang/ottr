package capture

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
)

// audioStream is one open microphone or system loopback capture. failCh
// carries an unexpected mid-capture failure once (nil for legacy sources that
// do not report asynchronous failures).
type audioStream struct {
	loopback bool
	rate     int
	channels int
	name     string
	stop     func()
	failCh   <-chan error
}

// pcmRecorder is the lifecycle surface of audiocapture.Recorder used by the
// capture engine; an interface lets tests substitute plugin fake backends or
// failing recorders without real hardware.
type pcmRecorder interface {
	Start() error
	Stop() error
	Close() error
}

type audioOpenFunc func(audiocapture.Options) (pcmRecorder, error)

func openPluginRecorder(opts audiocapture.Options) (pcmRecorder, error) {
	return audiocapture.Open(opts)
}

// audioHooks wires the cross-platform plugin-first policy to the platform's
// native fallback and hardware opener. Tests inject these directly.
type audioHooks struct {
	openRecorder   audioOpenFunc
	legacy         func(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error)
	pluginLoopback bool
}

// startAudioStream opens system loopback or microphone capture. MyGo's
// audiocapture is the primary backend: on macOS system audio it uses CoreAudio
// Process Tap when available (excluding Ottr's own playback), and on failure
// (or on macOS versions without Process Tap) it falls back to the platform's
// native SCK / WASAPI / AVFoundation path.
func startAudioStream(loopback bool, deviceID string, sink *liveFeed,
	emit func(name string, pcm []float32, rate, channels int)) (*audioStream, error) {
	return startAudioStreamWithHooks(loopback, deviceID, sink, emit, defaultAudioHooks(loopback))
}

func startAudioStreamWithHooks(loopback bool, deviceID string, sink *liveFeed,
	emit func(string, []float32, int, int), hooks audioHooks) (*audioStream, error) {
	name := "mic"
	if loopback {
		name = "system"
	}

	tryPlugin := hooks.openRecorder != nil && (!loopback || hooks.pluginLoopback)
	var pluginErr error
	if tryPlugin {
		failCh := make(chan error, 1)
		var failOnce sync.Once
		reportFail := func(err error) {
			if err == nil {
				return
			}
			failOnce.Do(func() { failCh <- err })
		}
		opts := audiocapture.Options{
			DeviceID:      deviceID,
			SystemAudio:   loopback,
			Format:        audiocapture.PresetStudio, // 48 kHz stereo, matching mixRate
			FrameDuration: 20 * time.Millisecond,
			// DC / low rumble blocking is for microphones; system music keeps its bass.
			HighPass: !loopback,
			OnSamples: func(samples []float32, info audiocapture.FrameInfo) {
				rate, ch := info.Format.SampleRate, info.Format.Channels
				if rate <= 0 {
					rate = mixRate
				}
				if ch <= 0 {
					ch = 2
				}
				if emit != nil {
					emit(name, samples, rate, ch)
				}
				// samples is reused by audiocapture after this callback returns;
				// both consumers below copy what they need synchronously.
				sink.writeFloat(samples, rate, ch)
			},
			OnError: reportFail,
		}
		if loopback {
			opts.ExcludePIDs = []int{os.Getpid()}
		}

		rec, err := hooks.openRecorder(opts)
		if err == nil && rec == nil {
			err = errors.New("audiocapture returned a nil recorder")
		}
		if err == nil {
			err = rec.Start()
		}
		if err == nil {
			var once sync.Once
			return &audioStream{
				loopback: loopback,
				rate:     mixRate,
				channels: 2,
				name:     name,
				failCh:   failCh,
				stop: func() {
					once.Do(func() {
						_ = rec.Stop()
						_ = rec.Close()
					})
				},
			}, nil
		}
		if rec != nil {
			_ = rec.Stop()
			_ = rec.Close()
		}
		pluginErr = err
	}

	if hooks.legacy != nil {
		st, legacyErr := hooks.legacy(loopback, deviceID, sink, emit)
		if legacyErr == nil {
			return st, nil
		}
		if pluginErr != nil {
			return nil, fmt.Errorf("audio capture failed: %w", errors.Join(pluginErr, legacyErr))
		}
		return nil, legacyErr
	}
	return nil, fmt.Errorf("audio capture failed: %w", pluginErr)
}

// audioDevicesFromPlugin converts audiocapture's device list into Ottr's
// picker model, placing each kind's default device first. hasSystem reports
// whether the plugin can capture system audio natively (Process Tap on macOS
// 14.2+, WASAPI loopback on Windows, PulseAudio monitor on Linux).
func audioDevicesFromPlugin(devices []audiocapture.Device) (speakers, mics []AudioDevice, hasSystem bool) {
	var defSpk, defMic []AudioDevice
	for _, d := range devices {
		switch d.Kind {
		case audiocapture.KindSystem:
			ad := AudioDevice{ID: d.ID, Name: d.Name}
			if d.IsDefault {
				defSpk = append(defSpk, ad)
			} else {
				speakers = append(speakers, ad)
			}
		case audiocapture.KindMicrophone:
			ad := AudioDevice{ID: d.ID, Name: d.Name}
			if d.IsDefault {
				defMic = append(defMic, ad)
			} else {
				mics = append(mics, ad)
			}
		}
	}
	speakers = append(defSpk, speakers...)
	mics = append(defMic, mics...)
	return speakers, mics, len(speakers) > 0
}
