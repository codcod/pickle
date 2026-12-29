---
id: T-163
title: Brine rules agree with each other and pickup stops only on a blocking finding
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: medium
complexity: low
cost: S
---

# T-163 — Brine rules agree with each other and pickup stops only on a blocking finding

## Outcome

After this ships, the brine skill gives one answer where it used to give two, on ticket ids, plan
amendments, docs build errors and what counts as blocking. An agent that picks up a ticket waits
for you only when the applicability check finds something blocking.

## Description

An audit of the prompt files that load in this repository (2026-12-29) found four places where the
skill contradicts itself, one approval that is asked for on every pickup, and one over-broad rule
in this repository's own `AGENTS.md`.

1. **Ticket ids.** The introduction and §0 of the rules describe one global id namespace. §3 and
   the code count ids per `ticket_prefix` (T-058).
2. **Plan amendments.** The `plan amended inline:` line is mandatory "after the ticket left
   `2-ready/`", but the applicability gate amends the plan while the ticket is still there.
   `internal/run/check.go` already requires the line for any plan change outside refinement.
3. **Docs build errors.** Review protocol step 4a says to fix any source error inline. Rules §5 says
   a pre-existing error is folded or noted.
4. **Blocking.** Review protocol steps 4a and 5 count missing docs coverage as blocking. Rules §5,
   which the protocol calls the single source of truth for severity, does not list it.
5. **Pickup approval.** Implement step 3 asks for approval of the routing even when there are no
   findings, or only non-blocking ones that take their default disposition.
6. **`AGENTS.md`, this repository only.** "Skip graphify only if…" sends plain text searches
   through the graph, against the graphify skill's own advice.

Prose only, no Go change.

**Not in scope:** whether the pickup audit still needs a fresh sub-agent on `low` complexity
tickets, and the re-check rules in the review protocol. Those are deliberate gates (T-022, T-112,
T-124), and no measurement exists yet to justify changing them.

## Implementation Plan

### 0. Feature branch (mandatory)

```
git worktree add -b feat/T-163-brine-rules-agree ../pickle-prompt-audit main
```

Work on this branch, committing locally. Never push or open a merge request without explicit user
approval. This is a root-path child (`path = "."`), so tidy WIP commits into atomic ones and keep
that history on merge. Before pushing, `git fetch origin main && git diff --name-only
origin/main...HEAD | grep '^tickets/'` must print nothing.

### Prerequisite gate (hard)

None. T-162 also changed `docs/user-manual/concepts/lifecycle.adoc`, in another section, and is
merged.

### Confirmed design decisions (do not deviate without asking)

1. **The newer rule wins each contradiction.** Per-prefix ids (rules §3), dispositions for
   pre-existing errors (rules §5) and docs coverage as blocking (review protocol) stay. The older
   sentence changes to match.
2. **The amendment rule is tied to the READY gate, not to the directory.** The line is mandatory for
   any plan edit after the ticket passed the gate, which covers pickup.
3. **Pickup waits only on a blocking finding.** Re-refining (case 2) and dropping (case 3) still
   stop for the user. No findings (case 1) and only non-blocking ones (case 4) proceed, and the
   agent reports how each finding was routed.
4. **`AGENTS.md` changes by hand, outside the marker block.** `MarkerBlock()` is not affected.

### Tasks

#### Task 1 — the skill
- `skill/resources/tickets-README.md`: introduction and §0 (ids), §1 (amendment line), §5 (blocking).
- `skill/SKILL.md`: implement step 3 (approval, amendment line).
- `skill/resources/TEMPLATE.md`: the History comment (amendment line).
- `skill/resources/review-protocol.md`: step 4a item 3 (docs build).
- `skill/resources/unattended.md`: the row for the applicability gate no longer says "approval of".

#### Task 2 — this repository
- `AGENTS.md`: the graphify skip rule names `rg` for literal strings, config values and comments.

### Acceptance test

- `just build`, `just test` and `just lint` pass. `payload_lint_test.go` runs in `just test`.
- `just docs-check` passes.
- This prints nothing:

```
grep -rnE 'ticket-id namespace|One global id namespace|after the ticket left|leaving `2-ready|ticket leaves `2-ready|get approval on the routing|approval of the applicability|fix any source errors' skill docs
```

### Docs update (mandatory when user-facing)

- `docs/user-manual/concepts/project-structure.adoc` (ids), `tickets.adoc` (amendment line) and
  `lifecycle.adoc` (blocking).
- `CHANGELOG.md`, under `[Unreleased]`: a `Changed` entry for the pickup and a `Fixed` entry for the
  contradictions.

### Finish (mandatory)

1. Acceptance test green.
2. Summary of what was done and anything deferred.
3. Suggested commits: `docs(skill): resolve contradictions between the brine rules (T-163)`,
   `feat(skill): wait at pickup only on a blocking finding (T-163)` and
   `docs(agents): use rg for literal searches (T-163)`.
4. Commit locally; do not push. Move the ticket to `4-in-review/`.

## Review

## History

- 2026-12-29 — created (TO DO). source: audit: prompt audit of the agent configuration that loads in this repository
- 2026-12-29 — TO DO → READY: plan complete
- 2026-12-29 — READY → IN DEVELOPMENT: picked up, branch feat/T-163-brine-rules-agree
- 2026-12-29 — IN DEVELOPMENT → IN REVIEW: acceptance green (docs-check with Homebrew's racc on GEM_PATH), branch at 4d83a50, not pushed
- 2026-12-29 — pickup note: the applicability gate was checked by the implementing session, not by a fresh sub-agent; no findings, the plan was written minutes earlier
