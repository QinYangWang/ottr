//go:build (!windows && !darwin) || !cgo

package capture

import (
	"context"
	"fmt"
	"runtime"
)

// newBackend is the platform's capture backend. Windows uses WGC and macOS
// uses ScreenCaptureKit.
func newBackend() Backend { return unsupportedBackend{} }

type unsupportedBackend struct{}

func (unsupportedBackend) Sources(context.Context) ([]Source, error) {
	return nil, fmt.Errorf("%w: %s", ErrUnsupported, runtime.GOOS)
}

func (unsupportedBackend) Open(context.Context, StreamConfig) (Stream, error) {
	return nil, fmt.Errorf("%w: %s", ErrUnsupported, runtime.GOOS)
}

func (unsupportedBackend) Close() error { return nil }
