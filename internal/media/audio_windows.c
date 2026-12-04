/* Ottr's audio decoding bridge. See audio.h for the contract. */
#define COBJMACROS
#include <windows.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mfreadwrite.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "audio.h"

struct ottr_audio {
	IMFSourceReader *reader;
	int channels;
	float *buf;
	size_t cap; /* floats */
};

static void audio_err(char *err, int errlen, const char *fmt, ...)
{
	if (!err || errlen <= 0)
		return;
	va_list ap;
	va_start(ap, fmt);
	vsnprintf(err, (size_t)errlen, fmt, ap);
	va_end(ap);
}

ottr_audio *ottr_audio_open(const uint16_t *path, int *rate, int *channels,
	char *err, int errlen)
{
	static int started = 0;
	HRESULT hr;
	/* COM is joined by the thread that uses the reader; Media Foundation is
	 * started once for the process, as the poster bridge does. */
	CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (!started) {
		if (FAILED(MFStartup(MF_VERSION, MFSTARTUP_FULL))) {
			audio_err(err, errlen, "Media Foundation did not start");
			return NULL;
		}
		started = 1;
	}
	IMFSourceReader *reader = NULL;
	hr = MFCreateSourceReaderFromURL((const wchar_t *)path, NULL, &reader);
	if (FAILED(hr) || !reader) {
		audio_err(err, errlen, "this container cannot be opened (0x%08lx)", (unsigned long)hr);
		return NULL;
	}
	IMFSourceReader_SetStreamSelection(reader, (DWORD)MF_SOURCE_READER_ALL_STREAMS, FALSE);
	hr = IMFSourceReader_SetStreamSelection(reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, TRUE);
	if (FAILED(hr)) {
		audio_err(err, errlen, "the file has no audio stream (0x%08lx)", (unsigned long)hr);
		IMFSourceReader_Release(reader);
		return NULL;
	}
	/* Asking for float makes the reader insert whatever decoder the system
	 * has for the stream. */
	IMFMediaType *want = NULL;
	if (FAILED(MFCreateMediaType(&want)) || !want) {
		audio_err(err, errlen, "no media type");
		IMFSourceReader_Release(reader);
		return NULL;
	}
	IMFMediaType_SetGUID(want, &MF_MT_MAJOR_TYPE, &MFMediaType_Audio);
	IMFMediaType_SetGUID(want, &MF_MT_SUBTYPE, &MFAudioFormat_Float);
	hr = IMFSourceReader_SetCurrentMediaType(reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, NULL, want);
	IMFMediaType_Release(want);
	if (FAILED(hr)) {
		audio_err(err, errlen, "Windows has no decoder for this sound (0x%08lx)", (unsigned long)hr);
		IMFSourceReader_Release(reader);
		return NULL;
	}
	IMFMediaType *got = NULL;
	UINT32 r = 0, ch = 0, bits = 0;
	if (SUCCEEDED(IMFSourceReader_GetCurrentMediaType(reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, &got)) && got) {
		IMFMediaType_GetUINT32(got, &MF_MT_AUDIO_SAMPLES_PER_SECOND, &r);
		IMFMediaType_GetUINT32(got, &MF_MT_AUDIO_NUM_CHANNELS, &ch);
		IMFMediaType_GetUINT32(got, &MF_MT_AUDIO_BITS_PER_SAMPLE, &bits);
		IMFMediaType_Release(got);
	}
	if (r == 0 || ch == 0 || bits != 32) {
		audio_err(err, errlen, "the decoded sound has no usable format (%u Hz, %u channels, %u bits)", r, ch, bits);
		IMFSourceReader_Release(reader);
		return NULL;
	}
	ottr_audio *a = calloc(1, sizeof *a);
	if (!a) {
		audio_err(err, errlen, "out of memory");
		IMFSourceReader_Release(reader);
		return NULL;
	}
	a->reader = reader;
	a->channels = (int)ch;
	*rate = (int)r;
	*channels = (int)ch;
	return a;
}

int ottr_audio_read(ottr_audio *a, const float **out, char *err, int errlen)
{
	for (;;) {
		DWORD flags = 0;
		IMFSample *sample = NULL;
		HRESULT hr = IMFSourceReader_ReadSample(a->reader, (DWORD)MF_SOURCE_READER_FIRST_AUDIO_STREAM, 0,
			NULL, &flags, NULL, &sample);
		if (FAILED(hr)) {
			audio_err(err, errlen, "decoding the sound failed (0x%08lx)", (unsigned long)hr);
			return -1;
		}
		if (flags & MF_SOURCE_READERF_CURRENTMEDIATYPECHANGED) {
			if (sample)
				IMFSample_Release(sample);
			audio_err(err, errlen, "the sound changes format partway");
			return -1;
		}
		if (!sample) {
			if (flags & MF_SOURCE_READERF_ENDOFSTREAM)
				return 0;
			continue; /* a gap, or the decoder warming up */
		}
		IMFMediaBuffer *buffer = NULL;
		hr = IMFSample_ConvertToContiguousBuffer(sample, &buffer);
		IMFSample_Release(sample);
		if (FAILED(hr) || !buffer) {
			audio_err(err, errlen, "no sound buffer (0x%08lx)", (unsigned long)hr);
			return -1;
		}
		BYTE *data = NULL;
		DWORD length = 0;
		if (FAILED(IMFMediaBuffer_Lock(buffer, &data, NULL, &length))) {
			IMFMediaBuffer_Release(buffer);
			audio_err(err, errlen, "the sound buffer is locked");
			return -1;
		}
		size_t n = length / sizeof(float);
		if (n > a->cap) {
			float *grown = realloc(a->buf, n * sizeof(float));
			if (!grown) {
				IMFMediaBuffer_Unlock(buffer);
				IMFMediaBuffer_Release(buffer);
				audio_err(err, errlen, "out of memory");
				return -1;
			}
			a->buf = grown;
			a->cap = n;
		}
		memcpy(a->buf, data, n * sizeof(float));
		IMFMediaBuffer_Unlock(buffer);
		IMFMediaBuffer_Release(buffer);
		int frames = (int)(n / (size_t)a->channels);
		if (frames == 0) {
			if (flags & MF_SOURCE_READERF_ENDOFSTREAM)
				return 0;
			continue;
		}
		*out = a->buf;
		return frames;
	}
}

void ottr_audio_close(ottr_audio *a)
{
	if (!a)
		return;
	if (a->reader)
		IMFSourceReader_Release(a->reader);
	free(a->buf);
	free(a);
}
