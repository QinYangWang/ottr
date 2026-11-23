/* Ottr's GPU colour conversion: BGRA to the two NV12 planes with a pixel
 * shader, so that no picture has to pass through the CPU on its way to the
 * hardware encoder. */
#ifndef OTTR_GPU_CONVERT_H
#define OTTR_GPU_CONVERT_H

#include <stdint.h>

/* ottr_gpu_convert_ok reports whether a D3D11 device and the shaders came up.
 * When it does not, the caller falls back to the CPU conversion. */
int ottr_gpu_convert_ok(char *err, int errlen);

/* ottr_gpu_convert_into converts with the shader and leaves the result in an
 * NV12 texture, for an encoder that takes one. Returns 1 on success. */
int ottr_gpu_convert_into(const uint8_t *bgra, int width, int height,
	char *err, int errlen);

/* ottr_gpu_convert_readback converts and copies the planes back out, which is
 * what a test needs to check the shader against the CPU arithmetic. */
int ottr_gpu_convert_readback(uint8_t *nv12, const uint8_t *bgra, int width,
	int height, char *err, int errlen);

/* ottr_gpu_convert_texture returns the NV12 texture the last conversion wrote,
 * as an ID3D11Texture2D *. */
void *ottr_gpu_convert_texture(void);

void ottr_gpu_convert_close(void);

#endif
