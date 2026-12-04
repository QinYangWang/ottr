// Command perfprobe measures what Ottr's recording and transcription paths cost
// the machine, one phase at a time, and says how much of that the Go runtime can
// see.
//
// It exists because a task manager shows one number, and that number has several
// sources: the Go heap, onnxruntime's arenas, Media Foundation's encoder, and
// the live recognizer's model. Guessing which one is large wastes an afternoon;
// this separates them.
//
//	go run ./cmd/perfprobe -seconds 60 -w 1920 -h 1080
//	go run ./cmd/perfprobe -seconds 120 -w 3840 -h 2160 -live -heap heap.pprof
//
// It never touches the screen or a capture device: pictures come from a
// generated buffer, so a measurement runs while the machine is in use. Build it
// with cgo for the encoder and the live recognizer; without cgo the picture
// phase reports that there is no encoder.
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"

	"ottr/internal/asr"
	"ottr/internal/media"
	"ottr/internal/sysres"
)

func main() {
	if asr.MaybeRunWorker() {
		return
	}
	seconds := flag.Int("seconds", 30, "how long the recording phase runs")
	width := flag.Int("w", 1920, "canvas width")
	height := flag.Int("h", 1080, "canvas height")
	fps := flag.Int("fps", 30, "frames a second")
	bitrate := flag.Int("bitrate", 0, "picture bits a second (0 picks one from the size)")
	audio := flag.Bool("audio", true, "encode a 48 kHz stereo track too")
	live := flag.Bool("live", false, "load the ASR model and run live recognition, as recording with live subtitles does")
	modelDir := flag.String("model", "", "the ASR model directory for -live (default: the app's models folder)")
	binDir := flag.String("bin", "", "the sherpa-onnx library directory for -live (default: resources/<os>-<arch>/bin)")
	heapFile := flag.String("heap", "", "write a Go heap profile here at the end")
	out := flag.String("out", "", "write the recording here and keep it (default: a temporary file, removed)")
	pace := flag.Bool("pace", true, "write in real time, as a recording does")
	silence := flag.Bool("silence", false, "feed silence instead of a tone, to see what a quiet recording costs")
	flag.Parse()

	if *modelDir == "" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			*modelDir = filepath.Join(appData, "Ottr", "models")
		}
	}
	if *binDir == "" {
		// What `go run` and a packaged build both put the library in.
		candidate := filepath.Join("resources", runtime.GOOS+"-"+runtime.GOARCH, "bin")
		if _, err := os.Stat(candidate); err == nil {
			*binDir = candidate
		}
	}
	path := *out
	if path == "" {
		path = filepath.Join(os.TempDir(), fmt.Sprintf("perfprobe-%d.mp4", os.Getpid()))
		defer os.Remove(path)
	}
	if *bitrate == 0 {
		*bitrate = max(2_000_000, *width**height**fps/10)
	}

	if width, height := desktop(); width > 0 {
		fmt.Printf("desktop: %dx%d as one canvas — a full-screen recording uses that, so pass it with -w/-h\n", width, height)
	}
	probe := newProbe()
	probe.print("idle")

	// A recording with live subtitles loads the model when the first sound
	// arrives, so this phase is where a model's memory becomes visible.
	var feedLive func([]float32)
	var closeLive func()
	if *live {
		feedLive, closeLive = startLive(*modelDir, *binDir)
		probe.print("live recognizer open")
	}

	writer, err := media.NewWriter(path, media.WriterConfig{
		Width: *width, Height: *height, FPS: *fps, Bitrate: *bitrate,
		Audio: *audio, AudioBitrate: 160000,
	})
	if err != nil {
		log.Fatalf("perfprobe: %v", err)
	}
	probe.print("writer open")

	bgra := make([]byte, *width**height*4)
	pcm := make([]float32, 960*2)
	frames := *seconds * *fps
	started := time.Now()
	for i := 0; i < frames; i++ {
		for p := 0; p < len(bgra); p += 4 * 4093 {
			bgra[p] = byte(i * 3)
		}
		if *silence {
			for j := range pcm {
				pcm[j] = 0
			}
		} else {
			tone(pcm, float64(i)/float64(*fps))
		}
		pts := time.Duration(i) * time.Second / time.Duration(*fps)
		if err := writer.WriteVideo(bgra, pts, time.Second/time.Duration(*fps)); err != nil {
			log.Fatalf("perfprobe: %v", err)
		}
		if *audio {
			if err := writer.WritePCM(pcm, pts); err != nil {
				log.Fatalf("perfprobe: %v", err)
			}
		}
		if feedLive != nil {
			feedLive(pcm)
		}
		if *pace {
			if wait := time.Until(started.Add(time.Duration(i+1) * time.Second / time.Duration(*fps))); wait > 0 {
				time.Sleep(wait)
			}
		}
		if i%(*fps*5) == 0 {
			probe.print(fmt.Sprintf("recording, %ds", i / *fps))
		}
	}
	elapsed := time.Since(started)
	info, err := writer.Close()
	if err != nil {
		log.Fatalf("perfprobe: %v", err)
	}
	probe.print("recording closed")
	if closeLive != nil {
		closeLive()
	}

	probe.finish("everything closed")
	fmt.Printf("\n%d frames of %dx%d in %v (%.1f a second), %s written, %.1f s of audio\n",
		frames, *width, *height, elapsed.Round(time.Millisecond),
		float64(frames)/elapsed.Seconds(), human(uint64(info.Size)), float64(info.DurationMs)/1000)
	if *heapFile != "" {
		file, err := os.Create(*heapFile)
		if err != nil {
			log.Fatalf("perfprobe: %v", err)
		}
		runtime.GC()
		if err := pprof.WriteHeapProfile(file); err != nil {
			log.Fatalf("perfprobe: %v", err)
		}
		file.Close()
		fmt.Printf("heap profile: %s  (go tool pprof -top %s)\n", *heapFile, *heapFile)
	}
}

// probe reads the process's memory and the Go heap together, so the two halves
// can be told apart: whatever a phase adds to rss but not to go heap is native —
// onnxruntime, Media Foundation, or the encoder.
type probe struct {
	lastRSS uint64
	lastGo  uint64
	lastCPU uint64
	rows    []row
}

type row struct {
	phase string
	rss   uint64
	priv  uint64
	goMem uint64
	peak  uint64
	cpu   uint64
}

func newProbe() *probe { return &probe{} }

func (p *probe) print(phase string) {
	usage := sysres.Process()
	var stats runtime.MemStats
	runtime.GC() // what is still reachable, not what is waiting to be collected
	runtime.ReadMemStats(&stats)
	cpuNow := sysres.CPUTime()
	fmt.Printf("  %-26s rss %9s (+%8s)  private %9s  go heap %9s  cpu %7s (+%7s)\n",
		phase,
		human(usage.RSS), delta(usage.RSS, p.lastRSS),
		human(usage.Private),
		human(stats.HeapAlloc),
		seconds(cpuNow), seconds(cpuNow-p.lastCPU))
	p.rows = append(p.rows, row{phase: phase, rss: usage.RSS, priv: usage.Private,
		goMem: stats.HeapAlloc, peak: usage.PeakRSS, cpu: cpuNow})
	p.lastRSS, p.lastGo, p.lastCPU = usage.RSS, stats.HeapAlloc, cpuNow
}

func (p *probe) finish(phase string) {
	p.print(phase)
	fmt.Printf("\n%-26s %10s %10s %10s %10s\n", "phase", "rss", "private", "go heap", "peak rss")
	for _, r := range p.rows {
		fmt.Printf("%-26s %10s %10s %10s %10s\n", r.phase,
			human(r.rss), human(r.priv), human(r.goMem), human(r.peak))
	}
	// The line that matters: what memory did the recording leave behind, and how
	// much of it can the Go runtime explain.
	first, last := p.rows[0], p.rows[len(p.rows)-1]
	native := int64(last.rss) - int64(last.goMem) - (int64(first.rss) - int64(first.goMem))
	fmt.Printf("\nleft over: rss %s, of which the Go heap explains %s and native memory %s\n",
		human(uint64(max(0, int64(last.rss)-int64(first.rss)))),
		human(uint64(max(0, int64(last.goMem)-int64(first.goMem)))),
		human(uint64(max(0, native))))
}

func delta(now, before uint64) string {
	if now < before {
		return human(before - now)
	}
	return human(now - before)
}

// tone fills interleaved stereo with a quiet 440 Hz tone: the recognizer then
// has something to decode, and its decode path is what costs memory, not the
// model alone.
func tone(dst []float32, at float64) {
	for i := 0; i+1 < len(dst); i += 2 {
		v := float32(0.1 * math.Sin(2*math.Pi*440*(at+float64(i/2)/48000)))
		dst[i], dst[i+1] = v, v
	}
}

func human(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// seconds renders process CPU time, which sysres reports in 100 ns units.
func seconds(ticks uint64) string {
	return fmt.Sprintf("%.2fs", float64(ticks)/1e7)
}
