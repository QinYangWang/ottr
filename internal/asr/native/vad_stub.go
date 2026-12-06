//go:build !cgo

package native

type VAD struct{}

func NewVAD(string, float32, float32, float32, int) (*VAD, error) { return nil, ErrUnavailable }

func (v *VAD) Accept([]float32) {}
func (v *VAD) Speech() bool     { return false }
func (v *VAD) Destroy()         {}
