//go:build darwin && cgo

#import <AVFoundation/AVFoundation.h>
#import <CoreAudio/CoreAudio.h>
#import <CoreMedia/CoreMedia.h>
#import <Foundation/Foundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "audio_darwin.h"

int ottr_darwin_device_access(int camera) {
	AVMediaType media = camera ? AVMediaTypeVideo : AVMediaTypeAudio;
	switch ([AVCaptureDevice authorizationStatusForMediaType:media]) {
	case AVAuthorizationStatusNotDetermined: return OTTR_DEVICE_UNDETERMINED;
	case AVAuthorizationStatusAuthorized: return OTTR_DEVICE_GRANTED;
	default: return OTTR_DEVICE_DENIED;
	}
}

void ottr_darwin_request_device_access(int camera) {
	@autoreleasepool {
		if (ottr_darwin_device_access(camera) != OTTR_DEVICE_UNDETERMINED) return;
		AVMediaType media = camera ? AVMediaTypeVideo : AVMediaTypeAudio;
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		[AVCaptureDevice requestAccessForMediaType:media completionHandler:^(BOOL granted) {
			dispatch_semaphore_signal(done);
		}];
		dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
	}
}

static void set_audio_err(char *buf, int len, const char *msg) {
	if (!buf || len <= 0)
		return;
	snprintf(buf, (size_t)len, "%s", msg ? msg : "audio capture error");
}

/* Shared PCM extractor for both ScreenCaptureKit (typically planar float32)
 * and AVFoundation (typically interleaved float32) audio sample buffers. */
static void deliver_sample_buffer(CMSampleBufferRef sampleBuffer,
	ottr_darwin_pcm_cb cb, uintptr_t ctx, float **scratch, size_t *scratch_cap) {
	if (!sampleBuffer || !CMSampleBufferIsValid(sampleBuffer) || !CMSampleBufferDataIsReady(sampleBuffer))
		return;
	CMItemCount numFrames = CMSampleBufferGetNumSamples(sampleBuffer);
	if (numFrames <= 0)
		return;

	CMFormatDescriptionRef fmt = CMSampleBufferGetFormatDescription(sampleBuffer);
	if (!fmt)
		return;
	const AudioStreamBasicDescription *asbd = CMAudioFormatDescriptionGetStreamBasicDescription(fmt);
	if (!asbd || asbd->mChannelsPerFrame == 0 || asbd->mSampleRate <= 0)
		return;

	int rate = (int)asbd->mSampleRate;
	int channels = (int)asbd->mChannelsPerFrame;
	if (channels > 8)
		channels = 8;

	size_t ablSize = 0;
	OSStatus st = CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(
		sampleBuffer, &ablSize, NULL, 0, NULL, NULL, 0, NULL);
	if (st != noErr || ablSize == 0)
		return;

	AudioBufferList *abl = (AudioBufferList *)malloc(ablSize);
	if (!abl)
		return;
	CMBlockBufferRef blockBuf = NULL;
	st = CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(
		sampleBuffer, NULL, abl, ablSize, NULL, NULL,
		kCMSampleBufferFlag_AudioBufferList_Assure16ByteAlignment, &blockBuf);
	if (st != noErr) {
		free(abl);
		return;
	}

	size_t totalSamples = (size_t)numFrames * (size_t)channels;
	if (*scratch_cap < totalSamples) {
		float *grown = (float *)realloc(*scratch, totalSamples * sizeof(float));
		if (!grown) {
			if (blockBuf) CFRelease(blockBuf);
			free(abl);
			return;
		}
		*scratch = grown;
		*scratch_cap = totalSamples;
	}

	BOOL isFloat = (asbd->mFormatFlags & kAudioFormatFlagIsFloat) != 0;
	BOOL isNonInterleaved = (asbd->mFormatFlags & kAudioFormatFlagIsNonInterleaved) != 0;
	BOOL delivered = NO;

	if (isFloat && asbd->mBitsPerChannel == 32) {
		if (isNonInterleaved && (int)abl->mNumberBuffers >= channels) {
			float *dst = *scratch;
			for (CMItemCount f = 0; f < numFrames; f++) {
				for (int ch = 0; ch < channels; ch++) {
					const float *src = (const float *)abl->mBuffers[ch].mData;
					dst[(size_t)f * (size_t)channels + (size_t)ch] =
						(src && (size_t)(f + 1) * sizeof(float) <= abl->mBuffers[ch].mDataByteSize)
						? src[f] : 0.0f;
				}
			}
			delivered = YES;
		} else if (abl->mNumberBuffers >= 1 && abl->mBuffers[0].mData != NULL) {
			size_t avail = abl->mBuffers[0].mDataByteSize / sizeof(float);
			if (avail >= totalSamples) {
				memcpy(*scratch, abl->mBuffers[0].mData, totalSamples * sizeof(float));
				delivered = YES;
			}
		}
	} else if (!isFloat && asbd->mBitsPerChannel == 16 && abl->mNumberBuffers >= 1 && abl->mBuffers[0].mData != NULL) {
		const int16_t *src = (const int16_t *)abl->mBuffers[0].mData;
		size_t avail = abl->mBuffers[0].mDataByteSize / sizeof(int16_t);
		if (avail >= totalSamples) {
			float *dst = *scratch;
			for (size_t i = 0; i < totalSamples; i++) {
				dst[i] = (float)src[i] / 32768.0f;
			}
			delivered = YES;
		}
	}

	if (delivered) {
		cb(ctx, *scratch, (int)numFrames, rate, channels);
	}

	if (blockBuf) CFRelease(blockBuf);
	free(abl);
}

@interface OttrDarwinAudio : NSObject <SCStreamOutput, SCStreamDelegate, AVCaptureAudioDataOutputSampleBufferDelegate> {
@public
	atomic_int stopped;
	ottr_darwin_pcm_cb cb;
	uintptr_t ctx;
	float *scratch;
	size_t scratchCap;
	SCStream *scStream;
	AVCaptureSession *avSession;
	dispatch_queue_t queue;
}
@end

@implementation OttrDarwinAudio

- (void)dealloc {
	free(scratch);
	scratch = NULL;
	scratchCap = 0;
}

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer ofType:(SCStreamOutputType)type {
	(void)stream;
	if (type != SCStreamOutputTypeAudio)
		return;
	if (atomic_load(&stopped))
		return;
	deliver_sample_buffer(sampleBuffer, cb, ctx, &scratch, &scratchCap);
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
	(void)stream;
	(void)error;
	atomic_store(&stopped, 1);
}

- (void)captureOutput:(AVCaptureOutput *)output
	didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer
	fromConnection:(AVCaptureConnection *)connection {
	(void)output;
	(void)connection;
	if (atomic_load(&stopped))
		return;
	deliver_sample_buffer(sampleBuffer, cb, ctx, &scratch, &scratchCap);
}

@end

void ottr_darwin_list_mics(ottr_darwin_mic_cb cb, uintptr_t ctx) {
	if (!cb)
		return;
	@autoreleasepool {
		AVCaptureDevice *defDev = [AVCaptureDevice defaultDeviceWithMediaType:AVMediaTypeAudio];
		NSString *defID = defDev ? defDev.uniqueID : @"";

		NSMutableArray<AVCaptureDeviceType> *types = [NSMutableArray array];
		if (@available(macOS 14.0, *)) {
			[types addObject:AVCaptureDeviceTypeMicrophone];
			[types addObject:AVCaptureDeviceTypeExternal];
		} else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
			[types addObject:AVCaptureDeviceTypeBuiltInMicrophone];
			[types addObject:AVCaptureDeviceTypeExternalUnknown];
#pragma clang diagnostic pop
		}
		AVCaptureDeviceDiscoverySession *disc = [AVCaptureDeviceDiscoverySession
			discoverySessionWithDeviceTypes:types
			mediaType:AVMediaTypeAudio
			position:AVCaptureDevicePositionUnspecified];
		for (AVCaptureDevice *dev in disc.devices) {
			const char *uid = [dev.uniqueID UTF8String];
			const char *name = [dev.localizedName UTF8String];
			int isDef = [dev.uniqueID isEqualToString:defID] ? 1 : 0;
			if (uid && name) {
				cb(ctx, uid, name, isDef);
			}
		}
	}
}

static void *open_sck_audio(OttrDarwinAudio *holder, char *err, int errlen) {
	__block SCShareableContent *content = nil;
	__block NSError *contentErr = nil;
	dispatch_semaphore_t sem = dispatch_semaphore_create(0);
	[SCShareableContent getShareableContentWithCompletionHandler:^(SCShareableContent *c, NSError *e) {
		content = c;
		contentErr = e;
		dispatch_semaphore_signal(sem);
	}];
	if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC)) != 0) {
		set_audio_err(err, errlen, "ScreenCaptureKit audio timed out");
		return NULL;
	}
	if (contentErr || !content || content.displays.count == 0) {
		const char *desc = contentErr ? [[contentErr localizedDescription] UTF8String] : "no display available for system audio";
		set_audio_err(err, errlen, desc);
		return NULL;
	}

	SCDisplay *disp = content.displays[0];
	SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:disp excludingWindows:@[]];

	SCStreamConfiguration *cfg = [[SCStreamConfiguration alloc] init];
	/* Minimal 2x2 @ 1fps video so ScreenCaptureKit only spends resources on audio. */
	cfg.width = 2;
	cfg.height = 2;
	cfg.minimumFrameInterval = CMTimeMake(1, 1);
	cfg.queueDepth = 1;
	cfg.showsCursor = NO;
	cfg.capturesAudio = YES;
	cfg.excludesCurrentProcessAudio = YES;
	cfg.sampleRate = 48000;
	cfg.channelCount = 2;

	SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:cfg delegate:holder];
	NSError *addErr = nil;
	if (![stream addStreamOutput:holder type:SCStreamOutputTypeAudio sampleHandlerQueue:holder->queue error:&addErr]) {
		const char *desc = addErr ? [[addErr localizedDescription] UTF8String] : "failed to add audio output";
		set_audio_err(err, errlen, desc);
		return NULL;
	}

	__block NSError *startErr = nil;
	dispatch_semaphore_t startSem = dispatch_semaphore_create(0);
	[stream startCaptureWithCompletionHandler:^(NSError *e) {
		startErr = e;
		dispatch_semaphore_signal(startSem);
	}];
	if (dispatch_semaphore_wait(startSem, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC)) != 0) {
		set_audio_err(err, errlen, "ScreenCaptureKit audio start timed out");
		return NULL;
	}
	if (startErr) {
		set_audio_err(err, errlen, [[startErr localizedDescription] UTF8String]);
		return NULL;
	}

	holder->scStream = stream;
	return (__bridge_retained void *)holder;
}

static void *open_mic_audio(OttrDarwinAudio *holder, const char *device_id, char *err, int errlen) {
	AVCaptureDevice *dev = nil;
	if (device_id && device_id[0] != '\0') {
		NSString *uid = [NSString stringWithUTF8String:device_id];
		dev = [AVCaptureDevice deviceWithUniqueID:uid];
	}
	if (!dev) {
		dev = [AVCaptureDevice defaultDeviceWithMediaType:AVMediaTypeAudio];
	}
	if (!dev) {
		set_audio_err(err, errlen, "no microphone available");
		return NULL;
	}

	NSError *inErr = nil;
	AVCaptureDeviceInput *input = [AVCaptureDeviceInput deviceInputWithDevice:dev error:&inErr];
	if (!input) {
		const char *desc = inErr ? [[inErr localizedDescription] UTF8String] : "could not open microphone";
		set_audio_err(err, errlen, desc);
		return NULL;
	}

	AVCaptureSession *session = [[AVCaptureSession alloc] init];
	if (![session canAddInput:input]) {
		set_audio_err(err, errlen, "cannot attach microphone input");
		return NULL;
	}
	[session addInput:input];

	AVCaptureAudioDataOutput *output = [[AVCaptureAudioDataOutput alloc] init];
	output.audioSettings = @{
		AVFormatIDKey: @(kAudioFormatLinearPCM),
		AVSampleRateKey: @(48000.0),
		AVLinearPCMBitDepthKey: @(32),
		AVLinearPCMIsFloatKey: @YES,
		AVLinearPCMIsNonInterleaved: @NO,
	};
	[output setSampleBufferDelegate:holder queue:holder->queue];
	if (![session canAddOutput:output]) {
		set_audio_err(err, errlen, "cannot attach microphone audio output");
		return NULL;
	}
	[session addOutput:output];
	[session startRunning];

	holder->avSession = session;
	return (__bridge_retained void *)holder;
}

void *ottr_darwin_audio_open(int loopback, const char *device_id,
	ottr_darwin_pcm_cb cb, uintptr_t ctx, char *err, int errlen) {
	if (!cb) {
		set_audio_err(err, errlen, "missing audio callback");
		return NULL;
	}
	@autoreleasepool {
		OttrDarwinAudio *holder = [[OttrDarwinAudio alloc] init];
		atomic_init(&holder->stopped, 0);
		holder->cb = cb;
		holder->ctx = ctx;
		holder->queue = dispatch_queue_create("ai.ottr.audio", DISPATCH_QUEUE_SERIAL);
		if (loopback) {
			return open_sck_audio(holder, err, errlen);
		}
		return open_mic_audio(holder, device_id, err, errlen);
	}
}

void ottr_darwin_audio_close(void *handle) {
	if (!handle)
		return;
	@autoreleasepool {
		OttrDarwinAudio *holder = (__bridge_transfer OttrDarwinAudio *)handle;
		atomic_store(&holder->stopped, 1);
		if (holder->scStream) {
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			[holder->scStream stopCaptureWithCompletionHandler:^(NSError *e) {
				(void)e;
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC));
			holder->scStream = nil;
		}
		if (holder->avSession) {
			[holder->avSession stopRunning];
			holder->avSession = nil;
		}
	}
}
