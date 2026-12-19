# Changelog

All notable changes to Ottr are documented in this file.

## [0.1.3](https://github.com/QinYangWang/ottr/compare/v0.1.2...v0.1.3) (2026-12-19)


### Features

* **e2e:** add self-capturing walkthrough recorder and scripts ([37b3faf](https://github.com/QinYangWang/ottr/commit/37b3faf0ba92cf50f16e7668a7bfe35899e7793f))
* local Qwen summaries, separate translation models, and UI fixes ([49dedbf](https://github.com/QinYangWang/ottr/commit/49dedbfa41bac13b9444a24dd464744910fdb45b))
* **translate,ocr:** local Qwen models, opt-in OCR context, and privacy updates ([1ac59a6](https://github.com/QinYangWang/ottr/commit/1ac59a617ece6c6c93d2a1fdcd611b2f1b8ddfab))
* **translate:** add optional AI source proofreading before translation ([c187866](https://github.com/QinYangWang/ottr/commit/c1878663ac34ebaef4dbaf85d26540d66e733487))
* **translate:** add Qwen3.5 0.8B/2B/4B local models and keep existing models ([c791143](https://github.com/QinYangWang/ottr/commit/c791143b240baef39dbad1e766aabe9837149310))
* **ui:** expand translation model menus and refine refresh icons ([30bba41](https://github.com/QinYangWang/ottr/commit/30bba41ad59d679d21196ae09ca07462106fa834))
* **ui:** simplify Local label and nest summary model menus ([cabcbc4](https://github.com/QinYangWang/ottr/commit/cabcbc45a73e7854710af0d9a73d008d40e44c4e))


### Bug Fixes

* batch startup updates and log view/control context on MyGo warnings ([1e9a54d](https://github.com/QinYangWang/ottr/commit/1e9a54d98eb9daa8c8662abeac019a404ab3b68f))
* bound recording memory and reclaim workers on shutdown ([5c09ff7](https://github.com/QinYangWang/ottr/commit/5c09ff7864c80425519f47a2b2bdd8b5aa9f0b13))
* **capture:** init CoreGraphics/AppKit before SCK window capture ([a7364a5](https://github.com/QinYangWang/ottr/commit/a7364a57eb5cb6554a27b6fa26b907bdf16837ef))
* **darwin:** link libobjc once to remove duplicate library warning ([7daea1f](https://github.com/QinYangWang/ottr/commit/7daea1f4e56f76846bce115aeed798fefe80b523))
* **e2e:** fix Windows close button and PS 5.1 process ExitCode ([1dc3cef](https://github.com/QinYangWang/ottr/commit/1dc3cefd31830916e14cd4a5e836b7c3cb9db256))
* **e2e:** pick largest matching window and focus on macOS start ([bd62980](https://github.com/QinYangWang/ottr/commit/bd62980f99fce76c6666a544a166868bf38fcf67))
* **e2e:** use tab role for Settings tabs and fix PS 5.1 polling ([2fe7436](https://github.com/QinYangWang/ottr/commit/2fe7436b7728a3e380483fcbeebf003a2b4c5ee5))
* **native:** wait for translation settings before rendering ([f0b567f](https://github.com/QinYangWang/ottr/commit/f0b567f57f7931977de24efb1ad82c45dd70811e))
* pause idle perf redraws and trim macOS memory ([741eed1](https://github.com/QinYangWang/ottr/commit/741eed12da902200776792e3eaf8c69449fa4b2a))
* stabilize live captions and Windows CI ([5892b0e](https://github.com/QinYangWang/ottr/commit/5892b0ee9c9425c6a96fb45460b35940d1888379))
* stop focus and source refresh from rebuilding settings repeatedly ([7011682](https://github.com/QinYangWang/ottr/commit/7011682f0cf666cc26937b0c619c98d866e1a64e))
* **ui:** use MyGo Spinner for all loading indicators ([6052ad5](https://github.com/QinYangWang/ottr/commit/6052ad5e301b5e6e0d2559cbf3989b1c4e01650a))

## [0.1.2](https://github.com/QinYangWang/ottr/compare/v0.1.1...v0.1.2) (2026-12-18)


### Features

* **capture,native:** present the preview on the GPU via MyGo native.Texture ([32e6290](https://github.com/QinYangWang/ottr/commit/32e62903e5925ad086854542f41e70a3df16969a))
* **native:** draw the onboarding otter as animated pixel blocks ([cbcdbb2](https://github.com/QinYangWang/ottr/commit/cbcdbb2152eaf8f586fbf30c0b2ec16f5f9c2884))


### Bug Fixes

* **native:** select library media on one click and test every control ([f9ee1a5](https://github.com/QinYangWang/ottr/commit/f9ee1a5f24c06db9af9d975e63473099614b29e5))


### Performance Improvements

* **native,capture:** stop the record page rebuilding the window for every meter sample and preview poll ([b0d2bbf](https://github.com/QinYangWang/ottr/commit/b0d2bbf8d708333f72370a5791f37766954afae8))

## [0.1.1](https://github.com/QinYangWang/ottr/compare/v0.1.0...v0.1.1) (2026-12-17)


### Features

* **native:** polish Practice and Virtual Mic ([6310700](https://github.com/QinYangWang/ottr/commit/6310700a1f3cb98a958f3b9bdf15ad4bdd8121c7))
* **native:** reveal live caption text as it arrives ([34ab7ed](https://github.com/QinYangWang/ottr/commit/34ab7ed53777c07d5f9aea3c111fe1729037645e))
* **playback:** restore translations and seek from transcript text ([ceb7737](https://github.com/QinYangWang/ottr/commit/ceb77373b897aba8cfb4ab440f6db7a4b2579dee))
* **practice:** add voice tutoring and virtual mic setup ([13ddbbc](https://github.com/QinYangWang/ottr/commit/13ddbbc9330d849797d3a6fce6c42ccb8d157c62))
* **practice:** keep voice chat live and stream tutor speech ([d4cf06f](https://github.com/QinYangWang/ottr/commit/d4cf06fe5aee8cc53cbd188970cfdf6a3bf92183))
* **site:** showcase Practice and Virtual Mic ([60f4d1a](https://github.com/QinYangWang/ottr/commit/60f4d1aa5b5de16ce4380e12ca6d47c492f41a93))
* **studio:** start local CrispASR speech on demand ([3281b89](https://github.com/QinYangWang/ottr/commit/3281b89b64a8c27497933cc35bae75667fb827b2))
* **tts:** manage voice providers and built-in speech settings ([0d6f5d4](https://github.com/QinYangWang/ottr/commit/0d6f5d48d337634dcb6c368754b2b53602f8fbf1))
* **virtual-mic:** add real-time speech-to-speech translation ([b88c70a](https://github.com/QinYangWang/ottr/commit/b88c70a65fd3ecc82e25bcbf8529a664410b5346))
* **virtual-mic:** route audio to selected output devices ([9bd97f0](https://github.com/QinYangWang/ottr/commit/9bd97f0167716c65a007953675b8f83603edf91b))


### Bug Fixes

* **asr:** keep live subtitle sentences whole ([fb6151b](https://github.com/QinYangWang/ottr/commit/fb6151b7c6cff40e7542e04a0b16aac821c5661f))
* **asr:** use the voice session language for microphone input ([957513c](https://github.com/QinYangWang/ottr/commit/957513ce8f70aae0125d8c0e171658661d01dbc2))
* **capture:** end a recording when its window closes on macOS ([60d44b4](https://github.com/QinYangWang/ottr/commit/60d44b48d1ea185719ca7b8e91608840f43a5ef1))
* **native:** adapt voice features to current MyGo APIs ([29e6f0c](https://github.com/QinYangWang/ottr/commit/29e6f0c7b211a05a469795bcc5a970d824b0f117))
* **native:** distinguish Virtual Mic in the sidebar ([dca5081](https://github.com/QinYangWang/ottr/commit/dca5081f6d365d784f9cd9559303d2fd7943157f))
* **native:** drop the blue caret after provisional live captions ([e06c0cb](https://github.com/QinYangWang/ottr/commit/e06c0cb305848d7c1cc3aabeb7296195e4a406e5))
* **native:** keep the orb for Practice in the rail ([a362009](https://github.com/QinYangWang/ottr/commit/a362009b482f2b94edb718e21b91aef5d9f1cadd))
* **native:** make Practice voice-only ([0705d78](https://github.com/QinYangWang/ottr/commit/0705d7855b917f0b96d08c6459bba39d106e0dea))
* **native:** make the wordmark test locale-independent and wait for async tabs ([e269aae](https://github.com/QinYangWang/ottr/commit/e269aaeb5d5041605dd755a7b2e607be2efbc104))
* **native:** prevent Virtual Mic form fields from overlapping ([c294907](https://github.com/QinYangWang/ottr/commit/c29490702023778405cc2d99d4ae5490428737a2))
* **onboarding:** probe Windows microphone and camera access ([670d5ab](https://github.com/QinYangWang/ottr/commit/670d5abea6422dde5968a28c673679777d8c2a0b))
* **onboarding:** request macOS capture permissions ([f0dc16d](https://github.com/QinYangWang/ottr/commit/f0dc16d73bdb509e0432ed15739d64d7749594d4))
* **release:** move builds to early Hong Kong hours ([861347b](https://github.com/QinYangWang/ottr/commit/861347bac3543ec17347f6ff27d98a051c9841fa))
* **release:** provide changelog notes for nightly builds ([d8738cc](https://github.com/QinYangWang/ottr/commit/d8738cc09c74fc6e7b1f6bf2e41054bcfa96fcd8))
* **release:** scope unchanged-commit gate to scheduled builds ([2e82b4b](https://github.com/QinYangWang/ottr/commit/2e82b4bd84c6854caf496d12cc630a33ee4d70cb))
* **tts:** recover from managed CrispASR disconnects ([04cb46b](https://github.com/QinYangWang/ottr/commit/04cb46b8d1b13419deaa8d284f8156a5d7fd2076))
* **updater:** allow prereleases on nightly builds ([7b3025b](https://github.com/QinYangWang/ottr/commit/7b3025b412a281aca56911ca3171c41f90fb2849))
* **virtual-mic:** fall back to restarting coreaudiod ([bd444f6](https://github.com/QinYangWang/ottr/commit/bd444f665dcc6115a8048dd1c60de384a13141c2))


### Performance Improvements

* **audio:** resample and write WAV through MyGo audiocapture ([5f0415e](https://github.com/QinYangWang/ottr/commit/5f0415ef6b906acb3fafda2a8654a80af63bb1d0))
* **translate,native:** keep llama-server only while translating; smoother live captions ([e43f2c4](https://github.com/QinYangWang/ottr/commit/e43f2c4787b08aeb8c851b078624ee8aed1cbb89))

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
