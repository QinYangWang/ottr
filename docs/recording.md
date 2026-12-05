# Recording

Windows-only in the current implementation. Other platforms report
`capture.ErrUnsupported` from the backend.

Capture is native now — Windows Graphics Capture through cgo, no `gdigrab`, no
`ddagrab`, no MJPEG preview socket. Encoding and muxing are native too:
`internal/media` encodes with Media Foundation's encoders and writes the MP4
itself, so a recording spawns no program at all. What is left,
and the plan for macOS and Linux, are under [Status](#status) and
[Other platforms](#other-platforms).

## Why this design

Governed by: [ADR-0002](adr/ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md)
(no FFmpeg, in process) and [ADR-0004](adr/ADR-0004-adopt-obs-style-gpu-resident-recording-pipeline-with-hardware-h-264-encoding.md)
(OBS-style GPU-resident recording pipeline with hardware D3D11 H.264 MFT and
automatic software fallback). What comes next is argued in
[research.md#recording-pipeline-next](research.md#recording-pipeline-next).

- **Video** comes from Windows Graphics Capture, which records a display or a
  window as Windows composites it. A small C ABI over cgo hands Go tightly
  packed BGRA rows; no C++ or WinRT type crosses the boundary, and no helper
  program runs.
- **Audio** is captured in-process with WASAPI through pure-Go COM bindings
  (`moutend/go-wca`), mixed to 48 kHz stereo by `capture.mix.go`, and encoded to
  AAC in the same process. A device keeps its own rate and channel count; the
  mixer converts, so neither the writer nor the transcriber sees a surprise.
- **Encoding and muxing** are `internal/media`: Media Foundation's software
  H.264 and AAC encoders behind a small C ABI, and this repository's fragmented
  MP4 writer, which patches the real duration into the header at `Close`.

Windows loopback capture through FFmpeg's `dshow` would require a separate
virtual-audio device driver, which is not acceptable as a product dependency;
that is why audio has always been captured in Go. Video used to be `gdigrab`
and then `ddagrab` through FFmpeg, and no longer is.

## Pipeline

```mermaid
flowchart LR
    WGC["Windows.Graphics.Capture<br/>display or window"]
    WGC -- BGRA --> PRE["preview<br/>Go RGBA, 960 px, 5 fps"] --> BMP["window bitmap"]
    WGC -- "BGRA, one frame in flight" --> PUMP["framePump<br/>each picture for as long as it is up"]

    subgraph W["internal/media.Writer"]
        NV["BGRA → NV12<br/>in place"] --> H264["H.264 MFT"]
        AAC["AAC MFT"]
    end
    PUMP --> NV
    H264 --> MP4["fragmented .mp4"]
    AAC --> MP4

    LOOP["WASAPI loopback"] --> MIX["pcmMixer<br/>48 kHz stereo"]
    MIC["WASAPI microphone"] --> MIX
    MIX --> AAC

    LOOP -. "first audio stream" .-> FEED["liveFeed"]
    MIC -.-> FEED
    FEED --> SINK["asr live sink"] --> SUBS["live subtitles"]
```

What a recording holds in memory, measured rather than guessed: a ring of four
BGRA readback buffers (8 MB each at 1080p, 33 MB at 4K), a ring of three NV12
pictures the encoder reuses (5 MB and 18 MB), and the pictures of the fragment
being written (about two seconds of the bitrate). Nothing in the picture path is
allocated per frame: Windows Graphics Capture's readback copies into the next
ring slot, and the conversion writes into the encoder's own buffer.

The cost of that is resident memory: 4K pays 133 MB to keep the frame path
allocation-free, against 33 MB of churn thirty times a second. That trade was
taken because the churn is what the collector and the allocator see; a longer
recording does not grow either number, and the fragment being written is the
only part that scales with the bitrate.

## Sources

`Recorder.Sources()` asks the capture backend. On Windows it enumerates three
kinds, each with the platform's own identity:

| Kind | ID format | How it is captured |
|---|---|---|
| `screen` | `screen` | WGC `CreateForMonitor` on the primary display |
| `display` | `display:<HMONITOR hex>` | WGC `CreateForMonitor` |
| `window` | `window:<HWND hex>` | WGC `CreateForWindow` |

A window is captured by Windows itself, not cropped out of the desktop, so a
covered window is still recorded correctly and resizing the window does not move
the capture. A window that closes ends its stream: the backend polls whether the
handle still names a visible window with a title.

The full screen is the bounding box of every display; per-display sources are
listed alongside it, not instead of it. `Detail` carries the size in physical
pixels. The pointer is drawn in recordings and left out of the idle preview.

The backend releases every native object on the thread that made it, and
`Stream.Close` waits for a callback already in flight before it returns, so no
frame arrives after close and the cgo handle can be freed with it.

## Preview before recording

`capture.Previewer` opens the same source at `previewFPS` (5) only while the
New Recording page is visible and the window is neither minimized nor hidden.
On all other pages (All Media, media details, Settings, Live Subtitles) and
when minimized, the capture stream stops, cached preview bitmaps are cleared,
and no periodic preview timer runs. While active, it keeps only the newest raw
frame and averages it into a pair of reused 960-pixel-wide RGBA buffers
(`shrinkBGRA` / `scaleFrameInto`), at most five times a second, so the preview
allocates zero per-frame image buffers after warm-up. There is no socket, no
MJPEG parser and no second process: the first frame appears in about 180 ms,
and a slower window only causes frames to be skipped.

The idle preview asks for no pointer — the display's own pointer already sits
over the picture, and a second one would lag behind it. Recordings take the pointer.

Library's recording page shows the recorder's own preview the same way; that
stream only runs while a recording does.

Starting a recording stops the previewer — the recording draws its own frames —
and stopping it starts the previewer again. Switching sources restarts it.

A source that cannot be opened reports the backend's error in the panel, with
`Try again` to retry. `OTTR_LIVE=1 go test ./internal/capture -run 'TestPreviewerDrawsTheSource'`
uses the real desktop.

## No external program

A recording runs nothing, and nothing external is looked for: capture,
encoding, muxing and probing are all in process. `internal/tools` and the
program finder it held are deleted with their last caller, and so are the named
pipes that fed FFmpeg.

Imports take MP4, MOV, M4A, MP3 and WAV. An MKV or WebM is refused when it is
picked, with one sentence: convert the file to MP4 first.

## Audio

`Recorder.AudioDevices()` enumerates active render and capture endpoints,
putting each default first. The recorder bar's system audio and microphone
menus choose a speaker and microphone by endpoint ID, or `Disabled`; choosing
one does not change the system default, and neither can change while a
recording runs. Enumeration runs off the UI thread, and an unreadable endpoint is
skipped rather than hiding the working devices.

While New Recording is visible, `MonitorAudio` opens the selected endpoints in shared mode and
reports RMS at most 20 times a second for the two level histories under the preview. It retains
no PCM; the window keeps only 8 levels per endpoint, and its meter shows their newest peak. Disabled endpoints are not opened, a
selection change restarts only that endpoint, and leaving the page stops both monitors.

Starting a recording closes the monitors and hands the histories to the recording: with
`Config.Levels` set, `levelTap` reports the RMS of each stream the recording captures
(`system`, `mic`) at most 20 times a second before its PCM goes on to the mixer, so the
histories keep moving while it records without a second stream on the endpoints. When the
recording stops or fails to start, the monitors take them back.
`startAudioStream(loopback, deviceID, sink)` opens that endpoint in shared mode:

1. `CoInitializeEx` on a locked OS thread.
2. Find the selected endpoint with `EnumAudioEndpoints`, or call
   `GetDefaultAudioEndpoint(ERender|ECapture, EConsole)` when no ID is given.
3. `IAudioClient.Initialize` in `AUDCLNT_SHAREMODE_SHARED`, with
   `AUDCLNT_STREAMFLAGS_LOOPBACK` for system audio.
4. `GetMixFormat` gives the endpoint's own sample rate and channel count. Both
   are handed to the mixer with each packet; the live sink opens with the first
   packet's format, so it hears what the recording does.
5. Packets are read with `GetBuffer`/`ReleaseBuffer` and converted to float
   samples: 32-bit float as it comes, 16-bit integer converted rather than
   assumed away. Silent buffers are passed on as zeros; error flags do not stop
   the stream.
6. If the loopback endpoint produces no packets (Windows suspends the audio
   engine when nothing is playing), 20 ms of silence is emitted per iteration to
   keep the recording's clock and the mix in step. Without this, a silent
   desktop produces a recording with a picture track but no sound.

The stream ends when `stop` is called (on `Stop`) or when a WASAPI call fails,
which covers device unplug.

## Session lifecycle

`Start(cfg)`:

1. Reject if a session is active.
2. Open the native capture stream and wait for its first frame; fail atomically
   on denial, cancellation or an empty initial frame. The first frame fixes the
   recording canvas and its poster, and its size picks the bitrate.
3. Open `media.Writer`: it fails here, before anything is captured, when the
   system has no encoder.
4. Start audio streams into the mixer (fail the whole start if a requested
   device is unavailable, releasing anything already started), and the
   recording's own preview stream.
5. Start `framePump`, which writes a picture when the screen changes or after a
   second of stillness, giving each picture the length it was up, and stops its
   clock while paused.
6. Publish `recording:state{recording:true, startedAt}`.

A writer that fails stops the pump, which records the cause on the session. A
failed recording can never be reported as successful.

A source that goes away on its own — a recorded window that closes — is not a
failure. The stream ends with `ErrSourceGone`, the session marks itself
`gone`, and state says `recording:true, gone:true`; nothing more is written.
The window sees that and calls `Stop()`, so the file is finalized, saved and
opened with the live lines it already has.

`Stop()`:

1. Clear `r.current` so a failure arriving now is not taken as expected.
2. Stop audio, cancel the capture stream, close the pump and flush the mixer's
   tail, so the last second of sound is written too.
3. `media.Writer.Close()` writes the last fragment, patches the duration into
   the header and reports the file's size and length. A session that failed
   aborts instead, which deletes the partial file.
4. Verify the file exists and is non-empty; otherwise delete and error.
5. Insert into the library with `AddNativeRecording`, which takes the writer's
   metadata: nothing probes the file it just wrote.
6. The window opens the recording with the live lines it heard, if any; the
   full pass runs when the user asks for it with `Transcribe again`.

## Live preview

`Recorder.Preview()` returns the newest picture from the recording's own preview
stream, and the window shows it in a bitmap at most five times a second, so
the view never touches the raw frames. See
[Preview before recording](#preview-before-recording) for how they are made.

## Live transcription

The same WASAPI buffers go to `audioSink`, which hands one buffer at a time to
the `LiveStarter` sink and drops the rest when the sink is behind: the capture
thread never waits. The sink is `asr.StartLive`, and the text it recognizes
appears in the window while the recording runs; see
[Transcription](transcription.md#live-in-recording-recognition). Only the first
audio stream is fed to it, so a recording of system audio and the microphone
gets live text from one of them.

## Output

Files are written to `<userData>/recordings/Recording YYYY-MM-DD HH.MM.SS.mp4`:
H.264 from Media Foundation's software encoder, and AAC at 160 kbit/s, 48 kHz
stereo, when audio is present. A recording has a bitrate, not a quality (see
[Encoder measurements](#encoder-measurements-windows)): `recordBitrate` asks for
about a tenth of a bit per pixel per frame at 30 fps, with a floor of 2 Mbit/s.

The recording canvas is fixed by the first frame: its size, rounded down to even
sides, is what the encoder is told. A window that resizes afterwards is scaled
and letterboxed into that canvas, so the codec's configuration never changes
mid-file. Frames are BGRA straight from the capture, converted to NV12 once.

The file is a **fragmented MP4**. The encoder emits a keyframe every two
seconds, and each keyframe's fragment is written as it finishes rather than
holding the index until the end. A recording that dies without stopping cleanly
— a killed process, a lost power — is still playable up to its last complete
fragment (`TestMP4CutShortKeepsCompleteFragments`; the incident behind it is
commit `900956f`). `Close` seeks back and writes the
real durations into the header; a file that never reached `Close` says 0.

The fragmentation changes nothing for the rest of the pipeline: `media.Probe`
reads the duration back out of the header the writer patched, and
`asr.ExtractWav` decodes the sound in Go.

## Testing

`backend_test.go` needs no desktop and no media program: it uses a fake backend
of synthetic frames and covers the bounded queue (newest two, oldest dropped,
cancellation), BGRA→RGBA channel order, stride removal, aspect-fit letterboxing,
the preview's scale and channel order and the previewer's error reporting.

`recorder_windows_test.go` performs real recordings, all behind `OTTR_LIVE=1`:

- sources enumeration,
- one stream: tightly packed BGRA at physical pixels, a monotonic PTS, and a
  second `Close` that is safe,
- preview: a picture arrives from the real desktop,
- screen + system audio: asserts a preview picture arrives, a second
  `Start` is rejected, and the output has both video and audio,
- video only,
- microphone,
- a closed window is refused rather than recorded,
- a screenshot is a PNG at the source's own size and lands as `screenshot`.

## Contracts

The boundaries stay this small:

```go
type Backend interface {
    Sources(context.Context) ([]Source, error)
    Open(context.Context, StreamConfig) (Stream, error)
    Close() error
}

type Stream interface {
    Next(context.Context) (Frame, error) // io.EOF on a normal end
    Close() error                       // idempotent; callbacks quiesced on return
}

type Frame struct {
    Data          []byte       // tightly packed, Go-owned BGRA8888
    Width, Height int          // physical pixels
    PTS           time.Duration // native monotonic timestamp
}
```

`StreamConfig` carries the source ID, requested fps, cursor policy and recording
canvas. `Next` hides each platform's callback thread behind one bounded queue.
A video queue holds at most two frames and drops the oldest when the consumer is
behind; native callback threads never wait for encoding or the UI. Sustained
audio overflow is an error instead of silently punching holes in the soundtrack.

Errors retain their cause and classify at least permission denied, user
cancelled, source disappeared, unsupported and encoder unavailable. The UI maps
those to OS-specific instructions; it never retries a denial in a loop.

### cgo boundary

Every platform exports a small C ABI, not C++/Objective-C types:

- Go registers callbacks with a `runtime/cgo.Handle`; no Go pointer is retained
  by native code.
- Native code supplies data, dimensions, stride and timestamp. The bridge
  removes row padding and the Go callback makes one Go-owned copy.
- Callbacks only enqueue data. They never call UI, encoder or Library code.
- Native objects and pixel buffers are released on the originating thread.
- `Close` stops the native stream, waits for callbacks to finish, and only then
  releases the cgo handle. It is safe after partial startup and safe to call
  twice.
- The common contract is tightly packed BGRA. Format conversion, readback and
  timestamp extraction stay in the platform bridge.

This costs one CPU copy per delivered frame but avoids unsafe Go/C ownership
rules and keeps all native encoders behind the same testable contract.

The same shape on every platform:

```mermaid
flowchart TD
    REC["Recorder"] --> BE["one capture.Backend per process"]
    PV["Previewer"] --> BE
    BE --> API["macOS: ScreenCaptureKit<br/>Windows: Windows.Graphics.Capture<br/>Wayland: XDG portal + PipeWire<br/>X11: XCB + XShm"]
    API -- "Go-owned BGRA frames + monotonic PTS" --> PRE["preview / PNG<br/>Go image packages"]
    API -- "Go-owned BGRA frames + monotonic PTS" --> MW["media.Writer"]
    MW --> VE["native H.264 encoder"]
    MW --> AE["native AAC encoder"]
    VE --> MUX["shared fragmented MP4 writer"]
    AE --> MUX
    MUX --> OUT["recording.mp4"]
```

One backend instance is constructed in `cmd/studio/main.go` and shared. This
is required on Wayland, where source selection, consent, the portal session and
its restore token belong together rather than to an individual recording.

## Encoder measurements (Windows)

Measured on Windows 11 (i5-12500, Intel UHD 770), which is what the bridge is
built on:

- Four H.264 encoders register: Intel's Quick Sync MFT, Microsoft's software
  `H264 Encoder MFT`, and `Microsoft AVC DX12 Encoder` (the vendor-neutral
  D3D12 one). There is no NVENC MFT — NVIDIA's encoder is reached through D3D12
  video encode, which is what the DX12 MFT wraps.
- Every hardware one is `MF_SA_D3D11_AWARE` and `MF_TRANSFORM_ASYNC`, and
  refuses system-memory NV12 input. Hardware encoding therefore needs a D3D11
device manager, GPU textures and the async event loop; the software MFT takes
  memory synchronously, and no encoder MFT accepts BGRA, so a BGRA→NV12
  conversion is ours to own: 5.4 ms a frame at 1080p, 24 ms at 4K in Go.
- The MFTs are plain COM, not C++/WinRT: `internal/media/encode_windows.c` is
  compiled by the same mingw cgo toolchain the capture bridge uses, with no
  MSVC build step and no extra DLL to package.
- `internal/media` therefore ships the software path first (10 ms a frame at
  1080p, 35 ms at 4K, so 1080p records and 4K waits for the GPU path), and the
  hardware MFTs come later behind the same `videoEncoder` interface.

Tried and it works, on Windows 11 with an Intel UHD 770 (this is the phase 2b
proof for the hardware encoder path):

- `MFTEnumEx(MFT_CATEGORY_VIDEO_ENCODER, MFT_ENUM_FLAG_HARDWARE)` finds
  `Intel Quick Sync Video H.264 Encoder MFT`, and the whole path is plain COM —
  built and run by mingw, no MSVC and no C++/WinRT.
- The sequence that works, in order: create the D3D11 device with
  `D3D11_CREATE_DEVICE_VIDEO_SUPPORT`; `MF_TRANSFORM_ASYNC_UNLOCK` and
  `MF_LOW_LATENCY` on the transform's attributes; `MFCreateDXGIDeviceManager`,
  `ResetDevice`, then `MFT_MESSAGE_SET_D3D_MANAGER`; `SetOutputType` H.264;
  `SetInputType` NV12 — which the MFT accepts, because the pictures arrive as
  GPU textures rather than system memory.
- Input is `MFCreateDXGISurfaceBuffer(IID_ID3D11Texture2D, texture, 0, FALSE)` on
  an `DXGI_FORMAT_NV12` texture, one sample per frame with its own timestamp.
- The encoder is asynchronous: `GetEvent` returns `METransformNeedInput` (601)
  and `METransformHaveOutput` (602), one `MF_E_TRANSFORM_STREAM_CHANGE` arrives
  after the first frame and needs the output type renegotiated from
  `GetOutputAvailableType`, and the output is Annex B — the conversion to the
  length-prefixed NAL units an `avc1` sample holds already exists in
  `encode_windows.c`.
- 30 of 30 frames encoded, first frame 515 bytes starting `00 00 00 01`.

What the real implementation still needs: WGC's BGRA texture is not NV12, so
something has to convert it — either a pixel shader drawing into the two NV12
planes (no CPU pass, but D3D11 plane render targets are fiddly), or the C
conversion that already exists followed by an upload to an NV12 texture (one
CPU pass, still saves the encode). That choice decides how much of the 8 ms a
frame at 1080p goes away, and it is the next thing to measure.

Tried and refused, so that nobody tries again:

- Quality-driven rate control (`ICodecAPI::SetValue` with
  `CODECAPI_AVEncCommonRateControlMode` = quality, then `AVEncCommonQuality`)
  is not accepted by Microsoft's software H.264 MFT: the call fails, and the
  file sizes at quality 0, 50, 70 and 90 are identical to the byte. Asking for
  it without `MF_MT_AVG_BITRATE` on the output type is worse: the MFT refuses
  the whole type (`0x80004005`). A recording therefore has a bitrate, not a
  quality.
- That bitrate is a ceiling the encoder undershoots by a lot on screen content:
  6.2 Mbit/s asked gave 2.43 Mbit/s on a 1080p frame of flat areas and hard
  edges, and 2.0 Mbit/s asked gave 1.55. So a 1080p recording lands near
  1 GB an hour, not near the 2.8 GB the bitrate arithmetic suggests.

## Timestamps and MP4

- Native APIs produce encoded H.264 and AAC access units; the shared Go muxer
  (`internal/media/mp4.go`, over `mp4ff`) writes the container.
  `AVAssetWriter` and `IMFSinkWriter` are not the common abstraction: they
  hide encoded samples and make the fragmented-MP4 recovery policy hard to keep.
- The muxer owns H.264 SPS/PPS to `avcC` and the AAC config, DTS/PTS ordering,
  keyframe flags and track timescales, an initialization segment and one
  `moof`/`mdat` fragment per keyframe group, and the final durations in
  `mvhd`, `tkhd` and `mdhd`. Measured on Media Foundation: an unpatched file
  reported 13 ms instead of 1200 ms.
- All video and audio use a common monotonic epoch captured at session start.
  The recorder passes native PTS through; it does not infer timing from a
  ticker. PCM is normalized to 48 kHz interleaved `float32` and mixed before
  AAC encoding.
- `media.Writer` exposes only `WriteVideo`, `WritePCM`, `Close` and `Abort`,
  and returns `media.Info` on success. `Recorder` inserts that metadata
  directly into Library; it does not probe its own output.

## Other platforms

Not built. `capture/backend_other.go` and `audio_other.go` report
`capture.ErrUnsupported`. Proposed baselines are macOS 14+ and current Wayland
or X11 Linux desktops.

| Platform | Source and stream | H.264 / AAC |
|---|---|---|
| macOS | `SCShareableContent`, `SCContentFilter`, `SCStream` | VideoToolbox / AudioToolbox |
| Wayland | XDG ScreenCast portal + PipeWire | OpenH264 / FDK-AAC |
| X11 | XCB + XShm | OpenH264 / FDK-AAC |

### macOS

An Objective-C cgo bridge links ScreenCaptureKit, CoreMedia, CoreVideo,
VideoToolbox and AudioToolbox. Display/window IDs come from
`SCShareableContent`, not window titles. Pixel buffers use physical pixels and
BGRA; sample-buffer presentation timestamps become monotonic nanoseconds.

Preflight Screen Recording and Microphone consent where the API permits, then
let the OS make the request. A denial explains the relevant System Settings
page. ScreenCaptureKit's system audio/microphone support can feed the common
PCM path on supported OS versions; microphone capture otherwise remains a
separate AVFoundation audio backend rather than blocking video-only recording.

**macOS, to build.**

- Implement shareable-content enumeration, permissions, display/window streams,
  native audio and VideoToolbox/AudioToolbox adapters.
- Verify Retina dimensions, display changes, window resize/close, Screen
  Recording denial, microphone denial and app sleep/wake.

Exit: the same recording acceptance suite passes on macOS.

### Linux

Wayland capture must use `org.freedesktop.portal.ScreenCast` and PipeWire;
there is no supported direct Wayland desktop-read API. The portal owns source
selection and consent, so `Sources` exposes a logical “Screen or window…”
picker entry rather than pretending to enumerate windows. `Open`
performs selection when necessary and reuses the authorized session. A portal
restore token is treated as a credential: never log it, and invalidate it when
the portal rejects it.

PipeWire negotiates BGRA where possible and copies mapped buffers while
respecting stride. dmabuf is an optimization only after the memfd path works.
X11 uses XCB/XShm and is selected at runtime from the actual session, not by
displaying a Wayland error on every Linux machine.

Linux has no system equivalent of AVAssetWriter or Media Foundation Sink
Writer. Use OpenH264 and FDK-AAC through the same cgo encoder boundary, with
libyuv for BGRA-to-I420 conversion if profiling shows the Go conversion is not
fast enough. These are linked libraries; none introduces a media executable.

**Linux, to build: Wayland, then X11.**

- Implement portal consent/session/restore-token handling and PipeWire streams.
- Add XCB/XShm only after Wayland works; share encoders, PCM and muxing.
- Test portal cancel/deny, token expiry, stream reconnect, compositor restart,
  multi-monitor selection and X11 source close.

Exit: recording works on Wayland and X11 with clear unsupported /
permission errors rather than fallback executables.

## Acceptance tests

- Correct BGRA/RGB channel order, alpha handling, stride and physical-pixel
  dimensions on every backend.
- Repeated 100× open/close and preview/recording switches with no callback after
  close, goroutine growth or native memory growth.
- 4K frame queues remain bounded; preview latency does not affect recording.
- Audio/video drift stays below 50 ms over a five-minute recording, including a
  silent system-audio stream and a 44.1 kHz microphone.
- Source close, permission denial, encoder failure and disk-full all finalize or
  abort according to one tested policy; none reports a false success.
- Fragmented output remains readable after process termination.
- All live desktop tests remain behind `OTTR_LIVE=1`; unit tests use synthetic
  frames and fake backends and require no desktop or media executable.

## Status

| Phase | State |
|---|---|
| 0. Lock behavior, prove the native ABI | **done on Windows.** |
| 1. Common frame pipeline and preview | **done on Windows.** |
| 2. Encoders, PCM, fragmented MP4 | **done on Windows.** |
| 3. Windows recording vertical slice | **in progress.** WGC, WASAPI, the software encoders and the muxer are wired through `Recorder`, and a finished recording is added from the writer's metadata without probing it. Missing: hardware encoders (4K does not keep up with the software one), and a five-minute 1080p30 take with system audio and microphone, which no test has run yet. |
| 4. macOS backend | not started. |
| 5. Linux Wayland, then X11 | not started. |
| 6. Remove the remaining ffprobe/FFmpeg users | **done.** Nothing external is spawned or searched: metadata is read in Go (`internal/media/probe.go`), an import's poster comes from Media Foundation's source reader (`poster_windows.c`), sound decodes in Go, and `internal/tools` is deleted. Imports take MP4, MOV, M4A, MP3 and WAV; an MKV or WebM is refused when it is picked, saying to convert it first. |

What comes next on Windows is argued in
[research.md](research.md#recording-pipeline-next).

## Deliberately excluded

No FFmpeg fallback, native UI video player, area selection, camera, streaming,
DRM bypass, custom shader compositor, GPU zero-copy requirement, or handwritten
general-purpose demuxer in the first implementation. Zero-copy dmabuf/D3D11
sharing is worthwhile only after measurements show the single CPU readback/copy
is the bottleneck.

