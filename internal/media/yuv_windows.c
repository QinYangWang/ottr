/* Ottr's BGRA to NV12 conversion. See yuv.h.
 *
 * It lives in C because this is the one step that touches every pixel of every
 * frame and the C compiler vectorises a plain loop that Go does not: measured at
 * 5.4 ms a frame for 1080p in Go, and about a fifth of that here.
 */
#include "yuv.h"

void ottr_bgra_to_nv12(uint8_t *dst, const uint8_t *src, int width, int height)
{
	uint8_t *luma = dst;
	uint8_t *chroma = dst + (size_t)width * (size_t)height;
	for (int y = 0; y < height; y++) {
		const uint8_t *row = src + (size_t)y * (size_t)width * 4;
		uint8_t *out = luma + (size_t)y * (size_t)width;
		for (int x = 0; x < width; x++) {
			int b = row[x * 4 + 0];
			int g = row[x * 4 + 1];
			int r = row[x * 4 + 2];
			out[x] = (uint8_t)(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
		}
	}
	for (int y = 0; y < height / 2; y++) {
		const uint8_t *top = src + (size_t)(2 * y) * (size_t)width * 4;
		const uint8_t *bottom = src + (size_t)(2 * y + 1) * (size_t)width * 4;
		uint8_t *out = chroma + (size_t)y * (size_t)width;
		for (int x = 0; x < width / 2; x++) {
			int i = x * 8; /* the first pixel of the pair */
			int b = top[i] + bottom[i];
			int g = top[i + 1] + bottom[i + 1];
			int r = top[i + 2] + bottom[i + 2];
			out[2 * x] = (uint8_t)(((-38 * r - 74 * g + 112 * b + 256) >> 9) + 128);
			out[2 * x + 1] = (uint8_t)(((112 * r - 94 * g - 18 * b + 256) >> 9) + 128);
		}
	}
}
