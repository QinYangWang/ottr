# Ottr

Local-first native desktop screen recorder with live & offline speech recognition, real-time bilingual subtitles, speaker diarization, AI summaries, and a searchable media library — written in Go with [MyGo](https://github.com/egoist/mygo). No Electron, no webview, no FFmpeg subprocesses.

![Ottr playback, speaker timeline, and bilingual transcript](docs/assets/playback.png)

## Features

- **GPU-resident hardware recording**: Windows Graphics Capture (WGC) + Direct3D 11 zero-copy asynchronous H.264 Media Foundation encoding (with automatic software fallback); macOS ScreenCaptureKit video + system audio, AVFoundation microphone, and VideoToolbox hardware H.264 encoding.
- **Fast local transcription**: Isolated self-reexec `sherpa-onnx` worker subprocess supporting SenseVoice, FunASR Nano, and Qwen3 ASR with Silero VAD, dynamic thread scaling, GPU execution provider auto-detection (with CPU fallback), and automatic idle exit to return RAM to the OS.
- **Live subtitles & translation**: Floating desktop overlay with customizable font size, colors, and click-through lock, powered by a dedicated 2-thread live ASR pool plus free default translation (`Index-Translate`) or any OpenAI-compatible provider (OpenAI, Gemini, DeepSeek, OpenRouter, Kimi, Zhipu GLM, Qwen, xAI, Mistral, Groq, Ollama, or custom local `llama-server`).
- **Structured AI summaries**: Generates overview, key points, action items, timestamped chapters, and highlights with one-click regeneration and copy.
- **Searchable media library**: Full-text SQLite search across recordings, imports, transcripts, speakers, and summaries, with grid/list views and SRT/plain-text/Markdown export.
- **Bilingual native UI**: Dark and light themes with English and Chinese localization.

## Screenshots

### Structured AI Summary
![Ottr structured AI summary](docs/assets/summary.png)

### Live Bilingual Subtitles
![Ottr live subtitles overlay preview and controls](docs/assets/live-subtitles.png)

### Screen Recording with Live Transcript
![Ottr screen recording with live bilingual transcript](docs/assets/recording.png)

### Media Library
![Ottr searchable media library](docs/assets/library.png)

## Measured Resource Footprint

| Workload | Windows | macOS |
| --- | --- | --- |
| Idle (empty library) | ~67 MB Working Set / 0% CPU | ~41 MB Physical footprint / 0% CPU |
| 4K 30 fps hardware recording | 30.0 fps, ~1.5% CPU, ~369 MB peak (drops to ~202 MB on stop) | VideoToolbox hardware H.264, ~78 MB footprint |
| 2-hour offline transcription (SenseVoice int8) | ~61 s (~119× real-time), main process ~27 MB, isolated worker exits after idle | Isolated worker exits after idle |

## Architecture

- **`cmd/studio`**: Native desktop application entry point and composition root.
- **`internal/native`**: Native MyGo UI, pages, `kit/` design system, playback stage, and EN/ZH i18n.
- **`internal/capture` & `internal/media`**: Platform capture (WGC/WASAPI on Windows; ScreenCaptureKit/AVFoundation on macOS), hardware H.264/AAC encoding, in-process fragmented MP4 muxing, probing, and poster extraction.
- **`internal/asr` & `internal/models`**: Runtime-loaded `sherpa-onnx` cgo shim, isolated self-reexec worker pool, streaming PCM pipeline, Silero VAD segmentation, and speaker diarization.
- **`internal/library`, `internal/storage`, `internal/translate`, `internal/summary`, `internal/providers`**: SQLite persistence (`migrations/`), translation, structured summaries, and AI provider catalog.
- **`docs/adr/`**: Immutable Architecture Decision Records (`ADR-0001` through `ADR-0004`).

## Building & Running

Requires Go (`go.mod` specifies Go 1.27.3) and a C compiler for cgo builds.

```bash
# 1. Fetch the pinned sherpa-onnx runtime for your platform
go run ./cmd/setup -platform windows/amd64   # or darwin/arm64

# 2. Run directly
CGO_ENABLED=1 go run ./cmd/studio

# 3. Package a release build (single NSIS installer on Windows, .app bundle on macOS)
CGO_ENABLED=1 go tool mygo build -platform windows/amd64
```

### Verification & UI Previews

```bash
# Vet, unit tests, and architecture invariants
go vet ./... && CGO_ENABLED=1 go test ./...

# Full verification gate (gofmt, vet, arch tests, cross-OS CGO_ENABLED=0 builds)
bash scripts/verify.sh

# Render deterministic UI preview PNGs
OTTR_PREVIEW=./previews go test ./internal/native -run TestPreview
```
