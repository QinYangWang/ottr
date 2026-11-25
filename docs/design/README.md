# Ottr UI design reference

Static snapshots of the Ottr desktop UI, exported from the Doop canvas, plus the tokens they
are drawn with. These pages are **design references only**: the shipped app is native Go/MyGo
in [`internal/native`](../../internal/native) and never renders HTML. Use this folder to check
spacing, colour and state behaviour, then mirror the change in Go.

The system is **"Desk app"** (Nov 2026), an Apple-esque look: a full-height light sidebar with
blue-tinted icons, a unified 52px toolbar per page that also holds the window controls,
capsule buttons, segmented controls, inset grouped forms, system blue as the only accent (what
is current: the playing line, the playhead, selection, switches, focus), red only for
recording and destruction, green for done, purple for online AI work (summaries,
translation) and Find yellow for search hits. Geist with tabular figures throughout; Geist
Mono only for keys and paths. The full brief is the canvas guideline `ottr-app-style`.

## Screens

Open any file in `pages/` in a browser. Each one is the frame's own HTML, self-contained
(the icons are hotlinked Lucide masks and only appear when served over http; the PNGs in
`screens/` are Doop's own renders).

| Screenshot / page | Size | What it shows |
| --- | --- | --- |
| `01-library` | 1280×800 | Home: sidebar, toolbar (list/grid, search, Import, Record), day sections, rows |
| `02-new-recording` | 1280×800 | Preview with the floating source bar, inset form, red Start Recording |
| `03-new-recording-dark` | 1280×800 | Same, dark |
| `04-recording` | 1280×800 | The island in the toolbar; live captions as the main column; clock, Pause/Stop |
| `05-recording-dark` | 1280×800 | Same, dark |
| `06-transcribing` | 1280×800 | Item page after Stop: the pipeline card and the dimmed live lines |
| `07-playback` | 1280×800 | Item page: video, chapter-segmented scrubber, chapters, document panel |
| `08-playback-dark` | 1280×800 | Same, dark |
| `09-summary` | 1280×800 | Document panel on Summary |
| `10-search` | 1280×800 | Transcript search: Find-yellow hits and scrubber ticks, "2 of 5" |
| `11-library-grid` | 1280×800 | Library as a grid |
| `12-library-empty` | 1280×800 | First run: Record Your First Screen, three feature rows |
| `13-speakers` | 1280×800 | Speaker library with inline rename |
| `14-settings-general` | 1280×800 | Settings section list beside the page; theme tiles, language, font |
| `15-settings-transcription` | 1280×800 | Models: In Use, Use This Model, a download in progress |
| `16-settings-provider` | 1280×800 | Provider tiles, connection fields, imports and prompts |
| `17-dialog-delete` | 400×318 | Alert: delete a recording |
| `18-dialog-export` | 460×520 | Sheet: export transcript / translation / summary |
| `19-dialog-failed` | 420×344 | Alert: transcription failed |
| `20-new-recording-900` | 900×620 | Sidebar behind the toolbar toggle; 300px form |
| `21-playback-900` | 900×620 | Item page with a 320px document panel |
| `22-library-420` | 420×800 | One column, large title, bottom tab bar |
| `23-playback-420` | 420×800 | Item page stacked, tab bar kept |

The prototype starts on `01-library` (`/c/<canvas>/proto`): Record → New Recording → Start →
Recording → Stop → Transcribing → Playback, with Summary, Search, Export and Delete overlays,
Settings tabs and the narrow flow wired.

### Breakpoints

| Width | Layout (`layoutOf` in `app.go`) |
| --- | --- |
| ≥ 1100 | `wide`: 240px sidebar (hide it with its toggle), one page beside it; item pages use a 380px document panel |
| 560 – 1099 | `mid`: the sidebar hidden behind the toolbar toggle; the recorder has a Library button; item pages use a 320px panel |
| < 560 | `narrow`: one column and a bottom tab bar (Library, Record, Speakers, Settings) |

## Tokens

[`tokens.css`](tokens.css) carries the canvas tokens (`--color-*`) for light and dark; the Go
mirror is [`kit/palette.go`](../../internal/native/kit/palette.go), with the same names.

| Token | Light | Dark | Use |
| --- | --- | --- | --- |
| window / sidebar | `#FFFFFF` / `#F4F4F6` | `#1C1C1E` / `#252527` | Content / sidebar and tab bar |
| grouped / cell | `#F5F5F7` / `#FFFFFF` | `#1C1C1E` / `#2C2C2E` | Ground under inset groups / the group |
| fill · hover · selected | `#EEEEF0` `#E8E8EC` `#E2E2E7` | `#323235` `#36363A` `#3A3A3E` | Fields, tracks, pop-ups · hover · sidebar selection |
| label 1–4 | `#1D1D1F` `#6E6E73` `#86868B` `#C7C7CC` | `#F5F5F7` `#A1A1A6` `#8D8D93` `#545458` | Text: primary, secondary, meta (≥11px), disabled |
| separator / separator2 | `#E5E5EA` / `#D1D1D6` | `#38383A` / `#48484A` | Hairlines / outlines, switch off |
| accent (soft, ink) | `#007AFF` (`#E8F1FE`, `#0062CC`) | `#0A84FF` (`#0D2A4A`, `#64AEFF`) | The one accent; text on its tint uses ink |
| red (soft, ink) | `#FF3B30` | `#FF453A` | Recording, Stop, destruction only |
| green / purple | `#34C759` / `#AF52DE` | `#30D158` / `#BF5AF2` | Done / online AI work (chips use soft + ink) |
| find / find-soft | `#FFD60A` / `#FFF3B8` | `#FFD60A` / `#4A3F0B` | The current search hit / other hits |
| media | `#0B0B0C` | `#000000` | Video stage and thumbnails |

Radii: fields and pop-ups **8**, rows **10**, groups, cards and video **12**, dialogs **16**,
buttons and chips are capsules. Controls are **30px** tall (40 large); the toolbar is **52**.
Two shadows: *raised* for the selected segment and switch knob, *pop* for dialogs, menus, the
source bar and the recording island. Groups are cells with a hairline, never shadowed.

## Native constraints

The canvas is drawn only with what MyGo can paint: flat fills, 1px borders, rounded rects,
two shadows, Lucide icons at stroke 1.75. No gradients, blur, backdrop filters or images as
chrome. Hover, on and focus states are fills and borders only.

## Regenerating pages and screenshots

```bash
DOOP_CLIENT="python3 <path-to>/doop.py" node .agents/skills/doop-canvas/scripts/build.js --shots
```

`DOOP_CLIENT` is a Doop MCP client that takes `call <tool> -` with JSON arguments on stdin.
Without it the pages are rebuilt from the gitignored `.doop/frames/` cache. Set
`DOOP_IMAGES=https://<doop host>/i` to download the screenshots Doop renders itself. Screenshots come
from a local Chromium/Edge (`DOOP_BROWSER`), or from Doop's `get_frame_screenshot` when none
is found. The frame → page table is at the top of `build.js`.

To compare the Go window with these screenshots, render it headless:

```bash
OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<a CJK .otf/.ttf> go test ./internal/native -run TestPreview
```

`TestPreview` writes PNGs under the same names as `screens/`. `OTTR_PREVIEW_CJK` is needed on
machines without a CJK font (Linux containers), where 中文 would otherwise draw as nothing.

## Mapping to the Go implementation

| Design | Go |
| --- | --- |
| Palette, radii, heights, fonts | [`kit/palette.go`](../../internal/native/kit/palette.go) |
| Buttons, chips, switches, groups, selects, bordered `Field`, avatars | [`kit/kit.go`](../../internal/native/kit/kit.go) |
| ui.Theme mapping, font registration, the one shadow | [`theme.go`](../../internal/native/theme.go), [`fonts/`](../../internal/native/fonts) |
| Window frame, breakpoints, title bar and REC pill, rail, back button | [`app.go`](../../internal/native/app.go) |
| Sidebar: Library, Settings sections, disk card | [`shell.go`](../../internal/native/shell.go) |
| New capture panel: source tiles, preview, audio rows, last recording, Ctrl+Shift+R | [`capture.go`](../../internal/native/capture.go) |
| Live panel while recording (clock, sounds, Pause/Stop, live transcript) | [`recorder.go`](../../internal/native/recorder.go) |
| Library page: title, search (Ctrl+K), filter chips, list/grid, day groups | [`library.go`](../../internal/native/library.go), [`details.go`](../../internal/native/details.go) |
| A library row's first line and speaker count | [`rowfacts.go`](../../internal/native/rowfacts.go) |
| Thumbnails | [`thumbnail.go`](../../internal/native/thumbnail.go) |
| Item page: stage, facts strip, document panel and its two tabs, summary | [`session.go`](../../internal/native/session.go) |
| Transport and seek bar | [`player.go`](../../internal/native/player.go) |
| Pipeline card after Stop | [`transcribing.go`](../../internal/native/transcribing.go) |
| Dialogs: delete, export, transcription failed | [`dialogs.go`](../../internal/native/dialogs.go) |
| Settings pages in the sidebar | [`settings.go`](../../internal/native/settings.go) |
| Subtitle settings menu (document panel) | [`settings_menu.go`](../../internal/native/settings_menu.go) |
| Icons (Lucide) | [`icons.go`](../../internal/native/icons.go), [`icons/`](../../internal/native/icons) |
| Strings, English and 中文 | [`i18n.go`](../../internal/native/i18n.go) |
| Headless screenshots of every screen | [`preview_test.go`](../../internal/native/preview_test.go) |

Where the Go window still differs from a frame, the gap is listed in
[ROADMAP §17](../ROADMAP.md#17-redesign-gaps-between-the-canvas-and-the-window--partial).
