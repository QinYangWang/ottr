# ADR-0005: Run CrispASR as a zero-cgo spawn-and-kill sidecar (CLI + `--stream-json`)

**Summary.** In the context of local speech recognition, facing ONNX Runtime's
~725 MB peak RSS for SenseVoice Small int8, dual-pool memory overhead, and
`CGO_ENABLED=0` builds having no working ASR engine, we decided to run a pinned
`crispasr` binary per task with immediate exit on completion — offline via
single-shot CLI (`-ojf`) and live subtitles via `crispasr --stream --stream-json`
stdin/stdout pipe — and against a persistent HTTP daemon, dual pools, `purego`
C-ABI bindings, or cross-recording speaker voiceprint matching on CrispASR, to
minimize active RSS (52–67% lower), guarantee 0 ms idle residency and 100% OS
memory reclamation, and unlock full ASR in zero-cgo builds.

- **Status**: proposed
- **Date**: 2026-12-08
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/asr/crispasr_*.go`, `internal/asr/runtime.go`, `internal/asr/service.go`, `internal/asr/live.go`, `internal/models/**`, `cmd/setup/main.go`
- **Related**: [ADR-0003](ADR-0003-isolate-sherpa-onnx-in-self-reexec-worker.md)

## Context

ADR-0003 isolated `sherpa-onnx` inside a self-reexec cgo worker with two pools
(`pool` 20 s idle, `livePool` 10 s idle) so ONNX Runtime memory returns to the
OS after idle. During active transcription and live subtitles, however, ONNX
Runtime still holds ~553 MB on load and peaks around ~725 MB RSS for SenseVoice
Small int8, and `CGO_ENABLED=0` builds cannot transcribe at all.

[CrispASR](https://github.com/CrispStrobe/CrispASR) is a single-binary C++/ggml
speech runtime that natively runs GGUF quantizations of SenseVoice Small,
FunASR Nano, and Qwen3 ASR. Because its CPU cold start (`-ng`) is ~60 ms,
keeping a persistent daemon or dual recognizer pools adds complexity and idle
memory with virtually no latency benefit.

**Requirements addressed**

- Minimum active memory footprint (>50% lower RSS for SenseVoice Small) and
  immediate 100% OS-level memory reclamation when a job or live recording ends.
- No dual-pool coexistence for CrispASR; no forced wrapping into `sherpa-onnx`'s
  recognizer pool or sliding-window `streamer`.
- Native streaming subtitles following CrispASR's `docs/streaming.md`
  (`--stream --stream-json` NDJSON over stdin/stdout pipes).
- Full offline and live-subtitle transcription in `CGO_ENABLED=0` builds with
  zero C compiler or dynamic library ABI maintenance.
- Pin release archives and GGUF model files by SHA-256 digest; never search
  `PATH` for arbitrary binaries.

**Evidence**: measured on macOS 26.6.2 (arm64, CrispASR v0.8.57 vs ADR-0003
`sherpa-onnx` SenseVoice Small int8 on the same OS/arch, 9 s 16 kHz WAV):

| Engine / Quant | Model file | Cold start | Loaded RSS (Phys) | Post-inference RSS (Phys) | 9 s decode |
| --- | --- | --- | --- | --- | --- |
| `sherpa-onnx` SenseVoice int8 | ~163 MB | — | 552.9 MB | ~725 MB peak | — |
| `CrispASR` SenseVoice Q4_K (CPU `-ng`) | 129 MB | 62 ms | 170.7 MB (162.3 MB) | 235.8 MB (226.4 MB) | 262 ms (~34× RT) |
| `CrispASR` SenseVoice Q8_0 (CPU `-ng`) | 240 MB | 60 ms | 281.5 MB (273.1 MB) | 346.5 MB (337.3 MB) | 195 ms (~46× RT) |
| `CrispASR` SenseVoice Q4_K (Metal) | 129 MB | 583 ms | 250.5 MB (207.7 MB) | 341.1 MB (298.4 MB) | 365 ms (VM Metal) |
| `CrispASR` SenseVoice Q8_0 (Metal) | 240 MB | 583 ms | 353.3 MB (310.6 MB) | 451.2 MB (408.6 MB) | 284 ms (VM Metal) |

2-thread live mode (`-t 2 -ng`) measured 234.7 MB RSS (Q4_K) and 345.4 MB RSS
(Q8_0).

## Decision drivers

- Minimal RAM during active use and 0 ms idle residency (spawn-and-kill).
- Clean separation from `sherpa-onnx`'s dual pools and sliding-window wrapper.
- Zero-cgo build compatibility (`CGO_ENABLED=0`) and zero C-struct ABI drift.
- Explicit scope boundary: no cross-recording speaker voiceprint library on the
  CrispASR path.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| Per-task CLI (`-ojf`) + `--stream --stream-json` pipe, spawn-and-kill | Zero cgo; zero ports/HTTP; zero dual pools; ~60 ms CPU cold start; 100% OS RAM reclamation immediately on exit/close; native `partial`/`final` JSON-Lines events | One optional platform binary (9.4 MB Win x64 CPU, 18.4 MB macOS arm64); offline extracts a temp WAV cleaned up on exit | chosen |
| Persistent `crispasr --server` HTTP sidecar in dual pools | Zero cgo; reuses `recognizer` interface | Keeps idle processes alive (10–20 s); risks dual-pool RAM doubling; duplicates CrispASR's own `--stream-json` sliding/finalization logic | rejected: unnecessary residency and hard-fitting into sherpa's pool |
| `ebitengine/purego` loading `libcrispasr` in self-reexec worker | Zero cgo; direct `[]float32` pointer | Must mirror `crispasr_session.h` C structs (ABI drift); Windows `libcrispasr` archive is 61.9 MB | rejected: high ABI maintenance cost and larger footprint |
| Keep `sherpa-onnx` only | No extra binary | ~725 MB active RSS; `CGO_ENABLED=0` has no ASR | rejected: does not solve active RAM or no-cgo |

## Decision

Add CrispASR as an independent, zero-cgo, spawn-and-kill ASR path in
`internal/asr` without touching `recognizers` (`internal/asr/pool.go`) or
`engine.go`. Models with `.gguf` weights are tagged `EngineCrispASR` in
`internal/models` and dispatched directly from `service.go` and `live.go`:

- **Offline transcription**: `transcribeCrispASR` extracts 16 kHz mono WAV into
  a temporary directory, runs `crispasr -m <gguf> -t <threads> -ng -sp -ojf -of <out> -f <wav>`
  under `exec.CommandContext(ctx, ...)`, parses `<out>.json` into `[]Segment`,
  and cleans up the temp directory. When the job finishes or is cancelled, the
  subprocess exits immediately so the OS reclaims 100% of ggml memory.
- **Live subtitles**: `startCrispASRStream` spawns one dedicated
  `crispasr --stream --stream-json -m <gguf> -t <liveThreads> -ng --stream-step 500 --stream-final-on-silence-ms 800`
  subprocess per recording. Capture audio is resampled to 16 kHz mono s16le PCM
  and piped to stdin through a bounded non-blocking queue; NDJSON `partial` and
  `final` events on stdout map directly to `LiveSubtitle`. `Close()` flushes
  stdin, waits briefly for the final utterance, and kills the subprocess
  immediately.
- **Cross-recording speaker voiceprint matching**: intentionally **not** run on
  the CrispASR path. CrispASR does not expose a standalone speaker-embedding
  endpoint; per-recording speaker labels (if produced by a diarizing GGUF
  backend) are mapped directly from JSON `speaker` fields.
- **Execution mode**: default to CPU (`-ng`) for ~60 ms startup and ~236–347 MB
  RSS; allow `OTTR_CRISPASR_GPU=1` to opt into Metal/Vulkan/CUDA acceleration.

## Consequences

**Positive**

- SenseVoice active RSS drops from ~725 MB to ~236 MB (Q4_K) or ~347 MB (Q8_0),
  with 0 MB retained once a transcription or live recording ends.
- `CGO_ENABLED=0` builds gain full offline and live-subtitle ASR when `crispasr`
  and a `.gguf` model are installed.
- `pool.go`, `engine.go`, and `streamer` stay clean and untouched by CrispASR
  special cases.

**Negative — accepted on purpose**

- No cross-recording speaker voiceprint matching on CrispASR models.
- CrispASR's `sensevoice` backend emits segment-level `[t0, t1]` timestamps
  without per-token timestamps and uses sliding-window steps in `--stream-json`
  (native token-level streaming requires a `CAP_STREAMING` GGUF backend such as
  Nemotron or Qwen3-ASR).

## Implementation and enforcement

- [`internal/asr/crispasr_client.go`](../../internal/asr/crispasr_client.go) — zero-cgo single-task CLI runner, `--stream --stream-json` live pipe, and JSON/NDJSON parsers.
- [`internal/asr/crispasr_assets.go`](../../internal/asr/crispasr_assets.go) — pinned `crispasr` release archives and SHA-256 verification.
- [`internal/models/models.go`](../../internal/models/models.go), [`internal/models/download.go`](../../internal/models/download.go) — `.gguf` detection (`EngineCrispASR`) and pinned SenseVoice Q4_K/Q8_0 downloads.
- [`internal/arch_test.go`](../../internal/arch_test.go) — `TestArchNoExternalMediaExec` allows `os/exec` in `internal/asr/crispasr_client.go` alongside `worker_client.go`.
- Mechanical: `GOOS={linux,darwin,windows} CGO_ENABLED=0 go build ./...`; `CGO_ENABLED=1 go test ./...`.
