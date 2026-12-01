# Research

Notes written before a decision, so the decision can cite them. A research note
is not a decision and binds no code: it records what was read, what was
measured, what was not, and the choices left to the owner.

- A note that ends in a decision gets an ADR in [`adr/`](adr/README.md),
  and its status line here names it. The note is then history; the ADR is the
  rule.
- A note is dated and names its sources by commit, so a reader can tell how old
  the facts are. Upstream projects move; re-read before relying on a note older
  than a release or two.
- "Verified" means a file was read or a command was run on the date given.
  Everything else is listed under "Not verified".

| Section | Question | Status |
| --- | --- | --- |
| [Cap comparison](#cap-comparison) | How Cap records, and how Ottr's pipeline compares | reference; no decision needed |
| [sherpa-onnx Go SDK](#sherpa-onnx-go-sdk) | Keep the runtime-loaded cgo shim or adopt the official Go SDK | decided: [ADR-0001](adr/ADR-0001-load-sherpa-onnx-at-run-time-through-our-own-cgo-shim.md) |
| [Recording pipeline next](#recording-pipeline-next) | GPU encode path, separate audio tracks, capture metadata | open: three owner decisions |
| [Editing readiness](#editing-readiness) | What to build, and what to capture now, so editing can be added later | open: two owner decisions |

## Cap comparison

- **Date**: 2026-11-29
- **Question**: how does Cap (cap.so) record the screen, and what in it is worth
  taking for Ottr?
- **Sources**: [CapSoftware/Cap](https://github.com/CapSoftware/Cap) `main` at
  `4300ccb`; Ottr `master` at `7cf9845`.
- **Status**: reference. The choices it raises are in
  [recording-pipeline-next.md](#recording-pipeline-next).

### What was read

In Cap: the `crates/` listing, `crates/recording/Cargo.toml`, `src/lib.rs`,
`src/capture_pipeline.rs`, `src/studio_recording.rs` (declarations only),
`src/output_pipeline/win.rs` (encoder selection), `src/output_pipeline/oop_muxer.rs`,
`crates/cap-muxer/src/main.rs` (stdin handling), `apps/desktop-gpui/README.md`,
and the root `AGENTS.md`.

In Ottr: `docs/recording.md`, `docs/recording.md`, `docs/architecture.md`,
and the file lists of `internal/capture` and `internal/media`.

### Cap, verified

- **Shape**: a Rust workspace with about fifty crates under `crates/`. The
  desktop app is `apps/desktop-gpui`, native GPUI; its README says it replaced
  the Tauri app from 0.6.1.
- **Capture**: per-platform crates — `scap-direct3d` (Windows), a
  ScreenCaptureKit path (macOS), and `pipewire`, `ashpd` and `x11rb` as Linux
  dependencies of the recording crate.
- **Windows encoding**: `win.rs` first tries `cap_enc_mediafoundation::H264Encoder`
  and feeds it `ID3D11Texture2D` frames. A validation failure, a recoverable
  runtime error, or a previously recorded hardware-encoder crash
  (`hardware_encoder_disabled`) switches to `cap_enc_ffmpeg::h264::H264Encoder`,
  the software path.
- **Muxing**: FFmpeg's libraries are linked (`ffmpeg::format::output`, with
  fragmented-MP4 options). An optional out-of-process muxer, the `cap-muxer`
  binary, takes packets on stdin; `oop_muxer.rs` spawns it, keeps its stderr and
  respawns it after a cooldown.
- **Modes**: `RecordingMode` is `Studio`, `Instant` or `Screenshot`.
- **Studio recordings**: a pipeline holds separate outputs for the screen, the
  microphone, the camera and system audio, plus a cursor pipeline. Each
  pause/resume starts a new `segment-N` directory under `content/segments`.
- **Robustness**: the recording crate has modules for `recovery`,
  `fragmentation` (with a manifest), `track_heal`, `sync_calibration` and
  `output_validation`.

### Comparison

| Aspect | Cap | Ottr |
| --- | --- | --- |
| Capture API on Windows | Windows Graphics Capture | Windows Graphics Capture |
| Frame path | D3D11 texture to the encoder | CPU BGRA readback, BGRA to NV12 in Go |
| Video encoder | Hardware Media Foundation H.264, FFmpeg software fallback | Media Foundation software H.264 |
| Muxer | FFmpeg libraries, optionally in a child process | Own fragmented MP4 writer over `mp4ff`, in process |
| Audio | Microphone and system audio as separate outputs | Mixed to one 48 kHz stereo AAC track |
| Output | Multi-track project per segment (Studio) or one MP4 (Instant) | One MP4 |
| Platforms | Windows, macOS, Linux | Windows |
| External media dependency | FFmpeg | None |

### What follows for Ottr

- **Take**: the texture-to-hardware-encoder path with a software fallback.
  `docs/recording.md` already records that 4K does not keep up with the
  software encoder and that the hardware sequence was proven on one machine.
- **Take**: keeping microphone and system audio apart, at least for ASR.
- **Leave**: the out-of-process muxer, the Studio project model and the FFmpeg
  dependency. They serve an editing product and hardware-driver crashes Ottr
  has not met; Ottr's no-FFmpeg rule is
  [ADR-0002](adr/ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md).

### Not verified

- How Cap composites a Studio recording at export. The `rendering`, `editor`
  and `export` crates exist; none was read.
- Cap's macOS and Linux encoders, and its camera path.
- Cap's speech recognition. `apps/desktop-gpui` has `transcription/`,
  `parakeet_split.rs` and a `diarize` crate; none was read.
- Any performance figure for Cap. None was measured.

## sherpa-onnx Go SDK

- **Date**: 2026-11-29
- **Question**: is calling sherpa-onnx through Ottr's own runtime-loaded cgo
  shim reasonable, or should it be replaced with the official Go SDK?
- **Sources**: [k2-fsa/sherpa-onnx-go](https://github.com/k2-fsa/sherpa-onnx-go)
  `go.mod` on `master`;
  [k2-fsa/sherpa-onnx-go-windows](https://github.com/k2-fsa/sherpa-onnx-go-windows)
  at `a2ca8bb`; Ottr `master` at `7cf9845`.
- **Status**: decided — keep the shim.
  [ADR-0001](adr/ADR-0001-load-sherpa-onnx-at-run-time-through-our-own-cgo-shim.md).

### The Go SDK, verified

- `github.com/k2-fsa/sherpa-onnx-go/v2` requires three platform modules
  (`-linux`, `-macos`, `-windows`), each at v2.0.3.
- The Windows module is cgo over the same C API Ottr uses: it ships `c-api.h`
  and `sherpa_onnx.go`, and `build_windows_amd64.go` is

  ```go
  // #cgo LDFLAGS: -L ${SRCDIR}/lib/x86_64-pc-windows-gnu -lsherpa-onnx-c-api -lonnxruntime
  ```

- The DLLs (`sherpa-onnx-c-api.dll`, `sherpa-onnx-cxx-api.dll`,
  `onnxruntime.dll`) are committed inside the module under `lib/<triple>/`.

So the SDK removes neither cgo nor the native libraries. It changes when the
library is bound: at link time instead of at run time.

### Ottr's shim, verified

- `internal/asr/native/sherpa_shim.c` loads `sherpa-onnx-c-api` with
  `LoadLibraryExW` (or `dlopen`) and resolves 36 entry points into a function
  table once per process; a missing symbol is one named error.
- Configuration structs come from the vendored header
  `sherpa_c_api_v2.0.1.h`.
- `native_stub.go` gives a `CGO_ENABLED=0` build the same Go API, returning
  `ErrUnavailable`.
- `internal/asr/runtime.go` looks only in the app's resources and the
  configured `bin` directory, never on `PATH`.
- Size: 525 lines of C, 85 of header, about 400 of Go, plus the 4,905-line
  vendored header.

### Comparison

| Requirement Ottr states | Shim | Go SDK |
| --- | --- | --- |
| The app starts and records without the ASR library (`docs/transcription.md`) | Yes: loaded on first use | The exe imports the DLLs at link time |
| A `CGO_ENABLED=0` build compiles and says ASR is unavailable (`AGENTS.md`) | Yes: `native_stub.go` | No stub in the module's file list; Ottr would wrap it |
| The library is fetched and pinned by archive digest, never committed (`docs/models.md`) | Yes | Version comes with the Go module; DLLs sit in the module cache |
| Only the app's own directories are searched | Yes | Decided by the OS loader |
| Maintenance per new sherpa feature | One table entry and one shim function | None |

### Recommendation

Keep the shim. Revisit if ASR becomes mandatory and always bundled, or if Ottr
needs a much wider part of the sherpa API than recognition, diarization and
speaker embedding.

### Not verified

- That an Ottr build linked against the SDK refuses to start without the DLLs.
  This is how Windows treats an import-table dependency; no such build was
  made.
- Whether `sherpa_onnx.go` carries a build tag that excludes it without cgo. It
  was not opened.
- The SDK on macOS and Linux.

## Recording pipeline next

- **Date**: 2026-11-29
- **Question**: with the same features and as few dependencies as possible,
  what should the recording pipeline change, and what does each change need
  proven first?
- **Sources**: [cap-recording-design.md](#cap-comparison);
  `docs/recording.md` (the encoder measurements and the hardware proof);
  `docs/recording.md`; Ottr `master` at `7cf9845`.
- **Status**: open. Three decisions below are the owner's; none is taken.

### The dependency position today

| Function | Provided by | Third-party code |
| --- | --- | --- |
| Screen and window capture | Windows Graphics Capture | none |
| Audio capture | WASAPI | `moutend/go-wca`, `go-ole` (COM bindings) |
| Encode | Media Foundation software H.264 and AAC | none |
| Container | `internal/media` fragmented MP4 writer | `Eyevinn/mp4ff` |
| Import decode | MyGo's Go decoders | via MyGo (`go-aac` is LGPL) |
| Storage | SQLite | `modernc.org/sqlite` |
| ASR, diarization | sherpa-onnx, loaded at run time | sherpa-onnx, onnxruntime |
| Window | MyGo | MyGo |

The only dependency that cannot be replaced by the operating system or a small
amount of Go is the inference runtime. Replacing `mp4ff` or `go-wca` with
hand-written code would trade a small dependency for maintenance and is not
proposed.

### Proposal 1 — GPU frame path with a hardware encoder

**Problem.** `docs/recording.md` measures the software path at 10 ms a
frame at 1080p and 35 ms at 4K, plus 5.4 ms and 24 ms for BGRA to NV12 in Go.
4K at 30 fps has 33 ms a frame, so 4K does not record.

**Shape.** Keep the captured frame as a D3D11 texture; convert BGRA to NV12 on
the GPU with the D3D11 video processor; hand the NV12 texture to a hardware
encoder MFT; fall back to today's software path when no hardware encoder
accepts a test frame or one fails mid-recording. No new dependency: all of it
is Direct3D 11 and Media Foundation.

**Already proven** (`docs/recording.md`, Intel UHD 770): the hardware MFT
is found, accepts NV12 textures through a DXGI device manager, runs
asynchronously, and its Annex B output converts to `avc1` samples with code
that exists.

**Not proven.**

- The GPU colour conversion: no measurement of the video processor exists.
- An NVIDIA or AMD machine. The note records that NVIDIA is reached only
  through the DX12 encoder MFT.
- The preview and the live poster, which read BGRA on the CPU today, once the
  frame stays on the GPU.
- Fallback mid-recording without a gap or a codec-configuration change.

**Conflicts.** `docs/recording.md` lists "GPU zero-copy requirement" and
"custom shader compositor" under *Deliberately excluded*, saying zero-copy is
worthwhile only after measurements show the CPU copy is the bottleneck. The 4K
figures above are that measurement for encode and conversion; the readback copy
itself has not been isolated.

### Proposal 2 — keep microphone and system audio apart

**Problem.** `capture/mix.go` mixes every source to one 48 kHz stereo track
before encoding. After that, who spoke on which side cannot be recovered, and a
later editor cannot change the balance.

**Options.**

| Option | For | Against |
| --- | --- | --- |
| A. Mixed track only (today) | Plays everywhere; smallest file | Sources are lost |
| B. Mixed track first, source tracks after it in the same MP4 | One file; default playback unchanged if players pick the first track | More bitrate; player behaviour with extra tracks is untested; the writer and probe must handle several audio tracks |
| C. Mixed track in the MP4, sources in sidecar files | MP4 unchanged | Two or three files to move, delete and keep in sync |
| D. Separate feeds to ASR only, nothing extra stored | No file change | Helps live and post-recording ASR only if the feed is kept until the offline pass |

**Not proven.** How Ottr's own player (`ui/video`), Windows' player and a
browser treat an MP4 with three audio tracks. Whether diarization quality
improves when the two sources are recognised separately; no comparison was run.

### Proposal 3 — record capture metadata

**Problem.** Things an editor or a zoom effect needs later cannot be
reconstructed from pixels: pointer position and clicks over time, display
scale, and the captured window's bounds.

**Shape.** A timed sidecar (or SQLite rows) on the recording's own clock, while
the pointer keeps being drawn into the picture as today (`StreamConfig.Cursor`).
Capturing clicks needs a global input hook, which is a new permission-shaped
surface and should be judged as one.

**Not proven.** The cost of sampling the pointer at frame rate; whether a
global hook is acceptable to the owner at all.

### Decisions for the owner

1. Lift the "no GPU zero-copy requirement" exclusion and build Proposal 1 as
   the rest of phase 3 — or keep 1080p as the supported ceiling.
2. Which audio option (A–D). B and C change the file a user ends up with.
3. Whether pointer and click metadata are captured at all, and whether a global
   input hook is acceptable.

Each becomes an ADR when it is decided and first implemented, not before.

### What to measure before implementing

- Frame time for texture conversion plus hardware encode at 1080p and 4K, on at
  least one Intel and one non-Intel GPU.
- A five-minute 1080p30 recording with system audio and microphone:
  `docs/recording.md` says no test has run it yet.
- Playback of a three-audio-track MP4 in the three players named above.

## Editing readiness

- **Date**: 2026-11-29
- **Question**: how should Ottr be shaped now so that editing can be added
  later without rewriting recording, storage or transcripts?
- **Sources**: `docs/native-playback.md` (decoder and seek contracts),
  `docs/storage.md`, `docs/recording.md` (muxer ownership),
  [cap-recording-design.md](#cap-comparison); Ottr `master` at
  `7cf9845`.
- **Status**: open. This is a design proposal; nothing here is built or
  measured.

### Principle: non-destructive

A recording is never modified. An edit is a list of source time ranges kept in
SQLite; preview and export read the original file through that list. Deleting
an edit restores the recording, and a transcript never has to be re-run because
of a cut.

### Three pieces

| Piece | What it is | Depends on |
| --- | --- | --- |
| `timeline` | Pure Go. The edit list and the mapping between source time and output time. No platform code, no I/O. | nothing |
| `media.Reader` | The counterpart of `media.Writer`: open, seek to a time, read decoded frames and PCM, and read encoded samples as they are. | Media Foundation Source Reader on Windows, as `docs/native-playback.md` already plans for the decoder |
| export service | Walks the timeline, copies or re-encodes, writes through `media.Writer`. Runs as a `jobs` job. | the two above |

**Transcripts.** Segments stay keyed to source time. The timeline maps them to
output time for display, subtitles and export. "Delete these sentences" is then
a cut whose range comes from the segments' own timestamps.

**Sample copy.** Ottr owns its MP4 writer, so an export can copy encoded
samples for every stretch between cuts and re-encode only the frames between a
cut point and the next keyframe. A trim then costs I/O, not an encode, and
loses no quality. Recordings already cut a fragment at each keyframe.

### Capture now what cannot be recovered later

These are in [recording-pipeline-next.md](#recording-pipeline-next), because
they change recording, not editing: separate audio sources, pointer and click
metadata, display scale and window bounds. A regular keyframe interval is
already there.

### Stages

Build one, stop when the product does not need the next.

| Stage | Adds | New machinery |
| --- | --- | --- |
| 1 | Trim and cut | `timeline`, a migration for the edit list, sample-copy export |
| 2 | Cuts driven from the transcript | time mapping in the transcript view and subtitle export |
| 3 | Crop, zoom, burned-in captions | frame-accurate decode, a per-frame transform, full re-encode |
| 4 | Several sources in one picture (camera overlay) | a compositor and a multi-track project format |

Only stage 4 needs what Cap's Studio mode has. Adopting a project format or a
compositor before then would be cost without a feature.

### Schema sketch

Not a migration; a shape to argue with.

```
edit(media_id, idx, src_start_ms, src_end_ms)   -- kept ranges, in output order
```

Migrations are append-only, so this is a new file when stage 1 starts. Whether
an edit belongs to the media row or to a separate "version" of it is one of the
decisions below.

### Conflicts with what is written

- `docs/recording.md` excludes a "custom shader compositor". Stage 3
  transforms can use the D3D11 video processor for crop and scale; captions
  and stage 4 cannot avoid drawing. Reaching stage 3 means reopening that line.
- `docs/native-playback.md` plans `media.Decoder` for playback; today video
  plays through MyGo's `ui/video`. `media.Reader` here is the same contract and
  should be one type, not two.

### Decisions for the owner

1. Whether editing is on the roadmap at all, and to which stage.
2. One edit per recording, or named versions of a recording.

### Not verified

- Frame-accurate seek with the Media Foundation Source Reader on Ottr's own
  fragmented files. `internal/media/poster_windows.c` reads one frame from an
  import; nothing reads a recording at an arbitrary time.
- That players accept a file whose first GOP after a cut was re-encoded with a
  different encoder configuration from the copied samples around it. This
  decides whether sample copy needs matching SPS/PPS or a second sample entry.
- Whether `ui/video` can play through an edit list, or preview needs its own
  player path.
