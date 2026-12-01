# Working in Ottr

## Before the first edit

1. Find the module's docs from the table in [`../AGENTS.md`](../AGENTS.md);
   prerequisites and run commands are in [`development.md`](development.md).
2. Reproduce the reported case on the surface the user has, or write the
   failing test.
3. Say in one message what changes, and what will show it worked.
4. Larger work — a capture backend, a schema change, a new provider, a
   restructured screen — is agreed in an issue first.

## Which branch

There is one line. Every change is a short-lived branch off it, and the owner
merges.

| Change | Branch | Base |
| --- | --- | --- |
| Fix | `fix/<slug>` | default branch |
| Feature | `feat/<slug>` | default branch |
| Refactor | `refactor/<slug>` | default branch |
| Docs, chore, tests | `<type>/<slug>` | default branch |
| Breaking | owner decides | default branch |

One branch, one kind. A fix adds no new surface, no reformat, no rename.

**Known mismatch.** The default branch of this checkout and of `origin` is
`master`. `.github/workflows/build.yml` runs on pushes to `main`,
`scripts/verify.sh` takes its commit range from `origin/main`, and the pull
request template names `main`. Until the owner renames the branch or changes
those three, CI runs on pull requests only and `verify.sh` lints the last
commit unless `RANGE=origin/master..HEAD` is set.

## Develop

1. Failing test or reproduction.
2. Read the ADRs your module's row names, or run `scripts/adr find <path>`
   (`node scripts/adr find <path>` from PowerShell). A decision that is not
   about files will not show up — ask if you are unsure.
3. Smallest complete change; fix the sibling cases the same pattern reaches:
   other callers, the other platform files, other providers, both locales.
4. Run the module's tests, then the whole suite, then the real thing:

   ```sh
   go vet ./...
   CGO_ENABLED=1 go test ./...
   bash scripts/verify.sh            # the same gates plus the commit-header lint
   CGO_ENABLED=1 go run ./cmd/studio
   ```

5. Update the module's doc in the same change when a contract, command, path
   or the schema changes.
6. If the change alters where an ADR applies, update its `Applies to` globs and
   the module doc's `Governed by:` line in the same change.

A visible change in `internal/native` is rendered before and after with
`OTTR_PREVIEW=<dir> OTTR_PREVIEW_CJK=<cjk font> go test ./internal/native -run TestPreview`
at 1280×800, 900×620 and 420×800, and keeps
[`design/README.md`](design/README.md) true. Chinese is a first-class locale:
both strings go in the same commit.

## Commit

`<type>(<scope>): <subject>` with a type from
`feat fix perf docs refactor test build ci chore`, or an imperative sentence;
at most 72 characters, no trailing period. `scripts/verify.sh` checks it.

- One goal per commit. A behaviour change never hides under `chore` or a
  reformat.
- The body says why, names the measurement or the failing case, and keeps
  `Refs #N`.
- Generated artifacts stay out of the tree: `.preview/`, `dist/`, `bin/`,
  built executables and model folders.

The body carries the evidence block:

```
Ran at <pushed sha>:
- Red check: <test> failed before with <output>; passes after.
- Break check: <mutation> made <test> red.
- Full suite: go test ./... locally -> <summary>, or the CI run at <sha>.
- Real use: <what was opened, recorded, transcribed>.
- Not run: <check> (<why>).
Docs: <owning doc updated>.
```

A change carries the evidence its kind can produce. "Tests pass" is not
evidence.

| Change | Evidence a reviewer accepts |
| --- | --- |
| Logic in a service | A test that fails on the parent commit and passes here, named in the body |
| Layout in `internal/native` | `OTTR_PREVIEW` PNGs before and after at 1280×800, 900×620, 420×800 |
| Capture, ASR, playback | The real media or device on Windows, with the command and its output |
| Translation or summary | One real request's request/response pair, credentials redacted |
| Performance or quality claim | The measured before and after |
| Tool or model pins | The upstream version, its archive, and the SHA-256 Ottr checks |
| Schema | The new migration file and the test that reads rows written before it |
| Docs only | The links that had to change, and the command output they quote |

## Pull request

- Title is the commit subject; one kind per PR.
- The template (`.github/pull_request_template.md`) asks for the change kind,
  the goal, the semantic change, the cost, the evidence block and the rollback.
- Link the issue, and the postmortem if one exists.
- The owner merges the reviewed head; a force-push restarts the review.

## Reporting a bug

Include the Windows build, whether the ASR library and a model were found
(Settings shows both), the exact steps, and the error text the window showed.

## When to call a skill

- `review` before merging, and once a week or per release in period mode. It
  runs [`REVIEW.md`](REVIEW.md).
- `adr` when a choice changes how the code is written and has an owner. The
  owner asks for it; an agent offers and does not write one unasked.
- `postmortem` when something had to be fixed twice, was reverted or
  hot-fixed. It creates `docs/POSTMORTEMS.md` with the first entry; there is
  none yet.

A plan that is not yet a decision is a note in [`research.md`](research.md).

## Safety

- Kill only a PID you captured at spawn, and stop what you started; leave the
  user's running Ottr alone. Never kill by matching a name.
- Never write to, clean, or start anything against `%APPDATA%\Ottr\`. Copy what
  you need into a temp directory, one way.
- A test uses a temp database and a temp recording directory.
- Do not print or commit tokens, API keys or personal paths.

## Stop and ask

Before: reversing a decision in [`adr/`](adr/README.md) or a row in
[`REVIEW.md`](REVIEW.md); changing CI, the release path, permissions or
secrets; changing the branch table or the commit lint; accepting a new model
family or a new API dependency; touching `migrations/` files already applied,
`resources/<platform>/`, `.github/workflows/` or the model pins in
`models.md`; deleting or moving a document; an irreversible migration or
deletion; spending money, contacting users or making a public claim.
