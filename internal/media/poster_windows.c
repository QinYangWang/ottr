/* Ottr's poster bridge. See poster.h for the contract. */
#define COBJMACROS
#include <windows.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mfreadwrite.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdarg.h>
#include <wchar.h>

#include "poster.h"

/* MinGW's Media Foundation headers leave this code out. */
#define OTTR_MF_E_TRANSFORM_NEED_MORE_INPUT ((HRESULT)0xC00D6D72L)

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

/* mf_once starts Media Foundation and COM for this thread the first time. */
static int mf_once(char *err, int errlen)
{
	static int started = 0;
	if (started)
		return 1;
	CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (failed(MFStartup(MF_VERSION, MFSTARTUP_FULL))) {
		set_err(err, errlen, "poster: Media Foundation did not start");
		return 0;
	}
	started = 1;
	return 1;
}

int ottr_poster(const uint16_t *path, uint8_t **out, int *width, int *height,
	char *err, int errlen)
{
	if (!out || !width || !height) {
		set_err(err, errlen, "poster: nothing to write to");
		return 0;
	}
	if (!mf_once(err, errlen))
		return 0;

	IMFAttributes *attrs = NULL;
	if (failed(MFCreateAttributes(&attrs, 2)) || !attrs) {
		set_err(err, errlen, "poster: no attributes");
		return 0;
	}
	/* Let the reader convert the picture to RGB32 for us: the encoder's input
	 * format is the decoder's business, not ours. */
	IMFAttributes_SetUINT32(attrs, &MF_SOURCE_READER_ENABLE_VIDEO_PROCESSING, TRUE);

	IMFSourceReader *reader = NULL;
	HRESULT hr = MFCreateSourceReaderFromURL((const wchar_t *)path, attrs, &reader);
	IMFAttributes_Release(attrs);
	if (failed(hr) || !reader) {
		set_err(err, errlen, "poster: this container cannot be opened (%s)", hr_text(hr));
		return 0;
	}

	int ok = 0;
	IMFMediaType *type = NULL;
	IMFSample *sample = NULL;
	IMFMediaBuffer *buffer = NULL;
	uint8_t *pixels = NULL;
	do {
		IMFSourceReader_SetStreamSelection(reader, (DWORD)MF_SOURCE_READER_ALL_STREAMS, FALSE);
		hr = IMFSourceReader_SetStreamSelection(reader, (DWORD)MF_SOURCE_READER_FIRST_VIDEO_STREAM, TRUE);
		if (failed(hr)) {
			set_err(err, errlen, "poster: no video stream (%s)", hr_text(hr));
			break;
		}
		if (failed(MFCreateMediaType(&type)) || !type) {
			set_err(err, errlen, "poster: no media type");
			break;
		}
		IMFMediaType_SetGUID(type, &MF_MT_MAJOR_TYPE, &MFMediaType_Video);
		IMFMediaType_SetGUID(type, &MF_MT_SUBTYPE, &MFVideoFormat_RGB32);
		hr = IMFSourceReader_SetCurrentMediaType(reader, (DWORD)MF_SOURCE_READER_FIRST_VIDEO_STREAM, NULL, type);
		if (failed(hr)) {
			set_err(err, errlen, "poster: RGB32 refused (%s)", hr_text(hr));
			break;
		}

		/* A reader may hand back an empty sample before the first picture. */
		DWORD flags = 0;
		for (int tries = 0; tries < 16; tries++) {
			if (sample) {
				IMFSample_Release(sample);
				sample = NULL;
			}
			hr = IMFSourceReader_ReadSample(reader, (DWORD)MF_SOURCE_READER_FIRST_VIDEO_STREAM, 0,
				NULL, &flags, NULL, &sample);
			if (failed(hr)) {
				set_err(err, errlen, "poster: reading a picture failed (%s)", hr_text(hr));
				break;
			}
			if (flags & MF_SOURCE_READERF_ENDOFSTREAM) {
				set_err(err, errlen, "poster: the file holds no picture");
				break;
			}
			if (sample)
				break;
		}
		if (!sample) {
			if (!err || errlen <= 0 || err[0] == 0)
				set_err(err, errlen, "poster: the file holds no picture");
			break;
		}

		/* The picture's real size and stride come from the stream's type. */
		IMFMediaType *current = NULL;
		UINT64 size = 0;
		UINT32 stride = 0;
		if (failed(IMFSourceReader_GetCurrentMediaType(reader, (DWORD)MF_SOURCE_READER_FIRST_VIDEO_STREAM, &current)) || !current) {
			set_err(err, errlen, "poster: no picture format");
			break;
		}
		IMFMediaType_GetUINT64(current, &MF_MT_FRAME_SIZE, &size);
		IMFMediaType_GetUINT32(current, &MF_MT_DEFAULT_STRIDE, &stride);
		IMFMediaType_Release(current);
		int w = (int)(size >> 32);
		int h = (int)(size & 0xffffffff);
		if (w <= 0 || h <= 0) {
			set_err(err, errlen, "poster: the picture has no size");
			break;
		}
		if (stride == 0)
			stride = (UINT32)(w * 4);

		if (failed(IMFSample_ConvertToContiguousBuffer(sample, &buffer)) || !buffer) {
			set_err(err, errlen, "poster: no picture buffer");
			break;
		}
		BYTE *data = NULL;
		DWORD length = 0;
		if (failed(IMFMediaBuffer_Lock(buffer, &data, NULL, &length))) {
			set_err(err, errlen, "poster: the picture buffer is locked");
			break;
		}
		int row = (int)stride;
		int bottomUp = row < 0;
		if (bottomUp)
			row = -row;
		int copy = w * 4 < row ? w * 4 : row;
		if (length < (DWORD)(row * h)) {
			IMFMediaBuffer_Unlock(buffer);
			set_err(err, errlen, "poster: the picture is shorter than it claims");
			break;
		}
		pixels = malloc((size_t)w * (size_t)h * 4);
		if (!pixels) {
			IMFMediaBuffer_Unlock(buffer);
			set_err(err, errlen, "poster: out of memory");
			break;
		}
		for (int y = 0; y < h; y++) {
			const BYTE *src = data + (size_t)(bottomUp ? h - 1 - y : y) * (size_t)row;
			memcpy(pixels + (size_t)y * (size_t)w * 4, src, (size_t)copy);
		}
		IMFMediaBuffer_Unlock(buffer);
		*out = pixels;
		*width = w;
		*height = h;
		pixels = NULL;
		ok = 1;
	} while (0);

	if (pixels)
		free(pixels);
	if (buffer)
		IMFMediaBuffer_Release(buffer);
	if (sample)
		IMFSample_Release(sample);
	if (type)
		IMFMediaType_Release(type);
	IMFSourceReader_Release(reader);
	return ok;
}

void ottr_poster_free(uint8_t *pixels) { free(pixels); }
