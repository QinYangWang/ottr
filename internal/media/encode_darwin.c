//go:build darwin && cgo

#include "encode_darwin.h"

#include <AudioToolbox/AudioToolbox.h>
#include <CoreFoundation/CoreFoundation.h>
#include <CoreMedia/CoreMedia.h>
#include <CoreVideo/CoreVideo.h>
#include <VideoToolbox/VideoToolbox.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* ---- VideoToolbox hardware H.264 encoder ---- */

struct ottr_vt_h264 {
	VTCompressionSessionRef session;
	CVPixelBufferPoolRef pool;
	int width;
	int height;
	int fps;
	int is_hw;
	char backend_info[128];

	pthread_mutex_t mu;
	uint8_t sps[256];
	int sps_len;
	uint8_t pps[256];
	int pps_len;

	ot_darwin_sample_cb cb;
	uintptr_t ctx;
	OSStatus last_err;
};

static void set_err(char *err, int errlen, const char *msg, OSStatus st) {
	if (!err || errlen <= 0) return;
	if (st != 0) {
		snprintf(err, (size_t)errlen, "%s (OSStatus %d)", msg, (int)st);
	} else {
		snprintf(err, (size_t)errlen, "%s", msg);
	}
}

static void vt_output_cb(void *refcon, void *sourceRefcon, OSStatus status,
	VTEncodeInfoFlags infoFlags, CMSampleBufferRef sampleBuffer) {
	(void)sourceRefcon;
	(void)infoFlags;
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)refcon;
	if (!e) return;
	if (status != noErr) {
		pthread_mutex_lock(&e->mu);
		e->last_err = status;
		pthread_mutex_unlock(&e->mu);
		return;
	}
	if (!sampleBuffer || !CMSampleBufferDataIsReady(sampleBuffer)) return;

	int key = 1;
	CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, false);
	if (attachments && CFArrayGetCount(attachments) > 0) {
		CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(attachments, 0);
		if (dict) {
			CFBooleanRef notSync = (CFBooleanRef)CFDictionaryGetValue(dict, kCMSampleAttachmentKey_NotSync);
			if (notSync && CFBooleanGetValue(notSync)) {
				key = 0;
			}
		}
	}

	if (key) {
		CMFormatDescriptionRef fmt = CMSampleBufferGetFormatDescription(sampleBuffer);
		if (fmt) {
			const uint8_t *sps = NULL, *pps = NULL;
			size_t spsLen = 0, ppsLen = 0;
			if (CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, 0, &sps, &spsLen, NULL, NULL) == noErr &&
				CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, 1, &pps, &ppsLen, NULL, NULL) == noErr &&
				spsLen > 0 && spsLen <= sizeof(e->sps) && ppsLen > 0 && ppsLen <= sizeof(e->pps)) {
				pthread_mutex_lock(&e->mu);
				memcpy(e->sps, sps, spsLen);
				e->sps_len = (int)spsLen;
				memcpy(e->pps, pps, ppsLen);
				e->pps_len = (int)ppsLen;
				pthread_mutex_unlock(&e->mu);
			}
		}
	}

	CMBlockBufferRef block = CMSampleBufferGetDataBuffer(sampleBuffer);
	if (!block) return;
	size_t totalLen = CMBlockBufferGetDataLength(block);
	if (totalLen == 0) return;

	char *dataPtr = NULL;
	size_t lengthAtOffset = 0;
	uint8_t *owned = NULL;
	const uint8_t *outBytes = NULL;

	if (CMBlockBufferGetDataPointer(block, 0, &lengthAtOffset, &totalLen, &dataPtr) == noErr &&
		lengthAtOffset == totalLen && dataPtr != NULL) {
		outBytes = (const uint8_t *)dataPtr;
	} else {
		owned = (uint8_t *)malloc(totalLen);
		if (!owned) return;
		if (CMBlockBufferCopyDataBytes(block, 0, totalLen, owned) != noErr) {
			free(owned);
			return;
		}
		outBytes = owned;
	}

	CMTime pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer);
	int64_t pts100ns = 0;
	if (CMTIME_IS_VALID(pts) && pts.timescale > 0) {
		pts100ns = (int64_t)((double)pts.value * 10000000.0 / (double)pts.timescale);
	}

	ot_darwin_sample_cb cb = e->cb;
	uintptr_t ctx = e->ctx;
	if (cb) {
		cb(ctx, outBytes, (int)totalLen, pts100ns, key);
	}
	if (owned) free(owned);
}

void *ottr_vt_h264_open(int width, int height, int fps, int bitrate,
	char *err, int errlen) {
	if (width <= 0 || height <= 0 || (width & 1) || (height & 1) || fps <= 0) {
		set_err(err, errlen, "videotoolbox: invalid dimensions or fps", 0);
		return NULL;
	}
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)calloc(1, sizeof(*e));
	if (!e) {
		set_err(err, errlen, "videotoolbox: out of memory", 0);
		return NULL;
	}
	e->width = width;
	e->height = height;
	e->fps = fps;
	pthread_mutex_init(&e->mu, NULL);

	/* Prefer Apple hardware H.264 encoder; VideoToolbox falls back to software
	 * if hardware acceleration is unavailable (e.g. headless VM). */
	CFMutableDictionaryRef spec = CFDictionaryCreateMutable(
		kCFAllocatorDefault, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	if (spec) {
		CFDictionarySetValue(spec,
			kVTVideoEncoderSpecification_EnableHardwareAcceleratedVideoEncoder,
			kCFBooleanTrue);
	}

	/* Source pixel buffer pool backed by IOSurface for zero-copy GPU access. */
	CFMutableDictionaryRef ioSurfProps = CFDictionaryCreateMutable(
		kCFAllocatorDefault, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFMutableDictionaryRef srcAttrs = CFDictionaryCreateMutable(
		kCFAllocatorDefault, 4, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	if (srcAttrs) {
		int32_t fmt = kCVPixelFormatType_32BGRA;
		CFNumberRef fmtNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberSInt32Type, &fmt);
		CFNumberRef wNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &width);
		CFNumberRef hNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &height);
		CFDictionarySetValue(srcAttrs, kCVPixelBufferPixelFormatTypeKey, fmtNum);
		CFDictionarySetValue(srcAttrs, kCVPixelBufferWidthKey, wNum);
		CFDictionarySetValue(srcAttrs, kCVPixelBufferHeightKey, hNum);
		if (ioSurfProps) {
			CFDictionarySetValue(srcAttrs, kCVPixelBufferIOSurfacePropertiesKey, ioSurfProps);
		}
		CFRelease(fmtNum);
		CFRelease(wNum);
		CFRelease(hNum);
	}
	if (ioSurfProps) CFRelease(ioSurfProps);

	OSStatus st = VTCompressionSessionCreate(
		kCFAllocatorDefault, width, height, kCMVideoCodecType_H264,
		spec, srcAttrs, kCFAllocatorDefault, vt_output_cb, e, &e->session);
	if (spec) CFRelease(spec);
	if (srcAttrs) CFRelease(srcAttrs);
	if (st != noErr || !e->session) {
		set_err(err, errlen, "videotoolbox: VTCompressionSessionCreate failed", st);
		ottr_vt_h264_close(e);
		return NULL;
	}

	VTSessionSetProperty(e->session, kVTCompressionPropertyKey_RealTime, kCFBooleanTrue);
	VTSessionSetProperty(e->session, kVTCompressionPropertyKey_AllowFrameReordering, kCFBooleanFalse);
	VTSessionSetProperty(e->session, kVTCompressionPropertyKey_ProfileLevel, kVTProfileLevel_H264_Main_AutoLevel);

	int maxKeyInterval = fps * 2;
	CFNumberRef keyNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &maxKeyInterval);
	VTSessionSetProperty(e->session, kVTCompressionPropertyKey_MaxKeyFrameInterval, keyNum);
	CFRelease(keyNum);

	CFNumberRef fpsNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &fps);
	VTSessionSetProperty(e->session, kVTCompressionPropertyKey_ExpectedFrameRate, fpsNum);
	CFRelease(fpsNum);

	if (bitrate > 0) {
		CFNumberRef brNum = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &bitrate);
		VTSessionSetProperty(e->session, kVTCompressionPropertyKey_AverageBitRate, brNum);
		CFRelease(brNum);
	}

	st = VTCompressionSessionPrepareToEncodeFrames(e->session);
	if (st != noErr) {
		set_err(err, errlen, "videotoolbox: PrepareToEncodeFrames failed", st);
		ottr_vt_h264_close(e);
		return NULL;
	}

	CFBooleanRef usingHW = NULL;
	if (VTSessionCopyProperty(e->session,
			kVTCompressionPropertyKey_UsingHardwareAcceleratedVideoEncoder,
			kCFAllocatorDefault, &usingHW) == noErr && usingHW != NULL) {
		e->is_hw = CFBooleanGetValue(usingHW) ? 1 : 0;
		CFRelease(usingHW);
	}
	snprintf(e->backend_info, sizeof(e->backend_info),
		e->is_hw ? "hardware VideoToolbox H.264" : "software VideoToolbox H.264");

	e->pool = VTCompressionSessionGetPixelBufferPool(e->session);
	if (e->pool) CFRetain(e->pool);
	return e;
}

int ottr_vt_h264_is_hardware(void *enc) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	return (e && e->is_hw) ? 1 : 0;
}

const char *ottr_vt_h264_backend_info(void *enc) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	return (e && e->backend_info[0]) ? e->backend_info : "VideoToolbox H.264";
}

int ottr_vt_h264_parameter_sets(void *enc, uint8_t *sps, int *sps_len,
	uint8_t *pps, int *pps_len) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	if (!e) return 0;
	pthread_mutex_lock(&e->mu);
	int ok = (e->sps_len > 0 && e->pps_len > 0);
	if (ok) {
		memcpy(sps, e->sps, (size_t)e->sps_len);
		memcpy(pps, e->pps, (size_t)e->pps_len);
		*sps_len = e->sps_len;
		*pps_len = e->pps_len;
	}
	pthread_mutex_unlock(&e->mu);
	return ok;
}

int ottr_vt_h264_submit_pixelbuffer(void *enc, uintptr_t cv_pixel_buffer,
	int64_t pts_100ns, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	if (!e || !e->session || !cv_pixel_buffer) return -1;
	e->cb = cb;
	e->ctx = ctx;
	e->last_err = noErr;

	CMTime pts = CMTimeMake(pts_100ns, 10000000);
	CMTime dur = CMTimeMake(10000000 / e->fps, 10000000);
	VTEncodeInfoFlags flags = 0;
	OSStatus st = VTCompressionSessionEncodeFrame(
		e->session, (CVImageBufferRef)cv_pixel_buffer, pts, dur, NULL, NULL, &flags);
	if (st != noErr) {
		set_err(err, errlen, "videotoolbox: EncodeFrame failed", st);
		return -1;
	}
	if (e->last_err != noErr) {
		set_err(err, errlen, "videotoolbox: output callback failed", e->last_err);
		return -1;
	}
	return 0;
}

int ottr_vt_h264_submit_bgra(void *enc, const uint8_t *bgra, int stride,
	int64_t pts_100ns, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	if (!e || !e->session || !bgra || stride <= 0) return -1;

	CVPixelBufferRef pb = NULL;
	CVReturn rc = kCVReturnError;
	if (e->pool) {
		rc = CVPixelBufferPoolCreatePixelBuffer(kCFAllocatorDefault, e->pool, &pb);
	}
	if (rc != kCVReturnSuccess || !pb) {
		rc = CVPixelBufferCreate(kCFAllocatorDefault, (size_t)e->width, (size_t)e->height,
			kCVPixelFormatType_32BGRA, NULL, &pb);
	}
	if (rc != kCVReturnSuccess || !pb) {
		set_err(err, errlen, "videotoolbox: cannot allocate CVPixelBuffer", rc);
		return -1;
	}

	CVPixelBufferLockBaseAddress(pb, 0);
	uint8_t *dst = (uint8_t *)CVPixelBufferGetBaseAddress(pb);
	size_t dstStride = CVPixelBufferGetBytesPerRow(pb);
	size_t rowBytes = (size_t)e->width * 4;
	if ((size_t)stride == dstStride && rowBytes == dstStride) {
		memcpy(dst, bgra, dstStride * (size_t)e->height);
	} else {
		for (int y = 0; y < e->height; y++) {
			memcpy(dst + (size_t)y * dstStride, bgra + (size_t)y * (size_t)stride, rowBytes);
		}
	}
	CVPixelBufferUnlockBaseAddress(pb, 0);

	int res = ottr_vt_h264_submit_pixelbuffer(e, (uintptr_t)pb, pts_100ns, cb, ctx, err, errlen);
	CVPixelBufferRelease(pb);
	return res;
}

int ottr_vt_h264_drain(void *enc, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	if (!e || !e->session) return 0;
	e->cb = cb;
	e->ctx = ctx;
	OSStatus st = VTCompressionSessionCompleteFrames(e->session, kCMTimeInvalid);
	if (st != noErr) {
		set_err(err, errlen, "videotoolbox: CompleteFrames failed", st);
		return -1;
	}
	return 0;
}

void ottr_vt_h264_close(void *enc) {
	struct ottr_vt_h264 *e = (struct ottr_vt_h264 *)enc;
	if (!e) return;
	if (e->session) {
		VTCompressionSessionInvalidate(e->session);
		CFRelease(e->session);
	}
	if (e->pool) CFRelease(e->pool);
	pthread_mutex_destroy(&e->mu);
	free(e);
}

/* ---- AudioToolbox AAC-LC encoder ---- */

struct ottr_at_aac {
	AudioConverterRef conv;
	uint8_t out_buf[4096];
	const int16_t *cur_pcm;
	int cur_frames;
	int cur_consumed;
};

static OSStatus aac_input_cb(AudioConverterRef conv, UInt32 *ioNumberDataPackets,
	AudioBufferList *ioData, AudioStreamPacketDescription **outDesc, void *userData) {
	(void)conv;
	(void)outDesc;
	struct ottr_at_aac *a = (struct ottr_at_aac *)userData;
	if (!a || !a->cur_pcm || a->cur_consumed >= a->cur_frames) {
		*ioNumberDataPackets = 0;
		ioData->mBuffers[0].mData = NULL;
		ioData->mBuffers[0].mDataByteSize = 0;
		return noErr;
	}
	int rem = a->cur_frames - a->cur_consumed;
	int take = ((int)*ioNumberDataPackets < rem) ? (int)*ioNumberDataPackets : rem;
	ioData->mBuffers[0].mNumberChannels = 2;
	ioData->mBuffers[0].mData = (void *)(a->cur_pcm + a->cur_consumed * 2);
	ioData->mBuffers[0].mDataByteSize = (UInt32)(take * 4);
	*ioNumberDataPackets = (UInt32)take;
	a->cur_consumed += take;
	return noErr;
}

void *ottr_at_aac_open(int bitrate, char *err, int errlen) {
	AudioStreamBasicDescription inDesc = {0};
	inDesc.mSampleRate = 48000.0;
	inDesc.mFormatID = kAudioFormatLinearPCM;
	inDesc.mFormatFlags = kAudioFormatFlagIsSignedInteger | kAudioFormatFlagIsPacked;
	inDesc.mBitsPerChannel = 16;
	inDesc.mChannelsPerFrame = 2;
	inDesc.mFramesPerPacket = 1;
	inDesc.mBytesPerFrame = 4;
	inDesc.mBytesPerPacket = 4;

	AudioStreamBasicDescription outDesc = {0};
	outDesc.mSampleRate = 48000.0;
	outDesc.mFormatID = kAudioFormatMPEG4AAC;
	outDesc.mChannelsPerFrame = 2;
	outDesc.mFramesPerPacket = 1024;

	struct ottr_at_aac *a = (struct ottr_at_aac *)calloc(1, sizeof(*a));
	if (!a) {
		set_err(err, errlen, "audiotoolbox: out of memory", 0);
		return NULL;
	}
	OSStatus st = AudioConverterNew(&inDesc, &outDesc, &a->conv);
	if (st != noErr || !a->conv) {
		set_err(err, errlen, "audiotoolbox: AudioConverterNew failed", st);
		free(a);
		return NULL;
	}
	UInt32 br = (UInt32)(bitrate > 0 ? bitrate : 128000);
	AudioConverterSetProperty(a->conv, kAudioConverterEncodeBitRate, sizeof(br), &br);
	return a;
}

int ottr_at_aac_block_size(void *enc) {
	(void)enc;
	return 1024;
}

int ottr_at_aac_pcm(void *enc, const int16_t *pcm, int frames,
	int64_t pts_100ns, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen) {
	struct ottr_at_aac *a = (struct ottr_at_aac *)enc;
	if (!a || !a->conv || !pcm || frames <= 0) return -1;
	a->cur_pcm = pcm;
	a->cur_frames = frames;
	a->cur_consumed = 0;

	AudioBufferList outList;
	outList.mNumberBuffers = 1;
	outList.mBuffers[0].mNumberChannels = 2;
	outList.mBuffers[0].mData = a->out_buf;
	outList.mBuffers[0].mDataByteSize = sizeof(a->out_buf);
	UInt32 outPackets = 1;
	AudioStreamPacketDescription pktDesc = {0};
	OSStatus st = AudioConverterFillComplexBuffer(
		a->conv, aac_input_cb, a, &outPackets, &outList, &pktDesc);
	if (st != noErr) {
		set_err(err, errlen, "audiotoolbox: encode failed", st);
		return -1;
	}
	if (outPackets > 0 && outList.mBuffers[0].mDataByteSize > 0 && cb) {
		cb(ctx, a->out_buf, (int)outList.mBuffers[0].mDataByteSize, pts_100ns, 1);
	}
	return 0;
}

int ottr_at_aac_drain(void *enc, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen) {
	(void)enc;
	(void)cb;
	(void)ctx;
	(void)err;
	(void)errlen;
	return 0;
}

void ottr_at_aac_close(void *enc) {
	struct ottr_at_aac *a = (struct ottr_at_aac *)enc;
	if (!a) return;
	if (a->conv) AudioConverterDispose(a->conv);
	free(a);
}
