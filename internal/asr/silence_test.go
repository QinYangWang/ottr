package asr

import (
	"math"
	"testing"
)

// A silent block is skipped and a spoken one is not: the threshold sits between
// a quiet room and a voice, and both sides of it are checked.
func TestSilentTellsQuietFromSpeech(t *testing.T) {
	quiet := make([]float32, 16000*4)
	for i := range quiet {
		quiet[i] = float32(0.0005 * math.Sin(float64(i)*0.1)) // room tone with dither
	}
	if !silent(quiet) {
		t.Fatal("a quiet room was treated as speech")
	}
	if !silent(nil) || !silent([]float32{}) {
		t.Fatal("an empty block is not silent")
	}
	speech := make([]float32, 16000*4)
	for i := range speech {
		speech[i] = float32(0.1 * math.Sin(float64(i)*0.3)) // about -20 dBFS
	}
	if silent(speech) {
		t.Fatal("speech was treated as silence")
	}
	// A quarter of a second of speech inside an otherwise quiet block keeps the
	// whole block: that is what a single word in a four-second window looks like,
	// and skipping it would drop the word from the transcript.
	withWord := append([]float32{}, quiet...)
	for i := 0; i < 16000/4; i++ {
		withWord[i] = float32(0.2 * math.Sin(float64(i)*0.3))
	}
	if silent(withWord) {
		t.Fatal("a block holding one word was skipped")
	}
}
