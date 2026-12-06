/* Ottr's Windows encoding bridge: a small C ABI over the Media Foundation
 * H.264 and AAC encoders. Go hands over one BGRA or NV12 picture or one block
 * of PCM at a time and gets encoded samples back; no COM type crosses the
 * boundary.
 *
 * Per ADR-0004 (OBS-style GPU-resident recording pipeline), H.264 prefers a
 * hardware D3D11 async MFT (NVENC / Intel QSV / AMD AMF) with GPU
 * ID3D11VideoProcessor BGRA->NV12 conversion, and falls back transparently to
 * the synchronous software MFT when no hardware encoder is usable.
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

/* ottr_h264_open starts the H.264 encoder (hardware D3D11 async MFT first,
 * automatic fallback to software MFT) at width×height and fps. The picture
 * size must be even. Returns NULL and fills err. */
void *ottr_h264_open(int width, int height, int fps, int bitrate,
	char *err, int errlen);

/* ottr_h264_is_hardware reports 1 when the encoder is running on a hardware
 * D3D11 MFT with GPU BGRA->NV12 conversion, or 0 on the software fallback. */
int ottr_h264_is_hardware(void *enc);

/* ottr_h264_backend_info returns a short static/owned diagnostic string naming
 * the active backend or why hardware encoding fell back to software. */
const char *ottr_h264_backend_info(void *enc);

/* ottr_h264_parameter_sets copies the SPS and PPS the encoder settled on,
 * after at least one frame went through it. Returns 1 when both are known. */
int ottr_h264_parameter_sets(void *enc, uint8_t *sps, int *sps_len,
	uint8_t *pps, int *pps_len);

/* ottr_h264_frame_buffer_locked locks the NV12 input picture to fill (used on
 * the software path): the encoder reuses a small ring, so a frame costs no
 * allocation. */
int ottr_h264_frame_buffer_locked(void *enc, uint8_t **out);

/* ottr_h264_submit_frame encodes the NV12 picture filled through the buffer
 * and releases it. */
int ottr_h264_submit_frame(void *enc, int64_t pts, ot_sample_cb cb,
	uintptr_t ctx, char *err, int errlen);

/* ottr_h264_submit_bgra uploads a tightly packed BGRA picture to GPU memory,
 * converts BGRA->NV12 on the GPU via ID3D11VideoProcessor, and submits it to
 * the hardware H.264 MFT. Only valid when ottr_h264_is_hardware(enc) == 1. */
int ottr_h264_submit_bgra(void *enc, const uint8_t *bgra, int stride,
	int64_t pts, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen);

/* ottr_h264_d3d_device returns the encoder's ID3D11Device* when hardware
 * encoding is active (for OBS-style zero-copy WGC capture sharing), or NULL. */
void *ottr_h264_d3d_device(void *enc);

/* ottr_h264_submit_d3d11_texture copies a GPU ID3D11Texture2D on the same
 * D3D11 device directly into the encoder's GPU BGRA surface (no CPU readback),
 * converts BGRA->NV12 on the GPU, and submits it to the hardware H.264 MFT. */
int ottr_h264_submit_d3d11_texture(void *enc, uintptr_t tex, int src_w, int src_h,
	int64_t pts, ot_sample_cb cb, uintptr_t ctx, char *err, int errlen);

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
