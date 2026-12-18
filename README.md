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
  <a href="https://github.com/egoist/mygo"><img alt="MyGo 1.0.0-beta.13" src="https://img.shields.io/badge/MyGo-1.0.0--beta.13-f4f6fa?labelColor=161b26"></a>
  <a href="https://awesomemygo.dev/apps/ottr"><img alt="Listed on Awesome MyGo" src="https://awesomemygo.dev/badge.svg"></a>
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
  <img src="docs/assets/playback.gif" alt="Ottr playback with waveform timeline, speaker transcript, and bilingual translation">
</p>

Sitting in a cross-language meeting, watching a foreign talk, or capturing a quick voice memo? **Ottr** records your screen or audio natively with hardware acceleration, transcribes speech locally on your machine, translates in real time, and turns every session into a searchable note — with **no Electron, no webview, and no FFmpeg subprocesses**.

- **Hardware-accelerated screen & meeting recording**: Windows Graphics Capture (WGC) + Direct3D 11 zero-copy H.264 Media Foundation encoding on Windows; ScreenCaptureKit + VideoToolbox hardware H.264 on macOS. Automatically refreshes newly opened meeting windows (Teams, Zoom, Slack, Feishu/Lark, WeCom, DingTalk) and lets you pop live subtitles out into a floating, recording-excluded window.
- **Audio-only Voice Note workspace**: Need transcripts and key takeaways without recording video? Switch to **Voice Note** for a focused split-pane workspace with real-time transcription, live waveform, timestamped key-point notes, and pure WAV capture.
- **Fast local speech recognition**: [CrispASR](https://github.com/CrispStrobe/CrispASR) runs offline transcription and live captions using GGUF speech models. FireRed voice activity detection (VAD) helps skip silence in offline jobs and finalize live captions during pauses. The sidecar exits when the job or live session ends, releasing its memory.
- **Live bilingual subtitles**: Floating desktop overlay with customizable typography, colors, and click-through lock — powered by free default translation (`Index-Translate`), a local Qwen3.5 / Qwen3 LLM via `llama-server` (with optional on-device OCR context and AI proofreading), or any OpenAI-compatible API (OpenAI, Gemini, DeepSeek, OpenRouter, Kimi, Zhipu GLM, Qwen, xAI, Mistral, Groq, Ollama).
- **Structured AI summaries & searchable library**: Generate overviews, key points, action items, and timestamped chapters with one click. Search across titles, transcripts, speakers, and summaries in SQLite, and export to SRT, plain text, or Markdown.
- **Bilingual native UI & auto-updates**: Light and dark themes in English and Simplified Chinese, with signed Sparkle-style self-updates via MyGo Updater.

## Demos

<table>
  <tr>
    <td><img src="docs/assets/recording.gif" alt="Screen recording with live bilingual transcript"></td>
    <td><img src="docs/assets/audio-notes.gif" alt="Audio-only Voice Note recording and live summary"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Screen Recording</b></sub></td>
    <td align="center"><sub><b>Voice Note</b></sub></td>
  </tr>
  <tr>
    <td><img src="docs/assets/live-subtitles.gif" alt="Live bilingual subtitles preview and controls"></td>
    <td><img src="docs/assets/library.gif" alt="Searchable media library"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Live Subtitles</b></sub></td>
    <td align="center"><sub><b>Media Library</b></sub></td>
  </tr>
  <tr>
    <td colspan="2" align="center"><img src="docs/assets/onboarding.gif" alt="First-run guided onboarding"></td>
  </tr>
  <tr>
    <td colspan="2" align="center"><sub><b>First-run Onboarding</b></sub></td>
  </tr>
</table>

## Download

Ottr supports **macOS** and **Windows** with built-in auto-updates. On Windows, install from GitHub Releases or the Microsoft Store.

| Platform | Requirements | Artifact |
| --- | --- | --- |
| **macOS** | macOS 13.0 or later (Apple Silicon or Intel) | `.dmg` / `.tar.gz` |
| **Windows** | Windows 10/11 (x64) | NSIS `.exe` installer or [Microsoft Store](https://apps.microsoft.com/detail/9n48jqp3pssc) |

### Install from Releases or Microsoft Store

Download the latest installer from [GitHub Releases](https://github.com/QinYangWang/ottr/releases/latest). After installation, Ottr checks for signed updates automatically.

- **macOS**: Choose `-arm64.dmg` for Apple Silicon or `-amd64.dmg` for Intel (when available). Open the disk image and drag **Ottr** to Applications. If macOS Gatekeeper warns on an unsigned/unnotarized build, allow it in **System Settings › Privacy & Security › Open Anyway**. On Intel, the bundled speech runtime requires AVX2, and the optional local translation runtime requires macOS 13.3 or later.
- **Windows**: Run the setup `.exe`. If SmartScreen warns on an unsigned build, click **More info › Run anyway**.
- **Windows (Microsoft Store)**: Open [Ottr Studio on the Microsoft Store](https://apps.microsoft.com/detail/9n48jqp3pssc) and click **Get**. Store installations update automatically through the Microsoft Store.

## Measured Resource Footprint

| Workload | Windows | macOS |
| --- | --- | --- |
| Idle (empty library) | ~67 MB Working Set / 0% CPU | ~41 MB Physical footprint / 0% CPU |
| 4K 30 fps hardware recording | 30.0 fps, ~1.5% CPU, ~369 MB peak (drops to ~202 MB on stop) | VideoToolbox hardware H.264, ~78 MB footprint |

## Privacy

- **Local-first by default**: Recordings, audio files, transcripts, and SQLite databases stay on your machine. Local translation and summaries use Qwen3.5 / Qwen3 via `llama-server`; on-device OCR (macOS Vision / Windows OCR) reads screen text locally and never uploads screenshots.
- **Offline or cloud, your choice**: Local ASR, local Qwen translation/proofreading/summaries, and OCR keep audio and recognized text on-device. Enabling OCR shows a privacy warning first; only when you configure a cloud AI provider is transcript text (and, if OCR context is enabled, recognized screen text) sent to that service.
- **No telemetry**: Ottr does not include analytics or tracking SDKs.

## Development

Requires Go (`go.mod` specifies Go 1.27.3) and a C compiler for cgo builds.

```bash
# 1. Fetch the pinned CrispASR sidecar and FireRed VAD model for your platform
go run ./cmd/setup -platform windows/amd64   # or darwin/arm64 (Apple Silicon), darwin/amd64 (Intel)

# 2. Run directly
CGO_ENABLED=1 go run ./cmd/studio

# 3. Verify (vet, unit tests, architecture invariants, cross-OS build)
go vet ./... && CGO_ENABLED=1 go test ./...
bash scripts/verify.sh

# 4. Render deterministic light-mode UI preview PNGs
OTTR_PREVIEW_LIGHT=1 OTTR_PREVIEW=./previews go test ./internal/native -run TestPreview

# 5. Drive the real macOS app through mygo-automation in an isolated HOME
scripts/e2e-macos.sh --keep   # needs a window server and Screen Recording permission

# 6. Regenerate docs/assets screenshots, GIFs, hero images, and demo video from fixed synthetic fixtures
bash scripts/docs-assets.sh   # requires ffmpeg (libx264) and cwebp
```

See [docs/verification.md](docs/verification.md) for the required evidence levels, motion checks and PR acceptance contract.

`cmd/setup` downloads `crispasr` (`crispasr.exe` on Windows) from the pinned CrispASR GitHub release and `firered-vad.gguf` from Hugging Face into `resources/<os>-<arch>/bin`. This does not install a speech recognition model; download and select a GGUF speech model in Ottr's **Settings → Speech**.

### Architecture

- **`cmd/studio`**: Native desktop entry point, updater registration, and composition root.
- **`internal/native`**: Native MyGo UI, pages, `kit/` design system, playback stage, and EN/ZH i18n.
- **`internal/capture` & `internal/media`**: Platform capture (WGC/WASAPI on Windows; ScreenCaptureKit/AVFoundation on macOS), pure WAV audio recorder, hardware H.264/AAC encoding, and in-process fragmented MP4 muxing.
- **`internal/asr` & `internal/models`**: CrispASR subprocesses for offline jobs and live PCM streaming, FireRed VAD, and GGUF speech model discovery, download, and selection.
- **`internal/library`, `internal/storage`, `internal/translate`, `internal/summary`, `internal/providers`**: SQLite persistence (`migrations/`), translation, structured summaries, and AI provider catalog.
- **`site/`**: Static landing page deployed automatically to GitHub Pages.
- **`docs/adr/`**: Architecture Decision Records, including the [CrispASR sidecar design](docs/adr/ADR-0005-add-crispasr-http-sidecar-engine.md).
