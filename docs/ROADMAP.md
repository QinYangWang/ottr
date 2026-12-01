# Roadmap

Items are grounded in the current code, not aspirations. Done work is
described in the other documents; item 1 is kept here for what it leaves open.

Status legend: `open` = no code exists; `partial` = some code exists but the
requirement is not met.

---

## 1. Live in-recording transcription — `done`

Recognized speech now shows while recording: the capture's PCM goes to a live
sink, chunks are decoded at quiet points, and `transcript:live` is emitted and
shown in the window. See
[Transcription](transcription.md#live-in-recording-recognition).

What it still does not do:

- Recognition is continuous and in process now (see
  [Transcription](transcription.md)), so nothing is lost at a chunk boundary;
  dropping live audio when inference falls behind is reported instead of hidden.
- Only the first audio stream is transcribed, so system audio plus microphone
  gives live text from one of them.
- The live pass is provisional by design: the post-recording pass replaces it.
Finalized lines are translated into the target language as they arrive, but a line
still being spoken is not sent until it freezes, and live translations are never
saved — the stored transcript is translated again after the recording stops.

---

## 2. Jobs module: persisted task state, progress, cancellation — `done`

`internal/jobs/` records every long task in the `job` table (kind, state,
progress, error) and keeps the context that ends it, so `Cancel(id)` stops the
work. `Transcribe`, `StartTranslate` and `StartGenerate` all return a job ID;
the window reads the newest job of the media shown each frame, draws its
progress, offers **Cancel**, and shows the error of the last failed one. A job
still `running` at startup is marked `interrupted` and its media is cleared from
`pending`. See [Storage](storage.md#job) and
[Architecture](architecture.md#concurrency-model).

What it still does not do:

- Translation and summarization report progress only where the work has stages
  worth reporting; translation is one batch, so its bar is indeterminate.
- Nothing runs two jobs over one media file on purpose, but nothing forbids it
  either: starting a second summary while one runs leaves two rows and the
  later one wins.
- `job:progress` is broadcast for web pages that do not exist yet.

---

## 3. Import → full pipeline — `done`

`Library.Import` probes and inserts, then the window runs one `import` job per
file with audio: `asr.TranscribeNow` (the offline pass a recording gets), and,
when the `Translate + summarize imports` switch in Settings ▸ Speech & translation is
on, translation into the Translate tab's language and a summary, in that order.
A file already in that language skips translation rather than spending quota on
it. One job means one progress bar and one Cancel for the whole chain. See
[UI](design/README.md).

What it still does not do:

- The checkbox is per session, not per file, and is not remembered across
  launches.
- The chain is all or nothing: no "translate but do not summarize".
- The target language is the one last chosen in the Translate tab, which is
  English until the user changes it.

---

## 4. Model management UI — `done`

The model list lives in the **Transcription** section of Settings: `ListModels()`
with sizes and the reason a folder is unusable, the model transcription uses marked, and `Use`
to switch. The choice is
`settings.asr_model_dir`, read by `Manager.Open` and consumed by
`FindASRModel`. See [Models](models.md#choosing-a-model).

What it still does not do:

- GPU selection: the recognizer is configured with `provider = "cpu"`, and no
  build with CUDA providers is shipped.
- No download, install, load/unload or disk management: the user puts the files
  there.
- Only ASR models are listed; `Info.Kind` has room for llm and translation
  models, which are still remote.

---

## 4b. Area and camera capture — `open`

The recorder bar's camera icon is disabled and explains the gap in its tooltip:
`Camera` would record a camera with no screen. Recording part of the screen
(`Area`) has no control until it is built.

Neither has a design since FFmpeg was removed
([ADR-0002](adr/ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md)):
an area needs a crop in the native frame path and a selection gesture, a camera
needs a native device source. Both need work in `capture` and a selection or
device UI, so neither is implemented.

---

## 5. macOS and Linux capture — `open`

The replacement design is [Native capture and media redesign](recording.md).
It uses cgo/native capture and encoding on all three platforms, includes
screenshots, and removes FFmpeg/ffprobe rather than adding platform-specific
FFmpeg inputs. The notes below are the old implementation direction.

**Requirement:** ScreenCaptureKit on macOS; XDG portal + PipeWire on Wayland;
X11/XCB on Linux.

**Current state:** `capture/backend_other.go` and `audio_other.go` report
`capture.ErrUnsupported`. The code compiles on all platforms; only Windows
captures, through `capture/backend_windows.go`.

**Notes:**
- `capture.Backend` is the seam: `Sources`, `Open`, `Snapshot`, `Close`, with a
  `Stream` of BGRA frames. A platform is a backend, not FFmpeg arguments.
- macOS requires Screen Recording and Microphone TCC permissions; Linux Wayland
  requires the XDG Desktop Portal and a PipeWire session.
- Audio on each platform comes from its native API into the common PCM queue,
  as [recording.md](recording.md) describes; no FFmpeg input is used
  ([ADR-0002](adr/ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md)).

---

## 6. Permissions handling — `open`

Permission and portal-session ownership are part of the
[native capture design](recording.md#other-platforms).

**Requirement:** explain correct authorization; never bypass it.

**Current state:** no permission checks or guidance anywhere. On Windows GDI
capture currently works without prompting; the macOS/Linux paths that would need
permissions are not implemented yet.

**Notes:** detect denial, show OS-specific instructions (System Settings →
Privacy → Screen Recording on macOS; portal approval on Wayland), and avoid
retry loops that look like bypass attempts.

---

## 7. Packaging and signing — `open`

**Requirement:** installers for the three platforms.

**Current state:** `mygo.json` names the bundle and `cmd/setup` fetches the pinned
`sherpa-onnx` runtime for each target into `resources/<os>-<arch>/bin`, which
`CGO_ENABLED=1 go tool mygo build` merges in; a hand-built `setup.exe` exists but is not
part of a release pipeline. There is still no signed installer, no notarization, and no
decision on bundling models.

**Notes:** `mygo build` produces `.app`/`.dmg`, `.exe` + NSIS installer, and
`.deb`. Shipping needs decisions on: whether to bundle
the sherpa-onnx native library, code signing/notarization, and license compliance for
everything bundled.

---

## 8. Settings table as a migration — `done`

`migrations/0006_settings.sql` creates `settings (key, value)`; the services
that used to create it lazily only read and write keys now. The keys are the
provider settings for translation and summaries, plus `asr_model_dir` for the
model chosen in the Models page.

---

## 9. Orphaned recording files — `done`

The policy is to surface them and let the user decide; nothing is deleted
silently. `Library.Orphans(dir)` lists the media files in the recordings folder
that no record refers to, the window shows "N recording files are not in the
library" under the card grid, and `Add back` (`Library.AddFiles`) or
`Delete files…` (`Library.DeleteFiles`, behind a modal that names the count)
acts on them. See [UI](design/README.md).

What it still does not do:

- The scan runs on each library reload, not on a schedule, and covers only the
  folder Ottr writes recordings to — an imported file whose record is deleted is
  out of reach.
- `Add back` probes with `media.Probe` like any import: a file it cannot read
  comes back as an error rather than a record.

---

## 10. Chunked summarization — `done`

`summary.generateSummary` cuts the transcript into groups under 6000
characters, summarizes each part (`map`), then rolls the parts up into one
overview, key points and action items (`reduce`); chapters and highlights are
merged from the parts in time order so their timestamps stay real. The job's
progress follows the parts. See [Summary](summary.md#long-recordings-parts-then-a-rollup).

What it still does not do:

- The rollup is a second full pass over what the parts said, not a token-budget
  calculation: a two-hour recording still makes many map requests.
- A part is bounded by characters, not tokens, and the model's window is not
  known to Ottr, so a model with a small context can still refuse a part.

---

## 11. Source language detection — `done`

`asr.DetectLanguage` reads the script of the recognized text (kana → `ja`,
hangul → `ko`, Han → `zh`, Latin → `en`, otherwise `und`), `saveTranscript`
stores that, and the Transcript tab's **Spoken language** select overrules it
through `asr.SetLanguage`. Translation uses it, sending `Autodetect` when it is
`und`. See [Transcription](transcription.md#language).

What it still does not do:

- It is script counting, not language identification: French, Spanish and
  English all say `en`, and Cantonese says `zh`.
- Switching the language does not retranslate stored translations.

---

## 12. Higher-fidelity Windows capture — `partial`

Windows.Graphics.Capture now feeds every capture path
([Native capture and media redesign](recording.md)): displays and windows are
captured by Windows itself, covered windows included, with the pointer optionally drawn
in. `ddagrab` and `gdigrab` are gone from the Windows backend.

Encoding and muxing are in process too (Media Foundation's software encoders and
`internal/media`'s MP4 writer). What is still missing is the rest of phase 3 of that
document: hardware encoders — 4K does not keep up with the software one.

Related smaller gaps:
- No 5-minute end-to-end recording has been manually verified (automated tests record
  ~5–11 s).
- The Windows backend has no automated coverage for a covered window or a display that
  changes resolution mid-recording.

---

## 13. In-window playback — `done`

Playback happens inside the Library item page (`internal/native/player.go`): video and its
sound play through MyGo's `ui.VideoPlayer`, audio-only media through `audio.Player` — never the system player
— with play/pause, seeking from the transport bar, mute, fullscreen, and transcript rows
that seek the media. See [In-window native playback](native-playback.md).

What it still does not do:
- Volume is mute-only (`SetVolume(0|1)`); there is no level control.
- Only H.264/AAC MP4 from Ottr's own recorder is expected; other containers are untested.

---

## 14. Offline translation and offline summaries — `open` (deferred by decision)

Both were explicitly deferred in favor of online providers. Offline translation
would use a local MT model; offline summarization would use llama.cpp with a
GGUF model. The remote paths in `translate/client.go` and `summary/client.go`
are behind interfaces/thin wrappers, so adding local implementations does not
require restructuring.

---

## 15. Speaker library — `done`

Diarization names the voices in a recording
([Transcription](transcription.md#speakers)), and Settings ▸ Speakers is the library they
accumulate in: name, avatar, how many recordings they were heard on, for how
long, and when last. **Rename** applies to every transcript; **Remove** forgets
the voice. `asr.Speakers()` counts once per recording, from `speaker` joined
through `segment` and `transcript` (migrations `0007_speaker.sql`,
`0008_global_speakers.sql`). Names given on transcripts to a speaker who is no
voice — a recording transcribed without the speaker models — are listed too,
one row per name with the recordings that carry it, marked **No voiceprint**;
Rename and Remove work on those recordings (`speaker_label`,
`0009_speaker_label.sql`).

What it still does not do:

- No **Merge duplicates** and no search, though the design shows both: two rows
  for one voice can only be fixed by removing one.
- Removing a speaker leaves its id on the segments, which then fall back to a
  numbered label; the audio is not reassigned.
- A row has no embedding, sample or delete-the-audio action, and nothing limits
  how many voices the library collects.

---

## 16. Things the design shows that the code does not do yet — `open`

Two things were designed with no code behind them:

- **A global recording shortcut.** Ctrl + Shift + R starts and stops a
  recording while the Ottr window has focus, and the capture panel shows it;
  Ottr registers no system-wide hotkey, so it does nothing from other apps.
- **Retry from the timestamp a transcription stopped at.** Recognition keeps no
  partial transcript, so the failure dialog offers a full retry.

---

## 17. Redesign gaps between the canvas and the window — `partial`

The window follows the "Desk app" canvas of 2026-11-25 (tokens, kit, sidebar, toolbar and
island, library, New Recording, live page, item page, Settings tabs, dialogs, the 900 and 420
layouts; [docs/design](design/README.md)). These parts of the frames are drawn differently or
have no code behind them yet:

- **Screenshot button.** The New Recording frames show a screenshot button beside Start
  Recording; the capture service has no still-image call, so the window leaves it out.
- **Form rows.** The canvas sets the display, audio and live rows as label-left,
  pop-up-right rows of inset groups; Go draws full-width pop-ups with a leading icon under
  each group heading, and keeps selects where the canvas draws switches.
- **Translation segment.** The canvas document panel has three segments (Transcript,
  Translation, Summary); Go has two, with the translation under each transcript line.
- **Chapter cards under the player.** Chapters live in the Summary tab; under the player Go
  shows the facts strip.
- **Monitor names, live level meters, recording size.** Not reported by the capture service.
- **The provider "Works" check, speaker merge and search** are not built.
- **Accent choice.** Blue is fixed; macOS-style accent colours are not offered.

When one of these is built, change the frame first if the code differs from it, then remove
the line here.

---

## 18. Modes — `partial`

The sidebar starts with four modes (frames 24–27 in [docs/design](design/README.md)):

- **Record** — built: recording, transcription, translation and summaries.
- **Live Subtitles** — built: system audio is recognized on this computer with nothing
  recorded (`capture.ListenSystem`), lines are translated with the live-caption
  translator, and a frameless always-on-top overlay shows them, kept out of screen
  recordings. The overlay covers the work area and takes no mouse until the pointer rests
  on the lines (after Tomoru's floating subtitles): then they sit on a dark plate that
  drags to move them, with edges that size them, under a dock — Lock, the spoken language,
  the target language, translation on or off. Locked, resting on them shows Unlock alone.
  Where they are is remembered; the page sets the text size and the two lines' colours.
  Not built yet: pause, stop and text size in the dock, choosing the display (it shows on
  the primary one), several recent lines rolling up, an outline edge, per-app audio and
  translate-ahead.
- **Practice** (AI conversation + phoneme-level correction) — not built; the sidebar entry
  is disabled with SOON.
- **Virtual Mic** (voiceprint + virtual microphone + real-time transcript) — not built; the
  sidebar entry is disabled with SOON. Needs a virtual audio driver.

The frames older than 24 still draw the previous sidebar (New Recording on top); the window
uses the Modes sidebar everywhere.

---

## Non-goals

Explicitly out of scope, per the product definition: timeline editing, effects,
transitions, filters, and any video editing capability.
