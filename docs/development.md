# Development

## Requirements

| Tool | Version | Why |
|---|---|---|
| Go | 1.27+ | MyGo requires 1.27 |
| sherpa-onnx | v2.0.1 C API library | offline ASR (optional; transcription tests skip without it) |
| C toolchain | gcc/clang (mingw on Windows) | cgo: the ASR wrapper, WGC capture and the encoder bridge are C |
| Windows 10/11 | — | recording is Windows-only today |

No Node, no Bun, no FFmpeg: the window is native UI written in Go, and every
media operation — capture, encoding, muxing, probing, decoding, playback — is
in process. cgo is used by `internal/asr/native`, `internal/capture` and
`internal/media`; `CGO_ENABLED=0` still builds the whole app, with ASR and
recording unavailable and saying so.

Nothing external is spawned or searched for media: FFmpeg, ffprobe,
`internal/tools` and the named pipes they fed are gone. Imports take MP4, MOV,
M4A, MP3 and WAV; anything else is refused with what to do about it.

The sherpa-onnx library is looked for in the app's merged `resources/bin`,
the platform directory used directly by `go run` (for example
`resources/windows-amd64/bin`), and then `<userData>/bin`.
`PATH` is never used, because a library from there could be any build with any
dependencies. See [Resources](models.md#packaging) for shipping it with the app — that
is why `CGO_ENABLED=1 go tool mygo build` is the command, not plain
`go tool mygo build`.

## Run

```sh
CGO_ENABLED=1 go run ./cmd/studio
```

`CGO_ENABLED=1` is what makes ASR work; without it the app builds and runs, and
transcription says native ASR is unavailable. Likewise `CGO_ENABLED=1 go tool
mygo dev` and `CGO_ENABLED=1 go tool mygo build`: the MyGo tool defaults to
`CGO_ENABLED=0`, and a build without cgo has no ASR.

The window has no webview and so no devtools. `ui.NewTester` runs the view
without a window, for tests (see below).

## Layout on disk

```
cmd/studio/main.go      entry point
internal/               services (see architecture.md) and the window (internal/native)
migrations/*.sql        embedded migrations
docs/                   documentation; docs/design holds the UI reference
docs/design/            tokens.css, component examples, page HTML and screenshots
.agents/skills/             project skills, including the Doop canvas workflow
```

## Data locations

| Path | Contents |
|---|---|
| `%APPDATA%\Ottr\ottr.db` | SQLite database |
| `%APPDATA%\Ottr\recordings\` | recorded `.mp4` files |
| `%APPDATA%\Ottr\models\` | ASR model directories |
| `%APPDATA%\Ottr\diarization\` | Pyannote segmentation and speaker embedding models |
| `%APPDATA%\Ottr\bin\` | `sherpa-onnx-c-api.dll` + onnxruntime DLLs |

## Prepare ASR

1. Install SenseVoice, FunASR Nano or Qwen3 ASR from **Settings ▸ Transcription**
   with `Download`; the pinned archive is verified and unpacked into
   `%APPDATA%\Ottr\models\`. Other model families are not supported yet.
2. To install one by hand instead, download it from the sherpa-onnx model
   releases and extract it under `%APPDATA%\Ottr\models\`; `Re-check` finds it.
3. Copy the C API library — `sherpa-onnx-c-api.dll` on Windows,
   `libsherpa-onnx-c-api.dylib` on macOS, `libsherpa-onnx-c-api.so` on Linux —
   with its `onnxruntime` libraries into `%APPDATA%\Ottr\bin\`, from the
   release matching the pinned version in
   [Models](models.md#native-runtime). No `sherpa-onnx` executable is used.

Transcription then appears automatically in the Session page. Without these
files the UI shows the real error and no transcript is produced.

## Tests

```sh
go vet ./...
go test ./...
```

Test suites and what they touch:

| Package | Kind |
|---|---|
| `internal/storage` | real SQLite temp DB |
| `internal/library` | real SQLite, real SQL |
| `internal/media` | real encoders write a real clip, and the prober reads it back |
| `internal/capture` | real screen/audio recording (Windows) |
| `internal/asr` | real sherpa-onnx library run on a real WAV (skips without it) |
| `internal/translate` | real HTTP call to MyMemory |
| `internal/summary` | local `httptest` server exercising the production HTTP path |
| `internal/native` | the view in `ui.NewTester`, over a real SQLite database |

Tests that need an external dependency call `t.Skip` (never `t.Fatal` or a
fake) when it is missing: no ffprobe, no recorder device, no ASR model, no
network.

Run a single suite:

```sh
go test ./internal/capture -run TestRecordScreenWithSystemAudio -v
```

The capture suite records real screen content for several seconds per test, so
the full run takes ~25 s.

## Measuring memory

A task manager shows one number and that number has several sources: the Go
heap, onnxruntime's arenas, Media Foundation's encoder and the live recognizer's
model. `cmd/perfprobe` separates them, phase by phase, with no screen capture and
no device:

```
CGO_ENABLED=1 go run ./cmd/perfprobe -seconds 30 -w 1920 -h 1080
CGO_ENABLED=1 go run ./cmd/perfprobe -seconds 30 -w 3840 -h 2160 -live -heap heap.pprof
```

It prints the resident set, the private bytes and the Go heap after each phase,
then names how much of what is left over the Go runtime can explain. Measured on
the development machine (i5-12500, software H.264):

| Canvas | Peak RSS recording | Peak private | Go heap |
|---|---|---|---|
| 1280×720 | ~210 MB | ~680 MB | 8.5 MB |
| 1920×1080 | ~450 MB | ~690 MB | 8.6 MB |
| 3840×2160 | ~600 MB | **1.9 GB** | 32 MB |

Read it as: the encoder owns a few hundred megabytes of native memory at 1080p
and a couple of gigabytes of commitment at 4K, while the Go side of a recording
is tens of megabytes. `-live` adds the ASR model and its recognizer, which is
where a `SenseVoice`-sized model's 250 MB and a `FunASR Nano`'s gigabyte go. A
`-heap` profile answers the Go half with `go tool pprof -top heap.pprof`.

## Adding a migration

1. Create `migrations/000N_name.sql`.
2. It is embedded automatically by `migrations/migrations.go`.
3. Never edit an applied file — add a new one.

## Adding a page

0. Draw the page on the Doop canvas first and sync it into `docs/design` with
   `node .agents/skills/doop-canvas/scripts/build.js --shots`; see
   [AGENTS.md](../AGENTS.md).
1. Add the state it shows to `internal/native.App`, and a `func (a *App) page(c
   *ui.Context)` that draws it.
2. Wire it into `App.view`, beside the recording and session pages.
3. If it runs a job, record it with `internal/jobs` (`jobs.Run` returns its
   ID and gives the work a context and a progress function). Change the state
   through `a.update`. `App.pending` asks the job table whether something is
   still running, so the view keeps drawing frames until it settles and can
   offer `Cancel` (`Jobs.Cancel`).
4. Test it with `ui.NewTester(a.view, w, h)`: click by label, then `tt.Frame()`
   until the job's result shows.
5. To look at a page while working on it, run
   `OTTR_PREVIEW=<folder> go test ./internal/native -run TestPreview`: it writes PNGs
   of the main window: the library, the recorder, the settings pages and every
   responsive layout, into that folder. See `internal/native/preview_test.go`.
