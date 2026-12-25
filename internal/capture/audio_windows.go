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

const audclntBufferflagsSilent = 0x2

func defaultAudioHooks(bool) audioHooks {
	return audioHooks{
		openRecorder:   openPluginRecorder,
		legacy:         legacyStartAudioStream,
		pluginLoopback: true,
	}
}

// legacyStartAudioStream is the native WASAPI fallback. It also inserts paced
// silence when loopback goes idle, so loopback can stay healthy on devices
// whose mix format audiocapture rejects.
func legacyStartAudioStream(loopback bool, deviceID string, sink *liveFeed,
	emit func(name string, pcm []float32, rate, channels int)) (*audioStream, error) {
	name := "system"
	if !loopback {
		name = "mic"
	}
	as := &audioStream{loopback: loopback, name: name}
	ready := make(chan error, 1)
	done := make(chan struct{})
	failCh := make(chan error, 1)
	as.failCh = failCh
	lost := func(err error) {
		select {
		case <-done:
			return
		default:
		}
		select {
		case failCh <- fmt.Errorf("WASAPI capture device lost: %w", err):
		default:
		}
	}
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
		defer ole.CoTaskMemFree(uintptr(unsafe.Pointer(wfx)))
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
		var silence []float32
		pacer := newLoopbackPacer(as.rate, time.Now())
		for {
			select {
			case <-done:
				return
			default:
			}
			now := time.Now()
			if sink != nil && sink.paused.Load() {
				pacer.setPaused(now, true)
				// Drain buffered WASAPI packets while paused so stale
				// pre-pause audio does not burst on resume.
				for {
					var pkt uint32
					if err := acc.GetNextPacketSize(&pkt); err != nil || pkt == 0 {
						break
					}
					var data *byte
					var frames, bflags uint32
					var devPos, qpcPos uint64
					if err := acc.GetBuffer(&data, &frames, &bflags, &devPos, &qpcPos); err != nil {
						break
					}
					if err := acc.ReleaseBuffer(frames); err != nil {
						break
					}
				}
				time.Sleep(20 * time.Millisecond)
				continue
			}
			pacer.setPaused(now, false)
			var packet uint32
			if err := acc.GetNextPacketSize(&packet); err != nil {
				lost(err) // device unplugged or session ended
				return
			}
			if packet == 0 {
				if as.loopback {
					if need := pacer.silenceNeeded(now); need > 0 {
						want := need * as.channels
						if cap(silence) < want {
							silence = make([]float32, want)
						} else {
							silence = silence[:want]
							clear(silence)
						}
						emit(as.name, silence, as.rate, as.channels)
					}
				}
				time.Sleep(5 * time.Millisecond)
				continue
			}
			var data *byte
			var frames, bflags uint32
			var devPos, qpcPos uint64
			if err := acc.GetBuffer(&data, &frames, &bflags, &devPos, &qpcPos); err != nil {
				lost(err)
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
					pacer.noteReal(time.Now(), int(frames))
					emit(as.name, samples, as.rate, as.channels)
					if sink != nil {
						sink.writeFloat(samples, as.rate, as.channels)
					}
				}
			}
			if err := acc.ReleaseBuffer(frames); err != nil {
				lost(err)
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
