//go:build darwin && cgo

#import <AppKit/AppKit.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <IOSurface/IOSurface.h>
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
	// Standalone CLI processes (such as cmd/ottr-capture) do not boot an
	// NSApplication run loop; initialize CoreGraphics/AppKit so
	// SCContentFilter window capture does not abort in CGS_REQUIRE_INIT.
	(void)CGMainDisplayID();
	NSApplicationLoad();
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
			// SCStreamErrorUserDeclined (-3801): Screen Recording is denied in TCC.
			if (code && reqErr && (reqErr.code == -3801 || !CGPreflightScreenCaptureAccess())) {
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

/* CoreGraphics' on-screen list entry for one window, or nil when the window is
 * not on screen at all (minimized, hidden, on another Space, or an off-screen
 * parked helper window at (0,456)). */
static NSDictionary *cg_window_info(CGWindowID wid) {
	CFArrayRef arr = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, wid);
	if (!arr) return nil;
	NSDictionary *d = nil;
	if (CFArrayGetCount(arr) > 0) {
		d = [(__bridge id)CFArrayGetValueAtIndex(arr, 0) copy];
	}
	CFRelease(arr);
	return d;
}

/* Shared window eligibility policy. SCWindow.isOnScreen alone misses some
 * helper/transparent states, so cross-check CoreGraphics' on-screen entry for
 * alpha and sharing state, and drop tiny system helper surfaces and services
 * that show up as blank or black cards. */
static BOOL ottr_window_allowed(SCWindow *w, NSDictionary *info, pid_t selfPid) {
	if (!w || w.windowLayer != 0 || !w.isOnScreen) return NO;
	if (w.frame.size.width < 96 || w.frame.size.height < 72) return NO;
	if (w.owningApplication && w.owningApplication.processID == selfPid) return NO;
	if (!info) return NO;

	NSNumber *onscreen = info[(__bridge id)kCGWindowIsOnscreen];
	if (onscreen && !onscreen.boolValue) return NO;
	NSNumber *alpha = info[(__bridge id)kCGWindowAlpha];
	if (alpha && alpha.doubleValue <= 0.05) return NO;
	NSNumber *sharing = info[(__bridge id)kCGWindowSharingState];
	if (sharing && sharing.intValue == kCGWindowSharingNone) return NO;

	NSString *appName = w.owningApplication ? w.owningApplication.applicationName : nil;
	if (appName.length > 0) {
		if ([appName isEqualToString:@"CursorUIViewService"] ||
			[appName isEqualToString:@"loginwindow"] ||
			[appName isEqualToString:@"CoreServicesUIAgent"] ||
			[appName hasPrefix:@"Open and Save Panel Service"]) {
			return NO;
		}
	}
	return YES;
}

int ottr_sck_list(ottr_sck_source_cb cb, uintptr_t ctx, char *err, int errlen) {
	@autoreleasepool {
		int code = 0;
		SCShareableContent *content = fetch_shareable_content(&code, err, errlen);
		if (!content) return code ? code : OTTR_SCK_ERR_OTHER;
		int idx = 0;
		for (SCDisplay *d in content.displays) {
			idx++;
			char idbuf[64], namebuf[64];
			snprintf(idbuf, sizeof(idbuf), "display:%u", (unsigned)d.displayID);
			snprintf(namebuf, sizeof(namebuf), "Display %d", idx);
			if (cb) cb(ctx, idbuf, "display", namebuf, (int)d.width, (int)d.height);
		}
		pid_t selfPid = getpid();
		CFArrayRef cgList = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID);
		NSMutableDictionary<NSNumber *, NSDictionary *> *cgByID = [NSMutableDictionary dictionary];
		if (cgList) {
			for (id item in (__bridge NSArray *)cgList) {
				NSDictionary *d = (NSDictionary *)item;
				NSNumber *num = d[(__bridge id)kCGWindowNumber];
				if (num) cgByID[num] = d;
			}
			CFRelease(cgList);
		}
		for (SCWindow *w in content.windows) {
			NSDictionary *info = cgByID[@((unsigned)w.windowID)];
			if (!ottr_window_allowed(w, info, selfPid)) continue;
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
	ottr_sck_end_cb endcb;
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
		/* Throttle CPU preview readback to <= 5 FPS. */
		if (!fcb || (last_preview_ns != 0 && (pts_ns - last_preview_ns) < 200000000LL)) {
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

/* The system ended the stream by itself — on macOS 12.3+ the recorded window
 * closed or its display went away (-3815). Tell the Go side so the recording is
 * finished and kept, the way a closed window ends one on Windows. A stop that
 * ottr_sck_close asked for sets closing first and is not reported. The lock is
 * held across the call, as the sample callback does, so Close cannot release
 * the handle under it. */
- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
	(void)stream;
	pthread_mutex_lock(&lock);
	if (closing || !endcb) {
		pthread_mutex_unlock(&lock);
		return;
	}
	NSString *msg = error ? error.localizedDescription : nil;
	int code = error ? (int)error.code : 0;
	endcb(ctx, msg ? [msg UTF8String] : "", code);
	pthread_mutex_unlock(&lock);
}

@end

typedef struct {
	void *stream_obj;
	void *output_obj;
	dispatch_queue_t queue;
} OttrSCKHandle;

void *ottr_sck_open(const char *id, int cursor, int max_fps,
	ottr_sck_pb_cb pbcb, ottr_sck_frame_cb fcb, ottr_sck_end_cb endcb,
	uintptr_t ctx, int *width, int *height, int *code, char *err, int errlen) {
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
						if (!ottr_window_allowed(win, cg_window_info(win.windowID), getpid())) {
							if (code) *code = OTTR_SCK_ERR_SOURCE;
							set_sck_err(err, errlen, @"window is minimized, hidden or protected");
							return NULL;
						}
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
			out->endcb = endcb;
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

void *ottr_sck_iosurface_from_pixel_buffer(void *pb) {
	if (!pb) return NULL;
	IOSurfaceRef surface = CVPixelBufferGetIOSurface((CVPixelBufferRef)pb);
	if (!surface) return NULL;
	CFRetain(surface);
	return (void *)surface;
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

int ottr_sck_snapshot(const char *id, int max_w,
	uint8_t **out_rgba, int *out_w, int *out_h) {
	if (!id || !out_rgba || !out_w || !out_h) return -1;
	*out_rgba = NULL;
	*out_w = 0;
	*out_h = 0;
	if (max_w <= 0) max_w = 320;
	@autoreleasepool {
		if (@available(macOS 14.0, *)) {
			SCShareableContent *content = fetch_shareable_content(NULL, NULL, 0);
			if (!content) return -1;
			SCContentFilter *filter = nil;
			int sw = 0, sh = 0;
			if (!id[0] || strcmp(id, "screen") == 0) {
				SCDisplay *d = content.displays.firstObject;
				if (d) {
					filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
					sw = (int)d.width;
					sh = (int)d.height;
				}
			} else if (strncmp(id, "display:", 8) == 0) {
				unsigned want = (unsigned)strtoul(id + 8, NULL, 10);
				for (SCDisplay *d in content.displays) {
					if ((unsigned)d.displayID == want) {
						filter = [[SCContentFilter alloc] initWithDisplay:d excludingWindows:@[]];
						sw = (int)d.width;
						sh = (int)d.height;
						break;
					}
				}
			} else if (strncmp(id, "window:", 7) == 0) {
				unsigned want = (unsigned)strtoul(id + 7, NULL, 10);
				for (SCWindow *win in content.windows) {
					if ((unsigned)win.windowID == want) {
						if (!ottr_window_allowed(win, cg_window_info(win.windowID), getpid())) {
							return -1;
						}
						filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:win];
						sw = (int)win.frame.size.width;
						sh = (int)win.frame.size.height;
						break;
					}
				}
			}
			if (!filter || sw < 4 || sh < 4) return -1;

			int dw = sw, dh = sh;
			if (dw > max_w) {
				dw = max_w;
				dh = (sh * max_w) / sw;
				if (dh < 1) dh = 1;
			}
			SCStreamConfiguration *cfg = [[SCStreamConfiguration alloc] init];
			cfg.width = (size_t)dw;
			cfg.height = (size_t)dh;
			cfg.showsCursor = NO;

			__block CGImageRef captured = NULL;
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			[SCScreenshotManager captureImageWithFilter:filter configuration:cfg completionHandler:^(CGImageRef img, NSError *e) {
				(void)e;
				if (img) captured = CGImageRetain(img);
				dispatch_semaphore_signal(sem);
			}];
			if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(2 * NSEC_PER_SEC))) != 0 || !captured) {
				if (captured) CGImageRelease(captured);
				return -1;
			}

			int iw = (int)CGImageGetWidth(captured);
			int ih = (int)CGImageGetHeight(captured);
			if (iw <= 0 || ih <= 0) {
				CGImageRelease(captured);
				return -1;
			}
			size_t n = (size_t)iw * (size_t)ih * 4;
			uint8_t *rgba = (uint8_t *)calloc(1, n);
			if (!rgba) {
				CGImageRelease(captured);
				return -1;
			}
			CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
			CGContextRef ctx = CGBitmapContextCreate(rgba, (size_t)iw, (size_t)ih, 8, (size_t)iw * 4, cs,
				kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big);
			CGColorSpaceRelease(cs);
			if (!ctx) {
				free(rgba);
				CGImageRelease(captured);
				return -1;
			}
			CGContextDrawImage(ctx, CGRectMake(0, 0, iw, ih), captured);
			CGContextRelease(ctx);
			CGImageRelease(captured);

			*out_rgba = rgba;
			*out_w = iw;
			*out_h = ih;
			return 0;
		}
		return -1;
	}
}
