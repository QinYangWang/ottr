# Ottr UI design

The window is native Go/MyGo in [`internal/native`](../../internal/native); there is no
separate design file. The palette and the shared controls are in
[`internal/native/kit`](../../internal/native/kit), and this page describes the system they
draw. Render a change with

```sh
OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<cjk font> go test ./internal/native -run TestPreview
```

before and after, at 1280×800, 900×620 and 420×800.

## The system: "Night desk"

Dark is the designed look (Settings can choose Light or System); it is content-first, like
a media library or a writing app at night:

- **Grounds.** Content `#1B1B1D`, sidebar `#232325`, cards `#262628` on a 1px `#333336`
  hairline with a 14px radius, fields and tracks `#2E2E31`, the selected row `#3A3A3E`.
- **Text.** `#EDEDEF`, secondary `#A1A1A6`, meta `#7C7C82`. Geist, tabular figures.
- **Pastel line icons** tell sections apart: coral (recordings, Record), teal (imports),
  lavender (summaries, Virtual Mic), amber (needs attention), pink (speakers), sky (Live
  Subtitles), sage (Practice, transcribed). The same pastels mark status badges and avatars.
- **One accent.** Blue `#0A84FF` for what is current: the selected tile, the playhead, the
  playing transcript line, focus. Red only for recording and destruction; Find yellow for
  search hits and the live-subtitle translation.
- **Menus and popovers** are solid `#2C2C2F` with a hairline and a deep shadow; MyGo cannot
  blur content inside the window, so nothing is see-through.

## Layout

- **Sidebar, 232px.** The wordmark and its toggle; search (Ctrl K); the modes (Record, Live
  Subtitles, and Practice and Virtual Mic with an outlined SOON); Library, Collections and
  People with counts; storage at the bottom, then Settings.
- **Toolbar, 48px**, the strip the window controls sit in: the page title on the left, its
  tools as small icon buttons on the right, and the red Record capsule. The recording island
  sits in the middle while recording.
- **Library** opens as a dense thumbnail grid grouped by day (about 220px tiles, 8px gutters,
  as many columns as fit): the picture fills the tile, badges for what has been made of it
  top left, the duration top right, the title on a dark strip at the bottom. The list view
  remains one click away.
- **Item page.** The player and its facts on the left; the transcript and summary in a card
  on the right. Transcript lines and live captions share one style: a small speaker and time
  line over the text, the playing line on a blue tint.
- **Live Subtitles.** The overlay preview, this session's lines, and what to listen to, the
  languages and the overlay's options; the overlay itself is a frameless window above the
  others.

## Breakpoints

| Width | Layout (`layoutOf` in `app.go`) |
| --- | --- |
| ≥ 1100 | `wide`: the sidebar beside the page |
| 560 – 1099 | `mid`: the sidebar behind the toolbar toggle |
| < 560 | `narrow`: one column and a bottom tab bar |
