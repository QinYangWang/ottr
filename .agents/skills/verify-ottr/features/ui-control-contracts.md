# All pages & UI control contracts

## User-visible goal

Every page, dialog, onboarding step, banner, overlay and popout window in Ottr
renders cleanly (no missing landmarks, off-screen clipping or unintended overlap
in English light or Chinese dark theme), and every visible interactive control
performs its documented function and meets its acceptance criteria.

## Current executable checks (L2 `ui.Tester`)

```bash
CGO_ENABLED=1 go test ./internal/native -run 'TestAllPageControlContracts|TestAllPagesRenderInChineseAndDarkTheme|TestEveryVisibleControlResponds' -count=1
```

Implemented in:
- `internal/native/control_contracts_test.go` — contract harness, page-health
  assertions (landmarks, non-empty accessible names, finite bounds, viewport
  containment, overlap detection) and `zh-CN` + Dark Theme smoke check.
- `internal/native/control_contracts_pages_test.go` — 19 main pages & states:
  `library-grid`, `library-list`, `library-empty`, `library-narrow`,
  `record-idle`, `record-active`, `voice-note-idle`, `voice-note-recording`,
  `subtitles-idle`, `subtitles-listening`, `practice-idle`,
  `practice-with-history`, `virtual-mic-idle`, `virtual-mic-with-history`,
  `detail-transcript`, `detail-summary-empty`, `detail-summary-populated`,
  `detail-transcribing`, `fullscreen-player`.
- `internal/native/control_contracts_settings_test.go` — 34 settings,
  onboarding, dialog, banner & secondary window states:
  `settings-general`, `settings-speech`, `settings-speech-installed`,
  `settings-speech-configure`, `settings-tts`, `settings-tts-add`,
  `settings-translation`, `settings-translation-configured`,
  `settings-prompt-editor`, `settings-logs-empty`, `settings-logs-populated`,
  `settings-about`, `onboarding-0`..`onboarding-4`,
  `dialog-delete-recording`, `dialog-delete-import`,
  `dialog-export-transcript`, `dialog-export-translation`,
  `dialog-export-summary`, `dialog-discard`, `dialog-orphans`,
  `dialog-source-picker`, `dialog-failed`, `dialog-ocr-warn`,
  `dialog-provider-openai`, `dialog-provider-custom`, `dialog-provider-ollama`,
  `error-banner`, `window-overlay-hover`, `window-overlay-locked`,
  `window-live-popout`.

The gate fails automatically if:
- any visible interactive control has no registered `controlSpec`;
- any registered `controlSpec` is stale (matches no visible control);
- any contract omits `purpose`, `acceptance`, or `verify`;
- any page is missing a required landmark, has clipped/zero-size/NaN bounds, or
  has unintended control overlap.

## Library and playback workspace (L2)

Run `go test ./internal/native -run 'TestLibrary|TestPlaybackWorkspace|TestPlaybackTimeline' -count=1`.
The library keeps its toolbar inside the collection, opens a grid card directly
when the inspector is collapsed, and restores the viewed item when playback
closes. The empty library's New recording button opens source selection without
starting capture. Library errors leave the toolbar available. The playback
checks cover compact, stacked and side-by-side layouts and a transcript seek
across a chapter boundary.

## Navigation and workspace precedence (L2)

- The narrow bottom bar lists all seven destinations (Library, Record, Live
  Subtitles, Voice Note, Practice, Virtual Mic, Settings) with full accessible
  labels and short visible labels; `library-narrow` verifies Live Subtitles and
  Voice Note navigation.
- Workspace pages (Live Subtitles, Voice Note, Practice, Virtual Mic) take
  priority over an asynchronously restored playback `sel` so closing or
  restoring playback never reclaims the main pane from a workspace.
- `TestVoiceWorkspacesStayVisibleWithRestoredSelection` covers clicking into
  Voice Note and Live Subtitles followed by a restored selection.

## Still requires L3 / L4 evidence (NOT proved by headless L2)

- Native OS dialogs (file/folder pickers, Finder/Explorer reveal, external
  browser links) — L2 verifies the button is enabled and sized, not OS dialog
  interaction.
- Real screen/audio capture, hardware microphone, live ASR output, TTS audio
  playback and real GGUF translation/summary quality.
- Real macOS/Windows window chrome, GPU rendering and visual frame-rate
  fluidity (use `scripts/e2e-macos.sh --keep` and actual-window recordings).
