/* Ottr's audio decoding bridge: the sound of a media file, decoded by Media
 * Foundation's own source reader into interleaved 32-bit float samples. It is
 * the fallback for what the Go decoders refuse, HE-AAC above all. A handle is
 * used from one thread, the one that opened it. */
#ifndef OTTR_AUDIO_H
#define OTTR_AUDIO_H

#include <stdint.h>

typedef struct ottr_audio ottr_audio;

/* ottr_audio_open opens the first audio stream of the file at path (UTF-16)
 * and reports its rate and channels. NULL and err on failure. */
ottr_audio *ottr_audio_open(const uint16_t *path, int *rate, int *channels,
	char *err, int errlen);

/* ottr_audio_read decodes the next buffer: it returns how many frames *out
 * holds, valid until the next call, 0 at the end of the stream and -1 with err
 * on failure. */
int ottr_audio_read(ottr_audio *a, const float **out, char *err, int errlen);

void ottr_audio_close(ottr_audio *a);

#endif
