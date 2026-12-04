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
- File transcription uses the selected offline recognizer on pieces cut at
  pauses (`pieces.go`); live text uses the smallest installed model (SenseVoice when it is
  there), re-decoding the utterance being spoken every 0.4 s.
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
    F["media file"] --> D["decodePCM<br/>(Go decoders else Media Foundation)"] --> P["pieceCutter<br/>(Silero VAD / loudness)"] --> R["recognizer<br/>(DecodeBatch)"] --> T["tokens"] --> G["GroupTokens"] --> S["segment rows"]
```

1. `decodePCM` decodes the sound in Go (and what Go decoders refuse through
   Media Foundation on Windows) straight into 16 kHz mono float32 chunks — no
   temporary WAV file is written to disk and nothing is spawned. When
   diarization models are absent, `recognizeMediaStream` feeds those chunks
   directly into `pieceCutter`, holding only the open piece (~1 MB) instead of
   the whole recording (~230 MB/h). When diarization models are installed, the
   16 kHz mono samples are collected in memory so diarization and recognition
   run in parallel over the same buffer.
2. `recognizeOffline` / `recognizeMediaStream` feed the selected model's offline
   recognizer a piece at a time (or in batches of 4 via
   `SherpaOnnxDecodeMultipleOfflineStreams` for SenseVoice, while LLM-decoder
   families stay at batch 1 to keep KV-cache memory bounded), using
   `min(8, max(2, NumCPU*3/4))` CPU threads. Silero VAD (loudness without its
   model) says where voice is; a 2 s pause ends a piece, one past 15 s is cut
   at its longest quiet moment, and audio with no voice is not decoded. A piece
   of 6 s or more that comes back with under a letter a second (Qwen3 ASR now
   and then answers one with "提纲") is split at its quietest moment and its
   halves decoded again. It checks the job's context between batches, so a
   cancelled job stops at a batch boundary. The pieces were 30 s every 30 s:
   cutting at pauses splits no word, gives Qwen3 ASR no silence or music to
   loop on ("decode collapsed into a repetition loop"), and keeps
   onnxruntime's scratch memory to the longest piece. Ten minutes of
   `example.mp4` with Qwen3 ASR: 97 s instead of about 170, the same text, no
   loop.
3. `GroupTokens` turns the token/timestamp arrays into subtitle lines.
4. Segments are written in one transaction, and `media.transcript_status`
   becomes `done`.

Progress follows the phases exported as `asr.Phase*`: extraction starts at
`PhaseExtracting`, recognition runs from `PhaseRecognizing` to `PhaseSpeakers`
and reports after every piece, speaker matching runs to `PhaseSaving`, and
saving ends the job. `RecognizedShare(p)` turns a job's progress back into the
share of the audio read, which is how the window says "1:55 of 3:00 processed",
estimates the time left, and says where a failed transcription stopped.
Extraction itself is still one step: it decodes in Go with MyGo's decoders for
mp4, m4a, mp3, wav, flac and ogg. What they refuse goes to Windows' own decoders
through Media Foundation's source reader, as the player does: HE-AAC (AAC with
SBR, the sound of much downloaded video), which go-aac does not decode, and
whatever else Windows plays. It decoded the HE-AAC of a 61-minute MP4 in 8 s.
Off Windows, and where Windows has no decoder either, the file is refused with
what to convert its sound to: nothing is spawned either way.

**Isolated worker subprocess**: in shipped binaries (`cmd/studio`,
`cmd/perfprobe`), `internal/asr` runs `sherpa-onnx` (recognition, Silero VAD,
diarization and runtime probing) inside a self-reexec child process
(`OTTR_ASR_WORKER=1`) over binary-framed stdin/stdout pipes rather than
mapping `onnxruntime` into the UI process. When idle for `recognizerIdle`
(2 minutes) or on `Service.Close()`, the worker exits and the OS reclaims
100% of ONNX Runtime's allocator arenas (in-process `Destroy()` left ~538 MB
resident on macOS). Diarization uses an ephemeral worker that exits
immediately after speaker labeling. See `ADR-0003`.

Stopping a recording starts this job for the new file. The transcript tab shows
the progress and the phases while it runs and the transcript when it ends; a
failure on the media shown opens a dialog with the error, **Try again**,
**Change model** (Settings · Transcription) and **Later**, and the library list
marks the file Failed.

## Segmentation rules

`GroupTokens(tokens, timestamps)` groups tokens into readable lines:

- Break when the gap since the previous token exceeds **750 ms** (a pause).
- Break after a token containing `。！？!?`.
- A line wider than **90 cells** (a Chinese or Japanese character is two) is
  cut as a live line is (`clauseCut`): after its last comma that fits, else
  between words, else at the widest gap between tokens. It was 25 tokens,
  which let Qwen3 ASR, whose tokens are words, write 64-character lines.
- Qwen3 ASR gives its tokens no times (all 0): they are spread over the voice
  of their piece by letters (`spreadTokens`, `voicedClock`), and no gap is read as a pause, so its
  lines have near times rather than one start time for the whole piece.
- Each segment's `StartMs` is the timestamp of its first token; `EndMs` is the
  last token's time plus a small tail so subtitles stay legible.
- Empty results are dropped; a text-less group never reaches the database.
- Fragments shorter than four runes merge with an adjacent row when they are
  close enough, unless the preceding row ends a sentence or the joined row would
  be wider than 90 cells. Offline chunk edges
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
2. The owner asks Silero VAD whether each 32 ms window holds speech (by
   loudness, `silent`, when `silero_vad.onnx` is not installed; see
   [Models](models.md#silero-vad)). The first voiced window opens an utterance,
   with 0.4 s kept before it for the word's onset; audio without voice is never
   decoded.
3. While the utterance goes on, every 0.4 s the audio from its start is decoded
   again, and the words two decodes in a row agree on are published as a
   **partial revision**. A decode is skipped while audio is queued behind it
   (`liveBehind`), so only the line ends have to keep up.
4. The utterance is made final at 0.5 s without voice, at the end of a sentence with
   speech after it (the next line starts there), or at 12 s, cut before its last
   word. A line wider than 90 cells (a Chinese or Japanese character is two, so
   45 of them) is cut as Tomoru cuts one: after its last comma that fits, or
   between words, and with neither at the widest gap between two tokens. The
   words after a cut stay on screen as the next line (`split`), and a final
   result too wide for one line becomes several (`clauseCut`). One with under 0.25 s of voice (a click) is dropped undecoded.
   Times are the recording's: each decode starts where its utterance began.
5. `Close` flushes the converter, publishes the last final revision and gives
   the recognizer back to the pool.

The Live Subtitles overlay shows the last two lines, the older fainter, each
glyph outlined in dark (`subStroke`). The overlay is a Windows tool window
(`toolWindow`): otherwise, once it takes the mouse and a click makes it the
foreground window, Chromium counts it as an opaque window over its pages, hides
them, and the video under it goes white.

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

## Memory

Qwen3 ASR's decoder keeps an attention cache `max_total_len` tokens long and
sets it aside on every decode. The shim asked for 32768, which is about 7 GB
on each piece, whatever its length: a transcription peaked at 10.5 GB. It is
1024 now (a 15 s piece is about 190 audio tokens, a short prompt and at most
`max_new_tokens` of text), and the same ten minutes recognize to the same text
with a 2.5 GB peak. The model itself holds about 1.1 GB once loaded and is
freed two minutes after its last use (`recognizerIdle`); SenseVoice holds about
300 MB. That gap is the model, not Ottr: an LLM decoder of 0.6 B parameters
against a CTC model of 230 MB.
