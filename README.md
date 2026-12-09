<p align="center">
  <img src="internal/native/icon.png" width="84" height="84" alt="Ottr icon">
</p>

<h1 align="center">Ottr</h1>

<p align="center">
  Local-first native screen &amp; audio recorder with live bilingual subtitles, offline transcription, AI summaries, and a searchable media library.
</p>

<p align="center">
  <a href="https://github.com/QinYangWang/ottr/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/QinYangWang/ottr?include_prereleases&amp;label=release&amp;color=0a84ff&amp;labelColor=161b26"></a>
  <img alt="macOS and Windows" src="https://img.shields.io/badge/platform-macOS_%7C_Windows-f4f6fa?labelColor=161b26">
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27-f4f6fa?logo=go&amp;logoColor=white&amp;labelColor=161b26">
  <a href="https://github.com/egoist/mygo"><img alt="MyGo 0.11.1" src="https://img.shields.io/badge/MyGo-0.11.1-f4f6fa?labelColor=161b26"></a>
</p>

<p align="center">
  <a href="https://qinyangwang.github.io/ottr/">Website</a> ·
  <a href="#download">Download</a> ·
  <a href="README_zh.md">中文</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

<p align="center">
  Built with <a href="https://github.com/egoist/mygo">MyGo</a> ·
  speech recognition by <a href="https://github.com/QwenAudio/SenseVoice">SenseVoice</a>, <a href="https://github.com/FunAudioLLM/FunASR">FunASR Nano</a> &amp; <a href="https://github.com/QwenLM/Qwen3-ASR">Qwen3-ASR</a> ·
  translation by <a href="https://github.com/bilibili/Index-Translate">Index-Translate</a> &amp; OpenAI-compatible models
</p>

<p align="center">
  <img src="docs/assets/playback.png" alt="Ottr playback with waveform timeline, speaker transcript, and bilingual translation">
</p>

Sitting in a cross-language meeting, watching a foreign talk, or capturing a quick voice memo? **Ottr** records your screen or audio natively with hardware acceleration, transcribes speech locally on your machine, translates in real time, and turns every session into a searchable note — with **no Electron, no webview, and no FFmpeg subprocesses**.

- **Hardware-accelerated screen & meeting recording**: Windows Graphics Capture (WGC) + Direct3D 11 zero-copy H.264 Media Foundation encoding on Windows; ScreenCaptureKit + VideoToolbox hardware H.264 on macOS. Automatically refreshes newly opened meeting windows (Teams, Zoom, Slack, Feishu/Lark, WeCom, DingTalk) and lets you pop live subtitles out into a floating, recording-excluded window.
- **Audio-only Voice Note workspace**: Need transcripts and key takeaways without recording video? Switch to **Voice Note** for a focused split-pane workspace with real-time transcription, live waveform, timestamped key-point notes, and pure WAV capture.
- **Fast local speech recognition**: Isolated self-reexec `sherpa-onnx` worker supporting SenseVoice, FunASR Nano, and Qwen3-ASR with Silero VAD, GPU auto-detection (CPU fallback), speaker diarization, and automatic idle exit so RAM returns to your OS.
- **Live bilingual subtitles**: Floating desktop overlay with customizable typography, colors, and click-through lock — powered by free default translation (`Index-Translate`), local `llama-server` models, or any OpenAI-compatible API (OpenAI, Gemini, DeepSeek, OpenRouter, Kimi, Zhipu GLM, Qwen, xAI, Mistral, Groq, Ollama).
- **Structured AI summaries & searchable library**: Generate overviews, key points, action items, and timestamped chapters with one click. Search across titles, transcripts, speakers, and summaries in SQLite, and export to SRT, plain text, or Markdown.
- **Bilingual native UI & auto-updates**: Light and dark themes in English and Simplified Chinese, with signed Sparkle-style self-updates via MyGo Updater.

## Screenshots

<table>
  <tr>
    <td><img src="docs/assets/audio-notes.png" alt="Audio-only Voice Note recording and live summary"></td>
    <td><img src="docs/assets/summary.png" alt="Structured AI summary"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Voice Note</b> — pure audio recording, live transcript &amp; timestamped key points</sub></td>
    <td align="center"><sub><b>AI Summary</b> — overview, key points, action items &amp; chapters</sub></td>
  </tr>
  <tr>
    <td><img src="docs/assets/live-subtitles.png" alt="Live bilingual subtitles preview and controls"></td>
    <td><img src="docs/assets/recording.png" alt="Screen recording with live bilingual transcript"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Live Subtitles</b> — floating bilingual overlay with customizable style</sub></td>
    <td align="center"><sub><b>Screen Recording</b> — live captions &amp; pop-out floating subtitle window</sub></td>
  </tr>
  <tr>
    <td><img src="docs/assets/library.png" alt="Searchable media library"></td>
    <td><img src="docs/assets/onboarding.png" alt="4-step guided onboarding"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Media Library</b> — full-text SQLite search, grid/list views &amp; export</sub></td>
    <td align="center"><sub><b>First-run Onboarding</b> — permissions, ASR model &amp; translator setup</sub></td>
  </tr>
</table>

## Download

`v0.0.1` supports **macOS** and **Windows** with built-in auto-updates.

| Platform | Requirements | Artifact |
| --- | --- | --- |
| **macOS** | macOS 13.0 or later (Apple Silicon) | `.dmg` / `.tar.gz` |
| **Windows** | Windows 10/11 (x64) | NSIS `.exe` installer |

### Install from Releases

Download the latest installer from [GitHub Releases](https://github.com/QinYangWang/ottr/releases/latest). After installation, Ottr checks for signed updates automatically.

- **macOS**: Open the `.dmg` and drag **Ottr** to Applications. If macOS Gatekeeper warns on an unsigned/unnotarized build, allow it in **System Settings › Privacy & Security › Open Anyway**.
- **Windows**: Run the setup `.exe`. If SmartScreen warns on an unsigned build, click **More info › Run anyway**.

## Measured Resource Footprint

| Workload | Windows | macOS |
| --- | --- | --- |
| Idle (empty library) | ~67 MB Working Set / 0% CPU | ~41 MB Physical footprint / 0% CPU |
| 4K 30 fps hardware recording | 30.0 fps, ~1.5% CPU, ~369 MB peak (drops to ~202 MB on stop) | VideoToolbox hardware H.264, ~78 MB footprint |
| 2-hour offline transcription (SenseVoice int8) | ~61 s (~119× real-time), main process ~27 MB, isolated worker exits after idle | Isolated worker exits after idle |

## Privacy

- **Local-first by default**: Recordings, audio files, transcripts, and SQLite databases stay on your machine.
- **Offline or cloud, your choice**: Local ASR and offline translation keep all audio and text on-device. When you configure an online translation or summary provider, data is sent only to the service you choose.
- **No telemetry**: Ottr does not include analytics or tracking SDKs.

## Development

Requires Go (`go.mod` specifies Go 1.27.3) and a C compiler for cgo builds.

```bash
# 1. Fetch the pinned sherpa-onnx runtime for your platform
go run ./cmd/setup -platform windows/amd64   # or darwin/arm64

# 2. Run directly
CGO_ENABLED=1 go run ./cmd/studio

# 3. Verify (vet, unit tests, architecture invariants, cross-OS build)
go vet ./... && CGO_ENABLED=1 go test ./...
bash scripts/verify.sh

# 4. Render deterministic light-mode UI preview PNGs
OTTR_PREVIEW_LIGHT=1 OTTR_PREVIEW=./previews go test ./internal/native -run TestPreview
```

### Architecture

- **`cmd/studio`**: Native desktop entry point, updater registration, and composition root.
- **`internal/native`**: Native MyGo UI, pages, `kit/` design system, playback stage, and EN/ZH i18n.
- **`internal/capture` & `internal/media`**: Platform capture (WGC/WASAPI on Windows; ScreenCaptureKit/AVFoundation on macOS), pure WAV audio recorder, hardware H.264/AAC encoding, and in-process fragmented MP4 muxing.
- **`internal/asr` & `internal/models`**: Runtime-loaded `sherpa-onnx` cgo shim, isolated self-reexec worker pool, streaming PCM pipeline, Silero VAD segmentation, and speaker diarization.
- **`internal/library`, `internal/storage`, `internal/translate`, `internal/summary`, `internal/providers`**: SQLite persistence (`migrations/`), translation, structured summaries, and AI provider catalog.
- **`site/`**: Static landing page deployed automatically to GitHub Pages.
- **`docs/adr/`**: Architecture Decision Records (`ADR-0001` through `ADR-0004`).
