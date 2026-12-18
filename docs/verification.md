# Verification and evidence

Ottr treats a change as verified only against an observable result. Compilation,
code review, a plausible explanation and an unrelated green suite are not proof
that a user-visible bug is gone.

## Evidence levels

Use the narrowest surface that exercises the changed behavior, then add the
outer surfaces its risk needs.

| Level | Surface | What it proves | What it does not prove |
| --- | --- | --- | --- |
| L1 | Unit and integration tests | Logic, parsing, persistence and error handling | Native appearance, real devices or model quality |
| L2 | `ui.Tester` | Native layout, accessibility, pointer/key input and deterministic frame-by-frame motion | Real OS window behavior, GPU frame rate or visual fluidity |
| L3 | `mygo-automation` on the built app | Real windows, multi-window input, navigation and persisted side effects | Exact animation timing unless separately instrumented |
| L4 | Real capture, ASR, GGUF model and OS recording | Device/media behavior, actual model output and visible motion | Anything not covered by the recorded scenario |

A green result means only what its surface covers. Name the unchecked surfaces
in the PR instead of implying they passed.

## Standard checks

```bash
# Logic, architecture and cross-platform compilation.
go vet ./... && CGO_ENABLED=1 go test ./...
bash scripts/verify.sh

# Native layouts, including motion, input and exhaustive 53-page UI control contracts, in Go tests.
CGO_ENABLED=1 go test ./internal/native
CGO_ENABLED=1 go test ./internal/native -run 'TestAllPageControlContracts|TestAllPagesRenderInChineseAndDarkTheme' -count=1

# Render human-reviewable layouts without opening the app.
OTTR_PREVIEW="$(mktemp -d)" go test ./internal/native -run TestPreview

# On macOS with a window server and Screen Recording permission:
# build the real app, drive it through mygo-automation, record and save media.
scripts/e2e-macos.sh --keep

# The same real-desktop check as part of the standard gate (opt-in).
OTTR_E2E=1 OTTR_E2E_KEEP=1 bash scripts/verify.sh
```

The E2E script uses a temporary `HOME`; it never reads or writes the user's real
Ottr data directory. It starts only its own app and TextEdit document, and its
cleanup kills only the app PID it spawned. `--keep` preserves the snapshots,
app log and recording as evidence.

## Bugs

1. Reproduce the smallest user-visible failure.
2. Add the narrowest executable regression check and run it against the
   unfixed code. Keep the failure output. If this is impractical, record the
   reproduction and why a test would be misleading or disproportionate.
3. Make the smallest fix justified by the observed mechanism.
4. Run the same check again, nearby tests and the full suite.
5. Repeat timing-sensitive checks and let Windows and macOS CI run. Virtual
   animation time does not wait for filesystem or network goroutines; use a
   real-time condition wait for those.
6. Exercise the original surface when the bug was visible there. A unit test
   proves the branch, not the absence of the original symptom.

## Features

Before implementation, write the user-observable finish condition. Cover the
main path and the relevant empty, loading, error, disabled, interrupted and
restored states. For native controls, use existing accessibility labels and the
control sweep rather than coordinate-only tests.

New behavior belongs in the feature map under
`.agents/skills/verify-ottr/features/` once a repeatable drive exists. Do not
list an unproven journey as passing.

## Motion and visual changes

Use two complementary checks:

- **Deterministic behavior:** with `ui.Tester`, advance its frame clock and
  assert the rendered text, state or bounds at each frame. Check monotonicity
  where required, completion within the intended window, user interruption,
  resize, and another window with a different viewport where applicable.
- **Real-window integration:** drive the built app with `mygo-automation`.
  Use `snapshot --full` or `snapshot --json` for bounds, `wheel` and pointer
  input for interaction, `wait --text` for asynchronous state, and `screenshot`
  for visual artifacts. `idle` does not wait for future app timers and may never
  finish for perpetual animation.

Two screenshots do not prove smoothness. The automation socket also adds
latency, so it must not be used to claim a frame rate. When visual fluidity is
the requirement, retain an actual-window recording or explicit frame-time
instrumentation; otherwise mark that part unverified.

For intentional visual equivalence, establish a human-approved baseline before
changing the component and compare on the same OS and font setup. Do not freeze
an already defective layout as the baseline.

## Local translation and summaries

A fake OpenAI-compatible server proves request formation, parsing, retry and
error behavior. It does not prove that a particular GGUF model translates a
real sentence well. Model changes need a versioned sample run that records the
model ID, source/target languages, inputs and outputs. Language mismatches can
be checked automatically; translation quality still needs reviewed examples.

## PR evidence

Include the pushed SHA and:

- the failing-before check and its failure, or why one was not practical;
- the passing-after command and nearby/full-suite results;
- the automation or real-use scenario and preserved artifacts;
- the evidence level reached and everything not run;
- before/after previews for layout changes.

The project skill at `.agents/skills/verify-ottr/SKILL.md` is the agent-facing
form of this contract.
