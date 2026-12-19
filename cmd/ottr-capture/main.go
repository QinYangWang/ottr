// Command ottr-capture records a desktop window or display directly to MP4
// using Ottr's own capture backend (ScreenCaptureKit / Windows Graphics
// Capture) and in-process H.264/MP4 writer (zero external ffmpeg dependency).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ottr/internal/capture"
)

func main() {
	var (
		listOnly    = flag.Bool("list", false, "list available capture sources as JSON and exit")
		outPath     = flag.String("out", "", "output MP4 file path")
		windowMatch = flag.String("window", "", "substring matching the target window title/detail (e.g. Ottr)")
		sourceID    = flag.String("source-id", "", "exact platform source ID to record")
		display     = flag.Bool("display", false, "capture the primary display instead of a single window")
		fps         = flag.Int("fps", 30, "target frames per second")
		cursor      = flag.Bool("cursor", true, "include mouse cursor in captured frames")
		waitTimeout = flag.Duration("wait-timeout", 15*time.Second, "max time to wait for the target window to appear")
		maxDuration = flag.Duration("max-duration", 10*time.Minute, "safety cap on total recording duration")
		stopFile    = flag.String("stop-file", "", "when this file appears, flush and finalize the MP4 cleanly")
		readyFile   = flag.String("ready-file", "", "written with JSON metadata once the first frame is captured")
		summaryFile = flag.String("summary-json", "", "optional path to write the final recording summary JSON")
	)
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	backend := capture.NewBackend()
	defer backend.Close()

	if *listOnly {
		sources, err := backend.Sources(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ottr-capture: %v\n", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sources)
		return
	}

	opts := Options{
		OutPath:     *outPath,
		WindowMatch: *windowMatch,
		SourceID:    *sourceID,
		Display:     *display,
		FPS:         *fps,
		Cursor:      *cursor,
		WaitTimeout: *waitTimeout,
		MaxDuration: *maxDuration,
		StopFile:    *stopFile,
		ReadyFile:   *readyFile,
	}

	summary, err := Record(ctx, backend, nil, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ottr-capture: %v\n", err)
		os.Exit(1)
	}

	data, _ := json.MarshalIndent(summary, "", "  ")
	if *summaryFile != "" {
		_ = os.WriteFile(*summaryFile, data, 0o644)
	}
	fmt.Println(string(data))
}
