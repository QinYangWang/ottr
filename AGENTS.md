# Ottr

Local-first screen recorder in Go (MyGo native UI, SQLite, in-process media, isolated CrispASR sidecar).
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

## Verification & Evidence

- Every new feature and bug fix needs executable acceptance at the narrowest meaningful surface: unit/integration tests for logic, `ui.Tester` for native layout, input and deterministic motion, and `mygo-automation` for the built desktop app. If automation is impractical, record the manual check and why in the PR.
- A bug fix proves the regression check fails on the unfixed code before trusting its green result. Never weaken or delete an assertion merely to make a fix pass.
- Do not claim a user-visible problem is fixed from compilation, code inspection, mocks or a green unrelated suite. Report the exact evidence and every unverified surface.
- Motion checks assert state, text or bounds across frames, including interruption and multi-window cases. Static screenshots do not prove smoothness; real OS frame rate and visual fluidity need an actual-window capture and stay unverified until one exists.
- Use `docs/verification.md` and `.agents/skills/verify-ottr/SKILL.md` for the commands, feature map and evidence contract.
