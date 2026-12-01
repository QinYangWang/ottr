# Transcription

Local speech recognition using SenseVoice, FunASR Nano and Qwen3 ASR, called
**in process** through sherpa-onnx's C API. Other model families are not
accepted. The library is loaded at run time, so
Ottr starts and works without it; only transcription needs it.

## Decision: the C API through cgo, not a process

Governed by: [ADR-0001](adr/ADR-0001-load-sherpa-onnx-at-run-time-through-our-own-cgo-shim.md)
(run-time loading, no Go SDK) and
[ADR-0002](adr/ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md) (audio is decoded in process).

`sherpa-onnx` used to be spawned as a process per transcription, with its stdout
scraped for token JSON, and live audio cut into 3–5.5 s chunks, each with a fresh
recognizer. That is gone:

- `internal/asr/native` wraps the C API through cgo. `native/sherpa_shim.c`
  loads `sherpa-onnx-c-api` with `LoadLibraryExW` / `dlopen` and resolves the
  entry points once; the configuration structs come from the vendored header
  `native/sherpa_c_api_v2.0.1.h`, so their layout is sherpa-onnx's own, never
  guessed.
- File transcription uses the selected offline recognizer in thirty-second
  chunks; live text uses the same model in four-second chunks, returning final
  lines.
- Diarization runs alongside recognition on the same decoded samples, so the
  wall time is the slower of the two rather than their sum. A diarizer that
  cannot label the audio leaves the transcript unlabeled instead of failing the
  job.
- A `CGO_ENABLED=0` build compiles, does everything except ASR, and answers
  “native ASR is not available in this build”. There is no executable fallback.
- A packaged app carries the library in its own resources, so an install needs
  no separate ASR setup; see [Models](models.md#packaging).

Nothing above `internal/asr` sees a C type, and no ASR file calls
`exec.Command`.

## Rules for the native wrapper

Carried from the migration plan that introduced `internal/asr/native`; they
bind any change there.

- All calls on one recognizer or stream are serialized by its single Go owner.
  No recognizer method runs concurrently with `Destroy`.
- C receives sample pointers only for the duration of a call that copies them.
- Result text, tokens and timestamps are copied into Go before the native
  result is destroyed. No C result pointer is kept in `Segment` or
  `LiveSubtitle`.
- Native errors name the operation and the model path, never audio contents.
- `Close` is idempotent: it stops input, drains the owner, finishes pending
  native calls, then destroys the stream before the recognizer. A failed create
  cleans up every object created before the failure.
- Cancellation is cooperative at read and decode boundaries. A job never frees
  memory under an active decode, and no process is reintroduced to make
  cancellation forceful.
- If live inference falls behind, only provisional live audio is dropped,
  never audio sent to the media writer.

## Pipeline

```mermaid
flowchart LR
    F["media file"] --> D["Go decoders"] --> WAV["16 kHz mono s16le WAV<br/>temp"]
    WAV --> C["Converter"] --> R["recognizer"] --> T["tokens"] --> G["GroupTokens"] --> S["segment rows"]
```

1. `ExtractWav` decodes the sound in Go to a 16 kHz mono 16-bit WAV in the
   system temp directory; nothing is spawned.
2. `readWav` reads it into float samples; `Converter` turns interleaved PCM at
   any rate or channel count into mono 16 kHz float32, keeping its fractional
   position across calls.
3. `recognizeWav` feeds the selected model's offline recognizer thirty
   seconds at a time. It checks the job's context between
   pieces, so a cancelled job stops at a piece boundary.
4. `GroupTokens` turns the token/timestamp arrays into subtitle lines.
5. Segments are written in one transaction, and `media.transcript_status`
   becomes `done`.

Progress follows the phases exported as `asr.Phase*`: extraction starts at
`PhaseExtracting`, recognition runs from `PhaseRecognizing` to `PhaseSpeakers`
and reports after every 30 s chunk, speaker matching runs to `PhaseSaving`, and
saving ends the job. `RecognizedShare(p)` turns a job's progress back into the
share of the audio read, which is how the window says "1:55 of 3:00 processed",
estimates the time left, and says where a failed transcription stopped.
Extraction itself is still one step: it decodes in Go with MyGo's decoders for
mp4, m4a, mp3, wav, flac and ogg, and refuses mkv and webm with what to do about
their sound: nothing is spawned either way.

Stopping a recording starts this job for the new file. The transcript tab shows
the progress and the phases while it runs and the transcript when it ends; a
failure on the media shown opens a dialog with the error, **Try again**,
**Change model** (Settings · Transcription) and **Later**, and the library list
marks the file Failed.

## Segmentation rules

`GroupTokens(tokens, timestamps)` groups tokens into readable lines:

- Break when the gap since the previous token exceeds **750 ms** (a pause).
- Break after a token containing `。！？!?`.
- Hard cap at 25 tokens per line.
- Each segment's `StartMs` is the timestamp of its first token; `EndMs` is the
  last token's time plus a small tail so subtitles stay legible.
- Empty results are dropped; a text-less group never reaches the database.
- Fragments shorter than four runes merge with an adjacent row when they are
  close enough, unless the preceding row ends a sentence. Offline chunk edges
  use a wider merge gap so Japanese characters do not become one row each.

This is deliberately simple. It is not sentence-level punctuation restoration —
see ROADMAP.

## Data model

`transcript` is one row per media (`language`, `created_at`), `segment` holds
ordered rows (`idx`, `start_ms`, `end_ms`, `text`). Deleting a media row cascades
to transcripts and segments through foreign keys.

Re-running transcription replaces the previous transcript for that media inside
a single transaction, so a partial failure never leaves a half-written result.

## Speakers

`segment.speaker` is an id into `speaker`, the global library of voices. The
offline pass (`assignSpeakers` in `internal/asr/speaker.go`) runs pyannote
segmentation and an eres2net embedding through the same C API, assigns each
segment the diarization cluster it overlaps most, then matches each cluster's
embedding against the library (cosine, `> 0.65`) and inserts a new
`Speaker N` row when nothing matches. Names are looked up by id, so renaming
one in Settings ▸ Speakers (or from a transcript row) changes every recording.

Without the diarization models every segment keeps speaker `0`, and the
transcript shows a single `Speaker 1`. That speaker is no library voice, so
renaming it from the transcript (`RenameSpeakerIn`) names it in
`speaker_label`, for that recording only — the same holds for a voice since
forgotten. Before, the rename updated no `speaker` row and reported success,
so the name was lost when the transcript was read again. Settings ▸ Speakers
lists these names beside the voices (`Speaker.Named`), one row per name, so a
name given on several recordings is renamed or forgotten on all of them at
once; it has no voiceprint, so a new recording is never matched to it.

## Language

`transcript.language` is what translation takes as its source, so it is
`DetectLanguage(segments)`, not a constant: it counts the scripts the recognizer
produced — kana means Japanese, hangul Korean, Han Chinese (unless Latin
outnumbers it), and Latin letters English — and answers `und` when there is
nothing to judge by. The limits are real: an English word inside Chinese does
not change the answer, but French, Spanish and English are all Latin letters and
all say `en`.

That guess is therefore an answer the user can overrule: the Transcript tab has
a **Spoken language** select (Detected / English / Chinese / Japanese) writing
through `asr.SetLanguage`, which is what the next translation reads. Switching
it does not retranslate what is already stored; translate again for that.

## Status transitions

`media.transcript_status`: `none → pending → done | error`.

`Transcribe` marks the media `pending`, records a job (`jobs.KindTranscribe`)
and returns its ID at once; the work runs under the job's context, which
carries a 30-minute limit and can be cancelled. Progress is reported at the
stages that exist — extraction done, then recognition done — so the window's
bar is coarse and honest rather than invented.

An import runs the same work through `TranscribeNow`, inside its own
`jobs.KindImport` job, so one progress bar and one Cancel cover the whole import
chain. See [UI](design/README.md).

Errors mark the row `error` and surface the real reason (missing native runtime,
missing model, a decode failure, sherpa-onnx refusing the model) in the tab that
offered the button. Cancelling marks it back to `none`: nothing was produced, so
nothing failed. Nothing is fabricated.

## Search and export

- `Search(mediaID, query)` performs a `LIKE %query%` over that media's segments;
  an empty query returns all segments.
- `Export` / `ExportWith` write SRT, VTT, TXT, Markdown or Word (`.docx`)
  through a native save dialog; `ExportTo` writes to a given path, which the
  delete dialog uses to keep a transcript as text. `Render` in `export.go`
  applies `ExportOptions`: speaker names, timestamps (text formats only —
  subtitles are always timed), a translation under each line, and for Markdown
  the summary in front. The `.docx` is a minimal WordprocessingML package
  written with the standard library.

Time formatting is `HH:MM:SS,mmm` for SRT and `HH:MM:SS.mmm` for WebVTT, with
negative values clamped to zero.

## Testing

- `TestGroupTokens` — pause split and punctuation split produce exactly two
  segments with correct boundaries.
- `TestConverter*` — 16 kHz mono passes through unchanged, channels are
  averaged, 48 kHz becomes 16 kHz, ragged splits convert exactly like one call,
  empty input resets nothing, output is clipped, and a flush invents no audio.
- `TestDetectLanguage` — Chinese, Japanese, Korean, English, a Chinese line with
  an English word, and nothing to judge by.
- `TestTranscriptLanguageIsDetectedAndCanBeSet` — a saved transcript says what
  its text is written in, and `SetLanguage` overrules it (and refuses a media
  file with no transcript).
- `TestFormatSRT/VTT/TXT` — timestamp text and header.
- `TestTranscriptSaveAndGet` — write, read back, `transcript_status = done`,
  substring search.
- `TestTranscribeRealModel` — **real** recognition of the installed model's
  bundled `test_wavs/0.wav` through the native library; asserts non-empty
  segments with ordered, sane timestamps. Skips (not fakes) when the runtime or
  model is absent.

## Live, in-recording recognition

The recorder hands every PCM buffer the capture produces to a live sink
(`capture.LiveStarter`), on a separate goroutine. `asr.StartLive` builds that
sink.

1. `Write` converts the interleaved f32le buffer to mono 16 kHz and queues it to
   the sink's single owner goroutine. The queue is bounded by audio duration
   (`liveQueueAudio`); capture never waits.
2. The owner feeds the samples to the recognizer and runs every available decode
   step, then reads the current result as a **partial revision**.
3. On an endpoint it publishes the final revision, resets the decoder and
   remembers where the utterance began, so native timestamps — which restart at
   zero after a reset — land back on the recording's own timeline.
4. `Close` flushes the converter, publishes the last final revision and waits for
   the stream and recognizer to be destroyed.

If the recognizer falls behind, live audio is dropped (never the audio written
to the media file) and, past `liveWarnAudio`, a warning revision says the live
text is behind. The post-recording pass remains the transcript of record.

### Revisions in the window

`LiveSubtitle` carries an `Utterance` number:

- the same number again: replace that line's text, in place;
- `Final: true`: freeze the line; the next utterance is a new line;
- the pane keeps every line, the one being spoken last; the document panel scrolls.

`Recorder.State.Live` carries the same revision, so a window that polls State
cannot append the same line twice. Provisional text is never written to SQLite:
after Stop the window shows the live lines it kept, and the full pass (speakers,
mistakes fixed) runs when the user asks for it.

## Not implemented

Imports take MP4, MOV, M4A, MP3 and WAV. MKV and WebM are refused with one
sentence: convert the file to MP4 first. Their metadata reader went with them —
`git log` has it if an import like that is ever wanted.
- Real language identification (sherpa-onnx LID): the language is guessed from
  the script the transcript is written in, and the user can overrule it.
