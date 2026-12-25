//go:build darwin && cgo

package capture

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ScreenCaptureKit -framework AVFoundation -framework CoreAudio -framework CoreMedia -framework Foundation
#include <stdlib.h>
#include "audio_darwin.h"

extern void goDarwinMic(uintptr_t ctx, char *id, char *name, int isDefault);
extern void goDarwinPCM(uintptr_t ctx, float *samples, int frames, int rate, int channels);
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"sync"
	"unsafe"

	"github.com/egoist/mygo/plugins/audiocapture"
)

var darwinProcessTap = sync.OnceValue(func() bool {
	devices, err := audiocapture.Devices()
	if err != nil {
		return false
	}
	_, _, hasSystem := audioDevicesFromPlugin(devices)
	return hasSystem
})

func defaultAudioHooks(bool) audioHooks {
	return audioHooks{
		openRecorder:   openPluginRecorder,
		legacy:         legacyStartAudioStream,
		pluginLoopback: darwinProcessTap(),
	}
}

func audioDevices() (speakers, microphones []AudioDevice, err error) {
	devices, pluginErr := audiocapture.Devices()
	if pluginErr == nil {
		speakers, microphones, _ = audioDevicesFromPlugin(devices)
	}
	if speakers == nil {
		// macOS 13–14.1: ScreenCaptureKit captures system audio natively.
		speakers = []AudioDevice{{
			ID:   "system",
			Name: "System Audio",
		}}
	}
	if len(microphones) > 0 {
		return speakers, microphones, nil
	}

	// Fallback enumeration through AVFoundation if HAL enumeration failed.
	microphones = nil
	handle := cgo.NewHandle(func(d AudioDevice, isDefault bool) {
		if isDefault {
			microphones = append([]AudioDevice{d}, microphones...)
		} else {
			microphones = append(microphones, d)
		}
	})
	defer handle.Delete()
	C.ottr_darwin_list_mics((C.ottr_darwin_mic_cb)(C.goDarwinMic), C.uintptr_t(handle))
	return speakers, microphones, nil
}

type darwinAudioState struct {
	name string
	sink *liveFeed
	emit func(name string, pcm []float32, rate, channels int)
}

func legacyStartAudioStream(loopback bool, deviceID string, sink *liveFeed,
	emit func(name string, pcm []float32, rate, channels int)) (*audioStream, error) {
	name := "system"
	if !loopback {
		name = "mic"
	}
	st := &darwinAudioState{
		name: name,
		sink: sink,
		emit: emit,
	}
	cbHandle := cgo.NewHandle(st)

	var cdev *C.char
	if deviceID != "" {
		cdev = C.CString(deviceID)
		defer C.free(unsafe.Pointer(cdev))
	}
	errBuf := (*C.char)(C.malloc(256))
	defer C.free(unsafe.Pointer(errBuf))

	lb := C.int(0)
	if loopback {
		lb = 1
	}
	native := C.ottr_darwin_audio_open(lb, cdev,
		(C.ottr_darwin_pcm_cb)(C.goDarwinPCM), C.uintptr_t(cbHandle),
		errBuf, 256)
	if native == nil {
		cbHandle.Delete()
		msg := C.GoString(errBuf)
		if msg == "" {
			msg = "audio capture failed to start"
		}
		return nil, errors.New(msg)
	}

	var closeOnce sync.Once
	as := &audioStream{
		loopback: loopback,
		rate:     48000,
		channels: 2,
		name:     name,
		stop: func() {
			closeOnce.Do(func() {
				C.ottr_darwin_audio_close(native)
				cbHandle.Delete()
			})
		},
	}
	return as, nil
}

//export goDarwinMic
func goDarwinMic(ctx C.uintptr_t, id, name *C.char, isDefault C.int) {
	fn, ok := cgo.Handle(ctx).Value().(func(AudioDevice, bool))
	if !ok {
		return
	}
	fn(AudioDevice{
		ID:   C.GoString(id),
		Name: C.GoString(name),
	}, isDefault != 0)
}

//export goDarwinPCM
func goDarwinPCM(ctx C.uintptr_t, samples *C.float, frames, rate, channels C.int) {
	st, ok := cgo.Handle(ctx).Value().(*darwinAudioState)
	if !ok || samples == nil || frames <= 0 || channels <= 0 || rate <= 0 {
		return
	}
	n := int(frames) * int(channels)
	pcm := unsafe.Slice((*float32)(unsafe.Pointer(samples)), n)
	if st.emit != nil {
		st.emit(st.name, pcm, int(rate), int(channels))
	}
	if st.sink != nil {
		st.sink.writeFloat(pcm, int(rate), int(channels))
	}
}
