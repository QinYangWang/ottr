/* Ottr's poster bridge: the first picture of a media file, decoded by Media
 * Foundation's own source reader. Unlike the encoder bridge this one is
 * synchronous: a still picture needs no event loop and no GPU textures. */
#ifndef OTTR_POSTER_H
#define OTTR_POSTER_H

#include <stdint.h>

/* ottr_poster reads the first picture of the file at path (UTF-16) as tightly
 * packed BGRA, top-down. Returns 1 on success and fills out, width and height;
 * the caller hands out to ottr_poster_free. Returns 0 and fills err on failure,
 * which includes a container no source reader here can open. */
int ottr_poster(const uint16_t *path, uint8_t **out, int *width, int *height,
	char *err, int errlen);

void ottr_poster_free(uint8_t *pixels);

#endif
