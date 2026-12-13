//go:build !(darwin && cgo) && !windows

package capture

import (
	"context"
	"errors"
)

func ListOutputDevices() []OutputDevice { return nil }

func PlayWAVToDevice(ctx context.Context, _ []byte, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("targeted audio output is not available in this build")
}
