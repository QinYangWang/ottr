//go:build windows && cgo

package capture

/*
#cgo LDFLAGS: -lmf -lmfplat -lmfuuid -lole32
#include <windows.h>
HRESULT ottr_probe_camera(void);
*/
import "C"

import "fmt"

func (*windowsBackend) ProbeCamera() error {
	if hr := C.ottr_probe_camera(); hr < 0 {
		return fmt.Errorf("open camera: HRESULT 0x%08x", uint32(hr))
	}
	return nil
}
