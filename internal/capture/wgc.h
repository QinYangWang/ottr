/* Ottr's Windows capture bridge: a small C ABI over Windows Graphics Capture
 * and D3D11. Go passes callbacks and an opaque handle, and receives tightly
 * packed BGRA rows with a monotonic timestamp; no C++ or WinRT type crosses.
 */
#ifndef OTTR_WGC_H
#define OTTR_WGC_H

#include <stdint.h>

/* Why a stream could not be opened, for capture's typed errors. */
#define OTTR_ERR_PERMISSION 1
#define OTTR_ERR_SOURCE 2
#define OTTR_ERR_OTHER 3

/* A source is "screen", "display:<monitor handle>" or "window:<hwnd>", the
 * last two in hex: the platform's own identity, not a title or an index. */
typedef void (*ottr_source_cb)(uintptr_t ctx, const char *id, const char *kind,
	const char *name, int width, int height);
typedef void (*ottr_frame_cb)(uintptr_t ctx, const uint8_t *bgra, int width,
	int height, int stride, int64_t pts_ns);
typedef void (*ottr_tex_cb)(uintptr_t ctx, void *d3d11_tex, int width,
	int height, int64_t pts_ns);

int ottr_wgc_list(ottr_source_cb cb, uintptr_t ctx, char *err, int errlen);

void *ottr_wgc_open(const char *id, int cursor, int max_fps, ottr_frame_cb fcb, uintptr_t ctx,
	int *width, int *height, int *code, char *err, int errlen);

/* ottr_wgc_open_shared opens WGC on an existing ID3D11Device (the hardware
 * H.264 encoder's device) for OBS-style zero-copy GPU texture handoff: tcb
 * receives the GPU ID3D11Texture2D* directly at recording FPS, while fcb
 * receives CPU readback frames throttled to preview FPS (<= 5 FPS). */
void *ottr_wgc_open_shared(const char *id, int cursor, int max_fps,
	uintptr_t shared_d3d_device, ottr_tex_cb tcb, ottr_frame_cb fcb, uintptr_t ctx,
	int *width, int *height, int *code, char *err, int errlen);

/* ottr_wgc_share_preview copies frame_tex, an ID3D11Texture2D* of the
 * stream's device, on the GPU into a BGRA8 NT-handle shared texture guarded by
 * an IDXGIKeyedMutex (key 0) and fills handle with the NT handle, which stays
 * valid until ottr_wgc_close; out_w/out_h are its size. Called only from
 * inside the texture callback on the stream's device. */
int ottr_wgc_share_preview(void *stream, void *frame_tex, int width, int height,
	uintptr_t *handle, int *out_w, int *out_h);

/* ottr_wgc_alive reports whether the source an id names still exists: a
 * closed window never ends its stream by itself. */
int ottr_wgc_alive(const char *id);

/* ottr_wgc_close stops the stream; when it returns no callback runs again. */
void ottr_wgc_close(void *stream);

/* ottr_wgc_snapshot captures a single downscaled RGBA thumbnail via lightweight
 * Win32 GDI (PrintWindow / StretchBlt) without creating a D3D11 device or WGC
 * session. Caller frees *out_rgba with free(). */
int ottr_wgc_snapshot(const char *id, int max_w,
	uint8_t **out_rgba, int *out_w, int *out_h);

#endif
