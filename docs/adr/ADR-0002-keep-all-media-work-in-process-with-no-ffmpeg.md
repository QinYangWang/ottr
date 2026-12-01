# ADR-0002: Keep all media work in process, with no FFmpeg

**Summary.** In the context of capturing, encoding, muxing, probing and
decoding media, facing a recorder that used to drive FFmpeg as a child process,
we decided for the operating system's own APIs plus this repository's MP4
writer — and against FFmpeg as a program or as a linked library — to achieve an
app that needs nothing installed and whose failures are its own, accepting
fewer import formats and encoder work we must do ourselves.

- **Status**: accepted
- **Date**: 2026-11-29
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/media/**`, `internal/capture/**`, `internal/asr/audio.go`, `internal/native/player.go`
- **Related**: [research.md#cap-comparison](../research.md#cap-comparison), [recording.md](../recording.md)

## Context

Recording was `gdigrab`, then `ddagrab`, through an FFmpeg process, with audio
fed over named pipes. The native capture redesign (now part of `docs/recording.md`) replaced that with Windows
Graphics Capture, Media Foundation encoders and a Go MP4 writer, and its phase
6 removed the last FFmpeg and ffprobe callers. This record exists because Cap,
the closest open-source comparison, links FFmpeg for muxing and software
encoding, so the question "why not just use FFmpeg" will be asked again.

**Requirements addressed**

- A clean machine with no FFmpeg can build, record, import supported media and
  transcribe.
- A recording stays playable if the process dies before `Close`.
- System-audio capture needs no virtual audio driver.

**Evidence**: `ef7e7d3` (an FFmpeg option that one grabber tolerated and
another rejected broke the preview) and `900956f` (a killed recording had no
`moov` atom); on 2026-11-29,
`rg -n 'os/exec|exec\.Command' --glob '*.go' .` printed nothing.

## Decision drivers

- Nothing to install, find or version-match on the user's machine.
- Timestamps come from the capture APIs, not from a child process's ticker.
- No GPL or LGPL media library to bundle and account for.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| OS APIs and our own MP4 writer, in process | No external program; one owner for cancellation and finalisation; native timestamps | We own colour conversion, the muxer and encoder selection; MKV and WebM imports are refused | chosen |
| FFmpeg as a child process | Every format and encoder | Must be installed or bundled; argument and version differences; pipes and a watchdog | rejected: what was removed |
| FFmpeg libraries linked in (Cap's approach) | Every format; a ready software encoder and muxer | A large native dependency to build, ship and license on every platform | rejected: the dependency this decision exists to avoid |

## Decision

No Ottr code runs or links FFmpeg or ffprobe. Capture uses the platform's
capture API, encoding uses the platform's encoders behind `internal/media`,
and the container is written by `internal/media`'s fragmented MP4 writer. A
format Ottr cannot read in process is refused at import with a sentence saying
what to convert it to; it is never handed to an external program.

## Consequences

**Positive**

- A recording spawns nothing; a packaged app carries no media executable.
- The muxer is ours, so fragment layout, crash recovery and later sample-level
  work are in our hands.

**Negative — accepted on purpose**

- Imports are limited to MP4, MOV, M4A, MP3 and WAV.
- There is no ready software fallback for a codec the platform lacks.
- Each new platform needs its own encoder adapter.

**Risks and follow-ups**

- Hardware encoding is not built; 4K does not keep up with the software
  encoder. See [research.md#recording-pipeline-next](../research.md#recording-pipeline-next).
- `tphakala/go-aac` (LGPL) is linked through MyGo's decoders; it is a Go
  library, not FFmpeg, and is recorded in `docs/README.md`.

**Not compliant yet**

- No code path. `docs/ROADMAP.md` sections 4b, 5 and 7 still describe FFmpeg
  directions from before this decision; they are marked as superseded there.

## Implementation and enforcement

- [`internal/media/writer.go`](../../internal/media/writer.go) — encode and mux in process.
- [`internal/media/probe.go`](../../internal/media/probe.go) — metadata without ffprobe.
- [`internal/asr/audio.go`](../../internal/asr/audio.go) — audio extraction in Go.
- Check: `docs/REVIEW.md` — "no code runs or links FFmpeg or any other media program".
- Mechanical: `rg -n 'os/exec|exec\.Command' --glob '*.go' .` prints nothing.
