//go:build !cgo

package main

import "log"

// startLive reports that this build has no recognizer: the ASR wrapper is cgo.
func startLive(string, string) (func(frames []float32), func()) {
	log.Fatal("perfprobe: -live needs a cgo build (CGO_ENABLED=1)")
	return nil, nil
}
