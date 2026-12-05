//go:build darwin && cgo

#import <AVFoundation/AVFoundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreMedia/CoreMedia.h>
#import <Foundation/Foundation.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void set_poster_err(char *buf, int len, const char *msg) {
	if (!buf || len <= 0)
		return;
	snprintf(buf, (size_t)len, "poster: %s", msg ? msg : "unknown error");
}

int ottr_poster_darwin(const char *path, uint8_t **out, int *width, int *height,
	char *err, int errlen) {
	if (!path || !out || !width || !height) {
		set_poster_err(err, errlen, "invalid arguments");
		return 0;
	}
	*out = NULL;
	*width = 0;
	*height = 0;

	@autoreleasepool {
		NSString *nsPath = [NSString stringWithUTF8String:path];
		if (!nsPath) {
			set_poster_err(err, errlen, "invalid UTF-8 path");
			return 0;
		}
		NSURL *url = [NSURL fileURLWithPath:nsPath];
		AVURLAsset *asset = [AVURLAsset URLAssetWithURL:url options:nil];
		if (!asset) {
			set_poster_err(err, errlen, "could not open media asset");
			return 0;
		}

		AVAssetImageGenerator *gen = [AVAssetImageGenerator assetImageGeneratorWithAsset:asset];
		gen.appliesPreferredTrackTransform = YES;
		gen.requestedTimeToleranceBefore = kCMTimeZero;
		gen.requestedTimeToleranceAfter = kCMTimePositiveInfinity;

		__block CGImageRef cgImg = NULL;
		__block NSError *nsErr = nil;
		if (@available(macOS 13.0, *)) {
			dispatch_semaphore_t sem = dispatch_semaphore_create(0);
			[gen generateCGImageAsynchronouslyForTime:kCMTimeZero
				completionHandler:^(CGImageRef image, CMTime actualTime, NSError *error) {
					(void)actualTime;
					if (image)
						cgImg = CGImageRetain(image);
					nsErr = error;
					dispatch_semaphore_signal(sem);
				}];
			dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER);
		} else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
			cgImg = [gen copyCGImageAtTime:kCMTimeZero actualTime:NULL error:&nsErr];
#pragma clang diagnostic pop
		}
		if (!cgImg) {
			const char *desc = nsErr ? [[nsErr localizedDescription] UTF8String] : "no picture";
			set_poster_err(err, errlen, desc);
			return 0;
		}

		size_t w = CGImageGetWidth(cgImg);
		size_t h = CGImageGetHeight(cgImg);
		if (w == 0 || h == 0) {
			CGImageRelease(cgImg);
			set_poster_err(err, errlen, "the picture has no size");
			return 0;
		}

		size_t bytes = w * h * 4;
		uint8_t *pixels = (uint8_t *)calloc(1, bytes);
		if (!pixels) {
			CGImageRelease(cgImg);
			set_poster_err(err, errlen, "out of memory");
			return 0;
		}

		CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
		CGContextRef ctx = CGBitmapContextCreate(
			pixels, w, h, 8, w * 4, cs,
			kCGImageAlphaNoneSkipLast | kCGBitmapByteOrder32Big);
		CGColorSpaceRelease(cs);
		if (!ctx) {
			free(pixels);
			CGImageRelease(cgImg);
			set_poster_err(err, errlen, "could not create bitmap context");
			return 0;
		}

		CGContextDrawImage(ctx, CGRectMake(0, 0, (CGFloat)w, (CGFloat)h), cgImg);
		CGContextRelease(ctx);
		CGImageRelease(cgImg);

		*out = pixels;
		*width = (int)w;
		*height = (int)h;
		return 1;
	}
}

void ottr_poster_darwin_free(uint8_t *pixels) {
	free(pixels);
}
