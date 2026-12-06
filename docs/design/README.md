# Ottr UI design

The window is native Go/MyGo in [`internal/native`](../../internal/native); there is no
separate design file. The palette and the shared controls are in
[`internal/native/kit`](../../internal/native/kit), and this page describes the system they
draw. Render a change with

```sh
OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<cjk font> go test ./internal/native -run TestPreview
```

before and after, at 1280×800, 900×620 and 420×800.

## The system: "Hairline"

One look on every platform, after Interfere's design system
([design.interfere.com](https://design.interfere.com/)), whose colours are Radix steps.
The tokens are in `kit/palette.go`, the scales in `kit/look.go`, the controls in
`kit/kit.go`. Dark is the designed look (Settings can choose Light or System).

- **Grounds step, they do not tint.** Achromatic greys from the shell to the page to a
  card: dark shell `#000000`, page `#111111`, card `#191919`; light shell `#F6F6F6`,
  page `#FFFFFF`, card `#FCFCFC`. The page lies on the shell as a sheet: a 12px radius,
  a half-pixel ring and a small drop (`kit.Floating`).
- **Controls are tints of the text colour.** A control's fill, hover and pressed are the
  reference's component steps (dark `#222`/`#2A2A2A`/`#313131`, light
  `#EFEFEF`/`#E8E8E8`/`#E0E0E0`); a segment or knob lifted off them is `Raise`. Fields,
  selects and secondary buttons share one ground (`controlGround`): a white sheet on a
  `#D8D8D8` hairline in light, the component fill in dark.
- **Hairlines, not boxes.** Borders are the default (`#222`, `#EBEBEB`) or the strong
  (`#3A3A3A`, `#D8D8D8`) step; groups and cards are a card fill on the default hairline.
- **Text.** Primary `#EEEEEE`/`#202020`, secondary `#B4B4B4`/`#5E5E5E`, tertiary (meta)
  `#868686`/`#737373`, disabled `#606060`/`#BBBBBB`. The reference's tertiary is
  lighter; it is darkened here to clear WCAG AA (4.5:1) on cards and fields.
- **Colour means something.** Blue (Radix blue) is the accent for what is current — the
  selected tile, the playhead, the playing transcript line, focus — and the primary
  button, `#0D74CE` (blue 11: white text on blue 9 is 3.3:1). Red (tomato) is recording
  and destruction only; a filled danger button is `RedBtn` `#CE3A1C`, for the same
  reason. Green is done, purple online AI work, Find yellow search hits and the
  live-subtitle translation. Subtle fills carry their own ink (`AccentSoft`/`AccentInk`
  and the like), each at 4.5:1 or better.
- **Pastel Vadivam icons** still tell content sections apart: coral (recordings, Record),
  teal (imports), lavender (summaries, Virtual Mic), amber (needs attention), pink
  (speakers), sky (Live Subtitles), sage (Practice, transcribed). The navigation rail is
  quieter: neutral icons, blue for the current mode.
- **Scales.** Radius 2, 4, 6, 8, 10, 12, 16, 20, 24 and pill: chips 4, buttons, rows and
  segments 6, fields, selects and segmented tracks 8, cards, groups, menus and the page
  12, dialogs 16. Type 10, 11, 12, 13, 15, 18, 20, 24, 28: body and controls 13, the
  line under a title 12, meta and badges 11–12, headings 15 to 20, semibold (600; the
  wordmark alone is bold). Controls are 28px high.
- **Shadows.** Default (a raised segment, a hovered rail icon, the page), Large (a
  select's options, by their trigger) and ExtraLarge (dialogs, menus, the recording
  island), each a half-pixel ring and a drop; on dark grounds the ring does the work.
  MyGo cannot blur content inside the window, so menus and popovers are solid (the modal
  ground: `#222222` dark, `#FFFFFF` light).
- **One kit for controls.** Every button starts from `kit.ButtonShell`: one corner radius
  (`RadiusButton`, 6px), the pointer, its name and tooltip; push buttons are `kit.Button`
  (28px, 13px medium; `lg` 36px), icon buttons `kit.IconButton` (32px, the hit area), and
  the rail, the recorder bar, the player's transport and the window controls build on the
  shell too (the player's large centred play stays round). A button that deletes or
  removes something is `kit.DeleteButton`: an icon button whose icon is red, over the red
  tint while hovered (a downloaded model's trash, an AI provider's Remove, the item page's
  delete, forgetting a speaker); a confirmation's Delete stays the red-filled Danger
  button. Status is `kit.Chip`, a 20px badge with 4px corners. Every select is
  `kit.Select` with a `kit.SelectStyle` (filled or bare, with or without an icon): its
  options are 30px rows 2px apart, the chosen one in the accent tint with a
  `circle-check` on its right, the hovered in grey. Every dropdown is `kit.MenuButton`
  with `kit.MenuChoice` items. The switch is 32×18.
- **No descriptions under titles.** Settings and Live Subtitles rows show their title alone;
  a constraint a row has is an `info` icon beside the title, its detail on hover
  (`kit.GroupRow`). A row's control keeps its room and the title gives way, so they never
  overlap. Settings' section icons are 16px, the height of their 13px labels.

The text is the system's own font (`system-ui`: Segoe UI on Windows, SF on macOS), so the
window still reads as the desktop's; numbers and timecodes are Geist Mono. The Fluent look
Windows had until 2026-11 is gone: no 4px corners and no accent bar on the selected
navigation item.

## Layout

- **Desktop top bar, 40px.** A full-width strip with the Ottr wordmark on the left and the
  window controls on the right, as in QQ. It and the 8px gutter around the section below
  are one frame colour, `kit.Chrome`: the sidebar ground tinted with the theme's accent, so
  it follows Light, Dark and the look. Everything else sits below it in one white section
  (`Window`, pure white in Light), inset 8px from the window's sides and bottom, rounded
  (`RadiusPane`) and floating over the frame on a soft shadow and hairline (`kit.Floating`).
- **Icon rail, 60px.** Record, Live Subtitles, Practice and Virtual Mic (disabled with a
  Coming soon tooltip), then Library and Speakers; Settings stays at the bottom. The rail,
  the mode list and the page share the white section. Rail icons are Vadivam's
  (`icons/vadivam`): the outline by default; the current mode is the solid shape in blue
  with nothing behind it; the pointer lifts an icon on a subtle shadow (`kit.HoverLift`).
- **Mode list.** Item pages can open a 272px media list: the search (Ctrl K) alone on top,
  then compact media rows. Settings uses a 240px section list in the same column, its icons
  drawn as the rail's (the outline at 20px in a 22px box, the filled shape in blue for the
  section open), with no way back in it: Close (`circle-x`) at the right of the Settings toolbar leaves. The
  toolbar's title is the section open (Speakers for Speakers), and the page under it starts
  at the title's left edge, not centred, and ends at the Close icon's right edge, not its
  button's (`toolbarRightIcon`: the toolbar's room plus the icon's inset). New Recording
  leaves this list out so its preview can grow.
- **Toolbar, 48px.** The second-row page header: title on the left, small tools on the right.
  The library's head is its search (no title, no Record button: the rail has Record), the
  list/grid switch and Import (`import`) right beside it, and the item count at the far
  right. Desktop window controls remain in the global top bar.
- **Loading** is one mark everywhere: Vadivam's `refresh-cw` turning once a second
  (`spinner` in `theme.go`).
- **Recorder** is laid out as a Microsoft Teams call, the same page before and while
  recording (`capture.go`). A 56px bar: the record mark and the clock on the left (00:00:00
  until a recording starts; the mark, a ring, turns into a red dot while recording); on the
  right, Vadivam icon menus for the screen (the displays), the window (the windows), system
  audio and the microphone (Disabled or an endpoint; the microphone is `mic-off`
  while off), the camera (disabled: not built yet) and the captions panel, then the one
  button, with the white section's corners (`RadiusPane`): white with a solid red play and
  Start, which becomes red with a solid stop and Stop while recording, a filled Pause (Resume
  while paused) square before it. No shortcut text on the button; Ctrl + Shift + R still
  works. A chosen source kind is its filled icon in blue; what a running recording cannot
  change is disabled and says so in its tooltip. Under the bar the picture fills the page,
  the source named in a chip, with the two real level histories below it before and while
  recording: level meters side by side (stacked when narrow), each the endpoint's icon and
  a rounded bar in the accent on a pale track that rises and falls with the newest levels'
  peak; the endpoint and its device are its name and tooltip. No background, no border.
  The narrow window puts the menus on a second row and keeps the picture's own shape.
- **Captions panel**, 340px beside the picture (under it when narrow), opened and closed by
  the bar's captions button: a header with only the spoken language
  (`message-square-text`, with Off before a recording) and the translation
  (`language`) as icon menus on its left, then the lines. No title, close button, idle text
  or footnote. The clock shows once, in the bar.
- **Library** opens as a dense thumbnail grid grouped by day (about 220px tiles, 8px gutters,
  as many columns as fit): the picture fills the tile, badges for what has been made of it
  top left, the duration top right, the title on a dark strip at the bottom. The list view
  remains one click away.
- **Item page.** The header is the title, edited in place (a pencil shows on hover; Enter or
  leaving the field saves, Escape cancels), then the folder, export, delete and close
  (`circle-x`) on the right; no back button. On the left the player, whose seek bar and
  transport (with a volume slider beside the speaker, and full screen: the video alone,
  filling the screen) lie over the bottom of the picture on a dark gradient while the
  pointer is over it; before it plays it shows the poster at its own size; under it, in a bordered card that
  takes the rest of the column and scrolls (its bottom level with the document card's),
  each speaker, longest talker first, with an avatar, a name edited in place like the
  title, and a track of the recording with their turns in their colour. No facts
  of the file (source, size, folder, language) under it. The player's left edge is the
  title's (`titleInset`, past Show Sidebar when it comes first) and its top the document
  card's (`docPanelTop`). The transcript and summary in a card on the right (350px at 900
  wide, its right edge the Close icon's, as on Settings): its tab bar holds Transcript and Summary, then search and export, always shown
  (disabled while there is nothing for them), and two dropdowns, Transcription
  (`audio-lines`) and Translation (`languages`, in the accent while it shows), each with a
  Model and a Language submenu (Translation's Model lists the translators of Settings ›
  Translate — Index-Translate and the AI providers — then Add AI provider…, which opens
  its cards); there is no row of language selects under it and no
  subtitle-style or run-again item. Search floats a panel under its button with the
  field, the count and Previous, Next and Close. The footer, with no line above it, holds Transcribe again as an icon
  (`refresh-cw`) on its left and the line count on its right. While a file is transcribed the Transcript tab shows the step it is in
  (Extracting audio, Transcribing with the model, Matching speakers, Saving the
  transcript), the share done on the right and the bar under them, then Cancel; no steps
  card or pipeline. An empty tab says what is
  missing and offers the action, without a sentence explaining it. Transcript lines and live captions share one style: a small speaker and time
  line over the text, the playing line on a blue tint.
- **Live Subtitles.** The overlay preview across the whole row (at least 200px high, the
  lines as wide as the overlay's, 760px, in its text size and colours: the text alone with
  its shadow, on the plate while the pointer is over it), then two titled groups side by
  side (stacked when narrow): Listen To (the system audio endpoint, the spoken language and
  the translation target, as rows) and Overlay (show the original line, lock in place);
  then Text, full width: Text size (a slider, 16–40px, default 24) and the Original and
  Translation colours (six swatches, the chosen one ringed in the accent, and a hex field
  that applies six digits as they are typed; under their title when narrow), each saved as
  it changes. There is no list of the session's lines. Start or Stop Subtitles is in the
  toolbar, disabled with the reason while a recording runs or the build cannot recognize
  speech live. Only settings Ottr has are drawn.
- **The overlay** (`overlay.go`; its behaviour follows Tomoru's floating subtitles,
  github.com/ACAne0320/Tomoru, written anew). A frameless, transparent window over the
  primary display's whole work area, above the others and kept out of recordings, that
  takes no mouse: the lines sit where they were left (centred, three fifths of the width,
  64 DIPs over the taskbar to start), and the rest of the screen works as if the window
  were not there. A goroutine watches the pointer every 50 ms; once it rests on the lines
  for 350 ms they, and only they, take the mouse (`SetInputRegion`), and they keep it
  500 ms after it leaves. At rest the overlay draws the text alone, with a light shadow
  (0, 1, blur 4, black at 60%); hovered, the lines sit on a dark plate (`#121214` at 72%,
  a white hairline at 12%) that drags to move them, with a bar on each edge that drags to
  size them (three tenths to nineteen twentieths of the screen, both sides at once), and a
  dock fades in above, its corners continuing the buttons' (their radius plus the bar's
  padding): Lock (`lock`), the spoken language (`message-square-text`) and the target
  (`languages`), whose menus draw in the window as the other dropdown buttons' do (the
  window covers the screen, so nothing clips them; while one is open its button stays
  lit and the window takes the whole screen's mouse, so its presses land and a press
  outside closes it), translation on or off
  (`captions` on its tint, or `captions-off`), and Close (`x`, after a divider), which
  stops the subtitles. Its root is cleared (`c.Root().Background(ui.Transparent)`):
  the window covers the screen, and the theme background would paint all of it. Locking says so in a pill for 2.6 s;
  locked, the lines never take the mouse, and resting on them (after the pointer has left
  them once) shows Unlock (`lock-open`) and Close, which alone take it. Where the lines are
  is saved as they are let go; the page's Overlay group resets it.
- **Settings › General ▸ Storage.** Under Language and Theme, a titled group of three rows: Recordings and
  App data, each with its folder in mono, written as the system writes paths (`displayPath`:
  `C:\Users\me\Videos\Ottr` on Windows, `~/Movies/Ottr` on macOS and Linux), cut short at
  the end where long and whole on hover,
  and Change… or Move…, and between them Save subtitles with the video, a switch, on to
  start. The buttons are disabled with the reason while a recording runs or another folder moves.
  A move shows its share in a meter row; a moved database adds a row saying so, with
  Restart now. **Settings › Speech & translation** adds Change… beside the models folder, with
  the same meter, and a trash on each downloaded model, which asks in the row
  (Delete this model? Cancel / Delete) first.
- **Settings › About** (`tabAbout`, listed after Speech & translation, Vadivam's `info`):
  a group with the 64px icon (drawn from `icon.svg`), Ottr, its version (`mygo.App.Version`;
  "Development build" when run from source, which has none) and its one-line description,
  then This computer (OS/arch and Go version, mono); then Made with, a row per project
  Ottr is made with or draws — MyGo (its version from the build), sherpa-onnx, Vadivam,
  Geist Mono, Lobe Icons — each with what it is for on hover, its license in
  mono and a Website link (`credits` in `about.go`).
- **Settings › Speech & translation.** One page, Tomoru's order: Speech recognition model (the
  models, then the models folder) and Spoken language, then Translation, AI providers,
  Summaries and AI prompts, and no Save; the sections list beside it is General and Speech &
  translation (`tabGeneral`, `tabSpeech`; Speakers is `tabSpeakers`, from the sidebar). A prompt is saved once its box is left, on
  Reset to default, and when the page or Settings is left with one changed
  (`flushPrompts`). Translation: Index-Translate
  and the AI providers as rows (an icon tile — `languages`, or the provider's brand or
  `server` — the name, and what it is in mono), In use on the chosen one and Use on the
  others, and a settings button on each AI provider's row that opens its dialog; no key
  fields. AI providers: a card each (a 32px tile — the brand mark, or the name's initial —
  the name, and under it in mono what it is, or, connected, its model), with + on the
  right, or Configure and Remove once connected: every entry of `providers.Catalog`,
  then the providers added by their address, then Custom provider; three to a row on a
  wide window, two on a mid one and one on a narrow one, the last row's cards as wide
  as the others. The marks are Lobe Icons' — color marks in their own colors, monochrome
  marks in `currentColor` for both light and dark themes, or the name's initial for custom
  providers (icons/README.md).
  The Translation rows of AI providers show the same
  tile. The provider dialog
  (460px, narrower on a narrow window): a 40px tile and Close, "Connect with {name}" or
  "Edit {name}", the link to get its API key (or that a local server needs none, or what
  a custom address must answer), Name and Address for a custom one, API key, then Model:
  the select of what came back with Fetch models (disabled, saying why, until the key
  and address are in) at the end of its row, "Fetch the models to choose one." before,
  or a field to type the id in with the error under it; then Thinking, the slider alone
  (`kit/effort`, the track of MyGo's effort-slider example, without its card): the
  levels the provider takes (Default, Off, Low, Medium, High, Max, less those it cannot
  express; `providers.ThinkingStops`) as ticks on a 20px track in the control fill, a
  brain for a thumb, Default's tick a bar, the level's name on the right (13px medium,
  its letters blurring in as it changes), the last stop going Galaxy (burst, shake,
  pixels, rays, which stop short of the name); the help is the slider's tooltip. Under
  it, when the model refused the level, an amber triangle and "{model}
  doesn't take {level} thinking, so it runs at its default." with the provider's message
  on hover, and the same triangle beside the provider's name on its card; Cancel and
  Connect (Save provider when editing), disabled, saying
  why, until the key and a model are in. Summaries: Summarize
  with (a select of the AI providers, or None; "Add an AI provider first" while there
  are none) and the import chain. AI prompts: the prompt templates, which only AI
  providers take.

## Breakpoints

| Width | Layout (`layoutOf` in `app.go`) |
| --- | --- |
| ≥ 1100 | `wide`: the rail beside the page; item pages open the media list |
| 560 – 1099 | `mid`: the rail stays; the media list sits behind the toolbar toggle |
| < 560 | `narrow`: one pane and a bottom tab bar |
