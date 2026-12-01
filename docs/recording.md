# Recording

Windows-only in the current implementation. Other platforms report
`capture.ErrUnsupported` from the backend.

Capture is native now — Windows Graphics Capture through cgo, no `gdigrab`, no
`ddagrab`, no MJPEG preview socket. Encoding and muxing are native too:
`internal/media` encodes with Media Foundation's encoders and writes the MP4
itself, so a recording spawns no program at all. See
[Native capture and media redesign](native-capture.md) for the remaining phases.

## Why this design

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

```
Windows.Graphics.Capture ──BGRA──┬─► preview (Go JPEG, 5 fps) ─► window bitmap
  (display or window)            └─► each picture for as long as it is up (framePump)
                                          │ BGRA, one frame in flight
                                          ▼
                              internal/media.Writer
                    BGRA → NV12 (in place) → H.264 MFT ─┐
WASAPI loopback ─┐                                     ├─► fragmented .mp4
WASAPI microphone┴─► pcmMixer (48 kHz stereo) ─► AAC MFT ┘
WASAPI (any) ───────────► liveFeed ─► asr live sink ─► live subtitles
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

`capture.Previewer` opens the same source at `previewFPS` (5) and keeps only the
newest raw frame; a goroutine in the process scales it to 1600 pixels wide and
encodes it as a quality-90 JPEG, at most five times a second. There is no socket, no MJPEG
parser and no second process: the first frame appears in about 180 ms, and a
slower window only causes frames to be skipped.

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

`Recorder.Preview()` returns the newest JPEG from the recording's own preview
stream, and the window decodes it into a bitmap at most five times a second, so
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

Files are written to `<userData>/recordings/Recording YYYY-MM-DD HH.MM.SS.mp4`
with `libx264 -preset veryfast -crf 23 -pix_fmt yuv420p` and `aac 160k` when
audio is present. `yuv420p` keeps the file playable everywhere, the system's
own player included.

The recording canvas is fixed by the first frame: its size, rounded down to even
sides, is what the encoder is told. A window that resizes afterwards is scaled
and letterboxed into that canvas, so the codec's configuration never changes
mid-file. Frames are BGRA straight from the capture, and the encoder converts
them once.

### Encoder

The encoder is probed once per run (`encoder_windows.go`): `h264_nvenc`,
then `h264_qsv`, then `h264_amf`, each opened on a tiny test frame, and
`libx264` when none opens. A build offering a hardware encoder is no promise it
works — `h264_nvenc` fails without `nvcuda.dll`.

Measured on a 4K desktop, 8 seconds of 30 fps capture: `libx264` used 14.08 CPU
seconds, `h264_qsv` 9.38 — 33% less, and a slightly smaller file.

The file is a **fragmented mp4** (`-g 30 -movflags
+frag_keyframe+empty_moov+default_base_moof`): each keyframe's fragment is
written as it finishes rather than holding the index until the end. A recording
that dies without stopping cleanly — a killed process, a lost power — is still
playable up to its last keyframe. Measured on a killed 8-second recording: the
fragmented file played 5.77 seconds, while the plain mp4 of the same recording
was unreadable and remuxing recovered nothing.

The fragmentation changes nothing for the rest of the pipeline: `media.Probe`
reads the duration back out of the header the writer patched, and
`asr.ExtractWav` decodes the sound in Go.

## Testing

`backend_test.go` needs no desktop and no media program: it uses a fake backend
of synthetic frames and covers the bounded queue (newest two, oldest dropped,
cancellation), BGRA→RGBA channel order, stride removal, aspect-fit letterboxing,
the JPEG preview rate and the previewer's error reporting.

`recorder_windows_test.go` performs real recordings, all behind `OTTR_LIVE=1`:

- sources enumeration,
- one stream: tightly packed BGRA at physical pixels, a monotonic PTS, and a
  second `Close` that is safe,
- preview: a JPEG arrives from the real desktop,
- screen + system audio: asserts a valid JPEG preview frame arrives, a second
  `Start` is rejected, and the output has both video and audio,
- video only,
- microphone,
- a closed window is refused rather than recorded,
- a screenshot is a PNG at the source's own size and lands as `screenshot`.
