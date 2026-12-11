#ifndef OTTR_AUDIO_DARWIN_H
#define OTTR_AUDIO_DARWIN_H

#include <stdint.h>

typedef void (*ottr_darwin_mic_cb)(uintptr_t ctx, const char *id, const char *name, int is_default);
typedef void (*ottr_darwin_pcm_cb)(uintptr_t ctx, const float *samples, int frames, int rate, int channels);

void ottr_darwin_list_mics(ottr_darwin_mic_cb cb, uintptr_t ctx);
void *ottr_darwin_audio_open(int loopback, const char *device_id,
	ottr_darwin_pcm_cb cb, uintptr_t ctx, char *err, int errlen);
void ottr_darwin_audio_close(void *handle);

#endif
