# Icons

The window's icons are from [Hugeicons](https://hugeicons.com)'s Free Stroke Rounded set,
taken from [`@iconify-json/hugeicons`](https://www.npmjs.com/package/@iconify-json/hugeicons)
1.2.36 (MIT, [hugeicons/LICENSE](hugeicons/LICENSE)): the 24px outline set in
[`hugeicons/outline`](hugeicons/outline) (`stroke-width="1.5"` in `currentColor`), and,
for what has an "on" state (the icon rail and the recorder bar), its active twin in
[`hugeicons/active`](hugeicons/active) (`stroke-width="2"`, with `play` and `stop` filled
for the record button). The kit's select check, info and chevron are `checkmark-circle-02`,
`information-circle` and `chevron-down`, inlined in `kit/kit.go`.

This is a Go window, so the project embeds the static SVG files directly: `icons.go`
embeds them and parses each once with `ui.MustParseSVG`, and `ui.Icon` paints them in
the color of the text around them. An `iconPair` is an outline drawn by default and its
active twin drawn while current.

The AI providers' marks are [Lobe Icons](https://icons.lobehub.com)'s, taken unmodified
from the [`@lobehub/icons-static-svg`](https://www.npmjs.com/package/@lobehub/icons-static-svg)
npm package 1.107.0 (MIT) into [`lobe`](lobe), covering all 13 catalog providers:
`openai`, `gemini-color`, `deepseek-color`, `openrouter`, `opencode`, `kimi`, `zhipu-color`,
`qwen-color`, `xiaomimimo`, `xai`, `mistral-color`, `groq`, and `ollama`.
Color marks (`-color`) are drawn in their own brand colors with `ui.Image`; monochrome marks
use `currentColor` and are drawn with `ui.Icon` so they adapt to both light and dark themes.
Custom providers fall back to the provider's initial letter in `providerTile`.

| Hugeicons Free icon | Used for |
|---|---|
| `ai-video` | Record in the rail, New Recording, Recordings |
| `captions` | Live Subtitles in the rail, the recorder's captions button, captions |
| `ai-voice` | the spoken language |
| `ai-translate` | translation, Speech & translation |
| `graduation-cap` | Practice (not yet) |
| `ai-concert` | Virtual Mic (not yet) |
| `mic-01`, `mic-off-01` | the microphone, on and off |
| `library` | Library |
| `users` | Speakers |
| `settings-01` | Settings |
| `monitor` | the screen and each display |
| `app-window` | recording a window |
| `volume-high`, `volume-off` | system audio on and off, the player's volume |
| `webcam` | the camera (not yet) |
| `pause`, `play` | the player; Pause and Resume while recording; the record button idle |
| `square`, `stop` | maximize the window; stop, and the record button while recording |
| `go-backward-10-sec`, `go-forward-10-sec`, `maximize-01`, `minimize-01` | the player: 10s skips, enter and exit full screen |
| `sliders-horizontal` | settings menus, General |
| `search-01`, `cancel-01`, `arrow-left-02`, `tick-02` | search, close, back, chosen |
| `import`, `download-04`, `share-08` | import, download, export |
| `delete-02`, `pencil-edit-01`, `copy-01` | delete, edit in place, copy |
| `refresh` | every loading state, turning; generating again |
| `cancel-circle` | closing an item page |
| `checkmark-circle-02` | the chosen option of a select or a dropdown menu, on its right (inlined in `kit/kit.go`) |
| `layout-grid`, `list-view`, `sidebar-left`, `minus-sign` | the library's grid, list and sidebar toggle; minimize the window |
| `message-01` | Practice in the sidebar |
| `server`, `key-01` | the provider, the API key |
| `lock`, `lock-open`, `captions-off` | the Live Subtitles overlay: lock it, unlock it, translation off |
| `plus-sign` | Add provider, on Settings › Speech & translation |
| `alert-circle`, `alert-02` | failed, needs attention |
| `file-text`, `ai-content-generator-01` | transcribed, summaries |
| `ai-transcribe-audio`, `film-01`, `image-01`, `folder-open` | transcription / audio-only media, a video, a screenshot, a folder |
| `arrow-up-02`, `arrow-down-02`, `more-horizontal`, `user-x` | sort, more, remove a speaker |
