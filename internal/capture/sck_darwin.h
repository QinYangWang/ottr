/* Ottr's macOS capture bridge: ScreenCaptureKit (macOS 12.3+).
 * Delivers zero-copy IOSurface-backed CVPixelBufferRef directly to VideoToolbox
 * on the hardware recording path (ADR-0004), and BGRA rows for live preview.
 */
#ifndef OTTR_SCK_DARWIN_H
#define OTTR_SCK_DARWIN_H

#include <stdint.h>

#define OTTR_SCK_ERR_PERMISSION 1
#define OTTR_SCK_ERR_SOURCE 2
#define OTTR_SCK_ERR_OTHER 3

typedef void (*ottr_sck_source_cb)(uintptr_t ctx, const char *id, const char *kind,
	const char *name, int width, int height);
typedef void (*ottr_sck_frame_cb)(uintptr_t ctx, const uint8_t *bgra, int width,
	int height, int stride, int64_t pts_ns);
typedef void (*ottr_sck_pb_cb)(uintptr_t ctx, void *cv_pixel_buffer, int width,
	int height, int64_t pts_ns);

/* ottr_sck_list returns 0, or an OTTR_SCK_ERR_* code with err filled in. */
int ottr_sck_list(ottr_sck_source_cb cb, uintptr_t ctx, char *err, int errlen);

/* Screen Recording (TCC) access: preflight never prompts; request shows the
 * system prompt once and registers the app in System Settings. Both return 1
 * when access is granted. */
int ottr_sck_screen_access(void);
int ottr_sck_request_screen_access(void);

void *ottr_sck_open(const char *id, int cursor, int max_fps,
	ottr_sck_pb_cb pbcb, ottr_sck_frame_cb fcb, uintptr_t ctx,
	int *width, int *height, int *code, char *err, int errlen);

void ottr_sck_close(void *stream);

/* ottr_sck_snapshot grabs a single downscaled RGBA thumbnail via
 * SCScreenshotManager (macOS 14+) without opening an SCStream. Caller frees
 * *out_rgba with free(). */
int ottr_sck_snapshot(const char *id, int max_w,
	uint8_t **out_rgba, int *out_w, int *out_h);

#endif
