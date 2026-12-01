# Storage

SQLite through `modernc.org/sqlite` (pure Go, no cgo), one writer connection
(`SetMaxOpenConns(1)`) to keep writes serialized.

Location: `<userData>/ottr.db`, where `<userData>` is
`mygo.App.Path(mygo.PathUserData)` — `%APPDATA%\Ottr` on Windows,
`~/Library/Application Support/Ottr` on macOS, `~/.local/share/ottr` on Linux.

PRAGMAs: `journal_mode=wal`, `foreign_keys=on`. Foreign keys are enforced, which
matters because every child table cascades from `media`.

## Migrations

Files in `migrations/*.sql` are embedded into the binary and applied in filename
order. Applied versions are recorded in `schema_migrations(version)` inside the
same transaction as the migration body, so a failed migration leaves no partial
state and is retried on next start.

| File | Creates |
|---|---|
| `0001_init.sql` | `media` |
| `0002_transcript.sql` | `transcript`, `segment` |
| `0003_translation.sql` | `translation`, `translation_segment` |
| `0004_summary.sql` | `summary` |
| `0005_jobs.sql` | `job` |
| `0006_settings.sql` | `settings` |
| `0007_speaker.sql` | `segment.speaker` |
| `0008_global_speakers.sql` | `speaker` |
| `0009_speaker_label.sql` | `speaker_label` |

`TestAllTablesExist` asserts all nine tables (including
`schema_migrations`) exist after a fresh `Open`.

`settings` (`key TEXT PRIMARY KEY, value TEXT`) holds what the user configured:
`recordings_dir` and `models_dir` for folders the user chose (Settings ▸ General and
▸ Transcription), `subtitles_with_video` (`off` stops saving subtitles beside the video), `ai_providers` for the AI providers translation and summaries share (a JSON
list, keys included), `llm_*` for summaries (`llm_provider` names the AI provider),
`trans_*` for translation (`trans_provider` names the translator; kept while Google and Bing are not offered: `trans_google_key`,
`trans_bing_key`, `trans_bing_region`), `live_subtitle_*` for the Live Subtitles
overlay's text, `asr_model_dir` for the
chosen speech recognition model, and `ui_theme` for the appearance. A stale
`ffmpeg_path` row from older builds is ignored: no screen sets it and nothing
reads it, since a recording no longer needs FFmpeg. The `*_prompt` keys hold the
instruction templates Settings ▸ Speech & translation shows. It was created lazily by the two services that
wrote it; `0006` makes it the migration chain's business, so a schema change
lives in one file.

## Entities

### media

One row per file in the knowledge base.

| Column | Notes |
|---|---|
| `id` | autoincrement |
| `name` | display name, filename without extension |
| `source` | `import` or `recording` |
| `path` | absolute path to the media file |
| `duration_ms`, `width`, `height`, `size` | from the writer for a recording, from `media.Probe` for an import |
| `has_audio`, `has_video` | the same |
| `created_at` | RFC 3339 UTC |
| `transcript_status` | `none`, `pending`, `done`, `error` |
| `summary_status` | same vocabulary |

Media bytes are **never** stored in SQLite; only the path.

### transcript / segment

`transcript(media_id, language, created_at)`;
`segment(transcript_id, idx, start_ms, end_ms, text)`.
Indexed by `transcript_id`; cascade delete from `media`.

### speaker / speaker_label

`speaker(id, name, embedding, created_at)` is the library of voices; `segment.speaker`
holds one of its ids. `speaker_label(media_id, speaker, name)` names a speaker who is no
voice in the library — every line of a recording transcribed without the diarization
models is speaker `0` — for that recording only; cascade delete from `media`.
`RenameSpeakerIn` writes one or the other; a transcript reads the library's names over
its own.

### translation / translation_segment

`translation(media_id, target_lang, source_lang, created_at)` with
`UNIQUE(media_id, target_lang)`;
`translation_segment(translation_id, segment_id, idx, start_ms, end_ms,
original_text, translated_text)`. Originals and translations live in separate
rows/tables, joined by `segment_id` and by identical timestamps.

### summary

One row per media with `UNIQUE(media_id)`, holding both structured JSON columns
and the rendered `content_markdown`.

### job

One row per piece of background work over one media file
(`media_id`, `kind`, `state`, `progress`, `error`, `created_at`, `updated_at`).
`kind` is `transcribe`, `translate`, `summarize` or `import` (the chain an import
runs: transcribe, then translate and summarize when asked for); `state` is `running`,
`done`, `failed` or `cancelled`; `progress` is 0..1. Rows cascade from
`media`, and `Latest(media_id)` gives the window both a running job's progress
and what became of the last one.

Work does not outlive the process that started it, so `jobs.Open` marks a job
still `running` before this launch as `failed` / `interrupted`, and clears the
`pending` status it had put on the media so the user can try again.

## Deletion semantics

`Library.Remove` deliberately distinguishes two operations:

1. Always: delete the `media` row (all dependent rows cascade).
2. Only if the user checks **"Also delete the file from disk"**: `os.Remove` the
   media file.

The checkbox is unchecked by default; a plain removal never destroys data
irrecoverably. The dialog is a native confirmation, so the destructive path
always requires an explicit second action.

## Testing

- `TestOpenMigrates` — migrations apply, `media` is usable, reopening the same
  file does not re-apply.
- `TestAllTablesExist` — schema completeness.
- Per-service tests exercise real SQL against real temporary databases.

## Where the database lives

The database is `ottr.db` in the user data folder (`%APPDATA%\Ottr`) unless it was
moved: **Settings ▸ General ▸ Storage ▸ App data ▸ Move…** calls `storage.MoveData`,
which copies the open database into the new folder as one consistent file
(`VACUUM INTO`), checks the copy (`PRAGMA quick_check`), and writes
`location.json` in the user data folder: `dataDir`, the new folder, and
`deleteAfterStart`, the old file. The database cannot record where it lives itself,
so that file is read before anything opens (`storage.DatabasePath`). The window
then offers Restart now; the next start opens the moved database and
`storage.AfterStart` deletes the old one (with its `-wal` and `-shm`), never the
one it opened. A moved database whose file is gone falls back to the user data
folder's. Models and recordings keep their own folders, chosen apart.

## Recordings folder, and subtitles with the video

**Recordings** (Settings ▸ General ▸ Storage) moves the recordings folder:
`library.MoveFolder` moves every file in it, a rename or a copy each, then points
the records at their new paths in one transaction; a file that cannot be moved puts
back those already moved. The folder is saved as `recordings_dir`, which `main`
gives the recorder at start. It is disabled while a recording runs.

Finished transcripts and translations are also saved beside their video, with the
video file's name, so that players load them and they share its folder:
`<video>.srt` and `<video>.<lang>.srt` (`asr.saveSubtitles`, `translate.saveSubtitles`,
`library.SubtitlePath`). Export's save dialog opens in that folder too. It is on
unless **Save subtitles with the video** (Settings ▸ General ▸ Storage) is turned
off. Moving the recordings folder moves them with their videos, and deleting a video
with its file deletes them. A file that cannot be written is logged: the transcript
is saved already.
