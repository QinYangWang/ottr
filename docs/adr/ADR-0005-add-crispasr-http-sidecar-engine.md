# ADR-0005: Run CrispASR as an optional zero-cgo HTTP sidecar engine

**Summary.** In the context of local speech recognition, facing ONNX Runtime's
~725 MB peak RSS for SenseVoice Small int8 and `CGO_ENABLED=0` builds having no
working ASR engine, we decided to run a pinned `crispasr --server` binary as an
optional localhost HTTP sidecar — and against `purego` C-ABI binding to
`libcrispasr` or per-job CLI invocations — to cut SenseVoice RSS by 52–67%,
unlock full ASR in no-cgo builds, and keep crash and memory isolation, accepting
one optional platform binary and a localhost HTTP hop.

- **Status**: proposed
- **Date**: 2026-12-08
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/asr/crispasr_*.go`, `internal/asr/pool.go`, `internal/asr/runtime.go`, `internal/models/**`, `cmd/setup/main.go`
- **Related**: [ADR-0003](ADR-0003-isolate-sherpa-onnx-in-self-reexec-worker.md)

## Context

ADR-0003 isolated `sherpa-onnx` inside a self-reexec cgo worker so idle memory
returns to the OS. During active transcription and live subtitles, however,
ONNX Runtime still holds ~553 MB on load and peaks around ~725 MB RSS for
SenseVoice Small int8, and `CGO_ENABLED=0` builds cannot transcribe at all.

[CrispASR](https://github.com/CrispStrobe/CrispASR) is a single-binary C++/ggml
speech runtime with a persistent HTTP server (`crispasr --server`) that natively
runs GGUF quantizations of SenseVoice Small, FunASR Nano, and Qwen3 ASR.

**Requirements addressed**

- Lower active ASR memory footprint by >50% for SenseVoice Small while keeping
  100% OS-level reclamation when idle.
- Full offline and live-subtitle transcription in `CGO_ENABLED=0` builds with
  zero C compiler or dynamic library ABI maintenance.
- Coexist cleanly with existing `sherpa-onnx` ONNX models, Silero VAD, and
  cross-recording speaker voiceprint matching.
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

- Active memory reduction during long live-subtitle and recording sessions.
- Zero-cgo build compatibility (`CGO_ENABLED=0`) and zero C-struct ABI drift.
- Reuse of Ottr's existing `recognizer` pool, `streamer` live-subtitle pipeline,
  and idle-exit lifecycle.
- Clean handling of live subtitles and speaker diarization capabilities.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| `crispasr --server` localhost HTTP sidecar | Zero cgo; ~60 ms CPU cold start; 100% RAM reclaimed on exit; small archives (9.4 MB Win x64 CPU, 18.4 MB macOS arm64); supports `/inference`, `/load`, `diarize=true` | One optional platform binary to fetch/package; in-memory WAV encoding over loopback HTTP (<1 ms overhead) | chosen |
| `ebitengine/purego` loading `libcrispasr` in self-reexec worker | Zero cgo; direct `[]float32` pointer; reuses ADR-0003 worker | Must manually mirror `crispasr_session.h` C structs (fragile across releases); Windows `libcrispasr` archive is 61.9 MB | rejected: high ABI maintenance cost and larger Windows footprint |
| Per-job `crispasr` CLI subprocess | Zero cgo; simplest code | Reloads model per chunk; unusable for 400 ms live-subtitle cadence | rejected: breaks live subtitles |
| Keep `sherpa-onnx` only | No extra binary | ~725 MB active RSS; `CGO_ENABLED=0` has no ASR | rejected: does not solve active RAM or no-cgo |

## Decision

Add CrispASR as an optional, zero-cgo ASR engine in `internal/asr` alongside
`sherpa-onnx`. Models with `.gguf` weights are tagged `EngineCrispASR` in
`internal/models` and routed by `recognizers` (`internal/asr/pool.go`) to a
dedicated `crispasrClient` (`internal/asr/crispasr_client.go`) that spawns the
pinned `crispasr` binary from Ottr's `binDirs()` on `127.0.0.1:<ephemeral-port>`
with `--server`, polls `GET /health`, sends in-memory 16-bit WAV audio to
`POST /inference`, hot-swaps models via `POST /load`, and terminates the process
after `recognizerIdle` (20 s) or `liveRecognizerIdle` (10 s).

- **Live subtitles**: reuse Ottr's existing `streamer` (`internal/asr/live.go`)
  over `crispasrClient.DecodeBatch` on the 2-thread `livePool` (`-t 2 -ng`).
  When Silero VAD is unavailable (e.g. `CGO_ENABLED=0`), `streamer` falls back
  to its built-in RMS loudness detector (`silent()`).
- **Speaker diarization**: when `sherpa-onnx` diarization models are installed,
  Ottr continues using `diarizeFile` + `assignSpeakersFromFile` for global
  cross-recording voiceprint matching (`speaker` table). When `sherpa-onnx`
  diarization is unavailable, `crispasrClient` can run single-recording speaker
  separation via `POST /inference` (`diarize=true`, `diarize_method=foxnose`)
  producing per-recording speaker labels stored via `speaker_label`.
- **Execution mode**: default to CPU (`-ng`) for SenseVoice to preserve the
  ~60 ms startup and ~236–347 MB RSS footprint; allow `OTTR_CRISPASR_GPU=1` to
  opt into Metal/Vulkan/CUDA acceleration.

## Consequences

**Positive**

- SenseVoice active RSS drops from ~725 MB to ~236 MB (Q4_K) or ~347 MB (Q8_0).
- `CGO_ENABLED=0` builds gain full offline and live-subtitle ASR when `crispasr`
  and a `.gguf` model are installed.
- Idle sidecar termination reclaims 100% of ggml memory and isolates crashes.

**Negative — accepted on purpose**

- CrispASR's `sensevoice` backend currently returns segment-level `[t0, t1]`
  timestamps without per-token timestamps; offline grouping uses Ottr's
  `spreadTokens` + `voicedClockAt` fallback and live clause-splitting relies on
  pause gaps and punctuation rather than CTC token timestamps.
- `crispasr --server` serializes inference per instance (`model_mutex`), so
  CrispASR uses `offlineBatchSize = 1` instead of `sherpa-onnx`'s batch-8.
- CrispASR HTTP server does not expose a standalone speaker-embedding endpoint,
  so cross-recording voiceprint matching still requires `sherpa-onnx` diarization
  models until upstream adds one.

**Risks and follow-ups**

- Track upstream CrispASR releases for SenseVoice CTC token timestamps and a
  standalone speaker-embedding HTTP endpoint so `sherpa-onnx` can eventually
  become fully optional even for cross-recording speaker libraries.

## Implementation and enforcement

- [`internal/asr/crispasr_client.go`](../../internal/asr/crispasr_client.go) — zero-cgo HTTP sidecar client, WAV framing, `/health`, `/inference`, `/load`, and diarization helper.
- [`internal/asr/crispasr_assets.go`](../../internal/asr/crispasr_assets.go) — pinned `crispasr` release archives and SHA-256 verification.
- [`internal/models/models.go`](../../internal/models/models.go), [`internal/models/download.go`](../../internal/models/download.go) — `.gguf` detection (`EngineCrispASR`) and pinned SenseVoice Q4_K/Q8_0 downloads.
- [`internal/arch_test.go`](../../internal/arch_test.go) — `TestArchNoExternalMediaExec` allows `os/exec` in `internal/asr/crispasr_client.go` alongside `worker_client.go`.
- Mechanical: `GOOS={linux,darwin,windows} CGO_ENABLED=0 go build ./...`; `CGO_ENABLED=1 go test ./...`.
