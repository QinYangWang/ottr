# Ottr

Local-first screen recorder in Go (MyGo native UI, SQLite, in-process media, isolated sherpa-onnx worker).
Architectural invariants (layer imports, cgo confinement, i18n completeness, no `os/exec` media, no static sherpa link, no webview, no ad-hoc prints, no `%APPDATA%` in tests, no ignored `time.Parse` errors) are enforced automatically by `internal/arch_test.go` and `scripts/verify.sh`.

## Commands

- Vet & test: `go vet ./... && CGO_ENABLED=1 go test ./...`
- All gates (including cross-OS `CGO_ENABLED=0` build): `bash scripts/verify.sh`
- Render UI previews: `OTTR_PREVIEW=<dir> go test ./internal/native -run TestPreview`

## Safety & Owner-Gated Boundaries

- Never write to, clean, or run tests against `%APPDATA%\Ottr\`; use `t.TempDir()`.
- Kill only PIDs you spawned; never kill processes by name.
- Do not print or commit tokens, API keys, or personal paths.
- Ask the owner before editing applied `migrations/*.sql` (append new files only), `resources/<platform>/`, `.github/workflows/`, or accepting a new ASR model family.
- Accepted ADRs in `docs/adr/` are immutable; supersede with a new ADR instead of editing them.
