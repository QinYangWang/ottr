# ADR-0001: Load sherpa-onnx at run time through our own cgo shim

**Summary.** In the context of local speech recognition, facing an ASR library
that is optional and fetched rather than committed, we decided for a small C
shim that loads `sherpa-onnx-c-api` at run time — and against the official Go
SDK and against spawning the `sherpa-onnx` program — to achieve an app that
starts, records and builds without the library, accepting that we maintain the
shim and a vendored header.

- **Status**: amended (2026-12-04: isolated self-reexec worker subprocess)
- **Date**: 2026-11-29 (amended 2026-12-04)
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/asr/native/**`, `internal/asr/runtime.go`, `internal/asr/worker*.go`
- **Related**: [research.md#sherpa-onnx-go-sdk](../research.md#sherpa-onnx-go-sdk), [transcription.md](../transcription.md)

## Context

Ottr recognises speech with sherpa-onnx. The shim has been in place since the
move off the spawned `sherpa-onnx` process; this record exists because the
choice was questioned again on 2026-11-29, when the official Go SDK was
proposed as a replacement.

**Requirements addressed**

- Ottr starts and records when the ASR library is missing; only transcription
  reports it.
- A `CGO_ENABLED=0` build compiles and answers "native ASR is not available in
  this build".
- The library is fetched and checked by archive digest, never committed, and is
  looked for only in the app's resources and the configured `bin` directory.

**Evidence**: the Go SDK's Windows module links with
`#cgo LDFLAGS: -lsherpa-onnx-c-api -lonnxruntime` and commits its DLLs inside
the module (`k2-fsa/sherpa-onnx-go-windows` at `a2ca8bb`). Details and what was
not tested are in the research note.

## Decision drivers

- ASR stays optional at start-up and at build time.
- One pinned library, in a place Ottr chooses.
- The API surface Ottr needs is narrow: online and offline recognition,
  diarization, speaker embedding.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| Own cgo shim, library loaded at run time | Start-up and no-cgo builds do not depend on the library; one clear error when it is missing or incompatible | About 525 lines of C and a vendored header to keep in step with upstream | chosen |
| Official Go SDK (`sherpa-onnx-go/v2`) | No shim to maintain; whole API available | Binds the DLLs at link time; no no-cgo stub; DLLs and version come from the Go module | rejected: breaks the three requirements above |
| Spawn the `sherpa-onnx` program | No cgo | A process per job, output scraped from stdout, a fresh recognizer per live chunk | rejected: this is what the shim replaced |

## Decision

Call sherpa-onnx only through `internal/asr/native`. The C shim loads the
library with `LoadLibraryExW` or `dlopen`, resolves its entry points once, and
takes its struct layouts from the vendored upstream header. No package links
against sherpa-onnx at build time, no package above `internal/asr` sees a C
type, and every exported function in `native_cgo.go` has a counterpart in
`native_stub.go`.

## Consequences

**Positive**

- Recording, import and the window work on a machine with no ASR library.
- Upgrading sherpa-onnx is a new header and a new recorded digest, not a Go
  module bump.

**Negative — accepted on purpose**

- Each new sherpa-onnx function Ottr uses needs a table entry, a shim function
  and a stub.
- The vendored header must match the library that is loaded; a mismatch is
  ours to catch.

**Risks and follow-ups**

- Revisit if ASR becomes mandatory and always bundled, or if Ottr needs a much
  wider part of the API.

**Not compliant yet**

- None found.

## Amendment (2026-12-04): Run the cgo shim in an isolated self-reexec worker

Measured on macOS 26.6.2 (arm64) with SenseVoice Small int8: loading the model
in-process raised RSS to 552.9 MB, and calling `SherpaOnnxDestroyOfflineRecognizer`
left 538.4 MB permanently retained in the app's process because ONNX Runtime's
C++ allocator does not return arenas to the OS. A crash inside native inference
also took down the desktop window.

To reclaim 100% of native memory when idle while keeping all three original
requirements (no build-time linking, `CGO_ENABLED=0` stub, single packaged
binary with no external `sherpa-onnx` CLI):

- `cmd/studio` and `cmd/perfprobe` invoke `asr.MaybeRunWorker()` at the very top
  of `main` before touching GUI or SQLite state.
- When ASR, VAD, diarization or runtime probing runs, `internal/asr` spawns
  `os.Executable()` with `OTTR_ASR_WORKER=1` and talks to it over length-prefixed
  binary-framed stdin/stdout pipes (`internal/asr/worker_proto.go`, `worker.go`,
  `worker_client.go`). The worker still loads `sherpa-onnx-c-api` at run time
  through `internal/asr/native`.
- After `recognizerIdle` (2 minutes) or `Service.Close()`, the worker exits and
  the OS reclaims 100% of ONNX Runtime and model memory. Diarization runs in an
  ephemeral worker that exits as soon as speaker labels finish.
- The parent UI process never calls `dlopen`/`LoadLibraryExW` on `onnxruntime`.

## Implementation and enforcement

- [`internal/asr/native/sherpa_shim.c`](../../internal/asr/native/sherpa_shim.c) — run-time loading and the function table.
- [`internal/asr/native/native_stub.go`](../../internal/asr/native/native_stub.go) — the no-cgo build.
- [`internal/asr/runtime.go`](../../internal/asr/runtime.go) — where the library is looked for.
- [`internal/asr/worker.go`](../../internal/asr/worker.go), [`internal/asr/worker_client.go`](../../internal/asr/worker_client.go) — isolated self-reexec worker and lifecycle.
- Check: `docs/REVIEW.md` — "sherpa-onnx is not linked at build time and the no-cgo build compiles".
- Mechanical: `CGO_ENABLED=0 go build ./...`; `rg 'sherpa-onnx-go|#cgo LDFLAGS.*sherpa' --glob '*.go' --glob go.mod .` prints nothing.
