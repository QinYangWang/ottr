# ADR-0003: Run the runtime-loaded sherpa-onnx cgo shim in an isolated self-reexec worker

**Summary.** In the context of local speech recognition, facing ONNX Runtime
retaining ~538 MB of RSS in the desktop process after a recognizer is destroyed
and native inference crashes taking down the UI, we decided to run our
runtime-loaded `sherpa-onnx` cgo shim inside an isolated self-reexec worker
subprocess — and against keeping inference in the UI process or packaging a
second binary — to reclaim 100% of native memory on idle while keeping one
binary, no build-time linking and a working `CGO_ENABLED=0` build, accepting a
small stdin/stdout RPC layer.

- **Status**: accepted
- **Date**: 2026-12-04
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/asr/native/**`, `internal/asr/runtime.go`, `internal/asr/worker*.go`
- **Supersedes**: ADR-0001
- **Related**: [ADR-0001](ADR-0001-load-sherpa-onnx-at-run-time-through-our-own-cgo-shim.md), [transcription.md](../transcription.md)

## Context

ADR-0001 moved `sherpa-onnx` to an in-process runtime-loaded cgo shim so Ottr
starts, records and builds without the library. In practice, ONNX Runtime's C++
allocator does not return freed arenas to the OS when a recognizer is destroyed,
leaving hundreds of megabytes permanently resident in the UI process after a
single transcription. A crash inside native inference also terminates the whole
desktop window.

**Requirements addressed**

- All three requirements from ADR-0001 still hold: Ottr starts and records
  without the ASR library, `CGO_ENABLED=0` compiles, and the library is loaded
  at run time from Ottr's own `bin` directory rather than linked at build time.
- Idle memory returns to baseline once recognition stops: exiting the worker
  reclaims 100% of ONNX Runtime and model RSS.
- Single packaged executable with no external `sherpa-onnx` CLI and no extra
  installer artifact.

**Evidence**: measured on macOS 26.6.2 (arm64, SenseVoice Small int8):
in-process `SherpaOnnxCreateOfflineRecognizer` raised RSS to 552.9 MB and
`SherpaOnnxDestroyOfflineRecognizer` left 538.4 MB permanently retained. With
the self-reexec worker, the parent process peak memory footprint stayed at
19.1 MB while the worker exited after `recognizerIdle`, returning 100% of its
~725 MB peak RSS to the OS.

## Decision drivers

- Full OS-level memory reclamation after transcription finishes.
- Crash isolation between native C++ inference and the desktop UI.
- Zero packaging complexity (one binary, works with `go run`, `mygo build` and
  `go test`).

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| Self-reexec worker running `internal/asr/native` | 100% memory reclaimed on exit; crash isolation; single binary; preserves runtime loading and `CGO_ENABLED=0` | Small binary-framed stdin/stdout RPC layer (~300 lines) | chosen |
| Keep inference in-process (ADR-0001) | No IPC | ~538 MB+ permanently retained after `Destroy()`; native crash kills UI | rejected: superseded |
| Separate `ottr-asr` binary | Same memory/crash isolation | Second binary to build, sign and package per platform; breaks `go run ./cmd/studio` out of the box | rejected: unnecessary packaging cost |
| Spawn upstream `sherpa-onnx` CLI | No cgo | One process per job, stdout scraping, no shared live/batch/VAD/diarization lifecycle | rejected: same reasons as ADR-0001 |

## Decision

Keep calling `sherpa-onnx` exclusively through `internal/asr/native`'s
runtime-loaded cgo shim with its `CGO_ENABLED=0` stub, and execute all native
ASR calls (runtime probing, offline/live recognition, Silero VAD, diarization
and speaker embeddings) inside a self-reexec child process of `os.Executable()`
started with `OTTR_ASR_WORKER=1`. Shipped binaries (`cmd/studio`,
`cmd/perfprobe`) call `asr.MaybeRunWorker()` at the top of `main` before
initializing GUI or database state. The worker exits after `recognizerIdle`
(2 minutes) or `Service.Close()`; diarization runs in an ephemeral worker that
exits immediately after speaker labeling.

## Consequences

**Positive**

- Parent UI process never maps `libonnxruntime` and stays near baseline RSS.
- 100% of ONNX Runtime and model memory is reclaimed by the OS on worker exit.
- A native inference crash returns an RPC error instead of terminating the UI.

**Negative — accepted on purpose**

- Maintains a small binary-framed RPC protocol (`internal/asr/worker_proto.go`).
- Adds one `<10 ms` child spawn when starting ASR from a cold idle state.

**Risks and follow-ups**

- Binaries that omit `asr.MaybeRunWorker()` fall back to in-process calls
  (guarded by `workerSupported`) so external test binaries never recursively
  re-exec themselves.

**Not compliant yet**

- None found.

## Implementation and enforcement

- [`internal/asr/native/sherpa_shim.c`](../../internal/asr/native/sherpa_shim.c) — run-time loading and the function table.
- [`internal/asr/native/native_stub.go`](../../internal/asr/native/native_stub.go) — the no-cgo build.
- [`internal/asr/worker.go`](../../internal/asr/worker.go), [`internal/asr/worker_client.go`](../../internal/asr/worker_client.go), [`internal/asr/worker_proto.go`](../../internal/asr/worker_proto.go) — self-reexec worker, RPC protocol and idle exit.
- Check: `docs/REVIEW.md` — sherpa-onnx is not linked at build time, no-cgo compiles, and `os/exec` is limited to self-reexec in `internal/asr/worker_client.go`.
- Mechanical: `CGO_ENABLED=0 go build ./...`; `rg 'sherpa-onnx-go|#cgo LDFLAGS.*sherpa' --glob '*.go' --glob go.mod .` prints nothing; `TestWorkerRealModelReclaimsOnIdle`.
