//go:build !cgo

package native

type SpeakerExtractor struct{}

func NewSpeakerExtractor(model string, threads int) (*SpeakerExtractor, error) {
	return nil, ErrUnavailable
}

func (e *SpeakerExtractor) Compute(samples []float32) ([]float32, error) {
	return nil, ErrUnavailable
}

func (e *SpeakerExtractor) Destroy() {}

func SpeakerEmbedding(model string, samples []float32, threads int) ([]float32, error) {
	return nil, ErrUnavailable
}
