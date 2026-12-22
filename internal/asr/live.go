package asr

import (
	"encoding/binary"
	"io"
	"math"
	"strings"

	"github.com/egoist/mygo"
)

// LiveEvent carries live captions from the active recording to open pages.
var LiveEvent = mygo.NewEvent[LiveSubtitle]("asr:live")

// BroadcastLive sends a live subtitle to the pages of the app.
func BroadcastLive(sub LiveSubtitle) { LiveEvent.Broadcast(sub) }

const (
	// liveQueueAudio caps how much unconsumed audio is queued for the streaming
	// child before dropping buffers so the capture thread never blocks.
	liveQueueAudio = 20 * 1000 // ms
	liveWarnAudio  = 250       // ms dropped before warning the user
)

// StartLive opens a dedicated spawn-and-kill `crispasr --stream --stream-json`
// subprocess for live subtitles. Audio written to the returned WriteCloser
// (interleaved f32le PCM at rate/channels) is resampled to 16 kHz mono s16le
// and piped to stdin; JSON-Lines partial/final events are forwarded to emit.
// Closing the sink flushes stdin and terminates the child immediately.
func (s *Service) StartLive(rate, channels int, emit func(LiveSubtitle)) (io.WriteCloser, error) {
	return s.StartLiveWithLanguage(rate, channels, "", emit)
}

// StartLiveWithLanguage sets the language for this live session only.
// A blank language uses the saved default; "auto" requests detection.
func (s *Service) StartLiveWithLanguage(rate, channels int, language string, emit func(LiveSubtitle)) (io.WriteCloser, error) {
	crispPath, err := s.readyCrispASR()
	if err != nil {
		return nil, err
	}
	mdl, err := s.models.FindLiveASRModel()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(language) == "" {
		language = s.defaultLanguage()
	}
	return startCrispASRStream(crispPath, s.VADModel(), *mdl, language, rate, channels, s.GetTuning(), emit, s.trackPID)
}

// f32le decodes interleaved little-endian float samples.
func f32le(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}
