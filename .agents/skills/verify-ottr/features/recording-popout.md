# Recording and floating captions

## Sub-features

- Record a window and stop automatically when that window closes.
- Keep recording controls usable while Settings owns the main pane.
- Save playable video, a poster and a library row.
- Pop live captions out, keep their scroll independent from the recorder, and
  preserve manual reading position when new lines arrive.

## How to get to it (user POV)

Open Record, choose Window, select the scratch document and start recording.
While recording, open Settings and close it. Pop out captions when live
captions are available. Close the recorded document to finish.

## Driving it with mygo-automation and ui.Tester

Run `scripts/e2e-macos.sh --keep`. It drives the built app through the source
picker, Start/Stop and Settings, closes only its TextEdit scratch document, and
checks the MP4, poster, media row and app log. Its temporary `HOME` isolates all
Ottr state.

Run the focused native tests for pop-out independence and follow-latest
behavior. The dual-view test lays out different viewport heights alternately;
the motion tests advance real MyGo frames and inject wheel input.

## Gotchas

The existing desktop E2E leaves live captions off, so it does not prove real
ASR captions or pop-out smoothness. That needs an installed ASR model and an
actual-window caption recording. Headless dual-view checks prove the scroll
state mechanism, not GPU frame rate.
