#import "output_darwin.h"
#import <AudioUnit/AudioUnit.h>
#import <CoreAudio/HostTime.h>
#import <CoreFoundation/CoreFoundation.h>
#import <stdatomic.h>
#import <stdlib.h>
#import <string.h>

struct ottr_output {
    AudioUnit unit;
    float *samples;
    size_t count, offset;
    UInt32 rate;
    _Atomic uint64_t endTime;
};

static AudioObjectPropertyAddress property(AudioObjectPropertySelector selector, AudioObjectPropertyScope scope) {
    return (AudioObjectPropertyAddress){selector, scope, kAudioObjectPropertyElementMain};
}

static AudioDeviceID default_output(void) {
    AudioDeviceID device = kAudioObjectUnknown;
    UInt32 size = sizeof(device);
    AudioObjectPropertyAddress p = property(kAudioHardwarePropertyDefaultOutputDevice, kAudioObjectPropertyScopeGlobal);
    AudioObjectGetPropertyData(kAudioObjectSystemObject, &p, 0, NULL, &size, &device);
    return device;
}

static char *device_string(AudioDeviceID device, AudioObjectPropertySelector selector) {
    CFStringRef value = NULL;
    UInt32 size = sizeof(value);
    AudioObjectPropertyAddress p = property(selector, kAudioObjectPropertyScopeGlobal);
    if (AudioObjectGetPropertyData(device, &p, 0, NULL, &size, &value) || !value) return NULL;
    CFIndex capacity = CFStringGetMaximumSizeForEncoding(CFStringGetLength(value), kCFStringEncodingUTF8) + 1;
    char *utf8 = capacity > 0 ? malloc((size_t)capacity) : NULL;
    if (utf8 && !CFStringGetCString(value, utf8, capacity, kCFStringEncodingUTF8)) {
        free(utf8);
        utf8 = NULL;
    }
    CFRelease(value);
    return utf8;
}

typedef void (*visit_output)(AudioDeviceID, char *, char *, void *);

static void each_output(visit_output visit, void *context) {
    AudioObjectPropertyAddress p = property(kAudioHardwarePropertyDevices, kAudioObjectPropertyScopeGlobal);
    UInt32 size;
    if (AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &p, 0, NULL, &size) || !size) return;
    AudioDeviceID *devices = malloc(size);
    if (!devices) return;
    if (!AudioObjectGetPropertyData(kAudioObjectSystemObject, &p, 0, NULL, &size, devices)) {
        for (UInt32 i = 0; i < size / sizeof(*devices); i++) {
            AudioObjectPropertyAddress streams = property(kAudioDevicePropertyStreams, kAudioDevicePropertyScopeOutput);
            UInt32 streamSize;
            if (AudioObjectGetPropertyDataSize(devices[i], &streams, 0, NULL, &streamSize) || !streamSize) continue;
            char *id = device_string(devices[i], kAudioDevicePropertyDeviceUID);
            char *name = device_string(devices[i], kAudioObjectPropertyName);
            if (id && *id) visit(devices[i], id, name && *name ? name : id, context);
            free(name);
            free(id);
        }
    }
    free(devices);
}

typedef struct { ottr_output_cb callback; uintptr_t context; AudioDeviceID fallback; } list_context;

static void list_output(AudioDeviceID device, char *id, char *name, void *context) {
    list_context *list = context;
    list->callback(list->context, id, name, device == list->fallback);
}

void ottr_list_outputs(ottr_output_cb cb, uintptr_t context) {
    list_context list = {cb, context, default_output()};
    each_output(list_output, &list);
}

typedef struct { const char *key; AudioDeviceID uid, name; unsigned names; } find_context;

static void find_output(AudioDeviceID device, char *id, char *name, void *context) {
    find_context *find = context;
    if (!strcmp(id, find->key)) find->uid = device;
    if (!strcmp(name, find->key)) {
        find->name = device;
        find->names++;
    }
}

OSStatus ottr_output_format(const char *id, AudioDeviceID *device, UInt32 *rate, UInt32 *channels) {
    find_context match = {.key = id};
    if (*id) each_output(find_output, &match);
    *device = !*id ? default_output() : match.uid ? match.uid : match.names == 1 ? match.name : kAudioObjectUnknown;
    if (!*device) return kAudioHardwareBadDeviceError;
    AudioObjectPropertyAddress p = property(kAudioDevicePropertyNominalSampleRate, kAudioObjectPropertyScopeGlobal);
    Float64 sampleRate = 0;
    UInt32 size = sizeof(sampleRate);
    OSStatus status = AudioObjectGetPropertyData(*device, &p, 0, NULL, &size, &sampleRate);
    if (status) return status;
    if (!(sampleRate >= 1 && sampleRate <= 768000)) return kAudioHardwareUnsupportedOperationError;
    *rate = (UInt32)sampleRate;
    p = property(kAudioDevicePropertyStreamConfiguration, kAudioDevicePropertyScopeOutput);
    status = AudioObjectGetPropertyDataSize(*device, &p, 0, NULL, &size);
    if (status) return status;
    AudioBufferList *buffers = malloc(size);
    if (!buffers) return kAudioHardwareUnspecifiedError;
    status = AudioObjectGetPropertyData(*device, &p, 0, NULL, &size, buffers);
    *channels = 0;
    if (!status) {
        for (UInt32 i = 0; i < buffers->mNumberBuffers; i++) *channels += buffers->mBuffers[i].mNumberChannels;
    }
    free(buffers);
    if (!status && (!*channels || *channels > 64)) return kAudioHardwareUnsupportedOperationError;
    return status;
}

static OSStatus render(void *context, AudioUnitRenderActionFlags *flags, const AudioTimeStamp *time,
                       UInt32 bus, UInt32 frames, AudioBufferList *buffers) {
    (void)flags; (void)bus;
    ottr_output *output = context;
    AudioBuffer *buffer = &buffers->mBuffers[0];
    size_t capacity = buffer->mDataByteSize / sizeof(float);
    size_t take = output->count - output->offset;
    if (take > capacity) take = capacity;
    if (take) memcpy(buffer->mData, output->samples + output->offset, take * sizeof(float));
    if (capacity > take) memset((float *)buffer->mData + take, 0, (capacity - take) * sizeof(float));
    output->offset += take;
    if (output->offset == output->count && !atomic_load_explicit(&output->endTime, memory_order_relaxed)) {
        uint64_t host = (time->mFlags & kAudioTimeStampHostTimeValid) ? time->mHostTime : AudioGetCurrentHostTime();
        uint64_t nanos = (uint64_t)frames * 1000000000 / output->rate;
        atomic_store_explicit(&output->endTime, host + AudioConvertNanosToHostTime(nanos), memory_order_release);
    }
    return noErr;
}

OSStatus ottr_output_start(AudioDeviceID device, UInt32 rate, UInt32 channels, const float *samples,
                           size_t count, ottr_output **result) {
    ottr_output *output = calloc(1, sizeof(*output));
    if (!output) return kAudioHardwareUnspecifiedError;
    atomic_init(&output->endTime, 0);
    output->samples = malloc(count * sizeof(float));
    if (!output->samples) { free(output); return kAudioHardwareUnspecifiedError; }
    memcpy(output->samples, samples, count * sizeof(float));
    output->count = count;
    output->rate = rate;
    AudioComponentDescription type = {kAudioUnitType_Output, kAudioUnitSubType_HALOutput, kAudioUnitManufacturer_Apple, 0, 0};
    AudioComponent component = AudioComponentFindNext(NULL, &type);
    OSStatus status = component ? AudioComponentInstanceNew(component, &output->unit) : kAudioHardwareUnspecifiedError;
    if (!status) status = AudioUnitSetProperty(output->unit, kAudioOutputUnitProperty_CurrentDevice, kAudioUnitScope_Global, 0, &device, sizeof(device));
    AudioStreamBasicDescription format = {rate, kAudioFormatLinearPCM, kAudioFormatFlagsNativeFloatPacked,
                                          channels * sizeof(float), 1, channels * sizeof(float), channels, 32, 0};
    if (!status) status = AudioUnitSetProperty(output->unit, kAudioUnitProperty_StreamFormat, kAudioUnitScope_Input, 0, &format, sizeof(format));
    AURenderCallbackStruct callback = {render, output};
    if (!status) status = AudioUnitSetProperty(output->unit, kAudioUnitProperty_SetRenderCallback, kAudioUnitScope_Input, 0, &callback, sizeof(callback));
    if (!status) status = AudioUnitInitialize(output->unit);
    if (!status) status = AudioOutputUnitStart(output->unit);
    if (status) ottr_output_close(output);
    else *result = output;
    return status;
}

int ottr_output_finished(ottr_output *output) {
    uint64_t end = atomic_load_explicit(&output->endTime, memory_order_acquire);
    return end && AudioGetCurrentHostTime() >= end;
}

int ottr_output_running(ottr_output *output) {
    UInt32 running = 0, size = sizeof(running);
    return !AudioUnitGetProperty(output->unit, kAudioOutputUnitProperty_IsRunning, kAudioUnitScope_Global, 0, &running, &size) && running;
}

void ottr_output_close(ottr_output *output) {
    if (output->unit) {
        AudioOutputUnitStop(output->unit);
        AudioUnitUninitialize(output->unit);
        AudioComponentInstanceDispose(output->unit);
    }
    free(output->samples);
    free(output);
}
