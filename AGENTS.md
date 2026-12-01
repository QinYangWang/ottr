# Ottr — start here
<!-- repo-governance: v3 -->

Ottr is a local-first screen recorder for Windows with live and offline
transcription, translation, AI summaries and a searchable media library, drawn
as a native [MyGo](https://github.com/egoist/mygo) window in Go — no webview,
no HTML, no external media program. Agents write and review here; the owner
merges and guards the decisions below.

## Align before you work

Open with three lines: what the user gets, the smallest change that delivers it,
and what will show it worked.

- Anything a run can answer, answer by running it; only product and preference
  calls go to the user.
- Name the choices that are the user's, each with your default beside it.
- Reversible, inside one module: restate, then go.
- Irreversible, public, cross-module, spending or new surface: restate and wait.

## The smallest complete change

Take the first option that works: does it need to exist → is it already here →
does the platform give it → is it an installed dependency → one line → the
minimum. Never cut validation at trust boundaries, error handling that prevents
data loss, security or accessibility. New non-trivial logic leaves one small
test; trivial changes need none. A known limit gets
`shortcut: <the limit>, <when to upgrade>`. End a report with what you skipped
and the risk.

## Modules

Each module owns its docs; this table only points at them. Two hops: this row,
the module's doc, the file. `—` under ADRs means no recorded decision governs
it.

| Module | What it owns | Docs | ADRs |
| --- | --- | --- | --- |
| `cmd/studio` | Composition root: opens the database, builds the view, opens the window | [docs/architecture.md](docs/architecture.md) | — |
| `cmd/setup` | Fetches and verifies the pinned ASR runtime for packaging | [docs/models.md](docs/models.md) | `ADR-0001` |
| `internal/native` | The window: `App` state, pages, i18n, player, `kit/` controls and palette | [docs/design/README.md](docs/design/README.md), [docs/native-playback.md](docs/native-playback.md) | `ADR-0002` (player) |
| `internal/capture` | Capture backends, recording session, preview, WASAPI, PCM mixing | [docs/recording.md](docs/recording.md) | `ADR-0002` |
| `internal/media` | Encoders, the MP4 writer, probing, posters | [docs/recording.md](docs/recording.md) | `ADR-0002` |
| `internal/asr` | sherpa-onnx through cgo, PCM conversion, segmentation, speakers, export | [docs/transcription.md](docs/transcription.md) | `ADR-0001`, `ADR-0002` (audio extraction) |
| `internal/models` | Model and runtime discovery, validation, download | [docs/models.md](docs/models.md) | — |
| `internal/translate`, `internal/providers` | Translators, the AI providers shared with summaries, alignment, export | [docs/translation.md](docs/translation.md) | — |
| `internal/summary` | Structured AI summaries, Markdown | [docs/summary.md](docs/summary.md) | — |
| `internal/storage`, `migrations/` | SQLite open, the migration runner, the schema | [docs/storage.md](docs/storage.md) | — |
| `internal/library`, `internal/jobs`, `internal/settings`, `internal/sysres` | Media records and import, background jobs, settings, system resources | [docs/architecture.md](docs/architecture.md) | — |

## Commands

Run from the repository root in Git Bash.

| What | Command |
| --- | --- |
| Install | none: `go` fetches modules on first build. The ASR runtime: `go run ./cmd/setup -platform windows/amd64` |
| Fast check | `go vet ./...` |
| Test | `CGO_ENABLED=1 go test ./...` |
| Gates | `bash scripts/verify.sh` (commit-header lint, gofmt, vet, tests) |
| Run | `CGO_ENABLED=1 go run ./cmd/studio` |
| Render layouts | `OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<cjk font> go test ./internal/native -run TestPreview` |
| Build | `CGO_ENABLED=1 go tool mygo build -platform windows/amd64` |
| Other platforms compile | `GOOS=linux CGO_ENABLED=0 go build ./...`, `GOOS=darwin CGO_ENABLED=0 go build ./...` |
| ADRs | `scripts/adr list`, `scripts/adr find <path or ADR-NNNN>` (`node scripts/adr …` from PowerShell) |

## Documents and skills

| When | Read or run |
| --- | --- |
| Starting a change | [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md) — branch, commit, evidence, PR, safety |
| Before editing a module | its `ADRs` above, then those files — a decision that names no file still binds behaviour |
| Before merging | `review` skill — checks the diff against [docs/REVIEW.md](docs/REVIEW.md), the ADRs and lint |
| A choice looks settled, or is being re-argued | [docs/adr/](docs/adr/README.md) — do not reverse one; the `adr` skill writes a new one when the owner asks |
| A choice is still open | [docs/research.md](docs/research.md) — comparisons and options, not rules |
| "This broke before" | [docs/REVIEW.md](docs/REVIEW.md) — each incident row names its commit; `git show <sha>` has the story |
| Something went wrong twice | `postmortem` skill — turns it into a check and starts `docs/POSTMORTEMS.md` |
| Every week or release | `review` skill, period mode — finds the repeats |
| What is not built yet | [docs/ROADMAP.md](docs/ROADMAP.md) |
| Threading, layers, data flow | [docs/architecture.md](docs/architecture.md) |
| Prerequisites, adding a page or a migration | [docs/development.md](docs/development.md) |
| A full visual overhaul | [redesign skill](.agents/skills/ottr-redesign/SKILL.md) |

## Safety

- Kill only a PID you captured at spawn; leave the user's running Ottr alone.
- Never write to, clean, or start anything against `%APPDATA%\Ottr\`; tests use
  a temp database and a temp recording directory.
- Do not print or commit tokens, API keys or personal paths.

## Needs the owner

- Applied files in `migrations/`, `resources/<platform>/`, `.github/workflows/`,
  the model pins in `docs/models.md`.
- A new model family (only SenseVoice, FunASR Nano and Qwen3 ASR are accepted)
  or a new API dependency.
- Anything under "Stop and ask" in [docs/CONTRIBUTING.md](docs/CONTRIBUTING.md).
