# Settings and native components

## Sub-features

- Navigate every Settings section and operate every visible enabled control.
- Persist switches and selects without stale initial loads overwriting input.
- Keep menus, dialogs, focus, hover, disabled and error states usable.
- Keep layouts coherent across supported widths, light/dark themes and
  English/Chinese copy.

## How to get to it (user POV)

Open Settings, change sections and operate controls, including while a
recording runs. Open prompt editors, provider forms and confirmation dialogs.

## Driving it with ui.Tester and mygo-automation

Run the native control sweep and focused settings/remake tests. Use
`OTTR_PREVIEW=<dir> go test ./internal/native -run TestPreview` for reviewable
layouts. The existing `scripts/e2e-macos.sh --keep` opens and closes Settings
in the real app during recording. Extend that script for another stable user
journey instead of adding test-only state setters.

## Gotchas

Initial settings and persistence complete asynchronously. Wait for the actual
UI/service condition with real time; advancing MyGo's animation clock is not a
SQLite wait. Preview images have no automatic baseline comparison and do not
prove animation or native OS chrome.
