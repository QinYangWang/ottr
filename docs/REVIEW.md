# Review checks

What a review runs, one row each. Every row cites its source — an ADR, a
commit, or a lint rule. A row with no source is an opinion and is deleted.

Run this list with the `review` skill: code-review mode checks a diff against it,
period mode finds rules that are missing.

Sources: `← ADR-NNNN` is a file in [`adr/`](adr/README.md); a commit SHA is the
incident that taught the rule (`git show <sha>`); `verify.sh` is a section of
`scripts/verify.sh`; `← CS` is an owner rule carried over from
`code-standards.md` on 2026-11-29 (its last full text is at `7cf9845`).

<!-- last period review: through 25801e5 (2026-11-10) -->

## Decisions and incidents

| Check | Run or judge by | Source |
| --- | --- | --- |
| sherpa-onnx is not linked at build time and the no-cgo build compiles | `CGO_ENABLED=0 go build ./...`; `rg 'sherpa-onnx-go\|#cgo LDFLAGS.*sherpa' --glob '*.go' --glob go.mod .` prints nothing; every export in `native_cgo.go` has a stub | `← ADR-0003` |
| No code runs or links FFmpeg or any other media program | `rg -n 'os/exec\|exec\.Command' --glob '*.go' --glob '!internal/asr/worker_client.go' .` prints nothing (`worker_client.go` only self-reexecs `os.Executable()` per `ADR-0003`) | `← ADR-0002`, `ADR-0003` |
| A symbol shared code reads exists under every build tag | `GOOS=linux CGO_ENABLED=0 go build ./...` and `GOOS=darwin CGO_ENABLED=0 go build ./...` | `← 6c950d9` |
| A recording cut short keeps its complete fragments | `go test ./internal/media -run TestMP4CutShortKeepsCompleteFragments` | `← 900956f` |
| Hardware H.264 MFT falls back cleanly to software MFT when no GPU encoder exists | `CGO_ENABLED=1 go test ./internal/media/...` on Windows CI (no GPU) and real Windows GPU | `← ADR-0004` |
| View state is a field on `App`, not a local in a page function | Read the diff of any page function for a local that must survive a frame | `← ac9c105` |
| A control a frame draws does something, or is disabled with a tooltip saying why | Click every new control in the running window, including in its empty state | `← 2b42ad4` |
| A custom child inside a rounded, bordered root is clipped | `OTTR_PREVIEW` render of the hovered state | `← 25801e5` |

## Mechanical

| Check | Run or judge by | Source |
| --- | --- | --- |
| Commit headers: `<type>(<scope>): <subject>` or an imperative sentence, at most 72 characters, no trailing period | `bash scripts/verify.sh` | `verify.sh`: commit convention |
| Go files are `gofmt` output (compared with `\r` stripped; the checkout is CRLF) | `bash scripts/verify.sh` | `verify.sh`: format |
| `go vet ./...` is clean | `go vet ./...` | `verify.sh`: vet |
| The full suite passes with cgo | `CGO_ENABLED=1 go test ./...` | `verify.sh`: full suite |

## Reviewer's steps

| Check | Run or judge by | Source |
| --- | --- | --- |
| The diff is on the runtime path the change claims to alter | Trace the path from the entry point | `← CS` review checklist |
| Siblings are covered: every other caller, provider, platform file, breakpoint and locale that reads the changed thing | `rg` the changed symbol | `← CS` review checklist |
| The named regression test fails on the parent commit | Run it there | `← CS` review checklist |
| A deliberate break (inverted condition, dropped write, wrong unit) turns a test red | Make the mutation, run the tests, undo it | `← CS` review checklist |
| The gates ran at the pushed head, or the check not run is named | `bash scripts/verify.sh` | `← CS` review checklist |
| The review says what was not run, and why | The review comment | `← CS` review checklist |
| The change carries the evidence its kind can produce | The evidence table in [`CONTRIBUTING.md`](CONTRIBUTING.md) | `← CS` evidence matrix |
| The diff is scoped: no unrelated refactor, reformat or dependency churn | Read the diff | `← CS` acceptance |
| The reviewed head is the merged head; a force-push restarts the review | Compare the SHAs | `← CS` commits and merges |

## Go

| Check | Run or judge by | Source |
| --- | --- | --- |
| No generated code without its generator in the repo | Read the diff | `← CS` Go |
| A new dependency has a reason in the PR; none is added for a few lines | `git diff go.mod` | `← CS` Go |
| Errors are returned and wrapped with `%w`; messages are lowercase with no trailing punctuation; no `panic` in service or UI code; a user sees an error through `App.setError` | Read the diff | `← CS` Go |
| `internal/native` opens no SQL and touches no capture or media API; services do not import `internal/native` | `rg '"ottr/internal/native"' internal --glob '!internal/native/**'` prints nothing; read new imports in `internal/native` | `← CS` Go |
| Packages talk through small interfaces and plain structs, not another package's unexported state | Read the diff | `← CS` Go |
| Services return values; the view changes only on its own frame through `App.update`; a goroutine doing I/O takes a `context`; shared state has a mutex or one owner | Read the diff | `← CS` Go |
| Platform code is split by build tag; cgo stays in `internal/asr/native`, `internal/capture` and `internal/media`; C keeps no Go pointer | `rg -l 'import "C"' internal cmd` | `← CS` Go |
| SQL is parameterised, never formatted with values; timestamps are UTC RFC 3339 strings | Read the diff | `← CS` Go |
| Migrations are new files; applied files are untouched | `git diff --stat <base> -- migrations/` shows only added files | `← CS` Go |
| Comments say why, in a line or two; no commented-out code, change logs or banners | Read the diff | `← CS` Go |
| Exported identifiers have a doc comment starting with the name | Read the diff | `← CS` Go |
| No ad-hoc prints on shipped paths | `rg 'fmt\.Print\|println\(' internal cmd/studio` on the diff | `← CS` Go |

## Window (`internal/native`)

| Check | Run or judge by | Source |
| --- | --- | --- |
| No webview, HTML or JavaScript enters the shipped app | Read the diff and `go.mod` | `← CS` acceptance |
| Colours, radii and shadows come from `ui.Theme` or the theme helpers; no raw hex in a page | `rg '#[0-9a-fA-F]{6}' internal/native --glob '!internal/native/kit/**' --glob '!*_test.go'` on the diff | `← CS` UI |
| Spacing is `t.Space(n)`; an existing `kit/` control is reused before a new one is written | Read the diff | `← CS` UI |
| Long-running work goes through `jobs` and `a.update` | Read the diff | `← CS` UI |
| Every user-facing string goes through `a.tr` / `a.trf` with an `i18n.go` entry in English and Chinese, in the same commit; model and provider names stay English | `rg` each new string in `internal/native/i18n.go` | `← CS` UI |
| Icons come from `icons.go` (Vadivam, 18 px default, `currentColor`); no one-off SVG path in a page | Read the diff | `← CS` UI |
| A control that can fail shows loading, empty and error states | Open the screen in each state | `← CS` UI |
| Icon-only buttons have a label and a tooltip; hit areas are at least 32 px | Read the diff; `OTTR_PREVIEW` render | `← CS` UI |
| A screen change is rendered before and after at 1280×800, 900×620 and 420×800, and `docs/design/README.md` still describes what the window draws | `OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<cjk font> go test ./internal/native -run TestPreview` | `← CS` design |
| No invented identities or real-looking fake data: speakers are `Speaker N` | Read the diff and the renders | `← CS` design |

## Tests

| Check | Run or judge by | Source |
| --- | --- | --- |
| Tests assert behaviour: table tests for parsing, a real temp database for services, `ui.NewTester` for the window | Read the tests | `← CS` tests |
| A test that needs a model, a device, the network or a display calls `t.Skip`; only the client side of an HTTP call may be faked | Read the tests | `← CS` tests |
| A test uses a temp database and a temp recording directory, never `%APPDATA%\Ottr` | `rg -i 'appdata' --glob '*_test.go' .` | `← CS` tests; `AGENTS.md` safety |
| A bug fix has a regression test that fails before the fix | Run it on the parent commit | `← CS` tests |
| New branches, loops, parsers and state machines have a test, and the PR names it | Read the PR body | `← CS` acceptance |
| No secret, token, API key or personal path in code, tests or fixtures | Read the diff | `← CS` acceptance |
| Docs change with paths, commands, schema or behaviour | Read the diff against the module's doc | `← CS` acceptance |
