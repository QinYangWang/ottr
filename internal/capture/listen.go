package capture

import "sync"

// ListenSystem streams the system audio of the render device deviceID (the
// default device when it is empty) to the live sink live opens, with nothing
// recorded: the engine of Live Subtitles. The returned stop ends the stream
// and closes the sink, which decodes what it still holds.
func ListenSystem(deviceID string, live LiveStarter) (stop func(), err error) {
	return listenAudio(true, deviceID, live)
}

// ListenMicrophone streams microphone audio to the live sink without recording.
// An empty deviceID selects the default microphone.
func ListenMicrophone(deviceID string, starter LiveStarter) (stop func(), err error) {
	return listenAudio(false, deviceID, starter)
}

func listenAudio(loopback bool, deviceID string, live LiveStarter) (stop func(), err error) {
	feed := newLiveFeed(live)
	as, err := startAudioStream(loopback, deviceID, feed, func(string, []float32, int, int) {})
	if err != nil {
		return nil, err
	}
	stopped := make(chan struct{})
	if as.failCh != nil {
		go func() {
			select {
			case <-as.failCh:
				feed.close()
			case <-stopped:
			}
		}()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stopped)
			as.stop()
			feed.close()
		})
	}, nil
}
