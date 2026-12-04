# Ottr — Documentation

Offline-first screen recorder with live transcription, translation, AI summaries,
and a local video knowledge base.

- **Language:** Go 1.27
- **UI:** [MyGo](https://github.com/egoist/mygo) v0.9.0, native UI written in Go (no webview, no HTML)
- **Database:** SQLite via `modernc.org/sqlite` (pure Go, no cgo)
- **Media:** encoded, muxed, probed and decoded in process (Media Foundation +
  `internal/media`); no external program is run or looked for
- **Audio:** MyGo's Go decoders — mp3, flac, ogg-vorbis, wav and ALAC in m4a; AAC in
  m4a and ADTS comes from `tphakala/go-aac`, which is **LGPL 2.1 or later** unlike
  the rest of MyGo (MIT). It is linked into the binary, not run as a program.
  What they refuse (HE-AAC) is decoded by Media Foundation on Windows.
- **Capture:** Windows Graphics Capture + WASAPI audio (Windows)

## Contents

| Document | Covers |
|---|---|
| [architecture.md](architecture.md) | Module layout, boundaries, data flow, threading |
| [recording.md](recording.md) | Windows capture pipeline, sources, lifecycle, encoder measurements, the plan for other platforms and its phase status |
| [native-playback.md](native-playback.md) | In-window video/audio playback |
| [transcription.md](transcription.md) | In-process sherpa-onnx recognition, the native wrapper's rules, segmentation, live subtitles |
| [translation.md](translation.md) | Online translation providers, bilingual alignment, export |
| [summary.md](summary.md) | Remote AI summarization, structured output, Markdown |
| [storage.md](storage.md) | SQLite schema, migrations, cascade behavior |
| [models.md](models.md) | ASR model discovery and validation |
| [design/README.md](design/README.md) | Screen inventory, design tokens, HTML references and component examples |
| [development.md](development.md) | Running, testing, environment requirements |
| [../AGENTS.md](../AGENTS.md) | Project overview and the documentation index for agents |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Branches, commits, evidence, pull requests, safety |
| [adr/README.md](adr/README.md) | Decisions: what was chosen, against what, and what it forbids |
| [REVIEW.md](REVIEW.md) | The checks a review runs, each with its source |
| [research.md](research.md) | Notes written before a decision: comparisons, options, what is unproven |
| [ROADMAP.md](ROADMAP.md) | What is not implemented yet |

## Status at a glance

Recording, offline transcription with live in-recording subtitles, online
translation and AI summaries are implemented and tested on Windows, in a
native window. Cross-platform capture, in-window playback and packaging remain
open — see [ROADMAP.md](ROADMAP.md).
