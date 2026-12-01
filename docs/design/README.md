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
- **Pastel Vadivam icons** tell content sections apart: coral (recordings, Record), teal
  (imports), lavender (summaries, Virtual Mic), amber (needs attention), pink (speakers), sky
  (Live Subtitles), sage (Practice, transcribed). The same pastels mark status badges and
  avatars. The desktop navigation rail is quieter: neutral icons, blue for the current mode.
- **One accent.** Blue `#0A84FF` for what is current: the selected tile, the playhead, the
  playing transcript line, focus. Red only for recording and destruction; Find yellow for
  search hits and the live-subtitle translation.
- **Menus and popovers** are solid `#2C2C2F` with a hairline and a deep shadow; MyGo cannot
  blur content inside the window, so nothing is see-through. The chosen option of a select
  or a dropdown menu shows a `circle-check` in the accent on its right (`kit.MenuChoice` for
  menu items), never a radio mark on its left.
- **One kit for controls.** Every button starts from `kit.ButtonShell`: one corner radius
  (`RadiusButton`, 8px in both looks), the pointer, its name and tooltip; push buttons are
  `kit.Button`, icon buttons `kit.IconButton`, and the rail, the recorder bar, the player's
  transport and the window controls build on the shell too (the player's large centred play
  stays round). The outline buttons — `kit.Button`'s Secondary and a filled
  `kit.Select`'s trigger — are filled with the top bar's colour, `kit.Chrome`, so the
  theme sets the frame and them at once. A button that deletes or removes something is
  `kit.DeleteButton`: an icon button whose icon is red, over the red tint while hovered
  (a downloaded model's trash, an AI provider's Remove, the item page's delete, forgetting
  a speaker); a confirmation's Delete stays the red-filled Danger button. Every select is
  `kit.Select` with a `kit.SelectStyle` (filled or bare, with
  or without an icon): its options are 34px rows 2px apart, the chosen one in the accent
  tint, the hovered in grey. Every dropdown is `kit.MenuButton` with `kit.MenuChoice` items.
- **No descriptions under titles.** Settings and Live Subtitles rows show their title alone;
  a constraint a row has is an `info` icon beside the title, its detail on hover
  (`kit.GroupRow`). A row's control keeps its room and the title gives way, so they never
  overlap. Settings' section icons are 16px, the height of their 13px labels.

## Platform looks

The window follows its platform (`kit.Current`, from `runtime.GOOS`; `kit/look.go`):

- **Fluent on Windows**: the Windows 11 base and layers (dark `#202020`/`#272727`/`#2B2B2B`,
  light `#F3F3F3` for the top bar, `#FFFFFF` below it), the Windows accent (`#60CDFF` dark, `#005FB8` light),
  4px controls and 8px layers, and the 3px accent bar on the selected navigation item.
- **macOS everywhere else**: the Night desk palette above, 6px push buttons, 12px cards, the
  selected row filled.

Both use the system font (`system-ui`: Segoe UI, SF) and share the pastel icon colours.
`TestPreview` writes `-fluent` and `-mac` renders of the library and recording pages so
both can be checked from one machine.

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
  Restart now. **Settings › Transcription** adds Change… beside the models folder, with
  the same meter, and a trash on each downloaded model, which asks in the row
  (Delete this model? Cancel / Delete) first.
- **Settings › Translate.** Four titled groups, and no Save: Summaries and AI prompts
  first, then Translation and AI providers. A prompt is saved once its box is left, on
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
  as the others. The marks are Simple Icons' (icons/README.md); a provider it has none
  for shows its initial. The provider dialog
  (460px, narrower on a narrow window): a 40px tile and Close, "Connect with {name}" or
  "Edit {name}", the link to get its API key (or that a local server needs none, or what
  a custom address must answer), Name and Address for a custom one, API key, then Model:
  Fetch models (disabled, saying why, until the key and address are in) above the select
  of what came back, "Fetch the models to choose one." before, or the error and a field
  to type the id in; Cancel and Connect (Save provider when editing), disabled, saying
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
