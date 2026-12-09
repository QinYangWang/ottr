# Changelog

All notable changes to Ottr are documented in this file.

## [0.0.2](https://github.com/QinYangWang/ottr/compare/v0.0.1...v0.0.2) (2026-12-09)


### Bug Fixes

* **release,brand:** trigger all platform builds on dispatch/tags and use full-bleed square icon ([7bf14b9](https://github.com/QinYangWang/ottr/commit/7bf14b9823d988b501ef2e51ab4851bac333bcf9))

## [0.0.1] - 2026-12-09

### Highlights
- **Native macOS & Windows release**: Hardware-accelerated screen recording (ScreenCaptureKit + VideoToolbox on macOS; WGC + D3D11 Media Foundation on Windows) with no Electron, no WebView, and no FFmpeg subprocesses.
- **Audio-only Voice Note workspace**: Split-pane pure WAV recording with real-time transcription, live waveform, and timestamped key-point notes.
- **Live bilingual subtitles & pop-out window**: Floating desktop subtitle overlay with customizable typography and colors, plus a recording-excluded pop-out subtitle window with top controls.
- **Offline speech recognition & AI summaries**: Isolated `sherpa-onnx` worker (SenseVoice, FunASR Nano, Qwen3-ASR) with Silero VAD, speaker diarization, searchable SQLite library, and one-click structured AI summaries.
- **4-step guided onboarding**: System permissions, local ASR model setup, translation provider setup (default Index-Translate, local llama-server, or OpenAI-compatible APIs), and animated sea otter ASCII art.
- **Built-in auto-updates**: Signed Sparkle-style updates via MyGo Updater.
