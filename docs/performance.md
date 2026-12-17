# Performance baselines

Ottr tracks performance in two layers, because two kinds of numbers answer two
different questions:

| Layer | What it measures | Where it gates | How a baseline is chosen |
| --- | --- | --- | --- |
| Counted engine work | Frames laid out and painted, nodes made / measured / shaped, bindings run | Every `go test ./...`, including Windows CI | Exact conditions and per-unit budgets derived from the design, never from a frozen stopwatch reading |
| Wall-clock time | ns/ms per interaction, per preview scale, CPU and RSS of the recording pipeline | On a fixed reference machine, compared with `benchstat`; not a CI gate | A recorded reference table below; only consistent changes on the same machine count as signal |

## 1. Counted work: the CI gates

`internal/native/interaction_perf_test.go` drives real interactions — pointer
moves, hovers, timer ticks, 40 Hz audio level bursts, live caption revisions —
through the MyGo UI tester and asserts `Stats()` from the engine: how many
frames it laid out and painted, and how many nodes it made, measured, arranged,
shaped and painted. The engine counts the same on every OS and runner, so a
shared CI machine or a Windows runner with its software-rasterised window
surface cannot make the test flaky; and the counters are what costs time on
Windows, where every frame copies and uploads the whole window.

Baselines here are of two shapes:

- **Invariants** — exact conditions that come from the promise, not from a
  measurement: an idle record page with its preview running asks for 0 frames
  and does 0 node work per simulated second; moving the pointer over the record
  page makes, measures, arranges and shapes 0 nodes and runs 0 bindings;
  40 level samples (both endpoints at 20 Hz) queue 1 frame, and sustained
  traffic asks for at most one frame per `audioMeterFrame`; a 1000-line live
  caption history costs a frame the same work as a history at `liveRenderMax`.
  Improvements pass automatically; a regression fails immediately.
- **Per-unit budgets** — where the work grows with what is shown, the budget is
  per rendered unit and multiplied by the cap, not a frozen total measured once.
  A live caption frame may make `liveLineNodes` (6), measure `liveLineMeasures`
  (8) and shape `liveLineShapes` (2) per line up to `liveRenderMax`; the test
  checks both the formula and that a history past the cap costs exactly what
  one at the cap does. Changing the view deliberately changes the per-line
  constant and its comment in the same PR; the diff then shows why the budget
  moved. Never raise a budget to make a regression pass.

Reference counts today (any OS; the engine counts nodes, not pixels):
a 200-line live caption frame makes 1012 nodes, measures 1608 and shapes 400
texts against budgets of 1216, 1616 and 400.

## 2. Wall-clock time: benchmarks on a reference machine

Run these on an otherwise idle machine, before and after the change, with the
same Go toolchain:

```sh
go test ./internal/native -run '^$' -bench 'RecordPage|LiveCaption' -benchmem -count=10 > old.txt
go test ./internal/capture -run '^$' -bench 'PreviewScale4K' -benchmem -count=10 > new.txt
benchstat old.txt new.txt   # go install golang.org/x/perf/cmd/benchstat@latest
```

`benchstat` compares medians and reports how much of the difference is noise.
Only a consistent change on the same machine counts (roughly ≥10% with p < 0.01
for micro-benchmarks); the absolute numbers below are reference points, not
thresholds. `-benchmem` matters because allocations on every frame have a cost
of their own.

Reference table — Apple M4, 10 cores, macOS arm64, Go 1.27.4, 2026-12-17:

| Benchmark | Result |
| --- | --- |
| `BenchmarkRecordPagePointerMove` (native) | 3.2 µs/op, 288 B/op, 1 allocs/op |
| `BenchmarkLiveCaptionFrame200Rows` (native) | 0.65 ms/op, 326 KB/op, 2757 allocs/op |
| `BenchmarkPreviewScale4KParallel` (capture) | 2.41 ms/op, 13 KB/op, 18 allocs/op |
| `BenchmarkPreviewScale4KSequential` (capture) | 9.99 ms/op, 52 KB/op, 0 allocs/op |

For the recording and live-recognition pipeline rather than the UI,
`cmd/perfprobe` measures a generated recording phase by phase (encoder CPU, Go
heap against native memory, live model cost):

```sh
go run ./cmd/perfprobe -seconds 60 -w 3840 -h 2160 -live
```

It never touches the screen or a capture device, so it runs on a machine in use.
Compare its `[perf]` lines between commits on the same machine.

## Preview on the GPU

The New Recording preview and the recording's embedded preview present their
frames into a MyGo `native.Texture` instead of copying them into Go memory:

- **macOS**: ScreenCaptureKit's `CVPixelBuffer` gives its `IOSurface`, which
  `native.Texture.Present` hands to the Metal renderer, which wraps it as a
  texture with no copy.
- **Windows**: WGC/encoder D3D11 textures are copied on their device into a
  BGRA8 NT shared texture with a keyed mutex (`ottr_wgc_share_preview`), which
  `native.Texture.PresentDXGI` attaches to the D3D11 renderer by handle, again
  with no CPU copy.
- The stage draws `ui.Image(texture)` as any other image (clipped, scaled and
  covered by the tag on the GPU); a new frame invalidates that image node only
  and does not rebuild the view tree, which is what the counted-work gates
  above protect. The CPU readback path (`Previewer.Frame`, `Recorder.Preview`)
  remains the fallback when a backend has no texture stream (Linux/CPU-only),
  when a stream fails to open, or in tests with a fake backend.
- Windows' DXGI texture is presented with a nil RGBA readback: the preview is
  GPU-only there (the D3D11 renderer, including WARP, handles shared textures);
  the macOS CPU renderer reads the IOSurface if `MYGO_GPU=0`.
- `scripts/e2e-macos.sh` exercises the real macOS texture path end to end.
  There is no CI GPU capture: `internal/capture` covers the texture-stream
  choice and CPU fallback with fake backends.

## 3. Opt-in desktop check

`scripts/e2e-macos.sh` (macOS, needs a window server and Screen Recording
permission) is a functional end-to-end check — recording a real window, closing
it, saving and listing the media — not a performance gate. See the script's
header for usage.
