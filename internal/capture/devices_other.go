//go:build !windows && !(darwin && cgo)

package capture

import (
	"fmt"

	"github.com/egoist/mygo/plugins/audiocapture"
)

func audioDevices() (speakers, microphones []AudioDevice, err error) {
	devices, err := audiocapture.Devices()
	if err != nil {
		return nil, nil, fmt.Errorf("enumerate audio devices: %w", err)
	}
	speakers, microphones, _ = audioDevicesFromPlugin(devices)
	return speakers, microphones, nil
}
