---
name: ottr-redesign
description: Redesign Ottr's native MyGo window end to end — choose a direction, change the palette and kit, then the shell and pages in internal/native, and prove it with preview renders and a screenshot of the running app. Use for a visual overhaul or a new design system, not for a one-screen tweak.
---

# Redesigning Ottr (native MyGo)

The window in `internal/native` is the design; there is no separate design file. A redesign
changes it in this order, and each step builds and passes `go test ./internal/native/...`.

1. **Truth first.** Read `docs/ROADMAP.md` and the services: draw only what Ottr does, and
   mark what is not built (SOON, disabled) instead of faking it.
2. **Palette.** `internal/native/kit/palette.go` holds both looks; field names are shared by
   every page, so change values and add fields rather than renaming.
3. **Kit.** Buttons, chips, switch, segmented control, groups, fields and selects in
   `internal/native/kit/kit.go`.
4. **Shell.** Sidebar, toolbar, recording island and tab bar in `shell.go`, the frame in
   `app.go`.
5. **Pages.** Library, recorder, live page, item page, Live Subtitles, Settings, dialogs.
6. **Strings.** Every new string through `a.tr`/`a.trf`, with a Chinese entry in `i18n.go`.
7. **Prove it.** `OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<font> go test ./internal/native -run
   TestPreview` before and after at the three widths, then run the app (`go run ./cmd/studio`)
   and capture the real window. Update `docs/design/README.md` to describe what is drawn.

Lessons:

- MyGo cannot blur inside the window: menus and overlays are solid or plainly translucent.
- Keys under one parent must be unique even after translation: key rows by their English
  label, not the translated one.
- Files in this repository are CRLF; edit them with a tool that keeps line endings.
