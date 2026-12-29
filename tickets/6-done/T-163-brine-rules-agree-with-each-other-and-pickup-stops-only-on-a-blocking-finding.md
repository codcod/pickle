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

Reviewed 2026-12-29 at 4d83a50. **Verdict: rework, one blocking finding (F1).**

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | docs-gap | — | The manual does not cover the new pickup behaviour, and one sentence still describes the old one | `docs/user-manual/concepts/lifecycle.adoc:211-212`: "the agent stops for you: at open decisions, at the pickup gate, and before publishing". The *Applicability* bullet at `:74-76` does not say when the agent waits either. `git grep` over `docs/` finds no other page that does. `CHANGELOG.md` announces the change, but review protocol step 4a.1 requires the docs to cover a changed workflow | In `lifecycle.adoc`, say at `:212` that regular brine stops at pickup only on a blocking finding, and at `:74-76` that other findings are reported and work carries on |
| F2 | non-blocking | stale-xref | fixed inline | The review checklist still asked for "docs build clean", which step 4a item 3 no longer requires for an error that was already there | `skill/resources/review-protocol.md:534` against `:296-297`; found by the host code-review tool, confirmed by reading both | done in 44483f6 |
| F3 | non-blocking | spec-unclear | noted | "After the ticket passed the READY gate" read literally also covers re-refining a ticket sent back to `1-to-do/`, where `pickle run` does not ask for the line | `skill/resources/tickets-README.md:186-192`; `internal/run/check.go:193` exempts `Refine`. The old wording ("left `2-ready/`") had the same reach, and an extra line does no harm | exempt refinement if the sentence is touched again |

Dispositions: 1 fixed inline (F2), 1 noted (F3), 0 folded, 0 new tickets. F1 is blocking and takes none.
cost: estimated S, actual S

- [x] Reviewer independence (step 0): independent. This session had no hand in the branch and ran its own audits; no delegated findings
- [x] In-tree stale-branch check (step 0a): `pickle doctor` in the branch's worktree, 0 errors, 0 warnings
- [x] Implementation audit: tasks 1 and 2 done in the files they name, decisions 1 to 4 honoured. `just build`, `just test`, `just lint` pass and the grep prints nothing. `just docs-check` fails on this machine with plain settings (Bundler cannot find `racc-1.8.1`) and passes with Homebrew's gem directory on `GEM_PATH`, so the cause is the environment, not the branch
- [x] Correctness hunt (step 3): host code-review tool at level low, run by the top-level session, 1 finding, 0 discarded (F2). Angle 7 run separately over the diff: prose only, nothing found. No `correctness` rows
- [x] Consistency audit (step 4): searched the tracked tree for each changed rule. F1, F2, F3
- [x] Documentation audit (step 4a): coverage fails (F1), whole-tree sweep done, docs build as above
- [x] Docs-readability pass (step 4b): skipped. `opencode` is not installed, and this session starts sub-agents only when the user asks
- [x] Findings recorded with severity, class and disposition (step 5)
- [x] Ticket moved to `5-rework/` (step 6)
- [x] Governing documents (step 7): `DESIGN.md` and `tickets/NOTES.md` say nothing this branch made false
- [x] Impact sweep (step 8): no ticket in `1-to-do/` relies on the changed rules; `2-ready/` is empty
- [ ] Commit message and merge-request approval (step 9): waits for a clean re-review

### Rework fix record — round 1 (commit 988e66b)

- F1: `docs/user-manual/concepts/lifecycle.adoc` now says, in the *Applicability* bullet, that regular
  brine waits only when the check finds something blocking and otherwise reports the findings and
  starts. The *Regular and unattended brine* introduction says the agent stops at pickup when a check
  fails or finds something blocking.
- Acceptance test re-run: build, test, lint and the grep pass; `just docs-check` passes with
  Homebrew's gem directory on `GEM_PATH`.
- F2 was fixed inline during the review, in 44483f6, before this round.

### Scoped re-review — round 1 (2026-12-29)

**Verdict: clean, no blocking findings.** F1 is resolved: both passages in `lifecycle.adoc` match the
four cases of `skill/SKILL.md`, implement step 3.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F4 | non-blocking | docs-gap | fixed inline | The changelog said the agent waits at pickup only for a blocking applicability finding, but an unmet dependency or a full WIP slot stops it too | `CHANGELOG.md`, `[Unreleased]` / Changed, against `skill/SKILL.md` implement step 2 | done: the entry is limited to the applicability check, in 27abb64 |
| F5 | non-blocking | spec-unclear | noted | The four pickup cases name no route for a blocking finding that neither invalidates the plan nor makes the feature pointless | `skill/SKILL.md`, implement step 3, cases 1 to 4 | none needed now: the manual says the agent waits on anything blocking |

Dispositions over both rounds: 2 fixed inline (F2, F4), 2 noted (F3, F5), 0 folded, 0 new tickets. F1 was blocking and is fixed.
cost: estimated S, actual S

- [x] Reviewer independence: delegated to a fresh sub-agent with the fixed prompt, because this session wrote the fix. Both of its observations were checked by hand and kept (F4, F5); none discarded
- [x] Fix diff read for new defects; angle hunt, one pass over 988e66b, all eight angles, by the delegated reviewer. No `correctness` rows
- [x] `pickle doctor` clean; build, test, lint, docs-check and the acceptance grep pass on the tidied branch
- [x] Docs-readability pass: skipped, `opencode` is not installed
- [x] Branch tidied into three commits: c207afd (holds 44483f6), 27abb64 (holds 988e66b and the F4 fix) and d8a5a58. The tree is identical to the one before the tidy, kept at `backup/T-163-before-tidy`
- [x] After a fetch, `origin/main...HEAD` carries no `tickets/` path
- [x] Commits and merge-request attributes presented for approval

## History

- 2026-12-29 — created (TO DO). source: audit: prompt audit of the agent configuration that loads in this repository
- 2026-12-29 — TO DO → READY: plan complete
- 2026-12-29 — READY → IN DEVELOPMENT: picked up, branch feat/T-163-brine-rules-agree
- 2026-12-29 — IN DEVELOPMENT → IN REVIEW: acceptance green (docs-check with Homebrew's racc on GEM_PATH), branch at 4d83a50, not pushed
- 2026-12-29 — pickup note: the applicability gate was checked by the implementing session, not by a fresh sub-agent; no findings, the plan was written minutes earlier
- 2026-12-29 — IN REVIEW → REWORK: F1: manual still says regular brine stops at every pickup
- 2026-12-29 — REWORK → IN REVIEW: findings fixed
- 2026-12-29 — IN REVIEW → DONE: re-review clean at d8a5a58; 2 fixed inline, 2 noted, no new tickets
- 2026-12-29 — merged to main (c0e0ba0, https://github.com/codcod/pickle/commit/c0e0ba0)
