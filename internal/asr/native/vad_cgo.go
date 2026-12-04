//go:build cgo

package native

/*
#include "sherpa_shim.h"
*/
import "C"

import "unsafe"

// VAD is one Silero voice activity detector, which tells speech from the
// music and noise under it. It keeps state across windows: one per stream.
type VAD struct{ h unsafe.Pointer }

// NewVAD loads the Silero model at path. Voice is heard once it has lasted
// minSpeech seconds and lost once silence has lasted minSilence; window is
// the samples one decision takes, at 16 kHz.
func NewVAD(path string, threshold, minSilence, minSpeech float32, window int) (*VAD, error) {
	if !loaded {
		return nil, ErrUnavailable
	}
	var h unsafe.Pointer
	withCString(path, func(p *C.char) {
		h = unsafe.Pointer(C.sherpa_vad_create(p, C.float(threshold), C.float(minSilence), C.float(minSpeech), C.int32_t(window), 1))
	})
	if h == nil {
		return nil, ErrNoRecognizer
	}
	return &VAD{h: h}, nil
}

// Accept takes mono 16 kHz samples.
func (v *VAD) Accept(samples []float32) {
	if v == nil || v.h == nil || len(samples) == 0 {
		return
	}
	C.sherpa_vad_accept(v.h, (*C.float)(unsafe.Pointer(&samples[0])), C.int32_t(len(samples)))
}

// Speech reports whether voice is heard at the end of what was accepted.
func (v *VAD) Speech() bool { return v != nil && v.h != nil && C.sherpa_vad_detected(v.h) != 0 }

func (v *VAD) Destroy() {
	if v != nil && v.h != nil {
		C.sherpa_vad_destroy(v.h)
		v.h = nil
	}
}
