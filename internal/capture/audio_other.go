//go:build !windows && !(darwin && cgo)

package capture

import "errors"

func defaultAudioHooks(bool) audioHooks {
	// audiocapture supports PulseAudio/PipeWire directly on Linux, including
	// when Ottr is built with CGO_ENABLED=0.
	return audioHooks{
		openRecorder:   openPluginRecorder,
		legacy:         legacyStartAudioStream,
		pluginLoopback: true,
	}
}

func legacyStartAudioStream(bool, string, *liveFeed, func(string, []float32, int, int)) (*audioStream, error) {
	return nil, errors.New("no native audio fallback on this platform")
}
