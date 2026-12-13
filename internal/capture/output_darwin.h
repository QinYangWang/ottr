#pragma once

#include <CoreAudio/CoreAudio.h>
#include <stdint.h>
#include <stddef.h>

typedef struct ottr_output ottr_output;
typedef void (*ottr_output_cb)(uintptr_t, char *, char *, int);
void ottr_list_outputs(ottr_output_cb, uintptr_t);
OSStatus ottr_output_format(const char *, AudioDeviceID *, UInt32 *, UInt32 *);
OSStatus ottr_output_start(AudioDeviceID, UInt32, UInt32, const float *, size_t, ottr_output **);
int ottr_output_finished(ottr_output *);
int ottr_output_running(ottr_output *);
void ottr_output_close(ottr_output *);
