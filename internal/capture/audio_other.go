//go:build !windows && !(darwin && cgo)

package capture

import "errors"

type audioStream struct {
	loopback bool
	rate     int
	channels int
	name     string
	stop     func()
}

func startAudioStream(loopback bool, deviceID string, sink *liveFeed,
	emit func(name string, pcm []float32, rate, channels int)) (*audioStream, error) {
	return nil, errors.New("audio capture is not implemented on this platform yet (Phase 6)")
}
