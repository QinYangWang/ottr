# Changelog

All notable changes to Ottr are documented in this file.

## [0.2.0](https://github.com/QinYangWang/ottr/compare/v0.1.0...v0.2.0) (2026-12-11)


### Features

* **playback:** restore translations and seek from transcript text ([ceb7737](https://github.com/QinYangWang/ottr/commit/ceb77373b897aba8cfb4ab440f6db7a4b2579dee))


### Bug Fixes

* **onboarding:** probe Windows microphone and camera access ([670d5ab](https://github.com/QinYangWang/ottr/commit/670d5abea6422dde5968a28c673679777d8c2a0b))
* **onboarding:** request macOS capture permissions ([f0dc16d](https://github.com/QinYangWang/ottr/commit/f0dc16d73bdb509e0432ed15739d64d7749594d4))
* **release:** move builds to early Hong Kong hours ([861347b](https://github.com/QinYangWang/ottr/commit/861347bac3543ec17347f6ff27d98a051c9841fa))
* **release:** provide changelog notes for nightly builds ([d8738cc](https://github.com/QinYangWang/ottr/commit/d8738cc09c74fc6e7b1f6bf2e41054bcfa96fcd8))
* **release:** scope unchanged-commit gate to scheduled builds ([2e82b4b](https://github.com/QinYangWang/ottr/commit/2e82b4bd84c6854caf496d12cc630a33ee4d70cb))
* **updater:** allow prereleases on nightly builds ([7b3025b](https://github.com/QinYangWang/ottr/commit/7b3025b412a281aca56911ca3171c41f90fb2849))

## [0.1.0](https://github.com/QinYangWang/ottr/compare/v0.0.1...v0.1.0) (2026-12-10)


### Features

* **release:** package Ottr for Intel Macs ([faf21c2](https://github.com/QinYangWang/ottr/commit/faf21c2b6ceb8ceba3060b929149effe0286dfd1))


### Bug Fixes

* **capture,native,sysres:** handle macOS Screen Recording TCC denial and read macOS CPU/memory ([ad35b7d](https://github.com/QinYangWang/ottr/commit/ad35b7d28f003f032b6e456fc5ae7ed90315479c))
* **library:** keep original files when removing imports ([9546c9b](https://github.com/QinYangWang/ottr/commit/9546c9bb1f3127dfc434ad9dc62803e0ffadbf67))
* **library:** reuse entries for repeated imports ([3f71f0f](https://github.com/QinYangWang/ottr/commit/3f71f0f3960eab756eb9ba4058a0440fd1911b38))
* **site:** label release links as fallbacks ([7372ae7](https://github.com/QinYangWang/ottr/commit/7372ae7c81e6ef4f68a02e0fd1b3508ea736fc7e))
* **storage:** keep edits after moving app data ([e94a206](https://github.com/QinYangWang/ottr/commit/e94a2068ac16c49164367da0e3c309df5def05dd))
* **transcript:** preserve existing text files on removal ([65d23d3](https://github.com/QinYangWang/ottr/commit/65d23d3c052069ed5674f8fd927098ccb5272787))

## [0.0.1] - 2026-12-09

### Highlights
- **Native macOS & Windows release**: Hardware-accelerated screen recording (ScreenCaptureKit + VideoToolbox on macOS; WGC + D3D11 Media Foundation on Windows) with no Electron, no WebView, and no FFmpeg subprocesses.
- **Audio-only Voice Note workspace**: Split-pane pure WAV recording with real-time transcription, live waveform, and timestamped key-point notes.
- **Live bilingual subtitles & pop-out window**: Floating desktop subtitle overlay with customizable typography and colors, plus a recording-excluded pop-out subtitle window with top controls.
- **Offline speech recognition & AI summaries**: Isolated `sherpa-onnx` worker (SenseVoice, FunASR Nano, Qwen3-ASR) with Silero VAD, speaker diarization, searchable SQLite library, and one-click structured AI summaries.
- **4-step guided onboarding**: System permissions, local ASR model setup, translation provider setup (default Index-Translate, local llama-server, or OpenAI-compatible APIs), and animated sea otter ASCII art.
- **Built-in auto-updates**: Signed Sparkle-style updates via MyGo Updater.
