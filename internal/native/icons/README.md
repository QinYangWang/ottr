# Icons

The window's icons are from [Vadivam](https://vadivam.praveenjuge.com), taken unmodified
from the [`vadivam`](https://unpkg.com/vadivam@0.0.82/dist/) npm package 0.0.82
(`dist/icons` and `dist/solid/icons`), and licensed under the MIT License in
[vadivam/LICENSE](vadivam/LICENSE). Vadivam redraws Lucide's icons under Lucide's names:
the 24px outline set in [`vadivam/outline`](vadivam/outline), stroked in `currentColor`,
and, for what has an "on" state (the icon rail and the recorder bar), its solid twin in
[`vadivam/solid`](vadivam/solid), filled in `currentColor`. The kit's select check and
chevron are the outline `circle-check` and `chevron-down`, inlined in `kit/kit.go`.

This is a Go window, so the project takes Vadivam's SVG files, not a JavaScript package:
`icons.go` embeds them and parses each once with `ui.MustParseSVG`, and `ui.Icon` paints
them in the color of the text around them. An `iconPair` is an outline drawn by default and
its solid twin drawn while current. Pick a new icon by searching Vadivam's names, tags and
categories (the MCP server's `search_icons` at https://vadivam.praveenjuge.com/mcp, or
`vadivam/manifest`), never by guessing: a few differ from Lucide's (`trash`,
`circle-exclamation-point`, `triangle-exclamation-point`). Copy the file from the same
version into `outline/` (and `solid/` for a pair).

The AI providers' marks are [svgl](https://svgl.app)'s where it has one, taken unmodified
from `https://svgl.app/library/` on 2026-11-30 into [`svgl`](svgl) (found through its API,
`https://api.svgl.app?search=<name>`): `openai` / `openai_dark` (OpenAI), `gemini`
(Google Gemini), `deepseek`, `openrouter_light` / `_dark`, `opencode` / `opencode-dark`
(OpenCode Go), `kimi-icon` (Kimi and Kimi China), `qwen_light` / `_dark` (Qwen, both
regions), `xai_light` / `_dark`, `mistral-ai_logo`, `groq` and `ollama_light` / `_dark`.
They are drawn in their own colors with `ui.Image` (`brandMark`), the `_dark` version on a
dark theme. svgl's code is MIT; the marks are their companies' trademarks, shown only to
name each provider, as svgl offers them. Gemini's has a blur filter, which MyGo leaves
out; the mark reads the same without it.

svgl has no mark for Zhipu GLM or Xiaomi MiMo. Zhipu's (its Z.ai
brand, `zdotai`) and Xiaomi's are [Simple Icons](https://simpleicons.org)',
taken unmodified from the [`simple-icons`](https://unpkg.com/simple-icons@16.38.0/icons/)
npm package 16.38.0 into [`simple`](simple), under CC0 ([simple/LICENSE.md](simple/LICENSE.md)),
and painted by `ui.Icon` in the text's color.
Add a mark from svgl by searching its API and copying the file, light and dark, into
`svgl`; from Simple Icons by finding its slug in the package's `data/simple-icons.json`.
The other Simple Icons files in `simple` (`googlegemini`, `deepseek`, `openrouter`,
`opencode`, `kimi`, `qwen`, `mistralai`, `ollama`, and `lmstudio` for LM Studio, no longer
offered) are the marks the cards used before
svgl's, and `deepseek.svg`, `openrouter.svg` and `ollama.svg` beside this file the ones
before those; nothing loads them any more.

| Vadivam icon | Used for |
|---|---|
| `video` (and solid) | Record in the rail, New Recording, Recordings |
| `captions` (and solid) | Live Subtitles in the rail, the recorder's captions button, captions |
| `message-square-text` | the spoken language |
| `languages` | translation |
| `graduation-cap` (and solid) | Practice (not yet) |
| `mic`, `mic-off` (and solid) | Virtual Mic (not yet); the microphone, on and off |
| `library` (and solid) | Library |
| `users` (and solid) | Speakers |
| `settings` (and solid) | Settings |
| `monitor` (and solid) | the screen and each display |
| `app-window` (and solid) | recording a window |
| `volume-2`, `volume-x` (and solid) | system audio on and off, the player's volume |
| `webcam` (and solid) | the camera (not yet) |
| `pause`, `play` (and solid) | the player; Pause and Resume while recording; the record button idle |
| `square` (and solid) | maximize the window; stop, and the record button while recording |
| `rewind`, `fast-forward`, `maximize`, `minimize` | the player: skips, enter and exit full screen |
| `sliders-horizontal` | settings menus, General |
| `search`, `x`, `arrow-left`, `check` | search, close, back, chosen |
| `import`, `download`, `share` | import, download, export |
| `trash`, `pencil`, `copy` | delete, edit in place, copy |
| `refresh-cw` | every loading state, turning; generating again |
| `circle-x` | closing an item page |
| `circle-check` | the chosen option of a select or a dropdown menu, on its right (inlined in `kit/kit.go`) |
| `layout-grid`, `list`, `panel-left`, `minus` | the library's grid, list and sidebar toggle; minimize the window |
| `message-circle` | Practice in the sidebar |
| `server`, `key-round` | the provider, the API key |
| `lock`, `lock-open`, `captions-off` | the Live Subtitles overlay: lock it, unlock it, translation off |
| `plus` | Add provider, on Settings › Speech & translation |
| `circle-exclamation-point`, `triangle-exclamation-point` | failed, needs attention |
| `file-text`, `sparkles` | transcribed, summaries |
| `audio-lines`, `film`, `image`, `folder-open` | audio-only media, a video, a screenshot, a folder |
| `arrow-up`, `arrow-down`, `ellipsis`, `user-x` | sort, more, remove a speaker |
