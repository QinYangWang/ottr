package media

import (
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

func TestMP4FlushesAACWithoutVideoKeyframes(t *testing.T) {
	sps, pps := paramSets(t)
	path := filepath.Join(t.TempDir(), "sparse.mp4")
	w, err := NewMP4(path, Config{SPS: sps, PPS: pps, Audio: true})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Abort()
	if err := w.Video([]byte{0, 0, 0, 1, 0x65}, time.Second, true); err != nil {
		t.Fatal(err)
	}
	const packets = 3*maxFragmentAudioSamples + 7
	const frame = time.Second * 1024 / audioTimescale
	for i := range packets {
		if i == maxFragmentAudioSamples {
			if err := w.Video([]byte{0, 0, 0, 1, 0x41}, time.Second, false); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Audio(binary.BigEndian.AppendUint32(nil, uint32(i)), frame); err != nil {
			t.Fatal(err)
		}
		if n := len(w.audio); n >= maxFragmentAudioSamples {
			t.Fatalf("packet %d: %d AAC packets still buffered", i, n)
		}
	}
	if got := len(fragmentsOf(decode(t, path))); got != 3 {
		t.Fatalf("%d complete fragments before Close, want 3", got)
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if want := (packets*1024*1000 + audioTimescale/2) / audioTimescale; info.DurationMs != int64(want) {
		t.Fatalf("duration = %d ms, want %d ms", info.DurationMs, want)
	}
	f := decode(t, path)
	audio, _ := f.Init.Moov.Mvex.GetTrex(w.audioID)
	video, _ := f.Init.Moov.Mvex.GetTrex(w.videoID)
	var count, pictures int
	for i, frag := range fragmentsOf(f) {
		if frag.Moof.Mfhd.SequenceNumber != uint32(i) {
			t.Fatalf("fragment %d has sequence number %d", i, frag.Moof.Mfhd.SequenceNumber)
		}
		samples, err := frag.GetFullSamples(audio)
		if err != nil {
			t.Fatal(err)
		}
		for _, sample := range samples {
			if sample.DecodeTime != uint64(count)*1024 || sample.Dur != 1024 ||
				len(sample.Data) != 4 || binary.BigEndian.Uint32(sample.Data) != uint32(count) {
				t.Fatalf("AAC packet %d: %+v", count, sample)
			}
			count++
		}
		samples, err = frag.GetFullSamples(video)
		if err != nil {
			t.Fatal(err)
		}
		for _, sample := range samples {
			if sample.DecodeTime != uint64(pictures)*videoTimescale || sample.IsSync() != (pictures == 0) {
				t.Fatalf("video sample %d: %+v", pictures, sample)
			}
			pictures++
		}
	}
	if count != packets || pictures != 2 {
		t.Fatalf("decoded %d AAC packets and %d pictures, want %d and 2", count, pictures, packets)
	}
}

func TestMP4AACThresholdReturnsWriteError(t *testing.T) {
	sps, pps := paramSets(t)
	w, err := NewMP4(filepath.Join(t.TempDir(), "unwritable.mp4"), Config{SPS: sps, PPS: pps, Audio: true})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Abort()
	if err := w.file.Close(); err != nil {
		t.Fatal(err)
	}
	for range maxFragmentAudioSamples - 1 {
		if err := w.Audio([]byte{1}, time.Second*1024/audioTimescale); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Audio([]byte{1}, time.Second*1024/audioTimescale); err == nil {
		t.Fatal("threshold flush did not report a write error")
	}
}

// avcSPS is a 1280x720 H.264 sequence parameter set, as an encoder hands one
// over; the muxer takes the picture size from it.
const (
	avcSPS = "67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380"
	avcPPS = "68b5df20"
)

func paramSets(t *testing.T) ([][]byte, [][]byte) {
	t.Helper()
	sps, err := hex.DecodeString(avcSPS)
	if err != nil {
		t.Fatal(err)
	}
	pps, err := hex.DecodeString(avcPPS)
	if err != nil {
		t.Fatal(err)
	}
	return [][]byte{sps}, [][]byte{pps}
}

func decode(t *testing.T, path string) *mp4.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	f, err := mp4.DecodeFile(file)
	if err != nil {
		t.Fatalf("the file does not parse: %v", err)
	}
	return f
}

// A file keeps a fragment per keyframe group, every group's first picture a
// sync sample, and its real length in the header a system player reads.
func TestMP4FragmentsAndDuration(t *testing.T) {
	sps, pps := paramSets(t)
	path := filepath.Join(t.TempDir(), "clip.mp4")
	w, err := NewMP4(path, Config{SPS: sps, PPS: pps, Audio: true})
	if err != nil {
		t.Fatal(err)
	}
	frame := time.Second / 30
	audioFrame := time.Second * 1024 / 48000 // one AAC frame at 48 kHz
	for i := 0; i < 30; i++ {
		if err := w.Video([]byte{0, 0, 0, 1, byte(i)}, frame, i%10 == 0); err != nil {
			t.Fatal(err)
		}
		if err := w.Audio([]byte{1, 2, 3, 4}, audioFrame); err != nil {
			t.Fatal(err)
		}
	}
	info, err := w.Close()
	if err != nil {
		t.Fatal(err)
	}

	if info.Width != 1280 || info.Height != 720 {
		t.Fatalf("info size = %dx%d, want the SPS's 1280x720", info.Width, info.Height)
	}
	if !info.HasVideo || !info.HasAudio {
		t.Fatalf("info tracks = video %v audio %v", info.HasVideo, info.HasAudio)
	}
	want := int64(1000 * 30 * frame.Seconds())
	if info.DurationMs < want-40 || info.DurationMs > want+40 {
		t.Fatalf("info duration = %dms, want about %dms", info.DurationMs, want)
	}
	if info.Size <= 0 {
		t.Fatalf("info = %+v", info)
	}

	f := decode(t, path)
	if f.Init == nil {
		t.Fatal("the file has no init segment")
	}
	segments := fragmentsOf(f)
	if len(segments) != 3 {
		t.Fatalf("fragments = %d, want one per keyframe group of 10", len(segments))
	}
	// The duration is what a system player reads: zero without this patch.
	scale := int64(f.Init.Moov.Mvhd.Timescale)
	if got := int64(f.Init.Moov.Mvhd.Duration) * 1000 / scale; got != info.DurationMs {
		t.Fatalf("mvhd duration = %dms, want the info it reported, %dms", got, info.DurationMs)
	}
	for i, segment := range segments {
		if got := segment.Moof.Mfhd.SequenceNumber; got != uint32(i) {
			t.Fatalf("fragment %d has sequence number %d", i, got)
		}
		video := segment.Moof.Trafs[0].Trun
		if got := int(video.SampleCount()); got != 10 {
			t.Fatalf("fragment %d holds %d pictures, want 10", i, got)
		}
		if err != nil {
			t.Fatal(err)
		}
		if !video.GetSamples()[0].IsSync() {
			t.Fatalf("fragment %d does not start on a sync sample", i)
		}
		if base := segment.Moof.Trafs[0].Tfdt.BaseMediaDecodeTime(); base != uint64(i)*10*3000 {
			t.Fatalf("fragment %d starts at %d, want %d", i, base, uint64(i)*10*3000)
		}
	}
}

// A file whose process died keeps every fragment it finished: that is the
// reason to write fragments at all.
func TestMP4CutShortKeepsCompleteFragments(t *testing.T) {
	sps, pps := paramSets(t)
	path := filepath.Join(t.TempDir(), "cut.mp4")
	w, err := NewMP4(path, Config{SPS: sps, PPS: pps})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Abort()
	frame := time.Second / 30
	for i := 0; i < 25; i++ { // three keyframes: two fragments finished
		if err := w.Video([]byte{0, 0, 0, 1, byte(i)}, frame, i%10 == 0); err != nil {
			t.Fatal(err)
		}
	}
	f := decode(t, path)
	segments := fragmentsOf(f)
	if len(segments) != 2 {
		t.Fatalf("a cut file kept %d fragments, want the 2 that finished", len(segments))
	}
	if f.Init.Moov.Mvhd.Duration != 0 {
		t.Fatalf("a cut file reports %d as its duration; only Close can know it",
			f.Init.Moov.Mvhd.Duration)
	}
	var pictures int
	for _, segment := range segments {
		pictures += int(segment.Moof.Trafs[0].Trun.SampleCount())
	}
	if pictures != 20 {
		t.Fatalf("the fragments hold %d pictures, want 20", pictures)
	}
}

// fragmentsOf lists the fragments of a file in write order: mp4ff groups them
// into DASH-style segments, and this file has no segment boundaries.
func fragmentsOf(f *mp4.File) []*mp4.Fragment {
	var fragments []*mp4.Fragment
	for _, segment := range f.Segments {
		fragments = append(fragments, segment.Fragments...)
	}
	return fragments
}

// A recording writes pictures from the capture thread and sound from the
// audio mixer's at the same time; the muxer takes both (run with -race).
func TestMP4ConcurrentVideoAndAudio(t *testing.T) {
	sps, pps := paramSets(t)
	path := filepath.Join(t.TempDir(), "both.mp4")
	w, err := NewMP4(path, Config{SPS: sps, PPS: pps, Audio: true})
	if err != nil {
		t.Fatal(err)
	}
	frame, audioFrame := time.Second/30, time.Second*1024/48000
	if err := w.Video([]byte{0, 0, 0, 1, 0}, frame, true); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 200; i++ {
			if err := w.Audio([]byte{1, 2, 3, 4}, audioFrame); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for i := 1; i < 60; i++ {
		if err := w.Video([]byte{0, 0, 0, 1, byte(i)}, frame, i%10 == 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := w.Close(); err != nil {
		t.Fatal(err)
	}
}
