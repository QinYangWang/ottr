package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"ottr/internal/library"
	"ottr/internal/storage"
)

// testRecorderDir is a recorder over a fake backend and a real database, so that
// a footprint can be measured with no desktop and no device.
func testRecorderDir(t *testing.T, backend Backend) *Recorder {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lib := &library.Service{}
	lib.Open(db)
	return &Recorder{Backend: backend, Dir: t.TempDir(), Lib: lib}
}

// What a recording costs: the bytes the whole path allocates per frame, and what
// stays in the heap once it stopped. A regression here is the difference between
// a recorder that uses a few tens of megabytes and one that makes the machine
// swap.
func TestRecordingFootprint(t *testing.T) {
	if testing.Short() {
		t.Skip("measures a two-second recording")
	}
	for _, c := range []struct {
		name          string
		sourceW, srcH int // what the "screen" is
		canvasW, cH   int // the size the recording starts at; different forces letterboxing
	}{
		{"1080p same size", 1920, 1080, 1920, 1080},
		{"1080p letterboxed", 1920, 1080, 1280, 720},
		{"4K same size", 3840, 2160, 3840, 2160},
	} {
		backend := &fakeBackend{
			sources: []Source{{ID: "screen", Kind: "screen"}},
			frames:  -1, width: c.sourceW, height: c.srcH,
		}
		r := testRecorderDir(t, backend)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		if err := r.Start(Config{SourceID: "screen"}); err != nil {
			t.Skip("no encoder on this system:", err)
		}
		time.Sleep(2 * time.Second)
		got, err := r.Stop()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)

		frames := backend.delivered.Load()
		if frames == 0 {
			t.Fatalf("%s: no frames", c.name)
		}
		perFrame := (after.TotalAlloc - before.TotalAlloc) / uint64(frames)
		t.Logf("%-18s %d frames, %s allocated per frame, %s written, heap %s live",
			c.name, frames, human(perFrame), human(uint64(got.Size)), human(after.HeapAlloc))
	}
}

func human(n uint64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// A still screen becomes a handful of samples, not one a frame: that is what
// makes a screen recording of a document cheap in CPU and in bytes. The file
// still says the length it was up.
func TestStillScreenIsAFewLongSamples(t *testing.T) {
	backend := &fakeBackend{
		sources: []Source{{ID: "screen", Kind: "screen"}},
		frames:  -1, width: 320, height: 240, still: true,
	}
	r := testRecorderDir(t, backend)
	if err := r.Start(Config{SourceID: "screen"}); err != nil {
		t.Skip("no encoder on this system:", err)
	}
	time.Sleep(2 * time.Second)
	got, err := r.Stop()
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(got.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	parsed, err := mp4.DecodeFile(file)
	if err != nil {
		t.Fatal(err)
	}
	samples := 0
	for _, segment := range parsed.Segments {
		for _, fragment := range segment.Fragments {
			samples += int(fragment.Moof.Trafs[0].Trun.SampleCount())
		}
	}
	if samples > 6 {
		t.Fatalf("%d video samples for %d ms of a still screen", samples, got.DurationMs)
	}
	if got.DurationMs < 1500 {
		t.Fatalf("the file says %d ms for two seconds of recording", got.DurationMs)
	}
	// A still screen sends one picture per stream — the recording and the
	// preview — as the capture backend does.
	if got := backend.delivered.Load(); got > 2 {
		t.Fatalf("%d frames were delivered for a still screen", got)
	}
}
