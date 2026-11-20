/* Ottr's Windows encoding bridge. See encode.h for the contract. */
#define COBJMACROS
#include <windows.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mftransform.h>
#include <codecapi.h>
#include <stdio.h>
#include <string.h>
#include <stdarg.h>

#include "encode.h"

/* MinGW's Media Foundation headers leave out these codes, so they are
 * spelled out here. */
#define OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT ((HRESULT)0xC00D6D72L)
#define OTTR_MF_E_TRANSFORM_STREAM_CHANGE ((HRESULT)0xC00D6D61L)
#define OTTR_MF_E_TOPO_CODEC_NOT_FOUND ((HRESULT)0xC00D5212L)

#define NAL_MAX 256
#define SPS_MAX 128
#define PPS_MAX 64

struct ottr_h264 {
	IMFTransform *mft;
	/* Input pictures come from a small ring: one an encoder still holds is
	 * not overwritten, and a frame costs no allocation. */
	IMFSample *ring[3];
	IMFMediaBuffer *ring_buf[3];
	uint8_t *ring_ptr[3];
	int ring_at, ring_locked, ring_size;
	int width, height, fps, bitrate;
	int frame_dur; /* 100 ns */
	int started;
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

/* pull drains every sample the encoder holds and hands it to cb. */
static HRESULT pull(struct ottr_h264 *e, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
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
					IMFSample_Release(got);
					return S_OK;
				}
			}
		}
		if (got && got != sample)
			IMFSample_Release(got);
		if (sample)
			IMFSample_Release(sample);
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
	if (!e)
		return NULL;
	e->width = width;
	e->height = height;
	e->fps = fps;
	e->bitrate = bitrate;
	e->frame_dur = 10000000 / fps;

	HRESULT hr = find_mft(&MFT_CATEGORY_VIDEO_ENCODER, &MFMediaType_Video, &MFVideoFormat_H264, 1, &e->mft);
	if (failed(hr) || !e->mft) {
		set_err(err, errlen, "h264: no software H.264 encoder is installed (%s)", hr_text(hr));
		free(e);
		return NULL;
	}
	IMFMediaType *out = NULL;
	if (failed(MFCreateMediaType(&out)) || !out) {
		set_err(err, errlen, "h264: could not describe an output type");
		ottr_h264_close(e);
		return NULL;
	}
	IMFMediaType_SetGUID(out, &MF_MT_MAJOR_TYPE, &MFMediaType_Video);
	IMFMediaType_SetGUID(out, &MF_MT_SUBTYPE, &MFVideoFormat_H264);
	IMFMediaType_SetUINT32(out, &MF_MT_AVG_BITRATE, (UINT32)bitrate);
	IMFMediaType_SetUINT32(out, &MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
	IMFMediaType_SetUINT64(out, &MF_MT_FRAME_SIZE, ((UINT64)width << 32) | (UINT64)height);
	IMFMediaType_SetUINT64(out, &MF_MT_FRAME_RATE, ((UINT64)fps << 32) | 1);
	IMFMediaType_SetUINT64(out, &MF_MT_PIXEL_ASPECT_RATIO, ((UINT64)1 << 32) | 1);
	/* A keyframe every two seconds, so a file cut short loses little. */
	IMFMediaType_SetUINT32(out, &MF_MT_MAX_KEYFRAME_SPACING, (UINT32)fps * 2);
	hr = IMFTransform_SetOutputType(e->mft, 0, out, 0);
	IMFMediaType_Release(out);
	if (failed(hr)) {
		set_err(err, errlen, "h264: the encoder refused H.264 %dx%d (%s)", width, height, hr_text(hr));
		ottr_h264_close(e);
		return NULL;
	}
	IMFMediaType *in = NULL;
	if (failed(MFCreateMediaType(&in)) || !in) {
		set_err(err, errlen, "h264: could not describe an input type");
		ottr_h264_close(e);
		return NULL;
	}
	IMFMediaType_SetGUID(in, &MF_MT_MAJOR_TYPE, &MFMediaType_Video);
	IMFMediaType_SetGUID(in, &MF_MT_SUBTYPE, &MFVideoFormat_NV12);
	IMFMediaType_SetUINT32(in, &MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive);
	IMFMediaType_SetUINT64(in, &MF_MT_FRAME_SIZE, ((UINT64)width << 32) | (UINT64)height);
	IMFMediaType_SetUINT64(in, &MF_MT_FRAME_RATE, ((UINT64)fps << 32) | 1);
	IMFMediaType_SetUINT64(in, &MF_MT_PIXEL_ASPECT_RATIO, ((UINT64)1 << 32) | 1);
	hr = IMFTransform_SetInputType(e->mft, 0, in, 0);
	IMFMediaType_Release(in);
	if (failed(hr)) {
		set_err(err, errlen, "h264: the encoder refused NV12 input %dx%d (%s)", width, height, hr_text(hr));
		ottr_h264_close(e);
		return NULL;
	}
	e->ring_size = width * height * 3 / 2;
	for (int i = 0; i < 3; i++) {
		if (failed(MFCreateSample(&e->ring[i])) ||
			failed(MFCreateMemoryBuffer((DWORD)e->ring_size, &e->ring_buf[i]))) {
			set_err(err, errlen, "h264: out of memory for an input picture");
			ottr_h264_close(e);
			return NULL;
		}
		IMFMediaBuffer_SetCurrentLength(e->ring_buf[i], (DWORD)e->ring_size);
		IMFSample_AddBuffer(e->ring[i], e->ring_buf[i]);
	}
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
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_FLUSH, 0);
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_BEGIN_STREAMING, 0);
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_START_OF_STREAM, 0);
	e->started = 1;
	return e;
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
	e->ring_at = (e->ring_at + 1) % 3;
	if (failed(pull(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

int ottr_h264_drain(void *enc, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen)
{
	struct ottr_h264 *e = enc;
	if (!e || !e->started)
		return 0;
	IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_COMMAND_DRAIN, 0);
	if (failed(pull(e, cb, ctx, err, errlen)))
		return -1;
	return 0;
}

void ottr_h264_close(void *enc)
{
	struct ottr_h264 *e = enc;
	if (!e)
		return;
	if (e->mft) {
		if (e->started)
			IMFTransform_ProcessMessage(e->mft, MFT_MESSAGE_NOTIFY_END_OF_STREAM, 0);
		IMFTransform_Release(e->mft);
	}
	for (int i = 0; i < 3; i++) {
		if (e->ring_buf[i])
			IMFMediaBuffer_Release(e->ring_buf[i]);
		if (e->ring[i])
			IMFSample_Release(e->ring[i]);
	}
	free(e->scratch);
	free(e);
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
	if (!e)
		return NULL;
	e->frames = 1024;
	HRESULT hr = find_mft(&MFT_CATEGORY_AUDIO_ENCODER, &MFMediaType_Audio, &MFAudioFormat_AAC, 0, &e->mft);
	if (failed(hr) || !e->mft) {
		set_err(err, errlen, "aac: no AAC encoder is installed (%s)", hr_text(hr));
		free(e);
		return NULL;
	}
	IMFMediaType *out = NULL;
	if (failed(MFCreateMediaType(&out)) || !out) {
		set_err(err, errlen, "aac: could not describe an output type");
		ottr_h264_close(e);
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
		ottr_h264_close(e);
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
		IMFTransform_Release(e->mft);
	}
	free(e);
}
