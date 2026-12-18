# Live subtitle overlay and motion

## Sub-features

- Reveal partial source and translated text without jumping or reversing.
- Follow the newest line only while the user follows it; manual upward
  scrolling detaches and returning to the bottom resumes.
- Keep overlay placement, resizing, locking and hover chrome coherent.
- Show the requested original/translation style and language.

## How to get to it (user POV)

Open Live Subtitles, choose system audio and languages, start listening, scroll
the text and hover/drag/lock the overlay. During recording, pop out the caption
window instead of using the always-on-top overlay.

## Driving it with ui.Tester and mygo-automation

Use `ui.Tester` for deterministic partial revisions, translation reveals,
frame-by-frame monotonicity, dual-window scroll stability, pointer dwell,
locking and dragging. Use `mygo-automation snapshot --full --json`, `wheel` and
pointer input for real-window integration when an ASR fixture is available.
Capture an actual-window video when visual smoothness is the acceptance
criterion.

## Gotchas

`mygo-automation idle` does not wait for future caption timers and perpetual
animation may not settle. Wait for expected text/state instead. Static overlay
PNGs prove appearance only. Real overlay exclusion from capture, ASR timing and
frame fluidity remain real-device checks.
