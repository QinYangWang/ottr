//go:build darwin && cgo

package capture

/*
#cgo LDFLAGS: -framework AudioUnit
#include <stdlib.h>
#include "output_darwin.h"
extern void goDarwinOutput(uintptr_t, char *, char *, int);
*/
import "C"

import (
	"context"
	"fmt"
	"runtime/cgo"
	"time"
	"unsafe"
)

func ListOutputDevices() (outputs []OutputDevice) {
	handle := cgo.NewHandle(&outputs)
	defer handle.Delete()
	C.ottr_list_outputs((C.ottr_output_cb)(C.goDarwinOutput), C.uintptr_t(handle))
	return outputs
}

//export goDarwinOutput
func goDarwinOutput(handle C.uintptr_t, id, name *C.char, isDefault C.int) {
	outputs := cgo.Handle(handle).Value().(*[]OutputDevice)
	*outputs = append(*outputs, OutputDevice{C.GoString(id), C.GoString(name), isDefault != 0})
}

func PlayWAVToDevice(ctx context.Context, wav []byte, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pcm, rate, channels, err := decodeWAVPCM(wav)
	if err != nil {
		return err
	}
	id := C.CString(deviceID)
	defer C.free(unsafe.Pointer(id))
	var device C.AudioDeviceID
	var outRate, outChannels C.UInt32
	if status := C.ottr_output_format(id, &device, &outRate, &outChannels); status != 0 {
		return fmt.Errorf("select CoreAudio output: OSStatus %d", int32(status))
	}
	pcm, err = adaptOutputPCM(pcm, rate, channels, int(outRate), int(outChannels))
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var player *C.ottr_output
	if status := C.ottr_output_start(device, outRate, outChannels, (*C.float)(&pcm[0]), C.size_t(len(pcm)), &player); status != 0 {
		return fmt.Errorf("start CoreAudio output: OSStatus %d", int32(status))
	}
	defer C.ottr_output_close(player)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			if C.ottr_output_finished(player) != 0 {
				return nil
			}
			if C.ottr_output_running(player) == 0 {
				return fmt.Errorf("CoreAudio output stopped before playback completed")
			}
		}
	}
}
