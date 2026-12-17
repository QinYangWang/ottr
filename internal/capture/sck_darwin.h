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
/* ottr_sck_end_cb reports a stream the system stopped on its own: the recorded
 * window closed, or the display it was on went away. Never called for a close
 * ottr_sck_close asked for. */
typedef void (*ottr_sck_end_cb)(uintptr_t ctx, const char *msg, int code);

/* ottr_sck_list returns 0, or an OTTR_SCK_ERR_* code with err filled in. */
int ottr_sck_list(ottr_sck_source_cb cb, uintptr_t ctx, char *err, int errlen);

void *ottr_sck_open(const char *id, int cursor, int max_fps,
	ottr_sck_pb_cb pbcb, ottr_sck_frame_cb fcb, ottr_sck_end_cb endcb,
	uintptr_t ctx, int *width, int *height, int *code, char *err, int errlen);

void ottr_sck_close(void *stream);

/* ottr_sck_iosurface_from_pixel_buffer returns a retained IOSurfaceRef of a
 * CVPixelBufferRef's backing surface, or NULL when it has none. The caller
 * takes the reference; mygo's native.Texture.Present consumes one. */
void *ottr_sck_iosurface_from_pixel_buffer(void *cv_pixel_buffer);

/* ottr_sck_snapshot grabs a single downscaled RGBA thumbnail via
 * SCScreenshotManager (macOS 14+) without opening an SCStream. Caller frees
 * *out_rgba with free(). */
int ottr_sck_snapshot(const char *id, int max_w,
	uint8_t **out_rgba, int *out_w, int *out_h);

#endif
