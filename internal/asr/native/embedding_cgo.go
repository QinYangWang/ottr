//go:build cgo

package native

/*
#include "sherpa_shim.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"unsafe"
)

// SpeakerExtractor keeps one loaded speaker embedding model so multiple
// speaker clusters can be embedded without reloading the ONNX session.
type SpeakerExtractor struct{ h unsafe.Pointer }

func NewSpeakerExtractor(model string, threads int) (*SpeakerExtractor, error) {
	if !loaded {
		return nil, ErrUnavailable
	}
	var h unsafe.Pointer
	withCString(model, func(cModel *C.char) {
		h = C.sherpa_speaker_extractor_create(cModel, C.int32_t(threads))
	})
	if h == nil {
		return nil, errors.New("speaker embedding extractor could not be created")
	}
	return &SpeakerExtractor{h: h}, nil
}

func (e *SpeakerExtractor) Compute(samples []float32) ([]float32, error) {
	if e == nil || e.h == nil {
		return nil, ErrUnavailable
	}
	if len(samples) == 0 {
		return nil, errors.New("speaker embedding needs audio")
	}
	var dim C.int32_t
	ptr := C.sherpa_speaker_extractor_compute(e.h, (*C.float)(unsafe.Pointer(&samples[0])), C.int32_t(len(samples)), &dim)
	if ptr == nil || dim <= 0 {
		if ptr != nil {
			C.sherpa_free(unsafe.Pointer(ptr))
		}
		return nil, errors.New("speaker embedding is not ready")
	}
	defer C.sherpa_free(unsafe.Pointer(ptr))
	values := unsafe.Slice(ptr, int(dim))
	result := make([]float32, len(values))
	for i, value := range values {
		result[i] = float32(value)
	}
	return result, nil
}

func (e *SpeakerExtractor) Destroy() {
	if e != nil && e.h != nil {
		C.sherpa_speaker_extractor_destroy(e.h)
		e.h = nil
	}
}

func SpeakerEmbedding(model string, samples []float32, threads int) ([]float32, error) {
	ex, err := NewSpeakerExtractor(model, threads)
	if err != nil {
		return nil, err
	}
	defer ex.Destroy()
	return ex.Compute(samples)
}
