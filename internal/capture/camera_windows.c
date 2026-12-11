//go:build windows && cgo

#define COBJMACROS
#include <windows.h>
#include <mfapi.h>
#include <mfidl.h>

HRESULT ottr_probe_camera(void) {
	HRESULT hr = CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (FAILED(hr)) return hr;

	hr = MFStartup(MF_VERSION, MFSTARTUP_FULL);
	if (SUCCEEDED(hr)) {
		IMFAttributes *attrs = NULL;
		IMFActivate **devices = NULL;
		UINT32 count = 0;
		hr = MFCreateAttributes(&attrs, 1);
		if (SUCCEEDED(hr))
			hr = IMFAttributes_SetGUID(attrs, &MF_DEVSOURCE_ATTRIBUTE_SOURCE_TYPE,
				&MF_DEVSOURCE_ATTRIBUTE_SOURCE_TYPE_VIDCAP_GUID);
		if (SUCCEEDED(hr))
			hr = MFEnumDeviceSources(attrs, &devices, &count);
		if (SUCCEEDED(hr)) {
			hr = HRESULT_FROM_WIN32(ERROR_NOT_FOUND);
			for (UINT32 i = 0; i < count; ++i) {
				IMFMediaSource *source = NULL;
				hr = IMFActivate_ActivateObject(devices[i], &IID_IMFMediaSource, (void **)&source);
				if (SUCCEEDED(hr)) {
					IMFActivate_ShutdownObject(devices[i]);
					IMFMediaSource_Release(source);
					break;
				}
				if (hr == E_ACCESSDENIED) break;
			}
		}
		for (UINT32 i = 0; i < count; ++i) IMFActivate_Release(devices[i]);
		CoTaskMemFree(devices);
		if (attrs) IMFAttributes_Release(attrs);
		MFShutdown();
	}
	CoUninitialize();
	return hr;
}
