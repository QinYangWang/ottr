//go:build windows

package capture

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

func withRenderEnumerator(run func(*wca.IMMDeviceEnumerator) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialized := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	var status *ole.OleError
	switch {
	case initialized == nil || errors.As(initialized, &status) && status.Code() == 1:
		defer ole.CoUninitialize()
	case status != nil && status.Code() == 0x80010106:
		// The thread is already in a different COM apartment.
	default:
		return fmt.Errorf("initialize WASAPI COM: %w", initialized)
	}
	var de *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &de); err != nil {
		return fmt.Errorf("open WASAPI enumerator: %w", err)
	}
	defer de.Release()
	return run(de)
}

func ListOutputDevices() (outputs []OutputDevice) {
	_ = withRenderEnumerator(func(de *wca.IMMDeviceEnumerator) error {
		devices, err := listAudioDevices(de, wca.ERender)
		if err != nil {
			return err
		}
		var endpoint *wca.IMMDevice
		var defaultID string
		if de.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &endpoint) == nil {
			_ = endpoint.GetId(&defaultID)
			endpoint.Release()
		}
		for _, device := range devices {
			outputs = append(outputs, OutputDevice{device.ID, device.Name, device.ID == defaultID})
		}
		return nil
	})
	return outputs
}

func PlayWAVToDevice(ctx context.Context, wav []byte, deviceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pcm, rate, channels, err := decodeWAVPCM(wav)
	if err != nil {
		return err
	}
	return withRenderEnumerator(func(de *wca.IMMDeviceEnumerator) error {
		endpoint, err := openAudioDevice(de, wca.ERender, deviceID)
		if err != nil {
			devices, listErr := listAudioDevices(de, wca.ERender)
			if listErr != nil {
				return err
			}
			var id string
			for _, d := range devices {
				if d.Name == deviceID {
					if id != "" {
						return errors.New("multiple WASAPI output devices have that name")
					}
					id = d.ID
				}
			}
			if id == "" {
				return err
			}
			endpoint, err = openAudioDevice(de, wca.ERender, id)
			if err != nil {
				return err
			}
		}
		defer endpoint.Release()
		return renderWASAPI(ctx, endpoint, pcm, rate, channels)
	})
}

func renderWASAPI(ctx context.Context, endpoint *wca.IMMDevice, pcm []float32, rate, channels int) error {
	var client *wca.IAudioClient
	if err := endpoint.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &client); err != nil {
		return fmt.Errorf("activate WASAPI output: %w", err)
	}
	defer client.Release()
	var mix *wca.WAVEFORMATEX
	if err := client.GetMixFormat(&mix); err != nil {
		return fmt.Errorf("read WASAPI mix format: %w", err)
	}
	outRate, outChannels := int(mix.NSamplesPerSec), int(mix.NChannels)
	ole.CoTaskMemFree(uintptr(unsafe.Pointer(mix)))
	if outRate <= 0 || outChannels <= 0 || outChannels > 64 {
		return errors.New("invalid WASAPI mix format")
	}
	pcm, err := adaptOutputPCM(pcm, rate, channels, outRate, outChannels)
	if err != nil {
		return err
	}
	format := wca.WAVEFORMATEX{
		WFormatTag: 3, NChannels: uint16(outChannels), NSamplesPerSec: uint32(outRate),
		NAvgBytesPerSec: uint32(outRate * outChannels * 4), NBlockAlign: uint16(outChannels * 4), WBitsPerSample: 32,
	}
	if err := client.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, wca.AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM, wca.REFERENCE_TIME(100*time.Millisecond/100), 0, &format, nil); err != nil {
		return fmt.Errorf("initialize WASAPI output: %w", err)
	}
	var size uint32
	if err := client.GetBufferSize(&size); err != nil {
		return fmt.Errorf("get WASAPI buffer size: %w", err)
	}
	if size == 0 {
		return errors.New("WASAPI returned an empty output buffer")
	}
	var render *wca.IAudioRenderClient
	if err := client.GetService(wca.IID_IAudioRenderClient, &render); err != nil {
		return fmt.Errorf("open WASAPI render client: %w", err)
	}
	defer render.Release()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	started := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var padding uint32
		if err := client.GetCurrentPadding(&padding); err != nil {
			return fmt.Errorf("read WASAPI output padding: %w", err)
		}
		if len(pcm) == 0 && padding == 0 {
			return nil
		}
		if padding < size {
			frames := min(int(size-padding), len(pcm)/outChannels)
			if frames > 0 {
				var buffer *byte
				if err := render.GetBuffer(uint32(frames), &buffer); err != nil {
					return fmt.Errorf("get WASAPI output buffer: %w", err)
				}
				samples := frames * outChannels
				copy(unsafe.Slice((*float32)(unsafe.Pointer(buffer)), samples), pcm[:samples])
				if err := render.ReleaseBuffer(uint32(frames), 0); err != nil {
					return fmt.Errorf("submit WASAPI output: %w", err)
				}
				pcm = pcm[samples:]
			}
		}
		if !started {
			if err := client.Start(); err != nil {
				return fmt.Errorf("start WASAPI output: %w", err)
			}
			defer client.Stop()
			started = true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
