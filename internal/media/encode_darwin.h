/* Ottr's macOS encoding bridge: VideoToolbox hardware H.264 + AudioToolbox AAC.
 * Per ADR-0004 (OBS-style GPU-resident recording pipeline), H.264 uses Apple's
 * VideoToolbox hardware encoder with zero-copy CVPixelBufferRef / IOSurface
 * input and automatic BGRA->NV12 conversion in hardware.
 */
#ifndef OTTR_ENCODE_DARWIN_H
#define OTTR_ENCODE_DARWIN_H

#include <stdint.h>

typedef int (*ot_darwin_sample_cb)(uintptr_t ctx, const uint8_t *data, int len,
	int64_t pts_100ns, int key);

void *ottr_vt_h264_open(int width, int height, int fps, int bitrate,
	char *err, int errlen);
int ottr_vt_h264_is_hardware(void *enc);
const char *ottr_vt_h264_backend_info(void *enc);
int ottr_vt_h264_parameter_sets(void *enc, uint8_t *sps, int *sps_len,
	uint8_t *pps, int *pps_len);
int ottr_vt_h264_submit_bgra(void *enc, const uint8_t *bgra, int stride,
	int64_t pts_100ns, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen);
int ottr_vt_h264_submit_pixelbuffer(void *enc, uintptr_t cv_pixel_buffer,
	int64_t pts_100ns, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen);
int ottr_vt_h264_drain(void *enc, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen);
void ottr_vt_h264_close(void *enc);

void *ottr_at_aac_open(int bitrate, char *err, int errlen);
int ottr_at_aac_block_size(void *enc);
int ottr_at_aac_pcm(void *enc, const int16_t *pcm, int frames,
	int64_t pts_100ns, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen);
int ottr_at_aac_drain(void *enc, ot_darwin_sample_cb cb, uintptr_t ctx,
	char *err, int errlen);
void ottr_at_aac_close(void *enc);

#endif
