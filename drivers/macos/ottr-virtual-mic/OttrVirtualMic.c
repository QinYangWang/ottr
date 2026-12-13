/* SPDX-License-Identifier: MIT */
#include <CoreAudio/AudioServerPlugIn.h>
#include <CoreAudio/HostTime.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <string.h>

enum {
    Plugin = kAudioObjectPlugInObject, Device = 2, Input = 3, Output = 4,
    Rate = 48000, Channels = 2, ClockPeriod = 512, Delay = 1024, RingFrames = 16384
};

static AudioServerPlugInDriverInterface interface;
static AudioServerPlugInDriverInterface *driver = &interface;
static atomic_uint refs = 0, running = 0;
static UInt64 epoch;
static const AudioStreamBasicDescription format = {
    Rate, kAudioFormatLinearPCM, kAudioFormatFlagsNativeFloatPacked,
    Channels * sizeof(Float32), 1, Channels * sizeof(Float32), Channels, 32, 0
};

typedef struct {
    _Atomic uint64_t stamp;
    _Atomic uint32_t samples[Channels];
} Frame;
static Frame ring[RingFrames];

static ULONG AddRef(void *self) {
    if (self != &driver) return 0;
    return atomic_fetch_add(&refs, 1) + 1;
}

static ULONG Release(void *self) {
    if (self != &driver) return 0;
    unsigned count = atomic_load(&refs);
    while (count && !atomic_compare_exchange_weak(&refs, &count, count - 1)) {}
    return count ? count - 1 : 0;
}

static HRESULT QueryInterface(void *self, REFIID id, LPVOID *out) {
    if (!out) return E_POINTER;
    *out = NULL;
    if (self != &driver) return E_NOINTERFACE;
    CFUUIDRef uuid = CFUUIDCreateFromUUIDBytes(NULL, id);
    if (!uuid) return E_NOINTERFACE;
    Boolean matches = CFEqual(uuid, IUnknownUUID) || CFEqual(uuid, kAudioServerPlugInDriverInterfaceUUID);
    CFRelease(uuid);
    if (!matches) return E_NOINTERFACE;
    AddRef(self);
    *out = &driver;
    return S_OK;
}

__attribute__((visibility("default")))
void *OttrVirtualMicFactory(CFAllocatorRef allocator, CFUUIDRef type) {
    (void)allocator;
    if (!type || !CFEqual(type, kAudioServerPlugInTypeUUID)) return NULL;
    AddRef(&driver);
    return &driver;
}

static OSStatus Initialize(AudioServerPlugInDriverRef self, AudioServerPlugInHostRef host) {
    (void)host;
    if (self != &driver) return kAudioHardwareBadObjectError;
    epoch = AudioGetCurrentHostTime();
    return noErr;
}

static OSStatus Create(AudioServerPlugInDriverRef self, CFDictionaryRef description,
                       const AudioServerPlugInClientInfo *client, AudioObjectID *id) {
    (void)self; (void)description; (void)client; (void)id;
    return kAudioHardwareUnsupportedOperationError;
}

static OSStatus Destroy(AudioServerPlugInDriverRef self, AudioObjectID id) {
    (void)self; (void)id;
    return kAudioHardwareUnsupportedOperationError;
}

static OSStatus CheckDevice(AudioServerPlugInDriverRef self, AudioObjectID id) {
    return self == &driver && id == Device ? noErr : kAudioHardwareBadObjectError;
}

static OSStatus DeviceClient(AudioServerPlugInDriverRef self, AudioObjectID id,
                             const AudioServerPlugInClientInfo *client) {
    (void)client;
    return CheckDevice(self, id);
}

static OSStatus ConfigChange(AudioServerPlugInDriverRef self, AudioObjectID id, UInt64 action, void *info) {
    (void)action; (void)info;
    return CheckDevice(self, id);
}

static OSStatus CopyProperty(const void *value, UInt32 size, UInt32 capacity, UInt32 *written, void *data) {
    if (data && capacity < size) return kAudioHardwareBadPropertySizeError;
    if (size && data) memcpy(data, value, size);
    *written = size;
    return noErr;
}

#define VALUE(type, value) CopyProperty(&(type){value}, sizeof(type), capacity, written, data)
#define EMPTY CopyProperty(NULL, 0, capacity, written, data)

static OSStatus Property(AudioObjectID id, const AudioObjectPropertyAddress *address, UInt32 qualifierSize,
                         const void *qualifier, UInt32 capacity, UInt32 *written, void *data) {
    if (id < Plugin || id > Output) return kAudioHardwareBadObjectError;
    AudioObjectPropertyScope scope = address->mScope;
    Boolean input = scope == kAudioObjectPropertyScopeInput;
    Boolean output = scope == kAudioObjectPropertyScopeOutput;
    Boolean global = scope == kAudioObjectPropertyScopeGlobal;
    if ((!global && (id != Device || (!input && !output))) ||
        address->mElement != kAudioObjectPropertyElementMain) return kAudioHardwareUnknownPropertyError;
    AudioObjectPropertySelector selector = address->mSelector;
    switch (selector) {
        case kAudioObjectPropertyBaseClass: return VALUE(AudioClassID, kAudioObjectClassID);
        case kAudioObjectPropertyClass:
            return VALUE(AudioClassID, id == Plugin ? kAudioPlugInClassID :
                         id == Device ? kAudioDeviceClassID : kAudioStreamClassID);
        case kAudioObjectPropertyOwner:
            return VALUE(AudioObjectID, id == Plugin ? kAudioObjectUnknown : id == Device ? Plugin : Device);
        case kAudioObjectPropertyOwnedObjects: {
            if (id == Plugin) return VALUE(AudioObjectID, Device);
            if (id != Device) return EMPTY;
            const AudioObjectID streams[] = {Input, Output};
            return global ? CopyProperty(streams, sizeof(streams), capacity, written, data) :
                   VALUE(AudioObjectID, input ? Input : Output);
        }
    }
    if (id == Plugin) {
        switch (selector) {
            case kAudioObjectPropertyManufacturer: return VALUE(CFStringRef, CFSTR("Ottr"));
            case kAudioPlugInPropertyDeviceList: return VALUE(AudioObjectID, Device);
            case kAudioPlugInPropertyBoxList: return EMPTY;
            case kAudioPlugInPropertyResourceBundle: return VALUE(CFStringRef, CFSTR(""));
            case kAudioPlugInPropertyTranslateUIDToDevice: {
                if (!data) return VALUE(AudioObjectID, kAudioObjectUnknown);
                if (qualifierSize != sizeof(CFStringRef) || !qualifier) return kAudioHardwareBadPropertySizeError;
                CFStringRef uid;
                memcpy(&uid, qualifier, sizeof(uid));
                return VALUE(AudioObjectID, uid && CFEqual(uid, CFSTR("com.ottr.virtualmic.device")) ?
                             Device : kAudioObjectUnknown);
            }
        }
    } else if (id == Device) {
        switch (selector) {
            case kAudioObjectPropertyName: return VALUE(CFStringRef, CFSTR("Ottr Virtual Mic"));
            case kAudioObjectPropertyManufacturer: return VALUE(CFStringRef, CFSTR("Ottr"));
            case kAudioDevicePropertyDeviceUID: return VALUE(CFStringRef, CFSTR("com.ottr.virtualmic.device"));
            case kAudioDevicePropertyModelUID: return VALUE(CFStringRef, CFSTR("com.ottr.virtualmic.model"));
            case kAudioDevicePropertyTransportType: return VALUE(UInt32, kAudioDeviceTransportTypeVirtual);
            case kAudioDevicePropertyRelatedDevices: return VALUE(AudioObjectID, Device);
            case kAudioDevicePropertyDeviceIsAlive:
            case kAudioDevicePropertyDeviceCanBeDefaultDevice: return VALUE(UInt32, 1);
            case kAudioDevicePropertyDeviceIsRunning: return VALUE(UInt32, atomic_load(&running) != 0);
            case kAudioDevicePropertyDeviceCanBeDefaultSystemDevice:
            case kAudioDevicePropertyClockDomain:
            case kAudioDevicePropertySafetyOffset:
            case kAudioDevicePropertyIsHidden: return VALUE(UInt32, 0);
            case kAudioDevicePropertyLatency: return VALUE(UInt32, input ? Delay : 0);
            case kAudioDevicePropertyZeroTimeStampPeriod: return VALUE(UInt32, ClockPeriod);
            case kAudioDevicePropertyNominalSampleRate: return VALUE(Float64, Rate);
            case kAudioDevicePropertyAvailableNominalSampleRates: {
                const AudioValueRange rates = {Rate, Rate};
                return CopyProperty(&rates, sizeof(rates), capacity, written, data);
            }
            case kAudioDevicePropertyStreams: {
                const AudioObjectID streams[] = {Input, Output};
                return global ? CopyProperty(streams, sizeof(streams), capacity, written, data) :
                       VALUE(AudioObjectID, input ? Input : Output);
            }
            case kAudioObjectPropertyControlList: return EMPTY;
            case kAudioDevicePropertyPreferredChannelsForStereo: {
                const UInt32 stereo[] = {1, 2};
                return CopyProperty(stereo, sizeof(stereo), capacity, written, data);
            }
            case kAudioDevicePropertyPreferredChannelLayout: {
                const AudioChannelLayout layout = {.mChannelLayoutTag = kAudioChannelLayoutTag_Stereo};
                return CopyProperty(&layout, offsetof(AudioChannelLayout, mChannelDescriptions), capacity, written, data);
            }
        }
    } else {
        switch (selector) {
            case kAudioObjectPropertyName: return VALUE(CFStringRef, id == Input ? CFSTR("Input") : CFSTR("Output"));
            case kAudioStreamPropertyIsActive:
            case kAudioStreamPropertyStartingChannel: return VALUE(UInt32, 1);
            case kAudioStreamPropertyDirection: return VALUE(UInt32, id == Input);
            case kAudioStreamPropertyTerminalType:
                return VALUE(UInt32, id == Input ? kAudioStreamTerminalTypeMicrophone : kAudioStreamTerminalTypeSpeaker);
            case kAudioStreamPropertyLatency: return VALUE(UInt32, 0);
            case kAudioStreamPropertyVirtualFormat:
            case kAudioStreamPropertyPhysicalFormat:
                return CopyProperty(&format, sizeof(format), capacity, written, data);
            case kAudioStreamPropertyAvailableVirtualFormats:
            case kAudioStreamPropertyAvailablePhysicalFormats: {
                const AudioStreamRangedDescription supported = {format, {Rate, Rate}};
                return CopyProperty(&supported, sizeof(supported), capacity, written, data);
            }
        }
    }
    return kAudioHardwareUnknownPropertyError;
}

static Boolean HasProperty(AudioServerPlugInDriverRef self, AudioObjectID id, pid_t pid,
                           const AudioObjectPropertyAddress *address) {
    (void)pid;
    UInt32 size = 0;
    return self == &driver && address && Property(id, address, 0, NULL, 0, &size, NULL) == noErr;
}

static OSStatus IsPropertySettable(AudioServerPlugInDriverRef self, AudioObjectID id, pid_t pid,
                                   const AudioObjectPropertyAddress *address, Boolean *settable) {
    (void)pid;
    if (self != &driver) return kAudioHardwareBadObjectError;
    if (!address || !settable) return kAudioHardwareIllegalOperationError;
    UInt32 size;
    OSStatus status = Property(id, address, 0, NULL, 0, &size, NULL);
    if (!status) *settable = false;
    return status;
}

static OSStatus GetPropertyDataSize(AudioServerPlugInDriverRef self, AudioObjectID id, pid_t pid,
                                   const AudioObjectPropertyAddress *address, UInt32 qualifierSize,
                                   const void *qualifier, UInt32 *size) {
    (void)pid;
    if (self != &driver) return kAudioHardwareBadObjectError;
    if (!address || !size) return kAudioHardwareIllegalOperationError;
    return Property(id, address, qualifierSize, qualifier, 0, size, NULL);
}

static OSStatus GetPropertyData(AudioServerPlugInDriverRef self, AudioObjectID id, pid_t pid,
                               const AudioObjectPropertyAddress *address, UInt32 qualifierSize,
                               const void *qualifier, UInt32 capacity, UInt32 *written, void *data) {
    (void)pid;
    if (self != &driver) return kAudioHardwareBadObjectError;
    if (!address || !written || !data) return kAudioHardwareIllegalOperationError;
    return Property(id, address, qualifierSize, qualifier, capacity, written, data);
}

static OSStatus SetPropertyData(AudioServerPlugInDriverRef self, AudioObjectID id, pid_t pid,
                               const AudioObjectPropertyAddress *address, UInt32 qualifierSize,
                               const void *qualifier, UInt32 size, const void *data) {
    (void)self; (void)id; (void)pid; (void)address; (void)qualifierSize;
    (void)qualifier; (void)size; (void)data;
    return kAudioHardwareUnsupportedOperationError;
}

static OSStatus StartIO(AudioServerPlugInDriverRef self, AudioObjectID id, UInt32 client) {
    (void)client;
    OSStatus status = CheckDevice(self, id);
    if (!status) atomic_fetch_add(&running, 1);
    return status;
}

static OSStatus StopIO(AudioServerPlugInDriverRef self, AudioObjectID id, UInt32 client) {
    (void)client;
    OSStatus status = CheckDevice(self, id);
    if (status) return status;
    unsigned count = atomic_load(&running);
    while (count && !atomic_compare_exchange_weak(&running, &count, count - 1)) {}
    return count ? noErr : kAudioHardwareIllegalOperationError;
}

static OSStatus ZeroTime(AudioServerPlugInDriverRef self, AudioObjectID id, UInt32 client,
                         Float64 *sample, UInt64 *host, UInt64 *seed) {
    (void)client;
    OSStatus status = CheckDevice(self, id);
    if (status) return status;
    UInt64 nanos = AudioConvertHostTimeToNanos(AudioGetCurrentHostTime() - epoch);
    UInt64 periods = (UInt64)((Float64)nanos * Rate / (1e9 * ClockPeriod));
    UInt64 frames = periods * ClockPeriod;
    *sample = (Float64)frames;
    *host = epoch + AudioConvertNanosToHostTime((UInt64)((Float64)frames * 1e9 / Rate));
    *seed = 1;
    return noErr;
}

static OSStatus WillDo(AudioServerPlugInDriverRef self, AudioObjectID id, UInt32 client, UInt32 op,
                       Boolean *willDo, Boolean *inPlace) {
    (void)client;
    OSStatus status = CheckDevice(self, id);
    if (status) return status;
    *willDo = op == kAudioServerPlugInIOOperationReadInput || op == kAudioServerPlugInIOOperationWriteMix;
    *inPlace = true;
    return noErr;
}

static OSStatus IOCycle(AudioServerPlugInDriverRef self, AudioObjectID id, UInt32 client, UInt32 op,
                        UInt32 frames, const AudioServerPlugInIOCycleInfo *cycle) {
    (void)client; (void)op; (void)frames; (void)cycle;
    return CheckDevice(self, id);
}

static OSStatus DoIO(AudioServerPlugInDriverRef self, AudioObjectID id, AudioObjectID stream, UInt32 client,
                     UInt32 op, UInt32 count, const AudioServerPlugInIOCycleInfo *cycle,
                     void *mainBuffer, void *secondaryBuffer) {
    (void)client; (void)secondaryBuffer;
    OSStatus status = CheckDevice(self, id);
    if (status) return status;
    if (!cycle || !mainBuffer) return kAudioHardwareIllegalOperationError;
    Float32 *pcm = mainBuffer;
    if (op == kAudioServerPlugInIOOperationWriteMix && stream == Output) {
        int64_t start = (int64_t)cycle->mOutputTime.mSampleTime;
        for (UInt32 i = 0; i < count; i++) {
            int64_t pos = start + i;
            if (pos < 0) continue;
            Frame *frame = &ring[(uint64_t)pos % RingFrames];
            atomic_store(&frame->stamp, 0);
            for (unsigned ch = 0; ch < Channels; ch++) {
                uint32_t bits;
                memcpy(&bits, pcm + (size_t)i * Channels + ch, sizeof(bits));
                atomic_store(&frame->samples[ch], bits);
            }
            atomic_store(&frame->stamp, (uint64_t)pos + 1);
        }
    } else if (op == kAudioServerPlugInIOOperationReadInput && stream == Input) {
        int64_t start = (int64_t)cycle->mInputTime.mSampleTime - Delay;
        for (UInt32 i = 0; i < count; i++) {
            int64_t pos = start + i;
            uint32_t bits[Channels] = {0};
            if (pos >= 0) {
                Frame *frame = &ring[(uint64_t)pos % RingFrames];
                uint64_t stamp = (uint64_t)pos + 1;
                if (atomic_load(&frame->stamp) == stamp) {
                    for (unsigned ch = 0; ch < Channels; ch++) bits[ch] = atomic_load(&frame->samples[ch]);
                    if (atomic_load(&frame->stamp) != stamp) memset(bits, 0, sizeof(bits));
                }
            }
            memcpy(pcm + (size_t)i * Channels, bits, sizeof(bits));
        }
    }
    return noErr;
}

static AudioServerPlugInDriverInterface interface = {
    .QueryInterface = QueryInterface, .AddRef = AddRef, .Release = Release,
    .Initialize = Initialize, .CreateDevice = Create, .DestroyDevice = Destroy,
    .AddDeviceClient = DeviceClient, .RemoveDeviceClient = DeviceClient,
    .PerformDeviceConfigurationChange = ConfigChange, .AbortDeviceConfigurationChange = ConfigChange,
    .HasProperty = HasProperty, .IsPropertySettable = IsPropertySettable,
    .GetPropertyDataSize = GetPropertyDataSize, .GetPropertyData = GetPropertyData, .SetPropertyData = SetPropertyData,
    .StartIO = StartIO, .StopIO = StopIO, .GetZeroTimeStamp = ZeroTime, .WillDoIOOperation = WillDo,
    .BeginIOOperation = IOCycle, .DoIOOperation = DoIO, .EndIOOperation = IOCycle
};
