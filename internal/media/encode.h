/* Ottr's Windows encoding bridge: a small C ABI over the Media Foundation
 * H.264 and AAC encoders. Go hands over one NV12 picture or one block of PCM at
 * a time and gets encoded samples back; no COM type crosses the boundary.
 *
 * Why the software MFTs and not the hardware ones: the hardware encoders in
 * this process are all D3D11-aware and asynchronous, so they need a device
 * manager and an event loop before they accept a single frame. That is a phase
 * of its own; these two accept system memory and answer synchronously.
 */
#ifndef OTTR_ENCODE_H
#define OTTR_ENCODE_H

#include <stdint.h>

/* ot_sample_cb receives one encoded sample: pictures as length-prefixed NAL
 * units (what an avc1 sample entry holds), sound as one raw AAC frame. The
 * timestamps are the encoder's, in 100 ns units, and key is set for a picture
 * that can start playback. Return non-zero to stop early. */
typedef int (*ot_sample_cb)(uintptr_t ctx, const uint8_t *data, int len,
	int64_t pts, int key);

/* ottr_h264_open starts the H.264 encoder on the software MFT, at width×height
 * and fps. The picture size must be even. Returns NULL and fills err. */
void *ottr_h264_open(int width, int height, int fps, int bitrate,
	char *err, int errlen);

/* ottr_h264_parameter_sets copies the SPS and PPS the encoder settled on,
 * after at least one frame went through it. Returns 1 when both are known. */
int ottr_h264_parameter_sets(void *enc, uint8_t *sps, int *sps_len,
	uint8_t *pps, int *pps_len);

/* ottr_h264_frame_buffer locks the input picture to fill: the encoder reuses
 * a small ring, so a frame costs no allocation. Returns NULL on failure. */
int ottr_h264_frame_buffer_locked(void *enc, uint8_t **out);

/* ottr_h264_submit_frame encodes the picture filled through the buffer and
 * releases it. */
int ottr_h264_submit_frame(void *enc, int64_t pts, ot_sample_cb cb,
	uintptr_t ctx, char *err, int errlen);

/* ottr_h264_drain gives back what the encoder still holds. */
int ottr_h264_drain(void *enc, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen);

void ottr_h264_close(void *enc);

/* ottr_aac_open starts the AAC-LC encoder at 48 kHz stereo, 1024 frames at a
 * time, and returns the number of bytes a call takes (1024 * 2 channels * 2). */
void *ottr_aac_open(int bitrate, char *err, int errlen);

int ottr_aac_block_size(void *enc);

int ottr_aac_pcm(void *enc, const int16_t *pcm, int frames, int64_t pts,
	ot_sample_cb cb, uintptr_t ctx, char *err, int errlen);

/* ottr_aac_drain pushes the encoder's silence padding out. */
int ottr_aac_drain(void *enc, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen);

void ottr_aac_close(void *enc);

#endif
