# ADRs — Ottr

A decision that changes how the code is written, one per file, written once. The
record answers **why**, which the code cannot.

Files are `ADR-NNNN-slug.md`, zero-padded, never renumbered. The blank template is
`_template.md`; `scripts/adr new "<title>"` fills it, and
`scripts/adr new -s ADR-0007 "<title>"` also supersedes the old one. The script is
Node ESM and needs only `node` and `git`.

## Status

| Status | Means | Who sets it |
| --- | --- | --- |
| `proposed` | Written, not agreed yet. | The author. |
| `accepted` | Agreed and in force. | The decider. |
| `in progress` | Agreed, only partly implemented; the rest is under "Not compliant yet". | The decider. |
| `rejected` | Considered and refused; kept so it is not proposed again. | The decider. |
| `deprecated` | No longer followed; the context moved. | The owner, with the reason. |
| `superseded by ADR-XXXX` | Replaced; the old file stays. | Whoever writes the new ADR. |

`accepted` is not a claim that every line complies. That is what `in progress` and
"Not compliant yet" are for. Statuses do not go backwards: a wrong decision is
superseded, not edited back to `proposed`.

## Immutability

An accepted ADR is not edited. The record of *why* is only worth keeping if it is
the reason that was true then. A change of mind writes a new file with
`Supersedes: ADR-0007`, and the old file's status becomes
`superseded by ADR-0012`. Keep the old file forever; deleting it loses the reason
the first choice looked right, which is the most useful thing in the log.

## Reviewing the set

Per release or per month, read the index (or `scripts/adr list`, which shows only
the current ones). For each `accepted` ADR ask: does the code still do this, and
does the reason still hold?

- The reason moved → `deprecated`, one line saying what changed.
- The code never followed it → it is `in progress`, or the ADR was a wish and gets
  superseded by what the code actually does.
- A review row whose ADR is `deprecated` or `superseded` is dead: remove or
  repoint it in the same change.

## Index

| # | Decision | Status | Owner | Date |
| --- | --- | --- | --- | --- |
| ADR-0001 | [Load sherpa-onnx at run time through our own cgo shim](ADR-0001-load-sherpa-onnx-at-run-time-through-our-own-cgo-shim.md) | superseded by ADR-0003 | QinYangWang | 2026-11-29 |
| ADR-0002 | [Keep all media work in process, with no FFmpeg](ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md) | accepted | QinYangWang | 2026-11-29 |
| ADR-0003 | [Run the runtime-loaded sherpa-onnx cgo shim in an isolated self-reexec worker](ADR-0003-isolate-sherpa-onnx-in-self-reexec-worker.md) | accepted | QinYangWang | 2026-12-04 |
| ADR-0004 | [Adopt OBS-style GPU-resident recording pipeline with hardware H.264 encoding](ADR-0004-adopt-obs-style-gpu-resident-recording-pipeline-with-hardware-h-264-encoding.md) | accepted | QinYangWang | 2026-12-04 |
| ADR-0005 | [Run CrispASR as a zero-cgo spawn-and-kill sidecar (CLI + --stream-json)](ADR-0005-add-crispasr-http-sidecar-engine.md) | proposed | QinYangWang | 2026-12-08 |

Add the row in the same commit as the ADR, and update it whenever the status
changes. An index that disagrees with the directory sends readers to the wrong
decision, which is worse than having none.

## Adding one

1. `scripts/adr new "<the decision>"` — creates the next number from
   `_template.md`. Add `-s ADR-0007` to supersede.
2. Fill it; keep it to one page. Delete sections that do not apply.
3. Add its check row to `docs/REVIEW.md`, citing `← ADR-NNNN`.
4. Add or fix the index row above (the script prints it).
5. Name it on the module page it governs, one line, so the next agent meets it
   before editing.

## Finding what an ADR governs

```bash
scripts/adr find ADR-0007      # the files this decision declares
scripts/adr find src/auth/x.go # the decisions that declare this file
```

The link is the `Applies to` globs in the ADR, and nothing else. Many decisions —
review cadence, who may release, a naming convention — govern no file at all, and
say so by leaving the field empty; that is a fact about the decision, not a gap.

Each module page names the ADRs that govern it, one line. That is how an agent
meets a decision before editing: it already opens the module page.

## What does not get an ADR

A bug fix, a rename, a style rule a linter enforces, a choice reversed in one
commit, a preference with no decider. An ADR is for a decision someone would
otherwise have to guess at.
