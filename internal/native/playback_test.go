package native

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"ottr/internal/media"
)

// drawUntil draws frames until cond holds, or fails the test.
func drawUntil(t *testing.T, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s never happened", what)
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
}

// recordClip writes a short H.264/AAC clip with Ottr's own encoder and muxer,
// so that a test needs neither FFmpeg nor a repository fixture.
func recordClip(t *testing.T, width, height, fps, frames int) (string, media.Info) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mp4")
	w, err := media.NewWriter(path, media.WriterConfig{
		Width: width, Height: height, FPS: fps, Bitrate: 1000000,
		Audio: true, AudioBitrate: 128000,
	})
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, width*height*4)
	pcm := make([]float32, 960*2)
	for i := 0; i < frames; i++ {
		for p := 0; p < len(bgra); p += 4 {
			bgra[p+0] = byte((p / 4 % width) * 255 / width)
			bgra[p+1] = byte((p / 4 / width) * 255 / height)
			bgra[p+2] = byte(i * 8)
			bgra[p+3] = 255
		}
		if err := w.WriteVideo(bgra, time.Duration(i)*time.Second/time.Duration(fps), time.Second/time.Duration(fps)); err != nil {
			t.Fatal(err)
		}
		for j := range pcm {
			pcm[j] = 0
		}
		if err := w.WritePCM(pcm, time.Duration(i)*20*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	return path, info
}

// A picture plays through the system's media framework: opening the media
// hands back a ready player with the sound inside it, and playing moves the
// position on. Neither FFmpeg nor any other program runs for it: the file was
// written by this build's encoder and muxer.
func TestPlaybackOpensInTheSystemEngine(t *testing.T) {
	path, clip := recordClip(t, 320, 240, 30, 30)
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`UPDATE media SET path = ?, duration_ms = ?, width = ?, height = ? WHERE id = ?`,
		path, clip.DurationMs, clip.Width, clip.Height, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	m, ok := a.byID(id)
	if !ok {
		t.Fatal("the media is gone from the list")
	}
	a.muted = true
	tt := ui.NewTester(a.view, 1100, 720)
	defer a.closePlayback()

	a.openDetail(id)
	tt.Frame()
	a.openPlayback(m)
	drawUntil(t, tt, "a ready player", func() bool {
		return a.playback.err != "" || a.playback.video != nil && a.playback.video.Ready()
	})
	if a.playback.err != "" {
		t.Skip("the system cannot play it here:", a.playback.err)
	}
	if a.playback.audio != nil {
		t.Fatal("video opened a second, FFmpeg audio player: the engine plays its sound")
	}
	if !a.playbackPlaying() {
		t.Fatal("the player did not start playing")
	}
	drawUntil(t, tt, "the position to move", func() bool { return a.playbackPosition(m) > 0 })
}

// writeWAV writes a short mono WAV, for an import that decodes in Go.
func writeWAV(t *testing.T, rate int, d time.Duration) string {
	t.Helper()
	frames := int(d.Seconds() * float64(rate))
	pcm := make([]byte, frames*2)
	for i := 0; i < frames; i++ {
		sample := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/float64(rate)))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(sample))
	}
	var buf bytes.Buffer
	put := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	buf.WriteString("RIFF")
	put(uint32(36 + len(pcm)))
	buf.WriteString("WAVEfmt ")
	put(uint32(16))
	put(uint16(1)) // PCM
	put(uint16(1)) // mono
	put(uint32(rate))
	put(uint32(rate * 2)) // bytes per second
	put(uint16(2))        // bytes per frame
	put(uint16(16))       // bits per sample
	buf.WriteString("data")
	put(uint32(len(pcm)))
	buf.Write(pcm)
	path := filepath.Join(t.TempDir(), "voice.wav")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// An audio-only import plays from the Go decoders: no FFmpeg process, and no
// video engine is opened for a file with no picture.
func TestAudioOnlyImportPlaysInGo(t *testing.T) {
	wav := writeWAV(t, 8000, 500*time.Millisecond)
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`UPDATE media SET path = ?, duration_ms = 500, has_video = 0, has_audio = 1 WHERE id = ?`,
		wav, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	m, ok := a.byID(id)
	if !ok {
		t.Fatal("the media is gone from the list")
	}
	a.muted = true
	defer audio.SetVolume(1)
	tt := ui.NewTester(a.view, 1100, 720)
	defer a.closePlayback()

	a.openDetail(id)
	tt.Frame()
	a.openPlayback(m)
	drawUntil(t, tt, "an audio player", func() bool {
		return a.playback.err != "" || a.playback.audio != nil
	})
	if a.playback.err != "" {
		t.Fatalf("an audio import did not play: %s", a.playback.err)
	}
	if a.playback.video != nil {
		t.Fatal("an audio file opened the video engine")
	}
	drawUntil(t, tt, "the position to move", func() bool { return a.playbackPosition(m) > 0 })
}

// A file whose picture is one long sample — what a still screen records — still
// opens and reports its length: the player accepts durations that are not one
// frame, which is what the frame pump now writes.
func TestLongSingleSamplePlays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "still.mp4")
	w, err := media.NewWriter(path, media.WriterConfig{Width: 320, Height: 240, FPS: 30, Bitrate: 800000})
	if err != nil {
		t.Skip("no encoder on this system:", err)
	}
	bgra := make([]byte, 320*240*4)
	for i := range bgra {
		bgra[i] = 120
	}
	if err := w.WriteVideo(bgra, 0, 2*time.Second); err != nil { // one picture, two seconds
		t.Fatal(err)
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if info.DurationMs < 1900 {
		t.Fatalf("a two-second picture wrote %d ms", info.DurationMs)
	}
	p, err := video.Open(path)
	if err != nil {
		t.Fatalf("the player refused a long sample: %v", err)
	}
	t.Cleanup(p.Close)
	p.SetMuted(true)
	tt := ui.NewTester(rooted(func() { ui.Video(p).Style(s.Width(320), s.Height(240)) }), 320, 240)
	drawUntil(t, tt, "the picture", func() bool { return p.Ready() || p.Err() != nil })
	if err := p.Err(); err != nil {
		t.Fatalf("the player failed on a long sample: %v", err)
	}
	if got := p.Duration(); got < 1900*time.Millisecond {
		t.Fatalf("the player says the file is %v, the writer said %d ms", got, info.DurationMs)
	}
}

// An audio-only file whose sound the Go decoders refuse (HE-AAC) plays in the
// system's engine instead of failing. No encoder here writes HE-AAC, so the
// file is the tester's: OTTR_TEST_HEAAC_AUDIO=<an .m4a with HE-AAC sound>.
func TestHEAACAudioPlaysInTheSystemEngine(t *testing.T) {
	path := os.Getenv("OTTR_TEST_HEAAC_AUDIO")
	if path == "" {
		t.Skip("set OTTR_TEST_HEAAC_AUDIO to an .m4a with HE-AAC sound")
	}
	a, id, db := newTestAppDB(t)
	if _, err := db.Exec(`UPDATE media SET path = ?, duration_ms = 10000, has_video = 0, has_audio = 1 WHERE id = ?`,
		path, id); err != nil {
		t.Fatal(err)
	}
	a.reload()
	m, _ := a.byID(id)
	a.muted = true
	tt := ui.NewTester(a.view, 1100, 720)
	defer a.closePlayback()
	a.openDetail(id)
	tt.Frame()
	a.openPlayback(m)
	drawUntil(t, tt, "a player", func() bool {
		return a.playback.err != "" || a.playback.video != nil && a.playback.video.Playing()
	})
	if a.playback.err != "" {
		t.Fatalf("HE-AAC did not play: %s", a.playback.err)
	}
	drawUntil(t, tt, "the position to move", func() bool { return a.playbackPosition(m) > 0 })
}
