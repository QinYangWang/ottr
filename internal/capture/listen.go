package capture

// ListenSystem streams the system audio of the render device deviceID (the
// default device when it is empty) to the live sink live opens, with nothing
// recorded: the engine of Live Subtitles. The returned stop ends the stream
// and closes the sink, which decodes what it still holds.
func ListenSystem(deviceID string, live LiveStarter) (stop func(), err error) {
	feed := newLiveFeed(live)
	as, err := startAudioStream(true, deviceID, feed, func(string, []float32, int, int) {})
	if err != nil {
		return nil, err
	}
	return func() {
		as.stop()
		feed.close()
	}, nil
}
