# ADR-0001: Load sherpa-onnx at run time through our own cgo shim

**Summary.** In the context of local speech recognition, facing an ASR library
that is optional and fetched rather than committed, we decided for a small C
shim that loads `sherpa-onnx-c-api` at run time — and against the official Go
SDK and against spawning the `sherpa-onnx` program — to achieve an app that
starts, records and builds without the library, accepting that we maintain the
shim and a vendored header.

- **Status**: superseded by ADR-0003
- **Date**: 2026-11-29
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/asr/native/**`, `internal/asr/runtime.go`
- **Related**: [research.md#sherpa-onnx-go-sdk](../research.md#sherpa-onnx-go-sdk), [transcription.md](../transcription.md)

## Context

Ottr recognises speech with sherpa-onnx. The shim has been in place since the
move off the spawned `sherpa-onnx` process; this record exists because the
choice was questioned again on 2026-11-29, when the official Go SDK was
proposed as a replacement.

**Requirements addressed**

- Ottr starts and records when the ASR library is missing; only transcription
  reports it.
- A `CGO_ENABLED=0` build compiles and answers "native ASR is not available in
  this build".
- The library is fetched and checked by archive digest, never committed, and is
  looked for only in the app's resources and the configured `bin` directory.

**Evidence**: the Go SDK's Windows module links with
`#cgo LDFLAGS: -lsherpa-onnx-c-api -lonnxruntime` and commits its DLLs inside
the module (`k2-fsa/sherpa-onnx-go-windows` at `a2ca8bb`). Details and what was
not tested are in the research note.

## Decision drivers

- ASR stays optional at start-up and at build time.
- One pinned library, in a place Ottr chooses.
- The API surface Ottr needs is narrow: online and offline recognition,
  diarization, speaker embedding.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| Own cgo shim, library loaded at run time | Start-up and no-cgo builds do not depend on the library; one clear error when it is missing or incompatible | About 525 lines of C and a vendored header to keep in step with upstream | chosen |
| Official Go SDK (`sherpa-onnx-go/v2`) | No shim to maintain; whole API available | Binds the DLLs at link time; no no-cgo stub; DLLs and version come from the Go module | rejected: breaks the three requirements above |
| Spawn the `sherpa-onnx` program | No cgo | A process per job, output scraped from stdout, a fresh recognizer per live chunk | rejected: this is what the shim replaced |

## Decision

Call sherpa-onnx only through `internal/asr/native`. The C shim loads the
library with `LoadLibraryExW` or `dlopen`, resolves its entry points once, and
takes its struct layouts from the vendored upstream header. No package links
against sherpa-onnx at build time, no package above `internal/asr` sees a C
type, and every exported function in `native_cgo.go` has a counterpart in
`native_stub.go`.

## Consequences

**Positive**

- Recording, import and the window work on a machine with no ASR library.
- Upgrading sherpa-onnx is a new header and a new recorded digest, not a Go
  module bump.

**Negative — accepted on purpose**

- Each new sherpa-onnx function Ottr uses needs a table entry, a shim function
  and a stub.
- The vendored header must match the library that is loaded; a mismatch is
  ours to catch.

**Risks and follow-ups**

- Revisit if ASR becomes mandatory and always bundled, or if Ottr needs a much
  wider part of the API.

**Not compliant yet**

- None found.

## Implementation and enforcement

- [`internal/asr/native/sherpa_shim.c`](../../internal/asr/native/sherpa_shim.c) — run-time loading and the function table.
- [`internal/asr/native/native_stub.go`](../../internal/asr/native/native_stub.go) — the no-cgo build.
- [`internal/asr/runtime.go`](../../internal/asr/runtime.go) — where the library is looked for.
- Check: `docs/REVIEW.md` — "sherpa-onnx is not linked at build time and the no-cgo build compiles".
- Mechanical: `CGO_ENABLED=0 go build ./...`; `rg 'sherpa-onnx-go|#cgo LDFLAGS.*sherpa' --glob '*.go' --glob go.mod .` prints nothing.
