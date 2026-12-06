//go:build windows

package capture

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

// audioStream is one WASAPI capture (system loopback or microphone) handing
// PCM to the recording, in process.
type audioStream struct {
	loopback bool
	rate     int
	channels int
	name     string
	stop     func()
}

const audclntBufferflagsSilent = 0x2

// startAudioStream opens the selected render (loopback) or capture endpoint,
// or the default when deviceID is empty, and starts streaming its mix format
// PCM to emit. The stream is live once nil is returned.
func startAudioStream(loopback bool, deviceID string, sink *liveFeed,
	emit func(name string, pcm []float32, rate, channels int)) (*audioStream, error) {
	name := "system"
	if !loopback {
		name = "mic"
	}
	as := &audioStream{loopback: loopback, name: name}
	ready := make(chan error, 1)
	done := make(chan struct{})
	var once atomic.Bool
	as.stop = func() {
		once.CompareAndSwap(false, true)
		select {
		case <-done:
		default:
			close(done)
		}
	}

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
		defer ole.CoUninitialize()

		var de *wca.IMMDeviceEnumerator
		if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &de); err != nil {
			ready <- fmt.Errorf("device enumerator: %w", err)
			return
		}
		defer de.Release()
		flow := uint32(wca.ERender)
		if !as.loopback {
			flow = wca.ECapture
		}
		mmd, err := openAudioDevice(de, flow, deviceID)
		if err != nil {
			ready <- err
			return
		}
		defer mmd.Release()
		var ac *wca.IAudioClient
		if err := mmd.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &ac); err != nil {
			ready <- fmt.Errorf("activate audio client: %w", err)
			return
		}
		defer ac.Release()
		var wfx *wca.WAVEFORMATEX
		if err := ac.GetMixFormat(&wfx); err != nil {
			ready <- fmt.Errorf("mix format: %w", err)
			return
		}
		var flags uint32
		if as.loopback {
			flags = wca.AUDCLNT_STREAMFLAGS_LOOPBACK
		}
		if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, wca.REFERENCE_TIME(200*time.Millisecond/100), 0, wfx, nil); err != nil {
			ready <- fmt.Errorf("initialize: %w", err)
			return
		}
		var acc *wca.IAudioCaptureClient
		if err := ac.GetService(wca.IID_IAudioCaptureClient, &acc); err != nil {
			ready <- fmt.Errorf("capture client: %w", err)
			return
		}
		defer acc.Release()
		if err := ac.Start(); err != nil {
			ready <- fmt.Errorf("start: %w", err)
			return
		}
		defer ac.Stop()
		as.rate = int(wfx.NSamplesPerSec)
		as.channels = int(wfx.NChannels)
		bits := int(wfx.WBitsPerSample)
		block := int(wfx.NBlockAlign)
		ready <- nil

		samples := make([]float32, 0, 8192)
		for {
			select {
			case <-done:
				return
			default:
			}
			if sink != nil && sink.paused.Load() {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			var packet uint32
			if err := acc.GetNextPacketSize(&packet); err != nil {
				return // device unplugged or session ended
			}
			if packet == 0 {
				if as.loopback {
					// WASAPI loopback produces no packets while the audio engine
					// is idle; silence keeps the recording's clock and the mix in
					// step with the sound being recorded.
					silence := make([]float32, as.rate/50*as.channels) // 20 ms
					emit(as.name, silence, as.rate, as.channels)
					time.Sleep(20 * time.Millisecond)
					continue
				}
				time.Sleep(5 * time.Millisecond)
				continue
			}
			var data *byte
			var frames, bflags uint32
			var devPos, qpcPos uint64
			if err := acc.GetBuffer(&data, &frames, &bflags, &devPos, &qpcPos); err != nil {
				return
			}
			if frames > 0 {
				samples = samples[:0]
				if bflags&audclntBufferflagsSilent != 0 {
					samples = append(samples, make([]float32, int(frames)*as.channels)...)
				} else {
					samples = float32PCM(samples, data, int(frames)*block, bits)
				}
				if len(samples) > 0 {
					emit(as.name, samples, as.rate, as.channels)
					if sink != nil {
						sink.writeFloat(samples, as.rate, as.channels)
					}
				}
			}
			if err := acc.ReleaseBuffer(frames); err != nil {
				return
			}
		}
	}()

	if err := <-ready; err != nil {
		as.stop()
		return nil, err
	}
	return as, nil
}

// float32PCM reads a WASAPI packet into interleaved float samples in [-1, 1]:
// the shared mode mix format is 32-bit float, and 16-bit integer is converted
// rather than assumed away.
func float32PCM(dst []float32, data *byte, bytes, bits int) []float32 {
	switch {
	case bits == 32 && bytes%4 == 0:
		raw := unsafe.Slice((*byte)(unsafe.Pointer(data)), bytes)
		for i := 0; i+4 <= len(raw); i += 4 {
			dst = append(dst, math.Float32frombits(binary.LittleEndian.Uint32(raw[i:])))
		}
	case bits == 16 && bytes%2 == 0:
		raw := unsafe.Slice((*byte)(unsafe.Pointer(data)), bytes)
		for i := 0; i+2 <= len(raw); i += 2 {
			dst = append(dst, float32(int16(binary.LittleEndian.Uint16(raw[i:])))/32768)
		}
	}
	return dst
}
