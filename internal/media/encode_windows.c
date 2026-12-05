/* Ottr's Windows encoding bridge. See encode.h for the contract. */
#define COBJMACROS
#include <windows.h>
#include <d3d11.h>
#include <dxgi.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mftransform.h>
#include <codecapi.h>
#include <stdio.h>
#include <string.h>
#include <stdarg.h>

#include "encode.h"

/* MinGW's Media Foundation headers leave out several codes, flags and GUIDs,
 * so they are spelled out here explicitly. */
#define OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT ((HRESULT)0xC00D6D72L)
#define OTTR_MF_E_TRANSFORM_STREAM_CHANGE ((HRESULT)0xC00D6D61L)
#define OTTR_MF_E_TOPO_CODEC_NOT_FOUND ((HRESULT)0xC00D5212L)
#define OTTR_MF_E_NO_EVENTS_AVAILABLE ((HRESULT)0xC00D3E80L)

#define OTTR_MF_EVENT_FLAG_NO_WAIT 0x00000001
#define OTTR_METransformNeedInput 601
#define OTTR_METransformHaveOutput 602
#define OTTR_METransformDrainComplete 603
#define OTTR_MFT_ENUM_FLAG_HARDWARE 0x00000004
#define OTTR_MFT_ENUM_FLAG_SORTANDFILTER 0x00000040
#define OTTR_MFT_MESSAGE_SET_D3D_MANAGER 0x00000002

static const GUID OTTR_MF_TRANSFORM_ASYNC = {
	0xf81a699a, 0x649a, 0x497d, {0x8c, 0x73, 0x29, 0xf8, 0xfe, 0xd6, 0xad, 0x7a}
};
static const GUID OTTR_MF_TRANSFORM_ASYNC_UNLOCK = {
	0xe5666d6b, 0x3422, 0x4eb6, {0xa4, 0x21, 0xda, 0x7d, 0xb1, 0xf8, 0xe2, 0x07}
};
static const GUID OTTR_IID_IMFMediaEventGenerator = {
	0x2cd0bd52, 0xbcd5, 0x4b89, {0xb6, 0x2c, 0xea, 0xdc, 0x0c, 0x03, 0x1e, 0x7d}
};
static const GUID OTTR_IID_ID3D10Multithread = {
	0x9b7e4e00, 0x342c, 0x4106, {0xa1, 0x9f, 0x4f, 0x27, 0x04, 0xf6, 0x89, 0xf0}
};
static const GUID OTTR_IID_ID3D11VideoDevice = {
	0x10ec4d5b, 0x975a, 0x4689, {0xb9, 0xe4, 0xd0, 0xaa, 0xc3, 0x0f, 0xe3, 0x33}
};
static const GUID OTTR_IID_ID3D11VideoContext = {
	0x61f21c45, 0x3c0e, 0x4a74, {0x9c, 0xea, 0x67, 0x10, 0x0d, 0x9a, 0xd5, 0xe4}
};
static const GUID OTTR_IID_ID3D11Texture2D = {
	0x6f15aaf2, 0xd208, 0x4e89, {0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}
};
static const GUID OTTR_IID_ICodecAPI = {
	0x901db4c7, 0x31ce, 0x41a2, {0x85, 0xdc, 0x8f, 0xa0, 0xbf, 0x41, 0xb8, 0xda}
};
static const GUID OTTR_CODECAPI_AVLowLatencyMode = {
	0x9c27891a, 0xed7a, 0x40e1, {0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee}
};
static const GUID OTTR_CODECAPI_AVEncMPVDefaultBPictureCount = {
	0x8d390aac, 0xdc5c, 0x4200, {0xb5, 0x7f, 0x81, 0x4d, 0x04, 0xba, 0xba, 0xb2}
};
static const GUID OTTR_CODECAPI_AVEncNumWorkerThreads = {
	0xb0c8bf60, 0x16f7, 0x4951, {0xa3, 0xb9, 0x3f, 0x80, 0x26, 0x85, 0x35, 0x0c}
};
static const GUID OTTR_CODECAPI_AVEncCommonQualityVsSpeed = {
	0x98332df8, 0x03cd, 0x476b, {0x89, 0xfa, 0x3f, 0x9e, 0x44, 0x2d, 0xec, 0x9f}
};
static const GUID OTTR_CODECAPI_AVEncMPVGOPSize = {
	0x95f31b26, 0x95a4, 0x41aa, {0x93, 0x03, 0x24, 0x6a, 0x7f, 0xc6, 0xee, 0xf1}
};
static const GUID OTTR_MF_MT_MPEG2_PROFILE = {
	0xad76a80b, 0x2d5c, 0x4e0b, {0xb3, 0x75, 0x64, 0xe5, 0x20, 0x13, 0x70, 0x36}
};
static const GUID OTTR_MFT_ENUM_ADAPTER_LUID = {
	0x1d39518c, 0xe220, 0x4da8, {0xa0, 0x7f, 0xba, 0x17, 0x25, 0x52, 0xd6, 0xb1}
};
static const GUID OTTR_IID_IDXGIFactory1 = {
	0x770aae78, 0xf26f, 0x4dba, {0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}
};
static const GUID OTTR_IID_IMFShutdown = {
	0x97ec2ea4, 0x0e42, 0x4937, {0x97, 0xac, 0x9d, 0x6d, 0x32, 0x88, 0x24, 0xe1}
};
static const GUID OTTR_IID_IDXGIDevice3 = {
	0x6007896c, 0x3244, 0x4afd, {0xbf, 0x18, 0xa6, 0xd3, 0xbe, 0xda, 0x50, 0x23}
};
#define OTTR_H264_PROFILE_MAIN 77
#define OTTR_H264_PROFILE_HIGH 100
#define SW_RING_SLOTS 2

typedef HRESULT (WINAPI *pfn_MFCreateDXGIDeviceManager)(UINT *resetToken, IMFDXGIDeviceManager **ppDeviceManager);
typedef HRESULT (WINAPI *pfn_MFCreateDXGISurfaceBuffer)(REFIID riid, IUnknown *punkSurface, UINT uSubresourceIndex, BOOL fBottomUpWhenLinear, IMFMediaBuffer **ppBuffer);

/* Minimal ICodecAPI vtable (strmif.h is not pulled in by codecapi.h on MinGW). */
typedef struct OttrCodecAPIVtbl {
	HRESULT (STDMETHODCALLTYPE *QueryInterface)(void *, REFIID, void **);
	ULONG   (STDMETHODCALLTYPE *AddRef)(void *);
	ULONG   (STDMETHODCALLTYPE *Release)(void *);
	HRESULT (STDMETHODCALLTYPE *IsSupported)(void *, const GUID *);
	HRESULT (STDMETHODCALLTYPE *IsModifiable)(void *, const GUID *);
	HRESULT (STDMETHODCALLTYPE *GetParameterRange)(void *, const GUID *, VARIANT *, VARIANT *, VARIANT *);
	HRESULT (STDMETHODCALLTYPE *GetParameterValues)(void *, const GUID *, VARIANT **, ULONG *);
	HRESULT (STDMETHODCALLTYPE *GetDefaultValue)(void *, const GUID *, VARIANT *);
	HRESULT (STDMETHODCALLTYPE *GetValue)(void *, const GUID *, VARIANT *);
	HRESULT (STDMETHODCALLTYPE *SetValue)(void *, const GUID *, VARIANT *);
} OttrCodecAPIVtbl;
typedef struct OttrCodecAPI {
	const OttrCodecAPIVtbl *lpVtbl;
} OttrCodecAPI;

/* Minimal IMFShutdown vtable (required by Media Foundation for async/hardware MFTs). */
typedef struct OttrMFShutdownVtbl {
	HRESULT (STDMETHODCALLTYPE *QueryInterface)(void *, REFIID, void **);
	ULONG   (STDMETHODCALLTYPE *AddRef)(void *);
	ULONG   (STDMETHODCALLTYPE *Release)(void *);
	HRESULT (STDMETHODCALLTYPE *Shutdown)(void *);
	HRESULT (STDMETHODCALLTYPE *GetShutdownStatus)(void *, DWORD *);
} OttrMFShutdownVtbl;
typedef struct OttrMFShutdown {
	const OttrMFShutdownVtbl *lpVtbl;
} OttrMFShutdown;

/* Minimal IDXGIDevice3 vtable up to Trim() (slot 17). */
typedef struct OttrDXGIDevice3Vtbl {
	HRESULT (STDMETHODCALLTYPE *QueryInterface)(void *, REFIID, void **);
	ULONG   (STDMETHODCALLTYPE *AddRef)(void *);
	ULONG   (STDMETHODCALLTYPE *Release)(void *);
	void *pad[14]; /* IDXGIObject (4) + IDXGIDevice (5) + IDXGIDevice1 (2) + IDXGIDevice2 (3) */
	void    (STDMETHODCALLTYPE *Trim)(void *);
} OttrDXGIDevice3Vtbl;
typedef struct OttrDXGIDevice3 {
	const OttrDXGIDevice3Vtbl *lpVtbl;
} OttrDXGIDevice3;

static void shutdown_mft(IMFTransform *mft)
{
	if (!mft)
		return;
	OttrMFShutdown *sd = NULL;
	if (SUCCEEDED(IMFTransform_QueryInterface(mft, &OTTR_IID_IMFShutdown, (void **)&sd)) && sd) {
		sd->lpVtbl->Shutdown(sd);
		sd->lpVtbl->Release(sd);
	}
}

static void trim_dxgi_device(ID3D11Device *dev)
{
	if (!dev)
		return;
	OttrDXGIDevice3 *dxgi3 = NULL;
	if (SUCCEEDED(ID3D11Device_QueryInterface(dev, &OTTR_IID_IDXGIDevice3, (void **)&dxgi3)) && dxgi3) {
		dxgi3->lpVtbl->Trim(dxgi3);
		dxgi3->lpVtbl->Release(dxgi3);
	}
}

#define NAL_MAX 256
#define SPS_MAX 128
#define PPS_MAX 64

struct ottr_h264 {
	IMFTransform *mft;
	IMFMediaEventGenerator *events; /* non-NULL for async hardware MFT */
	int is_hw;
	int is_async;

	/* D3D11 GPU pipeline (ADR-0004): BGRA -> ID3D11VideoProcessor -> NV12 -> HW MFT */
	ID3D11Device *d3d_dev;
	ID3D11DeviceContext *d3d_ctx;
	IMFDXGIDeviceManager *dxgi_mgr;
	ID3D11VideoDevice *vdev;
	ID3D11VideoContext *vctx;
	ID3D11VideoProcessorEnumerator *vpenum;
	ID3D11VideoProcessor *vp;
	ID3D11Texture2D *bgra_tex;
	ID3D11VideoProcessorInputView *vp_in;
	ID3D11Texture2D *nv12_tex[3];
	ID3D11VideoProcessorOutputView *vp_out[3];
	IMFSample *hw_sample[3];
	int hw_at;

	/* Software path: input pictures come from a small system-memory ring. */
	IMFSample *ring[SW_RING_SLOTS];
	IMFMediaBuffer *ring_buf[SW_RING_SLOTS];
	uint8_t *ring_ptr[SW_RING_SLOTS];
	int ring_at, ring_locked, ring_size;
	int width, height, fps, bitrate;
	int frame_dur; /* 100 ns */
	int started;
	char backend_info[128];
	/* parameter sets, from the output type or from the first sample */
	int sps_len, pps_len;
	uint8_t sps[SPS_MAX], pps[PPS_MAX];
	/* scratch for converting Annex B to length-prefixed NAL units */
	uint8_t *scratch;
	int scratch_len;
};

struct ottr_aac {
	IMFTransform *mft;
	int frames; /* frames per block: 1024 */
};

static void set_err(char *err, int errlen, const char *fmt, ...)
{
	if (!err || errlen <= 0)
		return;
	va_list ap;
	va_start(ap, fmt);
	vsnprintf(err, (size_t)errlen, fmt, ap);
	va_end(ap);
}

static int failed(HRESULT hr) { return hr < 0; }

static const char *hr_text(HRESULT hr)
{
	static char buf[32];
	snprintf(buf, sizeof buf, "0x%08lx", (unsigned long)hr);
	return buf;
}

/* find_mft picks the first encoder that wants out_sub and, when software is
 * set, is not a D3D11-aware hardware one: those are asynchronous and refuse
 * system memory. */
static HRESULT find_mft(const GUID *category, const GUID *out_major,
	const GUID *out_sub, int software, IMFTransform **out)
{
	IMFActivate **acts = NULL;
	UINT32 count = 0;
	MFT_REGISTER_TYPE_INFO info = { *out_major, *out_sub };
	HRESULT hr = MFTEnumEx(*category, MFT_ENUM_FLAG_ALL, NULL, &info, &acts, &count);
	if (failed(hr))
		return hr;
	HRESULT found = OTTR_MF_E_TOPO_CODEC_NOT_FOUND;
	for (UINT32 i = 0; i < count; i++) {
		IMFTransform *mft = NULL;
		hr = IMFActivate_ActivateObject(acts[i], &IID_IMFTransform, (void **)&mft);
		int usable = SUCCEEDED(hr) && mft;
		if (usable && software) {
			IMFAttributes *attrs = NULL;
			UINT32 aware = 0;
			if (SUCCEEDED(IMFTransform_GetAttributes(mft, &attrs)) && attrs) {
				IMFAttributes_GetUINT32(attrs, &MF_SA_D3D11_AWARE, &aware);
				IMFAttributes_Release(attrs);
			}
			if (aware)
				usable = 0;
		}
		IMFActivate_Release(acts[i]); /* once per activate, here */
		if (usable) {
			*out = mft;
			found = S_OK;
			break;
		}
		if (mft)
			IMFTransform_Release(mft);
	}
	CoTaskMemFree(acts);
	return found;
}

static IMFSample *make_sample(const void *data, DWORD len)
{
	IMFSample *sample = NULL;
	IMFMediaBuffer *buffer = NULL;
	if (failed(MFCreateSample(&sample)))
		return NULL;
	if (failed(MFCreateMemoryBuffer(len, &buffer))) {
		IMFSample_Release(sample);
		return NULL;
	}
	if (data) {
		BYTE *dst = NULL;
		if (failed(IMFMediaBuffer_Lock(buffer, &dst, NULL, NULL))) {
			IMFMediaBuffer_Release(buffer);
			IMFSample_Release(sample);
			return NULL;
		}
		memcpy(dst, data, len);
		IMFMediaBuffer_Unlock(buffer);
	}
	IMFMediaBuffer_SetCurrentLength(buffer, len);
	IMFSample_AddBuffer(sample, buffer);
	IMFMediaBuffer_Release(buffer);
	return sample;
}

/* sample_bytes copies a sample's payload into buf; returns its length. */
static int sample_bytes(IMFSample *sample, uint8_t *buf, int cap)
{
	IMFMediaBuffer *buffer = NULL;
	BYTE *src = NULL;
	DWORD len = 0;
	if (failed(IMFSample_ConvertToContiguousBuffer(sample, &buffer)) || !buffer)
		return -1;
	int copied = -1;
	if (SUCCEEDED(IMFMediaBuffer_Lock(buffer, &src, NULL, &len))) {
		if ((int)len <= cap) {
			memcpy(buf, src, len);
			copied = (int)len;
		}
		IMFMediaBuffer_Unlock(buffer);
	}
	IMFMediaBuffer_Release(buffer);
	return copied;
}

/* scrub_parameter_sets keeps the SPS and PPS a sample carries in band. */
static void scrub_parameter_sets(struct ottr_h264 *e, const uint8_t *nal, int len)
{
	int type = nal[0] & 0x1f;
	if (type == 7 && len <= SPS_MAX) {
		memcpy(e->sps, nal, (size_t)len);
		e->sps_len = len;
	} else if (type == 8 && len <= PPS_MAX) {
		memcpy(e->pps, nal, (size_t)len);
		e->pps_len = len;
	}
}

/* annexb_to_avcc rewrites start-code separated NAL units as 4-byte lengths,
 * which is what an avc1 sample holds, and reuses the parameter sets it finds.
 * Returns the new length, or -1. idr is set when an IDR NAL unit is present. */
static int annexb_to_avcc(struct ottr_h264 *e, const uint8_t *data, int len, int *idr)
{
	if (len + 4 > e->scratch_len) {
		uint8_t *grown = realloc(e->scratch, (size_t)(len + 4));
		if (!grown)
			return -1;
		e->scratch = grown;
		e->scratch_len = len + 4;
	}
	int out = 0;
	int i = 0;
	*idr = 0;
	while (i + 4 <= len) {
		int sc = 0; /* start code length */
		if (data[i] == 0 && data[i + 1] == 0) {
			if (data[i + 2] == 1)
				sc = 3;
			else if (i + 3 < len && data[i + 2] == 0 && data[i + 3] == 1)
				sc = 4;
		}
		if (!sc) {
			i++;
			continue;
		}
		int start = i + sc;
		int end = start;
		while (end + 3 <= len) {
			if (data[end] == 0 && data[end + 1] == 0 &&
				(data[end + 2] == 1 || (end + 3 < len && data[end + 2] == 0 && data[end + 3] == 1)))
				break;
			end++;
		}
		if (end + 3 > len)
			end = len;
		int nal = end - start;
		if (nal > 0) {
			int type = data[start] & 0x1f;
			if (type == 5)
				*idr = 1;
			if (type == 7 || type == 8) {
				scrub_parameter_sets(e, data + start, nal);
			} else if (type != 9) { /* access unit delimiter adds nothing */
				uint32_t n = (uint32_t)nal;
				e->scratch[out++] = (uint8_t)(n >> 24);
				e->scratch[out++] = (uint8_t)(n >> 16);
				e->scratch[out++] = (uint8_t)(n >> 8);
				e->scratch[out++] = (uint8_t)n;
				memcpy(e->scratch + out, data + start, (size_t)nal);
				out += nal;
			}
		}
		i = end;
	}
	return out;
}

/* pull_one reads a single encoded sample from e->mft and hands it to cb.
 * Returns S_OK when a sample was delivered, OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT
 * when none is ready, or an error HRESULT. */
static HRESULT pull_one(struct ottr_h264 *e, ot_sample_cb cb, uintptr_t ctx,
	char *err, int errlen, int *stopped)
{
	MFT_OUTPUT_STREAM_INFO info;
	memset(&info, 0, sizeof info);
	if (failed(IMFTransform_GetOutputStreamInfo(e->mft, 0, &info))) {
		set_err(err, errlen, "h264: no output stream info");
		return E_FAIL;
	}
	int provides = (info.dwFlags & MFT_OUTPUT_STREAM_PROVIDES_SAMPLES) != 0;
	for (;;) {
		IMFSample *sample = NULL;
		if (!provides) {
			sample = make_sample(NULL, info.cbSize ? info.cbSize : (DWORD)(e->width * e->height * 3 / 2));
			if (!sample) {
				set_err(err, errlen, "h264: out of memory for an output sample");
				return E_OUTOFMEMORY;
			}
		}
		MFT_OUTPUT_DATA_BUFFER out;
		memset(&out, 0, sizeof out);
		out.dwStreamID = 0;
		out.pSample = sample;
		DWORD status = 0;
		HRESULT hr = IMFTransform_ProcessOutput(e->mft, 0, 1, &out, &status);
		if (hr == OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT) {
			if (sample)
				IMFSample_Release(sample);
			return OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT;
		}
		if (hr == OTTR_MF_E_TRANSFORM_STREAM_CHANGE) {
			if (sample)
				IMFSample_Release(sample);
			IMFMediaType *type = NULL;
			if (SUCCEEDED(IMFTransform_GetOutputAvailableType(e->mft, 0, 0, &type)) && type) {
				IMFTransform_SetOutputType(e->mft, 0, type, 0);
				IMFMediaType_Release(type);
			}
			continue;
		}
		if (failed(hr)) {
			if (sample)
				IMFSample_Release(sample);
			set_err(err, errlen, "h264: ProcessOutput %s", hr_text(hr));
			return hr;
		}
		IMFSample *got = out.pSample ? out.pSample : sample;
		if (out.pEvents)
			IMFCollection_Release(out.pEvents);
		if (got) {
			LONGLONG pts = 0;
			IMFSample_GetSampleTime(got, &pts);
			UINT32 clean = 0;
			IMFAttributes_GetUINT32((IMFAttributes *)got, &MFSampleExtension_CleanPoint, &clean);
			static uint8_t payload[4 << 20];
			int len = sample_bytes(got, payload, (int)sizeof payload);
			if (len > 0) {
				int idr = 0;
				int avcc = annexb_to_avcc(e, payload, len, &idr);
				if (avcc > 0 && cb(ctx, e->scratch, avcc, pts, idr || clean)) {
					if (stopped)
						*stopped = 1;
				}
			}
		}
		if (got && got != sample)
			IMFSample_Release(got);
		if (sample)
			IMFSample_Release(sample);
		return S_OK;
	}
}

/* pull drains every sample the synchronous encoder holds and hands it to cb. */
static HRESULT pull(struct ottr_h264 *e, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	for (;;) {
		int stopped = 0;
		HRESULT hr = pull_one(e, cb, ctx, err, errlen, &stopped);
		if (hr == OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT)
			return S_OK;
		if (failed(hr))
			return hr;
		if (stopped)
			return S_OK;
	}
}

/* parse_avcc takes the SPS and PPS out of the AVCDecoderConfigurationRecord
 * Media Foundation reports as the encoder's sequence header. */
static void parse_avcc(struct ottr_h264 *e, const uint8_t *hdr, int len)
{
	if (len < 7 || hdr[0] != 1)
		return;
	int sps_count = hdr[5] & 0x1f;
	int i = 6;
	for (int n = 0; n < sps_count && i + 2 <= len; n++) {
		int size = (hdr[i] << 8) | hdr[i + 1];
		i += 2;
		if (size <= 0 || i + size > len || size > SPS_MAX)
			return;
		if (n == 0) {
			memcpy(e->sps, hdr + i, (size_t)size);
			e->sps_len = size;
		}
		i += size;
	}
	if (i >= len)
		return;
	int pps_count = hdr[i++];
	for (int n = 0; n < pps_count && i + 2 <= len; n++) {
		int size = (hdr[i] << 8) | hdr[i + 1];
		i += 2;
		if (size <= 0 || i + size > len || size > PPS_MAX)
			return;
		if (n == 0) {
			memcpy(e->pps, hdr + i, (size_t)size);
			e->pps_len = size;
		}
		i += size;
	}
}

/* cleanup_hw releases every D3D11 / DXGI / VideoProcessor / async MFT handle
 * held by e, leaving it safe to fall back to the software path or free. */
static void cleanup_hw(struct ottr_h264 *e)
{
	if (!e)
		return;
	if (e->events) {
		IMFMediaEventGenerator_Release(e->events);
		e->events = NULL;
	}
	if (e->mft && e->is_hw) {
		if (e->started) {
			IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_OF_STREAM, 0);
			IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_STREAMING, 0);
			IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_FLUSH, 0);
		}
		IMFTransform_ProcessMessage(e->mft, OTTR_MFT_MESSAGE_SET_D3D_MANAGER, 0);
		shutdown_mft(e->mft);
		IMFTransform_Release(e->mft);
		e->mft = NULL;
		e->started = 0;
	}
	for (int i = 0; i < 3; i++) {
		if (e->hw_sample[i]) {
			IMFSample_Release(e->hw_sample[i]);
			e->hw_sample[i] = NULL;
		}
		if (e->vp_out[i]) {
			ID3D11VideoProcessorOutputView_Release(e->vp_out[i]);
			e->vp_out[i] = NULL;
		}
		if (e->nv12_tex[i]) {
			ID3D11Texture2D_Release(e->nv12_tex[i]);
			e->nv12_tex[i] = NULL;
		}
	}
	if (e->vp_in) {
		ID3D11VideoProcessorInputView_Release(e->vp_in);
		e->vp_in = NULL;
	}
	if (e->bgra_tex) {
		ID3D11Texture2D_Release(e->bgra_tex);
		e->bgra_tex = NULL;
	}
	if (e->vp) {
		ID3D11VideoProcessor_Release(e->vp);
		e->vp = NULL;
	}
	if (e->vpenum) {
		ID3D11VideoProcessorEnumerator_Release(e->vpenum);
		e->vpenum = NULL;
	}
	if (e->vctx) {
		ID3D11VideoContext_Release(e->vctx);
		e->vctx = NULL;
	}
	if (e->vdev) {
		ID3D11VideoDevice_Release(e->vdev);
		e->vdev = NULL;
	}
	if (e->dxgi_mgr) {
		IMFDXGIDeviceManager_Release(e->dxgi_mgr);
		e->dxgi_mgr = NULL;
	}
	if (e->d3d_ctx) {
		ID3D11DeviceContext_ClearState(e->d3d_ctx);
		ID3D11DeviceContext_Flush(e->d3d_ctx);
		ID3D11DeviceContext_Release(e->d3d_ctx);
		e->d3d_ctx = NULL;
	}
	if (e->d3d_dev) {
		trim_dxgi_device(e->d3d_dev);
		ID3D11Device_Release(e->d3d_dev);
		e->d3d_dev = NULL;
	}
	e->is_hw = 0;
	e->is_async = 0;
}

static void configure_h264_codec_api(IMFTransform *mft, int fps, int is_hw)
{
	OttrCodecAPI *codec = NULL;
	if (failed(IMFTransform_QueryInterface(mft, &OTTR_IID_ICodecAPI, (void **)&codec)) || !codec)
		return;
	VARIANT v;
	/* Low-latency mode disables multi-frame lookahead and B-frame reordering,
	 * slashing both software MFT (msmpeg2venc.dll) 4K frame-pool RAM and
	 * hardware encoder buffering. */
	memset(&v, 0, sizeof v);
	v.vt = VT_BOOL;
	v.boolVal = VARIANT_TRUE;
	codec->lpVtbl->SetValue(codec, &OTTR_CODECAPI_AVLowLatencyMode, &v);

	memset(&v, 0, sizeof v);
	v.vt = VT_UI4;
	v.ulVal = 0;
	codec->lpVtbl->SetValue(codec, &OTTR_CODECAPI_AVEncMPVDefaultBPictureCount, &v);

	memset(&v, 0, sizeof v);
	v.vt = VT_UI4;
	v.ulVal = (ULONG)(fps * 2);
	codec->lpVtbl->SetValue(codec, &OTTR_CODECAPI_AVEncMPVGOPSize, &v);

	if (!is_hw) {
		/* Cap worker threads and bias toward speed on the software MFT so it
		 * does not allocate per-thread 4K reference pools or saturate CPU. */
		memset(&v, 0, sizeof v);
		v.vt = VT_UI4;
		v.ulVal = 2;
		codec->lpVtbl->SetValue(codec, &OTTR_CODECAPI_AVEncNumWorkerThreads, &v);

		memset(&v, 0, sizeof v);
		v.vt = VT_UI4;
		v.ulVal = 33;
		codec->lpVtbl->SetValue(codec, &OTTR_CODECAPI_AVEncCommonQualityVsSpeed, &v);
	}
	codec->lpVtbl->Release(codec);
}

static HRESULT set_h264_output_type(struct ottr_h264 *e, IMFTransform *mft, int with_profile, int with_keyframe)
{
	IMFMediaType *out = NULL;
	HRESULT hr = MFCreateMediaType(&out);
	if (failed(hr) || !out)
		return failed(hr) ? hr : E_FAIL;
	IMFMediaType_SetGUID(out, &MF_MT_MAJOR_TYPE, &MFMediaType_Video);
	IMFMediaType_SetGUID(out, &MF_MT_SUBTYPE, &MFVideoFormat_H264);
	IMFMediaType_SetUINT32(out, &MF_MT_AVG_BITRATE, (UINT32)e->bitrate);
	IMFMediaType_SetUINT32(out, &MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
	IMFMediaType_SetUINT64(out, &MF_MT_FRAME_SIZE, ((UINT64)e->width << 32) | (UINT64)e->height);
	IMFMediaType_SetUINT64(out, &MF_MT_FRAME_RATE, ((UINT64)e->fps << 32) | 1);
	IMFMediaType_SetUINT64(out, &MF_MT_PIXEL_ASPECT_RATIO, ((UINT64)1 << 32) | 1);
	if (with_profile)
		IMFMediaType_SetUINT32(out, &OTTR_MF_MT_MPEG2_PROFILE, OTTR_H264_PROFILE_MAIN);
	if (with_keyframe)
		IMFMediaType_SetUINT32(out, &MF_MT_MAX_KEYFRAME_SPACING, (UINT32)e->fps * 2);
	hr = IMFTransform_SetOutputType(mft, 0, out, 0);
	IMFMediaType_Release(out);
	return hr;
}

static HRESULT configure_h264_types(struct ottr_h264 *e, IMFTransform *mft)
{
	/* Hardware H.264 MFTs (NVENC / QSV / AMF) often require MF_MT_MPEG2_PROFILE
	 * explicitly and some reject MF_MT_MAX_KEYFRAME_SPACING on the output type.
	 * Try Main profile first, then fall back to minimal attributes. */
	HRESULT hr = set_h264_output_type(e, mft, 1, 0);
	if (failed(hr))
		hr = set_h264_output_type(e, mft, 1, 1);
	if (failed(hr))
		hr = set_h264_output_type(e, mft, 0, 1);
	if (failed(hr))
		hr = set_h264_output_type(e, mft, 0, 0);
	if (failed(hr))
		return hr;

	IMFMediaType *in = NULL;
	hr = MFCreateMediaType(&in);
	if (failed(hr) || !in)
		return failed(hr) ? hr : E_FAIL;
	IMFMediaType_SetGUID(in, &MF_MT_MAJOR_TYPE, &MFMediaType_Video);
	IMFMediaType_SetGUID(in, &MF_MT_SUBTYPE, &MFVideoFormat_NV12);
	IMFMediaType_SetUINT32(in, &MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
	IMFMediaType_SetUINT64(in, &MF_MT_FRAME_SIZE, ((UINT64)e->width << 32) | (UINT64)e->height);
	IMFMediaType_SetUINT64(in, &MF_MT_FRAME_RATE, ((UINT64)e->fps << 32) | 1);
	IMFMediaType_SetUINT64(in, &MF_MT_PIXEL_ASPECT_RATIO, ((UINT64)1 << 32) | 1);
	hr = IMFTransform_SetInputType(mft, 0, in, 0);
	IMFMediaType_Release(in);
	if (SUCCEEDED(hr))
		return hr;

	/* Fallback for hardware MFTs that prefer their own enumerated NV12 template. */
	for (DWORD idx = 0; idx < 32; idx++) {
		IMFMediaType *avail = NULL;
		HRESULT ahr = IMFTransform_GetInputAvailableType(mft, 0, idx, &avail);
		if (failed(ahr) || !avail)
			break;
		GUID sub = {0};
		if (SUCCEEDED(IMFMediaType_GetGUID(avail, &MF_MT_SUBTYPE, &sub)) &&
			IsEqualGUID(&sub, &MFVideoFormat_NV12)) {
			IMFMediaType_SetUINT32(avail, &MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
			IMFMediaType_SetUINT64(avail, &MF_MT_FRAME_SIZE, ((UINT64)e->width << 32) | (UINT64)e->height);
			IMFMediaType_SetUINT64(avail, &MF_MT_FRAME_RATE, ((UINT64)e->fps << 32) | 1);
			IMFMediaType_SetUINT64(avail, &MF_MT_PIXEL_ASPECT_RATIO, ((UINT64)1 << 32) | 1);
			hr = IMFTransform_SetInputType(mft, 0, avail, 0);
			IMFMediaType_Release(avail);
			if (SUCCEEDED(hr))
				return hr;
			continue;
		}
		IMFMediaType_Release(avail);
	}
	return hr;
}

static void read_sequence_header(struct ottr_h264 *e)
{
	/* The encoder reports its parameter sets on the output type once it is
	 * configured; the first sample carries them in band when it does not. */
	IMFMediaType *current = NULL;
	if (SUCCEEDED(IMFTransform_GetOutputCurrentType(e->mft, 0, &current)) && current) {
		uint8_t hdr[256];
		UINT32 hdr_len = 0;
		if (SUCCEEDED(IMFMediaType_GetBlob(current, &MF_MT_MPEG_SEQUENCE_HEADER, hdr,
				(UINT32)sizeof hdr, &hdr_len)) && hdr_len > 0)
			parse_avcc(e, hdr, (int)hdr_len);
		IMFMediaType_Release(current);
	}
}

/* find_adapter_by_luid returns the IDXGIAdapter1 whose AdapterLuid matches
 * luid, or NULL when no match is found. Caller releases the returned adapter. */
static IDXGIAdapter *find_adapter_by_luid(UINT64 luid_val)
{
	IDXGIFactory1 *factory = NULL;
	if (failed(CreateDXGIFactory1(&OTTR_IID_IDXGIFactory1, (void **)&factory)) || !factory)
		return NULL;
	LUID target;
	memcpy(&target, &luid_val, sizeof target);
	IDXGIAdapter *matched = NULL;
	for (UINT idx = 0; ; idx++) {
		IDXGIAdapter1 *a1 = NULL;
		if (failed(IDXGIFactory1_EnumAdapters1(factory, idx, &a1)) || !a1)
			break;
		DXGI_ADAPTER_DESC1 desc;
		memset(&desc, 0, sizeof desc);
		if (SUCCEEDED(IDXGIAdapter1_GetDesc1(a1, &desc)) &&
			desc.AdapterLuid.LowPart == target.LowPart &&
			desc.AdapterLuid.HighPart == target.HighPart) {
			matched = (IDXGIAdapter *)a1;
			break;
		}
		IDXGIAdapter1_Release(a1);
	}
	IDXGIFactory1_Release(factory);
	return matched;
}

/* open_hardware_h264 sets up the OBS-style GPU recording pipeline (ADR-0004):
 * D3D11 device + IMFDXGIDeviceManager + ID3D11VideoProcessor (BGRA -> NV12 on
 * GPU) + hardware async H.264 MFT (NVENC / Intel QSV / AMD AMF). Returns 0 on
 * success, -1 on any failure (after releasing partial state) so the caller can
 * fall back cleanly to the synchronous software MFT. */
static int open_hardware_h264(struct ottr_h264 *e)
{
	HMODULE mfplat = GetModuleHandleA("mfplat.dll");
	if (!mfplat)
		mfplat = LoadLibraryA("mfplat.dll");
	if (!mfplat) {
		snprintf(e->backend_info, sizeof e->backend_info, "software (mfplat.dll unavailable)");
		return -1;
	}
	pfn_MFCreateDXGIDeviceManager create_mgr =
		(pfn_MFCreateDXGIDeviceManager)(void *)GetProcAddress(mfplat, "MFCreateDXGIDeviceManager");
	pfn_MFCreateDXGISurfaceBuffer create_surf_buf =
		(pfn_MFCreateDXGISurfaceBuffer)(void *)GetProcAddress(mfplat, "MFCreateDXGISurfaceBuffer");
	if (!create_mgr || !create_surf_buf) {
		snprintf(e->backend_info, sizeof e->backend_info, "software (DXGI MF entrypoints missing)");
		return -1;
	}

	/* 1. Enumerate hardware H.264 encoders first: on CI / headless VMs with no
	 * hardware encoder this exits immediately without touching D3D11. */
	IMFActivate **acts = NULL;
	UINT32 count = 0;
	MFT_REGISTER_TYPE_INFO out_info = { MFMediaType_Video, MFVideoFormat_H264 };
	HRESULT hr = MFTEnumEx(MFT_CATEGORY_VIDEO_ENCODER,
		OTTR_MFT_ENUM_FLAG_HARDWARE | OTTR_MFT_ENUM_FLAG_SORTANDFILTER,
		NULL, &out_info, &acts, &count);
	if (failed(hr) || count == 0 || !acts) {
		if (acts)
			CoTaskMemFree(acts);
		snprintf(e->backend_info, sizeof e->backend_info, "software (no hardware H.264 MFT)");
		return -1;
	}

	/* 2. Create multithreaded D3D11 device with video support + DXGI manager.
	 * On hybrid-GPU machines (e.g. Intel iGPU + NVIDIA dGPU), match the first
	 * hardware MFT's adapter LUID so SET_D3D_MANAGER binds to the right GPU. */
	IDXGIAdapter *adapter = NULL;
	UINT64 luid_val = 0;
	if (SUCCEEDED(IMFActivate_GetUINT64(acts[0], &OTTR_MFT_ENUM_ADAPTER_LUID, &luid_val)))
		adapter = find_adapter_by_luid(luid_val);

	D3D_FEATURE_LEVEL levels[] = {
		D3D_FEATURE_LEVEL_11_1,
		D3D_FEATURE_LEVEL_11_0,
		D3D_FEATURE_LEVEL_10_1,
	};
	hr = D3D11CreateDevice(adapter,
		adapter ? D3D_DRIVER_TYPE_UNKNOWN : D3D_DRIVER_TYPE_HARDWARE, NULL,
		D3D11_CREATE_DEVICE_VIDEO_SUPPORT | D3D11_CREATE_DEVICE_BGRA_SUPPORT,
		levels, 3, D3D11_SDK_VERSION, &e->d3d_dev, NULL, &e->d3d_ctx);
	if (adapter)
		IDXGIAdapter_Release(adapter);
	if (failed(hr) || !e->d3d_dev || !e->d3d_ctx) {
		snprintf(e->backend_info, sizeof e->backend_info, "software (D3D11CreateDevice %s)", hr_text(hr));
		goto fail_acts;
	}

	ID3D10Multithread *mt = NULL;
	if (SUCCEEDED(ID3D11Device_QueryInterface(e->d3d_dev, &OTTR_IID_ID3D10Multithread, (void **)&mt)) && mt) {
		ID3D10Multithread_SetMultithreadProtected(mt, TRUE);
		ID3D10Multithread_Release(mt);
	}

	const char *fail_step = "hw setup";
	UINT reset_token = 0;
	if (failed(hr = create_mgr(&reset_token, &e->dxgi_mgr)) || !e->dxgi_mgr) {
		fail_step = "MFCreateDXGIDeviceManager";
		goto fail_acts;
	}
	if (failed(hr = IMFDXGIDeviceManager_ResetDevice(e->dxgi_mgr, (IUnknown *)e->d3d_dev, reset_token))) {
		fail_step = "ResetDevice";
		goto fail_acts;
	}

	/* 3. Set up ID3D11VideoProcessor for hardware GPU BGRA -> NV12 conversion. */
	if (failed(hr = ID3D11Device_QueryInterface(e->d3d_dev, &OTTR_IID_ID3D11VideoDevice, (void **)&e->vdev)) || !e->vdev) {
		fail_step = "QI ID3D11VideoDevice";
		goto fail_acts;
	}
	if (failed(hr = ID3D11DeviceContext_QueryInterface(e->d3d_ctx, &OTTR_IID_ID3D11VideoContext, (void **)&e->vctx)) || !e->vctx) {
		fail_step = "QI ID3D11VideoContext";
		goto fail_acts;
	}

	D3D11_VIDEO_PROCESSOR_CONTENT_DESC cdesc;
	memset(&cdesc, 0, sizeof cdesc);
	cdesc.InputFrameFormat = D3D11_VIDEO_FRAME_FORMAT_PROGRESSIVE;
	cdesc.InputFrameRate.Numerator = (UINT)e->fps;
	cdesc.InputFrameRate.Denominator = 1;
	cdesc.InputWidth = (UINT)e->width;
	cdesc.InputHeight = (UINT)e->height;
	cdesc.OutputFrameRate.Numerator = (UINT)e->fps;
	cdesc.OutputFrameRate.Denominator = 1;
	cdesc.OutputWidth = (UINT)e->width;
	cdesc.OutputHeight = (UINT)e->height;
	cdesc.Usage = D3D11_VIDEO_USAGE_PLAYBACK_NORMAL;
	if (failed(hr = ID3D11VideoDevice_CreateVideoProcessorEnumerator(e->vdev, &cdesc, &e->vpenum)) || !e->vpenum) {
		fail_step = "CreateVideoProcessorEnumerator";
		goto fail_acts;
	}
	if (failed(hr = ID3D11VideoDevice_CreateVideoProcessor(e->vdev, e->vpenum, 0, &e->vp)) || !e->vp) {
		fail_step = "CreateVideoProcessor";
		goto fail_acts;
	}

	D3D11_TEXTURE2D_DESC bgra_desc;
	memset(&bgra_desc, 0, sizeof bgra_desc);
	bgra_desc.Width = (UINT)e->width;
	bgra_desc.Height = (UINT)e->height;
	bgra_desc.MipLevels = 1;
	bgra_desc.ArraySize = 1;
	bgra_desc.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
	bgra_desc.SampleDesc.Count = 1;
	bgra_desc.Usage = D3D11_USAGE_DEFAULT;
	bgra_desc.BindFlags = 0;
	if (failed(hr = ID3D11Device_CreateTexture2D(e->d3d_dev, &bgra_desc, NULL, &e->bgra_tex)) || !e->bgra_tex) {
		fail_step = "CreateTexture2D(BGRA)";
		goto fail_acts;
	}

	D3D11_VIDEO_PROCESSOR_INPUT_VIEW_DESC ivd;
	memset(&ivd, 0, sizeof ivd);
	ivd.ViewDimension = D3D11_VPIV_DIMENSION_TEXTURE2D;
	if (failed(hr = ID3D11VideoDevice_CreateVideoProcessorInputView(e->vdev,
			(ID3D11Resource *)e->bgra_tex, e->vpenum, &ivd, &e->vp_in)) || !e->vp_in) {
		fail_step = "CreateVideoProcessorInputView";
		goto fail_acts;
	}

	D3D11_TEXTURE2D_DESC nv12_desc;
	memset(&nv12_desc, 0, sizeof nv12_desc);
	nv12_desc.Width = (UINT)e->width;
	nv12_desc.Height = (UINT)e->height;
	nv12_desc.MipLevels = 1;
	nv12_desc.ArraySize = 1;
	nv12_desc.Format = DXGI_FORMAT_NV12;
	nv12_desc.SampleDesc.Count = 1;
	nv12_desc.Usage = D3D11_USAGE_DEFAULT;
	nv12_desc.BindFlags = D3D11_BIND_RENDER_TARGET;
	D3D11_VIDEO_PROCESSOR_OUTPUT_VIEW_DESC ovd;
	memset(&ovd, 0, sizeof ovd);
	ovd.ViewDimension = D3D11_VPOV_DIMENSION_TEXTURE2D;

	for (int i = 0; i < 3; i++) {
		if (failed(hr = ID3D11Device_CreateTexture2D(e->d3d_dev, &nv12_desc, NULL, &e->nv12_tex[i])) || !e->nv12_tex[i]) {
			fail_step = "CreateTexture2D(NV12)";
			goto fail_acts;
		}
		if (failed(hr = ID3D11VideoDevice_CreateVideoProcessorOutputView(e->vdev,
				(ID3D11Resource *)e->nv12_tex[i], e->vpenum, &ovd, &e->vp_out[i])) || !e->vp_out[i]) {
			fail_step = "CreateVideoProcessorOutputView";
			goto fail_acts;
		}
		IMFMediaBuffer *buf = NULL;
		if (failed(hr = create_surf_buf(&OTTR_IID_ID3D11Texture2D, (IUnknown *)e->nv12_tex[i], 0, FALSE, &buf)) || !buf) {
			fail_step = "MFCreateDXGISurfaceBuffer";
			goto fail_acts;
		}
		if (failed(hr = MFCreateSample(&e->hw_sample[i])) || !e->hw_sample[i]) {
			IMFMediaBuffer_Release(buf);
			fail_step = "MFCreateSample";
			goto fail_acts;
		}
		IMFSample_AddBuffer(e->hw_sample[i], buf);
		IMFMediaBuffer_Release(buf);
	}

	/* 4. Try each enumerated hardware H.264 MFT until one accepts D3D11 + types. */
	for (UINT32 i = 0; i < count; i++) {
		IMFTransform *mft = NULL;
		hr = IMFActivate_ActivateObject(acts[i], &IID_IMFTransform, (void **)&mft);
		IMFActivate_Release(acts[i]);
		acts[i] = NULL;
		if (failed(hr) || !mft) {
			fail_step = "ActivateObject";
			continue;
		}

		IMFAttributes *attrs = NULL;
		UINT32 is_async = 0;
		IMFMediaEventGenerator *evgen = NULL;
		if (SUCCEEDED(IMFTransform_GetAttributes(mft, &attrs)) && attrs) {
			IMFAttributes_GetUINT32(attrs, &OTTR_MF_TRANSFORM_ASYNC, &is_async);
			if (is_async)
				IMFAttributes_SetUINT32(attrs, &OTTR_MF_TRANSFORM_ASYNC_UNLOCK, 1);
			IMFAttributes_Release(attrs);
		}
		if (is_async) {
			if (failed(hr = IMFTransform_QueryInterface(mft, &OTTR_IID_IMFMediaEventGenerator, (void **)&evgen)) || !evgen) {
				fail_step = "QI IMFMediaEventGenerator";
				shutdown_mft(mft);
				IMFTransform_Release(mft);
				continue;
			}
		}

		/* Bind the D3D11 device manager before setting media types. */
		hr = IMFTransform_ProcessMessage(mft, OTTR_MFT_MESSAGE_SET_D3D_MANAGER, (ULONG_PTR)e->dxgi_mgr);
		if (failed(hr)) {
			fail_step = "SET_D3D_MANAGER";
			if (evgen)
				IMFMediaEventGenerator_Release(evgen);
			shutdown_mft(mft);
			IMFTransform_Release(mft);
			continue;
		}

		/* Low-latency mode keeps hardware encoder buffering to 1-2 frames. */
		configure_h264_codec_api(mft, e->fps, 1);

		hr = configure_h264_types(e, mft);
		if (failed(hr)) {
			snprintf(e->backend_info, sizeof e->backend_info, "software (hw configure_types %s)", hr_text(hr));
			if (evgen)
				IMFMediaEventGenerator_Release(evgen);
			IMFTransform_ProcessMessage(mft, OTTR_MFT_MESSAGE_SET_D3D_MANAGER, 0);
			shutdown_mft(mft);
			IMFTransform_Release(mft);
			continue;
		}

		/* Release remaining activation objects and start streaming. */
		for (UINT32 j = i + 1; j < count; j++) {
			if (acts[j])
				IMFActivate_Release(acts[j]);
		}
		CoTaskMemFree(acts);
		e->mft = mft;
		e->events = evgen;
		e->is_hw = 1;
		e->is_async = is_async ? 1 : 0;
		snprintf(e->backend_info, sizeof e->backend_info, "hardware D3D11 (%s)", is_async ? "async" : "sync");
		read_sequence_header(e);
		IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_FLUSH, 0);
		IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_BEGIN_STREAMING, 0);
		IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_START_OF_STREAM, 0);
		e->started = 1;
		return 0;
	}

fail_acts:
	if (e->backend_info[0] == '\0')
		snprintf(e->backend_info, sizeof e->backend_info, "software (%s failed %s)", fail_step, hr_text(hr));
	for (UINT32 i = 0; i < count; i++) {
		if (acts[i])
			IMFActivate_Release(acts[i]);
	}
	CoTaskMemFree(acts);
	cleanup_hw(e);
	return -1;
}

void *ottr_h264_open(int width, int height, int fps, int bitrate, char *err, int errlen)
{
	if (width <= 0 || height <= 0 || fps <= 0 || bitrate <= 0) {
		set_err(err, errlen, "h264: bad size, rate or bitrate");
		return NULL;
	}
	if (width % 2 || height % 2) {
		set_err(err, errlen, "h264: %dx%d is not even", width, height);
		return NULL;
	}
	/* Go threads are not COM apartments: make this one multithreaded before
	 * anything asks Media Foundation for an object. */
	CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (failed(MFStartup(MF_VERSION, MFSTARTUP_LITE))) {
		set_err(err, errlen, "h264: Media Foundation did not start");
		return NULL;
	}
	struct ottr_h264 *e = calloc(1, sizeof *e);
	if (!e) {
		MFShutdown();
		return NULL;
	}
	e->width = width;
	e->height = height;
	e->fps = fps;
	e->bitrate = bitrate;
	e->frame_dur = 10000000 / fps;

	/* Prefer hardware D3D11 H.264 MFT (ADR-0004); fall back to software MFT. */
	if (open_hardware_h264(e) == 0)
		return e;

	HRESULT hr = find_mft(&MFT_CATEGORY_VIDEO_ENCODER, &MFMediaType_Video, &MFVideoFormat_H264, 1, &e->mft);
	if (failed(hr) || !e->mft) {
		set_err(err, errlen, "h264: no software H.264 encoder is installed (%s)", hr_text(hr));
		free(e);
		MFShutdown();
		return NULL;
	}
	/* Configure ICodecAPI BEFORE SetOutputType/SetInputType: msmpeg2venc.dll
	 * locks its internal 4K reference/lookahead pool size during type setup. */
	configure_h264_codec_api(e->mft, e->fps, 0);
	hr = configure_h264_types(e, e->mft);
	if (failed(hr)) {
		set_err(err, errlen, "h264: the encoder refused H.264/NV12 %dx%d (%s)", width, height, hr_text(hr));
		ottr_h264_close(e);
		return NULL;
	}
	e->ring_size = width * height * 3 / 2;
	for (int i = 0; i < SW_RING_SLOTS; i++) {
		if (failed(MFCreateSample(&e->ring[i])) ||
			failed(MFCreateMemoryBuffer((DWORD)e->ring_size, &e->ring_buf[i]))) {
			set_err(err, errlen, "h264: out of memory for an input picture");
			ottr_h264_close(e);
			return NULL;
		}
		IMFMediaBuffer_SetCurrentLength(e->ring_buf[i], (DWORD)e->ring_size);
		IMFSample_AddBuffer(e->ring[i], e->ring_buf[i]);
	}
	read_sequence_header(e);
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_FLUSH, 0);
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_BEGIN_STREAMING, 0);
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_START_OF_STREAM, 0);
	e->started = 1;
	return e;
}

int ottr_h264_is_hardware(void *enc)
{
	struct ottr_h264 *e = enc;
	return (e && e->is_hw) ? 1 : 0;
}

const char *ottr_h264_backend_info(void *enc)
{
	struct ottr_h264 *e = enc;
	return (e && e->backend_info[0]) ? e->backend_info : "software";
}

int ottr_h264_parameter_sets(void *enc, uint8_t *sps, int *sps_len, uint8_t *pps, int *pps_len)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->sps_len || !e->pps_len)
		return 0;
	memcpy(sps, e->sps, (size_t)e->sps_len);
	memcpy(pps, e->pps, (size_t)e->pps_len);
	*sps_len = e->sps_len;
	*pps_len = e->pps_len;
	return 1;
}

int ottr_h264_frame_buffer_locked(void *enc, uint8_t **out)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->ring[e->ring_at])
		return -1;
	if (failed(IMFMediaBuffer_Lock(e->ring_buf[e->ring_at], &e->ring_ptr[e->ring_at], NULL, NULL)))
		return -1;
	e->ring_locked = 1;
	*out = e->ring_ptr[e->ring_at];
	return 0;
}

int ottr_h264_submit_frame(void *enc, int64_t pts, ot_sample_cb cb,
	uintptr_t ctx, char *err, int errlen)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->ring_locked)
		return -1;
	IMFMediaBuffer_Unlock(e->ring_buf[e->ring_at]);
	e->ring_locked = 0;
	IMFSample_SetSampleTime(e->ring[e->ring_at], pts);
	IMFSample_SetSampleDuration(e->ring[e->ring_at], e->frame_dur);
	HRESULT hr = IMFTransform_ProcessInput(e->mft, 0, e->ring[e->ring_at], 0);
	if (failed(hr)) {
		set_err(err, errlen, "h264: ProcessInput %s", hr_text(hr));
		return -1;
	}
	e->ring_at = (e->ring_at + 1) % SW_RING_SLOTS;
	if (failed(pull(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

/* async_wait_need_input pumps Media Foundation async MFT events until the
 * encoder asks for the next input sample, draining any output samples along
 * the way. */
static HRESULT async_wait_need_input(struct ottr_h264 *e, ot_sample_cb cb,
	uintptr_t ctx, char *err, int errlen)
{
	for (;;) {
		IMFMediaEvent *ev = NULL;
		HRESULT hr = IMFMediaEventGenerator_GetEvent(e->events, 0, &ev);
		if (failed(hr) || !ev) {
			set_err(err, errlen, "h264: GetEvent %s", hr_text(hr));
			return failed(hr) ? hr : E_FAIL;
		}
		MediaEventType type = 0;
		IMFMediaEvent_GetType(ev, &type);
		IMFMediaEvent_Release(ev);
		if (type == OTTR_METransformNeedInput)
			return S_OK;
		if (type == OTTR_METransformHaveOutput) {
			int stopped = 0;
			hr = pull_one(e, cb, ctx, err, errlen, &stopped);
			if (failed(hr) && hr != OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT)
				return hr;
			if (stopped)
				return S_OK;
		}
	}
}

void *ottr_h264_d3d_device(void *enc)
{
	struct ottr_h264 *e = enc;
	return (e && e->is_hw) ? (void *)e->d3d_dev : NULL;
}

static int submit_hw_bgra_ready(struct ottr_h264 *e, int64_t pts,
	ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	int slot = e->hw_at;
	e->hw_at = (e->hw_at + 1) % 3;

	D3D11_VIDEO_PROCESSOR_STREAM stream;
	memset(&stream, 0, sizeof stream);
	stream.Enable = TRUE;
	stream.pInputSurface = e->vp_in;
	HRESULT hr = ID3D11VideoContext_VideoProcessorBlt(e->vctx, e->vp, e->vp_out[slot], 0, 1, &stream);
	if (failed(hr)) {
		set_err(err, errlen, "h264: VideoProcessorBlt %s", hr_text(hr));
		return -1;
	}

	IMFSample_SetSampleTime(e->hw_sample[slot], pts);
	IMFSample_SetSampleDuration(e->hw_sample[slot], e->frame_dur);

	if (e->is_async) {
		if (failed(async_wait_need_input(e, cb, ctx, err, errlen)))
			return -1;
		hr = IMFTransform_ProcessInput(e->mft, 0, e->hw_sample[slot], 0);
		if (failed(hr)) {
			set_err(err, errlen, "h264: hw ProcessInput %s", hr_text(hr));
			return -1;
		}
		return 0;
	}

	hr = IMFTransform_ProcessInput(e->mft, 0, e->hw_sample[slot], 0);
	if (failed(hr)) {
		set_err(err, errlen, "h264: hw ProcessInput %s", hr_text(hr));
		return -1;
	}
	if (failed(pull(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

int ottr_h264_submit_bgra(void *enc, const uint8_t *bgra, int stride,
	int64_t pts, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->is_hw || !bgra || stride <= 0)
		return -1;
	/* Upload BGRA to GPU texture and run hardware BGRA -> NV12 blit. */
	ID3D11DeviceContext_UpdateSubresource(e->d3d_ctx,
		(ID3D11Resource *)e->bgra_tex, 0, NULL, bgra, (UINT)stride, 0);
	return submit_hw_bgra_ready(e, pts, cb, ctx, err, errlen);
}

int ottr_h264_submit_d3d11_texture(void *enc, uintptr_t tex, int src_w, int src_h,
	int64_t pts, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->is_hw || !tex || src_w <= 0 || src_h <= 0)
		return -1;
	if (src_w == e->width && src_h == e->height) {
		ID3D11DeviceContext_CopyResource(e->d3d_ctx,
			(ID3D11Resource *)e->bgra_tex, (ID3D11Resource *)tex);
	} else {
		D3D11_BOX box;
		box.left = 0;
		box.top = 0;
		box.front = 0;
		box.right = (UINT)(src_w < e->width ? src_w : e->width);
		box.bottom = (UINT)(src_h < e->height ? src_h : e->height);
		box.back = 1;
		ID3D11DeviceContext_CopySubresourceRegion(e->d3d_ctx,
			(ID3D11Resource *)e->bgra_tex, 0, 0, 0, 0,
			(ID3D11Resource *)tex, 0, &box);
	}
	return submit_hw_bgra_ready(e, pts, cb, ctx, err, errlen);
}

int ottr_h264_drain(void *enc, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->started)
		return 0;
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_DRAIN, 0);
	if (e->is_async && e->events) {
		for (;;) {
			IMFMediaEvent *ev = NULL;
			HRESULT hr = IMFMediaEventGenerator_GetEvent(e->events, 0, &ev);
			if (failed(hr) || !ev)
				break;
			MediaEventType type = 0;
			IMFMediaEvent_GetType(ev, &type);
			IMFMediaEvent_Release(ev);
			if (type == OTTR_METransformDrainComplete)
				return 0;
			if (type == OTTR_METransformHaveOutput) {
				int stopped = 0;
				hr = pull_one(e, cb, ctx, err, errlen, &stopped);
				if (failed(hr) && hr != OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT)
					return -1;
				if (stopped)
					return 0;
			}
		}
		return 0;
	}
	if (failed(pull(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

void ottr_h264_close(void *enc)
{
	struct ottr_h264 *e = enc;
	if (!e)
		return;
	if (e->is_hw) {
		cleanup_hw(e);
	} else if (e->mft) {
		if (e->started) {
			IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_OF_STREAM, 0);
			IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_STREAMING, 0);
		}
		shutdown_mft(e->mft);
		IMFTransform_Release(e->mft);
	}
	for (int i = 0; i < SW_RING_SLOTS; i++) {
		if (e->ring_buf[i])
			IMFMediaBuffer_Release(e->ring_buf[i]);
		if (e->ring[i])
			IMFSample_Release(e->ring[i]);
	}
	free(e->scratch);
	free(e);
	MFShutdown();
}

/* ---- AAC ---- */

static HRESULT pull_aac(struct ottr_aac *e, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	MFT_OUTPUT_STREAM_INFO info;
	memset(&info, 0, sizeof info);
	if (failed(IMFTransform_GetOutputStreamInfo(e->mft, 0, &info)))
		return E_FAIL;
	int provides = (info.dwFlags & MFT_OUTPUT_STREAM_PROVIDES_SAMPLES) != 0;
	for (;;) {
		IMFSample *sample = NULL;
		if (!provides) {
			sample = make_sample(NULL, info.cbSize ? info.cbSize : 4096);
			if (!sample)
				return E_OUTOFMEMORY;
		}
		MFT_OUTPUT_DATA_BUFFER out;
		memset(&out, 0, sizeof out);
		out.pSample = sample;
		DWORD status = 0;
		HRESULT hr = IMFTransform_ProcessOutput(e->mft, 0, 1, &out, &status);
		if (hr == OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT) {
			if (sample)
				IMFSample_Release(sample);
			return S_OK;
		}
		if (hr == OTTR_MF_E_TRANSFORM_STREAM_CHANGE) {
			if (sample)
				IMFSample_Release(sample);
			IMFMediaType *type = NULL;
			if (SUCCEEDED(IMFTransform_GetOutputAvailableType(e->mft, 0, 0, &type)) && type) {
				IMFTransform_SetOutputType(e->mft, 0, type, 0);
				IMFMediaType_Release(type);
			}
			continue;
		}
		if (failed(hr)) {
			if (sample)
				IMFSample_Release(sample);
			set_err(err, errlen, "aac: ProcessOutput %s", hr_text(hr));
			return hr;
		}
		IMFSample *got = out.pSample ? out.pSample : sample;
		if (out.pEvents)
			IMFCollection_Release(out.pEvents);
		if (got) {
			LONGLONG pts = 0;
			IMFSample_GetSampleTime(got, &pts);
			static uint8_t payload[64 << 10];
			int len = sample_bytes(got, payload, (int)sizeof payload);
			if (len > 0 && cb(ctx, payload, len, pts, 1)) {
				IMFSample_Release(got);
				return S_OK;
			}
		}
		if (got && got != sample)
			IMFSample_Release(got);
		if (sample)
			IMFSample_Release(sample);
	}
}

void *ottr_aac_open(int bitrate, char *err, int errlen)
{
CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (failed(MFStartup(MF_VERSION, MFSTARTUP_LITE))) {
		set_err(err, errlen, "aac: Media Foundation did not start");
		return NULL;
	}
	struct ottr_aac *e = calloc(1, sizeof *e);
	if (!e) {
		MFShutdown();
		return NULL;
	}
	e->frames = 1024;
	HRESULT hr = find_mft(&MFT_CATEGORY_AUDIO_ENCODER, &MFMediaType_Audio, &MFAudioFormat_AAC, 0, &e->mft);
	if (failed(hr) || !e->mft) {
		set_err(err, errlen, "aac: no AAC encoder is installed (%s)", hr_text(hr));
		free(e);
		MFShutdown();
		return NULL;
	}
	IMFMediaType *out = NULL;
	if (failed(MFCreateMediaType(&out)) || !out) {
		set_err(err, errlen, "aac: could not describe an output type");
		ottr_aac_close(e);
		return NULL;
	}
	IMFMediaType_SetGUID(out, &MF_MT_MAJOR_TYPE, &MFMediaType_Audio);
	IMFMediaType_SetGUID(out, &MF_MT_SUBTYPE, &MFAudioFormat_AAC);
	IMFMediaType_SetUINT32(out, &MF_MT_AUDIO_SAMPLES_PER_SECOND, 48000);
	IMFMediaType_SetUINT32(out, &MF_MT_AUDIO_NUM_CHANNELS, 2);
	IMFMediaType_SetUINT32(out, &MF_MT_AUDIO_BITS_PER_SAMPLE, 16);
	IMFMediaType_SetUINT32(out, &MF_MT_AUDIO_AVG_BYTES_PER_SECOND, (UINT32)(bitrate / 8));
	IMFMediaType_SetUINT32(out, &MF_MT_AAC_PAYLOAD_TYPE, 0); /* raw, no ADTS */
	IMFMediaType_SetUINT32(out, &MF_MT_AAC_AUDIO_PROFILE_LEVEL_INDICATION, 0x29); /* AAC-LC */
	hr = IMFTransform_SetOutputType(e->mft, 0, out, 0);
	IMFMediaType_Release(out);
	if (failed(hr)) {
		set_err(err, errlen, "aac: the encoder refused AAC-LC 48 kHz stereo (%s)", hr_text(hr));
		ottr_aac_close(e);
		return NULL;
	}
	IMFMediaType *in = NULL;
	if (failed(MFCreateMediaType(&in)) || !in) {
		set_err(err, errlen, "aac: could not describe an input type");
		ottr_aac_close(e);
		return NULL;
	}
	IMFMediaType_SetGUID(in, &MF_MT_MAJOR_TYPE, &MFMediaType_Audio);
	IMFMediaType_SetGUID(in, &MF_MT_SUBTYPE, &MFAudioFormat_PCM);
	IMFMediaType_SetUINT32(in, &MF_MT_AUDIO_SAMPLES_PER_SECOND, 48000);
	IMFMediaType_SetUINT32(in, &MF_MT_AUDIO_NUM_CHANNELS, 2);
	IMFMediaType_SetUINT32(in, &MF_MT_AUDIO_BITS_PER_SAMPLE, 16);
	IMFMediaType_SetUINT32(in, &MF_MT_AUDIO_BLOCK_ALIGNMENT, 4);
	IMFMediaType_SetUINT32(in, &MF_MT_AUDIO_AVG_BYTES_PER_SECOND, 48000 * 4);
	hr = IMFTransform_SetInputType(e->mft, 0, in, 0);
	IMFMediaType_Release(in);
	if (failed(hr)) {
		set_err(err, errlen, "aac: the encoder refused 48 kHz stereo PCM (%s)", hr_text(hr));
		ottr_aac_close(e);
		return NULL;
	}
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_BEGIN_STREAMING, 0);
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_START_OF_STREAM, 0);
	return e;
}

int ottr_aac_block_size(void *enc)
{
	struct ottr_aac *e = enc;
	return e ? e->frames : 0;
}

int ottr_aac_pcm(void *enc, const int16_t *pcm, int frames, int64_t pts,
	ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	struct ottr_aac *e = enc;
	if (!e)
		return -1;
	DWORD bytes = (DWORD)(frames * 4);
	IMFSample *sample = make_sample(pcm, bytes);
	if (!sample) {
		set_err(err, errlen, "aac: out of memory for a block");
		return -1;
	}
	IMFSample_SetSampleTime(sample, pts);
	HRESULT hr = IMFTransform_ProcessInput(e->mft, 0, sample, 0);
	IMFSample_Release(sample);
	if (failed(hr)) {
		set_err(err, errlen, "aac: ProcessInput %s", hr_text(hr));
		return -1;
	}
	if (failed(pull_aac(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

int ottr_aac_drain(void *enc, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	struct ottr_aac *e = enc;
	if (!e)
		return 0;
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_DRAIN, 0);
	if (failed(pull_aac(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

void ottr_aac_close(void *enc)
{
	struct ottr_aac *e = enc;
	if (!e)
		return;
	if (e->mft) {
		IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_OF_STREAM, 0);
		IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_STREAMING, 0);
		shutdown_mft(e->mft);
		IMFTransform_Release(e->mft);
	}
	free(e);
	MFShutdown();
}
