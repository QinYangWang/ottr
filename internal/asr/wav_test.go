package asr

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// writeTestWav writes seconds of 16 kHz mono 16-bit silence.
func writeTestWav(t *testing.T, seconds int) string {
	t.Helper()
	pcm := make([]byte, 16000*2*seconds)
	header := make([]byte, 44)
	copy(header[0:], "RIFF")
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], 16000)
	binary.LittleEndian.PutUint32(header[28:], 32000)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[40:], uint32(len(pcm)))
	path := filepath.Join(t.TempDir(), "sound.wav")
	if err := os.WriteFile(path, append(header, pcm...), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// What a WAV costs to read: only the samples, not the file as well. A minute of
// audio is 1.9 MB as a WAV and 3.8 MB as float samples; holding both, as this
// used to, is what made a long recording's transcription look like a leak.
func TestReadWavAllocatesOnlyTheSamples(t *testing.T) {
	const seconds = 60
	path := writeTestWav(t, seconds)

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	samples, rate, err := readWav(path)
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	if rate != 16000 || len(samples) != seconds*16000 {
		t.Fatalf("read %d samples at %d Hz", len(samples), rate)
	}
	allocated := after.TotalAlloc - before.TotalAlloc
	perSecond := allocated / seconds
	// Float samples alone are 4 bytes × 16000 = 64 kB a second. The file's own
	// bytes would add 32 kB more; this catches that coming back.
	if perSecond > 70_000 {
		t.Fatalf("%d bytes a second of audio, want about 64 kB: the WAV is being held too", perSecond)
	}
}
