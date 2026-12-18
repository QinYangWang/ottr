---
name: verify-ottr
description: Verify Ottr features and bug fixes with executable evidence. Use before declaring work fixed or done, when reviewing a risky diff, testing native UI or motion, driving the built app with mygo-automation, or checking real ASR, recording and local-model behavior.
---

# Verify Ottr

Prove the requested behavior on the narrowest meaningful surface, then report
what remains unverified. Read `docs/verification.md` for the human-facing
contract and the relevant file under `features/` for the user journey.

## Choose the surface

- Logic, parsing, persistence and error handling: focused Go tests.
- Native layout, accessibility, pointer/key input and deterministic motion:
  `ui.Tester` in `internal/native` or `internal/native/kit`.
- Built desktop windows and cross-window interaction: the existing
  `scripts/e2e-macos.sh`, which uses `mygo-automation` against a `-tags e2e`
  build in a temporary `HOME`.
- Actual capture, ASR, GGUF output and visible fluidity: the real device/model
  and an actual-window recording. A headless or fake-server pass is not a
  substitute.

## Doctor

1. Work from a clean checkout or know exactly which existing changes belong to
   the task. Never erase another change to make verification pass.
2. Use `t.TempDir()` or the E2E script's temporary `HOME`. Never inspect,
   modify or run tests against the user's real Ottr app-data directory.
3. Run the focused check first. If it cannot run, report the precise blocker
   and the highest evidence level actually reached.
4. For an unfamiliar `mygo-automation` command, load the matching CLI guide:

   ```bash
   mygo-automation skills
   ```

## Bugs

1. Reproduce the failure and capture the observable result.
2. Add a focused regression check when practical and run it against the
   unfixed code. Keep the failing command/output. Do not force a brittle test;
   if impractical, record the reproduction and why.
3. Fix the observed mechanism with the smallest justified change.
4. Rerun the identical check, nearby tests and `CGO_ENABLED=1 go test ./...`.
   Repeat timing-sensitive checks and wait for both desktop CI platforms.
5. Verify the original user surface when possible. If only a lower-level check
   ran, say so rather than claiming the symptom is gone.

Never weaken an existing assertion to accommodate a suspected bug. Never use
`Tester.Advance` as a wait for real filesystem, network or SQLite goroutines;
wait on their actual condition with real time.

## Features

Write the finish condition as something a user can observe. Cover the main
path and applicable empty, loading, error, disabled, interrupted and restored
states. Use stable labels/keys and real input, not internal setters presented
as an end-to-end test.

## Exhaustive UI control contracts (structural gate)

Every page, dialog, onboarding step, banner, overlay and popout window in
`internal/native` is gated by `TestAllPageControlContracts` and
`TestAllPagesRenderInChineseAndDarkTheme` (`internal/native/control_contracts*_test.go`).

- **Encode rules in structure, not prose:** adding or renaming a visible control
  without registering its `controlSpec` (`purpose`, `acceptance`, `verify`) fails
  `TestAllPageControlContracts` automatically. Stale contracts also fail.
- **Display health is mandatory:** every registered page must render its required
  landmarks with non-empty accessibility labels, finite non-zero bounds inside
  the viewport, and no unintended control overlap (in both English light and
  `zh-CN` dark theme).
- **Prove it works (no rubber-stamping):** a green test is only trusted when it
  would fail if the behavior broke. Never weaken an assertion, skip a broken
  control, or replace a state assertion with a click-only check to make CI pass.
- **Blast-radius check before shipping:** review every caller, state transition,
  and sibling page touched by a change, and keep the feature map under
  `features/` aligned with the code in the same PR.

## Motion

With `ui.Tester`, advance the frame clock and inspect the rendered value on
each frame. Assert the intended invariant: monotonic reveal, no oscillation,
bounded completion, correct interruption, or independent multi-window state.
A final screenshot alone is not a motion test.

With `mygo-automation`, use `snapshot --full`/`--json` for real element bounds,
`wheel`/pointer/key input for interaction, `wait --text` for asynchronous
state, and `screenshot` for artifacts. `idle` does not wait for future app
timers and can time out on perpetual animation. Socket captures cannot prove
FPS. If visual fluidity matters and no actual-window recording or frame-time
trace exists, mark it unverified.

## Standard commands

```bash
go vet ./... && CGO_ENABLED=1 go test ./...
bash scripts/verify.sh
OTTR_PREVIEW="$(mktemp -d)" go test ./internal/native -run TestPreview
scripts/e2e-macos.sh --keep
# Or include the real macOS desktop drive in the standard gate:
OTTR_E2E=1 OTTR_E2E_KEEP=1 bash scripts/verify.sh
```

The macOS E2E needs a window server, TextEdit and Screen Recording permission.
It is opt-in, not a headless CI test. Its preserved directory contains the app
log, snapshots and recording.

## Evidence and cleanup

Report the pushed SHA when available, failing-before evidence, passing-after
commands, real-use artifacts, CI links, evidence level and explicit not-run
items. Keep proof artifacts; do not print secrets, personal paths or private
subtitle contents in public reports.

Kill only PIDs spawned by the verification, never processes by name. Remove
scratch state only after evidence is preserved. Do not close user documents or
delete user data. A failed verification still needs cleanup.

## Feature map

Read `features/README.md` and the feature being changed. Add a proven,
repeatable journey when a new feature needs one. Never mark a journey passing
because its implementation looks correct.
