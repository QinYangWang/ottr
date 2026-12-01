<!-- FILL: this is the blank template. `scripts/adr new "<title>"` copies it to
ADR-NNNN-slug.md and fills the number, title and date. Replace every remaining
<…>, delete sections that do not apply, and delete this block. One page; one
decision — if the title needs "and", it is two ADRs. -->
# ADR-<NNNN>: <the decision, as a sentence>

**Summary.** In the context of <the use case>, facing <the concern>, we decided
for <option> — and against <the alternatives> — to achieve <the quality>,
accepting <the downside>.

- **Status**: proposed
- **Date**: <YYYY-MM-DD>
- **Deciders**: <who decided, by role or name>
- **Owner**: <who keeps this current>
- **Applies to**: `<glob>`, `<glob>`
- **Supersedes**: <ADR-XXXX, or delete this line>
- **Related**: <issue, PR, requirement>

## Context

<The forces: what the system must do, what it must not, what broke, what changed.
Two to five sentences.>

**Requirements addressed** — the architecturally significant ones, measurable:

- <NFR-1>: <latency, availability, cost ceiling, compliance rule>.
- <NFR-2>: <…>.

**Evidence**: <the benchmark, incident, ticket or measurement this rests on>.

## Decision drivers

- <the quality attribute or constraint that decided this: operability, latency,
  security, cost, migration effort>.
- <…>

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| <A> | <…> | <…> | chosen |
| <B> | <…> | <…> | rejected: <why> |

## Decision

<What is now true, imperative, one paragraph. A reader should be able to repeat it
without reading the rest.>

## Consequences

**Positive**

- <…>

**Negative — accepted on purpose**

- <…>

**Risks and follow-ups**

- <…>

**Not compliant yet**

- <Paths or features that still violate this, with an owner or a linked issue. An
  ADR does not fix old code by existing.>

## Implementation and enforcement

- [`<path>`](<relative link>) — <what enforces it here>.
- Check: `docs/REVIEW.md` — <the row this ADR added>.
- Mechanical: <lint rule, type or test — or "none: a judgment call">.
