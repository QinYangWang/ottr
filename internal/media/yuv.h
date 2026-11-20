/* Ottr's colour conversion: BGRA, which the capture delivers, to the NV12 the
 * H.264 encoder takes. */
#ifndef OTTR_YUV_H
#define OTTR_YUV_H

#include <stdint.h>

/* ottr_bgra_to_nv12 converts a tightly packed BGRA picture to NV12: height rows
 * of luma, then half as many rows of interleaved chroma, BT.601 limited range.
 * dst holds width*height*3/2 bytes. */
void ottr_bgra_to_nv12(uint8_t *dst, const uint8_t *src, int width, int height);

#endif
