//go:build darwin && cgo

#import <CoreGraphics/CoreGraphics.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <dispatch/dispatch.h>
#import <pthread.h>
#import <stdio.h>
#import <stdlib.h>
#import <string.h>
#import <unistd.h>

#include "sck_darwin.h"

static void set_sck_err(char *err, int errlen, NSString *msg) {
	if (!err || errlen <= 0) return;
	const char *s = msg ? [msg UTF8String] : "ScreenCaptureKit error";
	snprintf(err, (size_t)errlen, "%s", s ? s : "ScreenCaptureKit error");
}

static SCShareableContent *fetch_shareable_content(int *code, char *err, int errlen) {
	if (code) *code = OTTR_SCK_ERR_OTHER;
	if (@available(macOS 12.3, *)) {
		__block SCShareableContent *content = nil;
		__block NSError *reqErr = nil;
		dispatch_semaphore_t sem = dispatch_semaphore_create(0);
		[SCShareableContent getShareableContentExcludingDesktopWindows:YES
			onScreenWindowsOnly:NO
			completionHandler:^(SCShareableContent *sc, NSError *e) {
				content = sc;
				reqErr = e;
				dispatch_semaphore_signal(sem);
			}];
		dispatch_time_t deadline = dispatch_time(DISPATCH_TIME_NOW, (int64_t)(5 * NSEC_PER_SEC));
		if (dispatch_semaphore_wait(sem, deadline) != 0) {
			set_sck_err(err, errlen, @"ScreenCaptureKit timed out");
			return nil;
		}
		if (reqErr || !content) {
			if (code && reqErr && reqErr.code == -3801) {
				*code = OTTR_SCK_ERR_PERMISSION;
			}
			set_sck_err(err, errlen, reqErr ? reqErr.localizedDescription : @"no shareable content");
			return nil;
		}
		return content;
	}
	set_sck_err(err, errlen, @"ScreenCaptureKit requires macOS 12.3+");
	return nil;
}

int ottr_sck_list(ottr_sck_source_cb cb, uintptr_t ctx, char *err, int errlen) {
	@autoreleasepool {
		int code = 0;
		SCShareableContent *content = fetch_shareable_content(&code, err, errlen);
		if (!content) return -1;
		int idx = 0;
		for (SCDisplay *d in content.displays) {
			idx++;
			char idbuf[64], namebuf[64];
			snprintf(idbuf, sizeof(idbuf), "display:%u", (unsigned)d.displayID);
			snprintf(namebuf, sizeof(namebuf), "Display %d", idx);
			if (cb) cb(ctx, idbuf, "display", namebuf, (int)d.width, (int)d.height);
		}
		pid_t selfPid = getpid();
		for (SCWindow *w in content.windows) {
			if (w.windowLayer != 0) continue;
			if (w.frame.size.width < 64 || w.frame.size.height < 64) continue;
			if (w.owningApplication && w.owningApplication.processID == selfPid) continue;
			NSString *appName = w.owningApplication ? w.owningApplication.applicationName : nil;
			NSString *title = w.title;
			NSString *label = nil;
			if (title && title.length > 0 && appName && appName.length > 0) {
				if ([title rangeOfString:appName options:NSCaseInsensitiveSearch].location != NSNotFound) {
					label = title;
				} else {
					label = [NSString stringWithFormat:@"%@ — %@", appName, title];
				}
			} else if (title && title.length > 0) {
				label = title;
			} else if (appName && appName.length > 0) {
				label = appName;
			}
			if (!label || label.length == 0) continue;
			char idbuf[64];
			snprintf(idbuf, sizeof(idbuf), "window:%u", (unsigned)w.windowID);
			if (cb) {
				cb(ctx, idbuf, "window", [label UTF8String],
					(int)w.frame.size.width, (int)w.frame.size.height);
			}
		}
		return 0;
	}
}

API_AVAILABLE(macos(12.3))
@interface OttrSCKOutput : NSObject <SCStreamOutput, SCStreamDelegate> {
@public
	pthread_mutex_t lock;
	int closing;
	ottr_sck_pb_cb pbcb;
	ottr_sck_frame_cb fcb;
	uintptr_t ctx;
	int64_t last_preview_ns;
}
@end

@implementation OttrSCKOutput

- (instancetype)init {
	self = [super init];
	if (self) {
		pthread_mutex_init(&lock, NULL);
	}
	return self;
}

- (void)dealloc {
	pthread_mutex_destroy(&lock);
}

- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer
	ofType:(SCStreamOutputType)type {
	(void)stream;
	if (type != SCStreamOutputTypeScreen || !sampleBuffer || !CMSampleBufferIsValid(sampleBuffer)) {
		return;
	}
	CVImageBufferRef img = CMSampleBufferGetImageBuffer(sampleBuffer);
	if (!img) return;

	CMTime pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer);
	int64_t pts_ns = 0;
	if (CMTIME_IS_VALID(pts) && pts.timescale > 0) {
		pts_ns = (int64_t)((double)pts.value * 1000000000.0 / (double)pts.timescale);
	}

	int w = (int)CVPixelBufferGetWidth(img);
	int h = (int)CVPixelBufferGetHeight(img);
	if (w <= 0 || h <= 0) return;

	pthread_mutex_lock(&lock);
	if (closing) {
		pthread_mutex_unlock(&lock);
		return;
	}
	if (pbcb) {
		/* Zero-copy GPU/IOSurface handoff directly to VideoToolbox. */
		pbcb(ctx, (void *)img, w, h, pts_ns);
		/* Throttle CPU preview readback to <= 10 FPS. */
		if (!fcb || (last_preview_ns != 0 && (pts_ns - last_preview_ns) < 100000000LL)) {
			pthread_mutex_unlock(&lock);
			return;
		}
		last_preview_ns = pts_ns;
	}
	if (fcb) {
		if (CVPixelBufferLockBaseAddress(img, kCVPixelBufferLock_ReadOnly) == kCVReturnSuccess) {
			const uint8_t *base = (const uint8_t *)CVPixelBufferGetBaseAddress(img);
			int stride = (int)CVPixelBufferGetBytesPerRow(img);
			if (base && stride > 0) {
				fcb(ctx, base, w, h, stride, pts_ns);
			}
			CVPixelBufferUnlockBaseAddress(img, kCVPixelBufferLock_ReadOnly);
		}
	}
	pthread_mutex_unlock(&lock);
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
	(void)stream;
	(void)error;
}

@end

typedef struct {
	void *stream_obj;
	void *output_obj;
	dispatch_queue_t queue;
} OttrSCKHandle;

void *ottr_sck_open(const char *id, int cursor, int max_fps,
	ottr_sck_pb_cb pbcb, ottr_sck_frame_cb fcb, uintptr_t ctx,
	int *width, int *height, int *code, char *err, int errlen) {
	@autoreleasepool {
		if (@available(macOS 12.3, *)) {
			SCShareableContent *content = fetch_shareable_content(code, err, errlen);
			if (!content) return NULL;

			SCContentFilter *filter = nil;
			int w = 0, h = 0;

			if (!id || !id[0] || strcmp(id, "screen") == 0) {
				SCDisplay *d = content.displays.firstObject;
				if (!d) {
					if (code) *code = OTTR_SCK_ERR_SOURCE;
					set_sck_err(err, errlen, @"no display available");
					return NULL;
				}
				filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
				w = (int)d.width;
				h = (int)d.height;
			} else if (strncmp(id, "display:", 8) == 0) {
				unsigned want = (unsigned)strtoul(id + 8, NULL, 10);
				for (SCDisplay *d in content.displays) {
					if ((unsigned)d.displayID == want) {
						filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
						w = (int)d.width;
						h = (int)d.height;
						break;
					}
				}
			} else if (strncmp(id, "window:", 7) == 0) {
				unsigned want = (unsigned)strtoul(id + 7, NULL, 10);
				for (SCWindow *win in content.windows) {
					if ((unsigned)win.windowID == want) {
						filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:win];
						w = (int)win.frame.size.width;
						h = (int)win.frame.size.height;
						break;
					}
				}
			}

			if (!filter || w <= 0 || h <= 0) {
				if (code) *code = OTTR_SCK_ERR_SOURCE;
				set_sck_err(err, errlen, @"capture source is not available");
				return NULL;
			}

			SCStreamConfiguration *cfg = [[SCStreamConfiguration alloc] init];
			cfg.width = (size_t)(w & ~1);
			cfg.height = (size_t)(h & ~1);
			cfg.pixelFormat = kCVPixelFormatType_32BGRA;
			cfg.showsCursor = cursor != 0;
			cfg.queueDepth = 2; /* Bounded IOSurface pool for minimal VRAM/RAM */
			if (max_fps > 0) {
				cfg.minimumFrameInterval = CMTimeMake(1, max_fps);
			}

			OttrSCKOutput *out = [[OttrSCKOutput alloc] init];
			out->pbcb = pbcb;
			out->fcb = fcb;
			out->ctx = ctx;

			SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:cfg delegate:out];
			dispatch_queue_t q = dispatch_queue_create("ottr.sck.capture", DISPATCH_QUEUE_SERIAL);
			NSError *addErr = nil;
			if (![stream addStreamOutput:out type:SCStreamOutputTypeScreen sampleHandlerQueue:q error:&addErr]) {
				set_sck_err(err, errlen, addErr ? addErr.localizedDescription : @"addStreamOutput failed");
				return NULL;
			}

			__block NSError *startErr = nil;
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			[stream startCaptureWithCompletionHandler:^(NSError *e) {
				startErr = e;
				dispatch_semaphore_signal(sem);
			}];
			dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(5 * NSEC_PER_SEC)));
			if (startErr) {
				if (code && startErr.code == -3801) *code = OTTR_SCK_ERR_PERMISSION;
				set_sck_err(err, errlen, startErr.localizedDescription);
				return NULL;
			}

			if (width) *width = (int)cfg.width;
			if (height) *height = (int)cfg.height;

			OttrSCKHandle *hnd = (OttrSCKHandle *)calloc(1, sizeof(OttrSCKHandle));
			hnd->stream_obj = (__bridge_retained void *)stream;
			hnd->output_obj = (__bridge_retained void *)out;
			hnd->queue = q;
			return hnd;
		}
		if (code) *code = OTTR_SCK_ERR_OTHER;
		set_sck_err(err, errlen, @"ScreenCaptureKit requires macOS 12.3+");
		return NULL;
	}
}

void ottr_sck_close(void *ptr) {
	if (!ptr) return;
	@autoreleasepool {
		OttrSCKHandle *hnd = (OttrSCKHandle *)ptr;
		if (@available(macOS 12.3, *)) {
			OttrSCKOutput *out = (__bridge_transfer OttrSCKOutput *)hnd->output_obj;
			SCStream *stream = (__bridge_transfer SCStream *)hnd->stream_obj;
			if (out) {
				pthread_mutex_lock(&out->lock);
				out->closing = 1;
				pthread_mutex_unlock(&out->lock);
			}
			if (stream) {
				dispatch_semaphore_t sem = dispatch_semaphore_create(0);
				[stream stopCaptureWithCompletionHandler:^(NSError *e) {
					(void)e;
					dispatch_semaphore_signal(sem);
				}];
				dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(2 * NSEC_PER_SEC)));
			}
		}
		free(hnd);
	}
}
