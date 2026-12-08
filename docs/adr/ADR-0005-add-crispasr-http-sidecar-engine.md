# ADR-0005: Replace sherpa-onnx with CrispASR spawn-and-kill sidecar (CLI + `--stream-json` + FireRed VAD)

**Summary.** In the context of local speech recognition, facing ONNX Runtime's
~725 MB peak RSS for SenseVoice Small int8, dual-pool memory overhead, cgo
worker complexity, and `CGO_ENABLED=0` builds having no working ASR engine, we
decided to replace `sherpa-onnx` and the global cross-recording speaker
voiceprint library with a pinned `crispasr` binary + FireRed VAD
(`firered-vad.gguf`) run per task with immediate exit on completion — offline
via single-shot CLI (`-np -sp -ojf`) and live subtitles via
`crispasr --stream --stream-json --vad --vad-model firered-vad.gguf`
stdin/stdout pipe — and against a persistent HTTP daemon, dual pools, `purego`
C-ABI bindings, or cross-recording speaker voiceprint matching, to minimize
active RSS (52–67% lower), guarantee 0 ms idle residency and 100% OS memory
reclamation, and unlock full ASR in zero-cgo builds.

- **Status**: proposed
- **Date**: 2026-12-08
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/asr/**`, `internal/models/**`, `internal/native/**`, `cmd/setup/main.go`
- **Related**: [ADR-0003](ADR-0003-isolate-sherpa-onnx-in-self-reexec-worker.md) (superseded by this ADR when accepted)

## Context

ADR-0003 isolated `sherpa-onnx` inside a self-reexec cgo worker with two pools
(`pool` 20 s idle, `livePool` 10 s idle) so ONNX Runtime memory returns to the
OS after idle. During active transcription and live subtitles, however, ONNX
Runtime still holds ~553 MB on load and peaks around ~725 MB RSS for SenseVoice
Small int8, and `CGO_ENABLED=0` builds cannot transcribe at all.

[CrispASR](https://github.com/CrispStrobe/CrispASR) is a single-binary C++/ggml
speech runtime that natively runs GGUF quantizations of SenseVoice Small,
FunASR Nano, and Qwen3 ASR. Because its CPU cold start (`-ng`) is ~38–60 ms,
keeping a persistent daemon or dual recognizer pools adds complexity and idle
memory with virtually no latency benefit.

**Requirements addressed**

- Minimum active memory footprint (>50% lower RSS for SenseVoice Small) and
  immediate 100% OS-level memory reclamation when a job or live recording ends.
- CrispASR-only ASR architecture: remove `sherpa-onnx`, the cgo worker, dual
  recognizer pools, and the global cross-recording speaker voiceprint library.
- Native streaming subtitles following CrispASR's `docs/streaming.md`
  (`--stream --stream-json` NDJSON over stdin/stdout pipes) with FireRed VAD
  (`--vad --vad-model firered-vad.gguf`) so trailing silence triggers `final`
  segmentation reliably.
- Full offline and live-subtitle transcription in `CGO_ENABLED=0` builds with
  zero C compiler or dynamic library ABI maintenance.
- Pin release archives, `firered-vad.gguf`, and GGUF model files by SHA-256
  digest; never search `PATH` for arbitrary binaries.

**Evidence**: measured on macOS 26.6.2 (arm64, CrispASR v0.8.57 vs ADR-0003
`sherpa-onnx` SenseVoice Small int8 on the same OS/arch):

| Engine / Quant | Model file | Cold start | Loaded RSS (Phys) | Post-inference RSS (Phys) | 9 s decode |
| --- | --- | --- | --- | --- | --- |
| `sherpa-onnx` SenseVoice int8 | ~163 MB | — | 552.9 MB | ~725 MB peak | — |
| `CrispASR` SenseVoice Q4_K (CPU `-ng`) | 129 MB | 62 ms | 170.7 MB (162.3 MB) | 235.8 MB (226.4 MB) | 262 ms (~34× RT) |
| `CrispASR` SenseVoice Q8_0 (CPU `-ng`) | 240 MB | 60 ms | 281.5 MB (273.1 MB) | 346.5 MB (337.3 MB) | 195 ms (~46× RT) |
| `CrispASR` SenseVoice Q4_K (Metal) | 129 MB | 583 ms | 250.5 MB (207.7 MB) | 341.1 MB (298.4 MB) | 365 ms (VM Metal) |
| `CrispASR` SenseVoice Q8_0 (Metal) | 240 MB | 583 ms | 353.3 MB (310.6 MB) | 451.2 MB (408.6 MB) | 284 ms (VM Metal) |

Offline thread tuning + FireRed VAD (7.23 s speech WAV, Q4_K CPU `-ng`):
- Previous `-t 4` without VAD: `327.5 ms`
- Tuned `-t 7` (`min(8, max(2, cpus-1))`) without VAD: `192.1 ms` (1.70× faster)
- Tuned `-t 7` with `--vad --vad-model firered-vad.gguf`: `237.2 ms` (1.38× faster on continuous speech, skips silence on long recordings)

Live streaming with FireRed VAD (`--stream --stream-json --vad --vad-model firered-vad.gguf --stream-step 500 --stream-final-on-silence-ms 800`):
- Cold start + exit: `37.5 ms`
- Trailing silence emits `{"type":"final",...}` automatically before `Close()`, followed by `{"type":"silence",...}` heartbeats.

## Decision drivers

- Minimal RAM during active use and 0 ms idle residency (spawn-and-kill).
- Single ASR engine (`crispasr`) with no `sherpa-onnx` runtime/cgo/worker code
  or dual-pool maintenance.
- Reliable silence-triggered `final` segmentation in live subtitles via FireRed
  VAD.
- Explicit scope boundary: no global cross-recording speaker voiceprint library;
  per-recording speaker labels (`speaker_label`) remain supported.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| CrispASR-only per-task CLI (`-np -sp -ojf`) + `--stream --stream-json` + FireRed VAD | Zero cgo in ASR; zero ports/HTTP; zero dual pools; ~38–60 ms cold start; 100% OS RAM reclamation immediately on exit/close; reliable silence `final` via FireRed VAD | One platform binary + 2.2 MB VAD GGUF; no cross-recording voiceprint matching | chosen |
| Dual-engine coexistence (`sherpa-onnx` + `crispasr`) | Keeps global speaker voiceprint library | Maintains cgo worker, dual pools, ONNX download catalog, and two ASR stacks | rejected by owner |
| Persistent `crispasr --server` HTTP sidecar | Reuses `recognizer` interface | Keeps idle processes alive (10–20 s); risks dual-pool RAM doubling; duplicates `--stream-json` | rejected: unnecessary residency |
| `ebitengine/purego` loading `libcrispasr` | Direct `[]float32` pointer | Must mirror C structs (ABI drift); larger Windows archive | rejected: ABI maintenance cost |

## Decision

Remove `sherpa-onnx`, `internal/asr/native`, the self-reexec worker, recognizer
pools, and the global cross-recording speaker voiceprint library/UI, and run
CrispASR exclusively:

- **Setup**: `cmd/setup -engine crispasr` downloads and SHA-256 verifies both
  the pinned `crispasr` v0.8.57 binary and `firered-vad.gguf` (from
  `cstr/firered-vad-GGUF`) into `resources/<os>-<arch>/bin/`.
- **Offline transcription**: `transcribeCrispASR` extracts 16 kHz mono WAV into
  a temporary directory, runs `crispasr -m <gguf> -t <threads> --backend <b?> -l <l> [--vad --vad-model <vad>] -ng -np -sp -ojf -of <out> -f <wav>`
  under `exec.CommandContext(ctx, ...)` with `min(8, max(2, cpus-1))` threads,
  parses `<out>.json` into `[]Segment`, and cleans up the temp directory. When
  the job finishes or is cancelled, the subprocess exits immediately.
- **Live subtitles**: `startCrispASRStream` spawns one dedicated
  `crispasr --stream --stream-json -m <gguf> -t <liveThreads> [--vad --vad-model <vad>] -ng --stream-step 500 --stream-final-on-silence-ms 800`
  subprocess per recording. Capture audio is resampled to 16 kHz mono s16le PCM
  and piped to stdin through a bounded non-blocking queue; NDJSON `partial` and
  `final` events map directly to `LiveSubtitle` (`t0`/`t1` seconds -> `StartMs`/`EndMs`).
- **Speaker labels**: per-recording `speaker_label` renaming is preserved in
  transcripts; the global cross-recording `Speakers` voiceprint library and
  Settings -> Speakers page are removed.
- **Execution mode**: default to CPU (`-ng`) for ~38–60 ms startup and
  ~236–347 MB RSS; allow `OTTR_CRISPASR_GPU=1` to opt into Metal/Vulkan/CUDA.

## Consequences

**Positive**

- SenseVoice active RSS drops from ~725 MB to ~236 MB (Q4_K) or ~347 MB (Q8_0),
  with 0 MB retained once a transcription or live recording ends.
- `CGO_ENABLED=0` builds have full offline and live-subtitle ASR; `internal/asr`
  is 100% pure Go with zero cgo.
- Live subtitles reliably emit `final` on trailing silence via FireRed VAD.
- Offline transcription runs up to 1.4–1.7× faster with tuned thread count and
  `-np`.

**Negative — accepted on purpose**

- No cross-recording speaker voiceprint matching or global Speakers library.
- CrispASR's `sensevoice` backend emits segment-level `[t0, t1]` timestamps
  without per-token timestamps.

## Implementation and enforcement

- [`internal/asr/crispasr_client.go`](../../internal/asr/crispasr_client.go) — zero-cgo single-task CLI runner, `--stream --stream-json` live pipe with `--vad`, and JSON/NDJSON parsers.
- [`internal/asr/crispasr_assets.go`](../../internal/asr/crispasr_assets.go) — pinned `crispasr` v0.8.57 release archives and `firered-vad.gguf` SHA-256 installer.
- [`internal/models/models.go`](../../internal/models/models.go), [`internal/models/download.go`](../../internal/models/download.go), [`internal/models/mirror.go`](../../internal/models/mirror.go) — `.gguf`-only detection (`EngineCrispASR`), pinned SenseVoice Q4_K/Q8_0, Cohere Transcribe 2 Nano Q4_K/Q8_0, Cohere Transcribe 2 Q4_K/Q8_0 (`cohere_v2`), and Haas-ja v1.0 Q4_K/Q8_0 (`haas`) downloads, plus China mirror fallback (`hf-mirror.com` / `HF_ENDPOINT` / `OTTR_HF_MIRROR` / `OTTR_GH_MIRROR`).
- [`internal/arch_test.go`](../../internal/arch_test.go) — `TestArchCgoConfined` forbids cgo in `internal/asr`; `TestArchNoExternalMediaExec` allows `os/exec` only in `internal/asr/crispasr_client.go`.
- Mechanical: `GOOS={linux,darwin,windows} CGO_ENABLED=0 go build ./...`; `CGO_ENABLED=1 go test ./internal ./internal/asr ./internal/models`.
