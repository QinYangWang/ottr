//go:build cgo

package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"math"

	"ottr/internal/asr"
	"ottr/internal/models"
)

// startLive opens what a recording with live subtitles opens: the ASR model
// loaded and a recognizer streaming. It returns a feeder and a closer.
func startLive(modelDir, binDir string) (func(frames []float32), func()) {
	svc := asr.NewService(nil, models.NewManager(modelDir, binDir), nil)
	sink, err := svc.StartLive(48000, 2, func(asr.LiveSubtitle) {})
	if err != nil {
		log.Fatalf("perfprobe: the live recognizer could not start: %v", err)
	}
	fmt.Printf("  live recognizer opened on %s\n", modelDir)
	raw := make([]byte, 0, 8192)
	feed := func(frames []float32) {
		if cap(raw) < len(frames)*4 {
			raw = make([]byte, len(frames)*4)
		}
		raw = raw[:len(frames)*4]
		for i, v := range frames {
			binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(v))
		}
		_, _ = sink.Write(raw)
	}
	return feed, func() { _ = sink.Close() }
}
