package asr

import (
	"bufio"
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"ottr/internal/asr/native"
)

func writeRawFloat32(t *testing.T, path string, samples []float32) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	bw := bufio.NewWriterSize(f, 64*1024)
	var b [4]byte
	for _, s := range samples {
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(s))
		if _, err := bw.Write(b[:]); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := bw.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
}

func TestPCMFileRoundTripAndSpeakerCollect(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.f32")

	// 40 seconds of deterministic 16 kHz samples.
	const total = 16000 * 40
	want := make([]float32, total)
	for i := range want {
		want[i] = float32(i%997) / 997.0
	}
	writeRawFloat32(t, path, want)

	// 1. readPCMFloat32File matches exactly.
	loaded, err := readPCMFloat32File(path)
	if err != nil {
		t.Fatalf("readPCMFloat32File: %v", err)
	}
	if len(loaded) != len(want) {
		t.Fatalf("read len = %d, want %d", len(loaded), len(want))
	}
	for i := range want {
		if loaded[i] != want[i] {
			t.Fatalf("read mismatch at %d: got %v, want %v", i, loaded[i], want[i])
		}
	}

	// 2. streamPCMFloat32File streams every sample in order.
	var streamed []float32
	if err := streamPCMFloat32File(context.Background(), path, func(chunk []float32) error {
		streamed = append(streamed, chunk...)
		return nil
	}); err != nil {
		t.Fatalf("streamPCMFloat32File: %v", err)
	}
	if len(streamed) != len(want) {
		t.Fatalf("streamed len = %d, want %d", len(streamed), len(want))
	}
	for i := range want {
		if streamed[i] != want[i] {
			t.Fatalf("stream mismatch at %d: got %v, want %v", i, streamed[i], want[i])
		}
	}

	// 3. collectSpeakerAudioFromFile matches collectSpeakerAudio bit-for-bit,
	// including the 20 s cap and longest-turn preference.
	ranges := []native.SpeakerSegment{
		{StartMs: 0, EndMs: 5000, Speaker: 1},
		{StartMs: 6000, EndMs: 14000, Speaker: 0},
		{StartMs: 15000, EndMs: 32000, Speaker: 1},
		{StartMs: 33000, EndMs: 39000, Speaker: 1},
	}
	wantAudio := collectSpeakerAudio(want, ranges, 1)
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	gotAudio, err := collectSpeakerAudioFromFile(f, int64(len(want)), ranges, 1)
	if err != nil {
		t.Fatalf("collectSpeakerAudioFromFile: %v", err)
	}
	if len(gotAudio) != len(wantAudio) || len(gotAudio) != maxSpeakerEmbedSamples {
		t.Fatalf("speaker audio len = %d, want %d", len(gotAudio), maxSpeakerEmbedSamples)
	}
	for i := range wantAudio {
		if gotAudio[i] != wantAudio[i] {
			t.Fatalf("speaker audio mismatch at %d: got %v, want %v", i, gotAudio[i], wantAudio[i])
		}
	}
}

// TestPCMFile52MinStreamingFootprint verifies that streaming and extracting
// speaker audio from a 52-minute (200 MB) PCM file keeps Go heap O(1) (< 16 MB)
// instead of retaining the full 200 MB float32 slice in the main process.
func TestPCMFile52MinStreamingFootprint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "52min.f32")

	// 52 minutes at 16 kHz = 49,920,000 samples (~199.7 MB on disk).
	const totalSamples = 52 * 60 * 16000
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	block := make([]byte, 64*1024)
	remaining := int64(totalSamples) * 4
	for remaining > 0 {
		n := min(remaining, int64(len(block)))
		if _, err := f.Write(block[:n]); err != nil {
			f.Close()
			t.Fatalf("write: %v", err)
		}
		remaining -= n
	}
	f.Close()

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	var seen int64
	if err := streamPCMFloat32File(context.Background(), path, func(chunk []float32) error {
		seen += int64(len(chunk))
		return nil
	}); err != nil {
		t.Fatalf("stream: %v", err)
	}
	if seen != totalSamples {
		t.Fatalf("streamed %d samples, want %d", seen, totalSamples)
	}

	rf, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer rf.Close()
	ranges := []native.SpeakerSegment{
		{StartMs: 10000, EndMs: 40000, Speaker: 0},
		{StartMs: 1500000, EndMs: 1530000, Speaker: 1},
	}
	for sp := 0; sp < 2; sp++ {
		audio, err := collectSpeakerAudioFromFile(rf, totalSamples, ranges, sp)
		if err != nil {
			t.Fatalf("collect speaker %d: %v", sp, err)
		}
		if len(audio) != maxSpeakerEmbedSamples {
			t.Fatalf("speaker %d len = %d, want %d", sp, len(audio), maxSpeakerEmbedSamples)
		}
	}

	runtime.GC()
	runtime.ReadMemStats(&after)
	liveDeltaMB := float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)) / (1024 * 1024)
	t.Logf("52-min (199.7 MB) PCM stream + 2-speaker collect: HeapAlloc before=%.2f MB after=%.2f MB delta=%.2f MB",
		float64(before.HeapAlloc)/(1024*1024), float64(after.HeapAlloc)/(1024*1024), liveDeltaMB)
	if after.HeapAlloc > 16<<20 {
		t.Fatalf("HeapAlloc = %.2f MB after 52-min PCM stream, want < 16 MB", float64(after.HeapAlloc)/(1024*1024))
	}
}
