---
id: T-165
title: the skill says an in-tree project has one child, but further nested children are allowed
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: low-medium
complexity: low
cost: S
---

# T-165 — the skill says an in-tree project has one child, but further nested children are allowed

## Outcome

After this ships, the brine rules say what pickle already allows: an in-tree project has exactly one
child at `.` and may register further children in nested repositories. `pickle run` and its preview
refuse a project with a nested child and say why, instead of failing with a misleading error or working
in the wrong repository.

## Description

The skill and the rest of pickle disagree, and the skill is the one that is wrong.

**What pickle allows.** T-108 decision 7 sets the rule: the layout is `in-tree` if and only if exactly
one child is registered at `.`. It limits the children at `.`, not the number of children, and
`checkLayoutInvariant` (`internal/doctor/doctor.go`) counts only those. T-108's review ran
`install --in-tree` followed by two nested `project add`s and accepted the result. Tried again on
2026-12-29 in a throwaway install: `project add`, `ticket new`, `board audit` and `doctor` handle a
nested second child with no errors. The manual documents it too (`your-first-project.adoc` step 2,
`concepts/project-structure.adoc`).

**What the skill says.** `skill/resources/tickets-README.md` §0 (text from T-109; T-109 records no
decision to forbid more children):

- The `in-tree` bullet: "there is one child, registered at `path = "."`". An agent that follows the
  skill could refuse a valid setup.
- Two sentences hold only for the child at `.`: that under `in-tree` a branch can fork the board "in
  every child, on every ticket", and that the repository holding `tickets/` "under `in-tree` is every
  child". A nested child's branches contain no `tickets/`. The "Under the `in-tree` layout that
  repository is the child's own" sub-bullet makes the same assumption.

**Wanted.** §0 says that exactly one child is registered at `.`, that further children are nested
repositories of their own, and that the base-branch rule covers the child at `.`.

The other `in-tree` passages were checked for steps that go wrong on a nested child's ticket. Two
phrases in `SKILL.md` need the same correction. The steps in `review-protocol.md`,
`procedure-rework.md` and `TEMPLATE.md` stay correct: the ticket is still read from the base branch of
the repository holding `tickets/`, and the stale-branch and origin-base checks find nothing in a nested
child. The comment on `LayoutInTree` in `internal/config/config.go` says "the sole child".

**`pickle run` with a nested child is broken today** (reproduced on 2026-12-29 with the test harness
of `internal/run`). `Supported` accepts the project, so `--dry-run` announces a next action. The run
itself then does one of these:

- The child's directory is ignored by git, the setup the manual describes. The loop's clone has no such
  directory, so the run stops with `project "demo" path "services/api" does not resolve to a
  directory`. No ticket can be run, not even one for the child at `.`.
- The child is a submodule or gitlink, so the clone has an empty directory. The loop starts sessions for
  the nested child's ticket, and the code is committed on a branch of the overarching repository.
  Tickets for the child at `.` do work in this setup.

An umbrella project whose child is ignored gets the same misleading directory error instead of the one
about the layout.

Soft coupling: the documentation review of 2026-12-29 raised this as its finding 16. The manual needs
no change for the child count.

## Implementation Plan

### 0. Feature branch (mandatory)

```
git checkout main
git checkout -b feat/T-165-nested-in-tree-children
```

Commit locally on this branch. Never push or open a merge request without explicit user approval. This
is a root-path child (`path = "."`), so tidy WIP commits into atomic ones and keep that history on
merge. Before pushing, `git fetch origin main && git diff --name-only origin/main...HEAD | grep
'^tickets/'` must print nothing. Leave the untracked `TECHNICAL_WRITER_REVIEW.md` alone.

### Prerequisite gate (hard)

None.

### Confirmed design decisions (do not deviate without asking)

1. **`pickle run` refuses the whole project when any child is at another path than `.`.** Refusing only
   the nested child's tickets would not help in the documented setup, where the run cannot load
   `pickle.toml` at all, and the preview would still disagree with the run. The cost: tickets for the
   child at `.` no longer run beside a submodule child, and a second child that is a plain tracked
   directory is refused too. Both work today; `doctor` reports the second one as an error.
2. **The check sits in `Supported`, and a missing child directory in the loop's clone gives the same
   error.** `config.Load` fails before `Supported` is reached there. `.` always exists, so a missing
   directory always belongs to a nested child.
3. **Working on nested children is out of scope, and no follow-up ticket is filed.** Nobody has asked
   for it.
4. **The rules define the nested child once, in §0.** `review-protocol.md`, `procedure-rework.md`,
   `TEMPLATE.md` and the generated `AGENTS.md` block stay as they are.

### Tasks

#### Task 1 — `pickle run`

- `internal/config/config.go`: add `var ErrNoDirectory = errors.New("does not resolve to a directory")`
  with a one-line comment, and wrap it with `%w` in the directory check of `Validate`. The message text
  does not change.
- `internal/run/run.go`: add `errNestedChild` with the text `a child at another path than "." is not
  supported: the loop works only in the repository that holds the board`. `Supported` returns it after
  the layout check when a child's path is not `vcs.IsRepoRoot`.
- `internal/run/clone.go`, `prepare`: when `config.Load` fails with `config.ErrNoDirectory`, use
  `errNestedChild` instead. Prefix every load error with `on origin/<base>: `, like the errors after it.

#### Task 2 — tests

- `internal/cli/run_test.go`, `TestRunRefusals`: add "nested child". `run --dry-run` with a second child
  at `services/api` exits 1 with `a child at another path than "." is not supported`.
- `internal/run/loop_test.go`: add `TestNestedChildIsRefused`. The second child's directory exists in the
  checkout and is in `.gitignore`. `p.run(nil)` returns `on origin/main: ` plus `errNestedChild`, and
  `p.unlocked()` holds. (`newProject` accepts `../pickle.toml`, `../.gitignore` and `../services/api/…`
  as file names.)

#### Task 3 — `skill/resources/tickets-README.md` §0

- `in-tree` bullet: "exactly one child is registered at `path = "."`, and it *is* the overarching
  project: a single repository serving both roles. Any further child is a git repository of its own at a
  nested path, as under `umbrella`."
- Next paragraph: "Under `in-tree` every branch of the child at `.` can; a nested child's cannot." Then,
  for the repository that holds `tickets/`: "under `in-tree` that is the child at `.`, so the rule
  governs its `feat/T-NNN-<slug>` branches as a matter of course, and what is said below about a child's
  branches under `umbrella` holds for a nested child".
- "Where commits land": "which under `in-tree` is the child at `.` and under `umbrella` is …".
- "Bookkeeping is committed on the base branch …": "Under the `in-tree` layout that repository is the
  child at `.` — its code and the board share one repository and one branch namespace — so the rule
  governs the `feat/T-NNN-<slug>` branch of every ticket for that child as a matter of course."
- Its merge-style sub-bullet: "A child registered at a nested path is unaffected" (drop "under
  `umbrella`").

Rewrap the changed paragraphs to the width of the text around them.

#### Task 4 — `skill/SKILL.md` and the code comment

- "`--in-tree` registers the sole child at `.`" → "the first child at `.`".
- Commit policy: "that repository is the child's own" → "that repository is the child at `.`".
- `internal/config/config.go`, comment on `LayoutInTree`: exactly one child, the one at `.`, is the same
  repository as the overarching project; further children are nested repositories of their own.
- `internal/cli/cli.go` (install help) and `internal/cli/install.go` (`--in-tree` usage and the comment
  on the layout): the child at ".", not "its sole child".

### Acceptance test

1. `just build`, `just test`, `just lint` and `just docs-check` pass. `internal/run` takes about three
   minutes; the other checks can run beside it.
2. `TestNestedChildIsRefused` fails with `main`'s `internal/run/clone.go`, and the "nested child" case
   fails without the new check in `Supported`.
3. `grep -rnE "there is one child|in every child, on every ticket|is every child|sole child" skill
   internal/config/config.go internal/cli/cli.go internal/cli/install.go` prints nothing. Read §0 once in full: each statement about `in-tree` must
   hold for a nested child too, or name the child at `.`.
4. In a throwaway install, from the repository root after `just build`:

```
D=$(mktemp -d) && cp pickle "$D/pickle-test" && cd "$D" && git init -q
./pickle-test install --in-tree --project demo
printf '\n[unattended]\nsandbox = ["env"]\n' >> pickle.toml
./pickle-test run --dry-run                       # next: nothing to do
git init -q services/api
./pickle-test project add api services/api
./pickle-test run --dry-run                       # exit 1: a child at another path than "." is not supported: …
./pickle-test ticket new x --project api          # still works
./pickle-test board audit                         # 0 error(s)
```

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-run.adoc`, requirements paragraph: "the `in-tree` layout with no child besides
  the one at `.`".
- `docs/user-manual/cli-project.adoc` (layout table and the in-tree paragraph on hooks) and
  `concepts/project-structure.adoc` (twice in "The root child"): the child at `.`, not "the sole child"
  or "the child's own". Where the latter says that adding a second child needs no rework, add that
  `pickle run` does not work with one.
- `CHANGELOG.md`, `[Unreleased]` → `Fixed`, two entries:
  - The brine rules no longer say that an in-tree project has only one child: further children can be
    registered at nested paths (T-165).
  - `pickle run` and its preview refuse a project that has a child at another path than `.`, because the
    loop works only in the repository that holds the board. Before, the preview accepted it, and the run stopped with a
    misleading error or, if the child was a submodule, worked in the wrong repository (T-165).

### Finish (mandatory)

1. Acceptance test green.
2. Summary of what was done and anything deferred.
3. Suggested commits: `fix(run): refuse projects with a nested child (T-165)` with code, tests, manual
   and its changelog entry, and `docs(skill): allow further children in in-tree projects (T-165)` with
   the rules, the code comment and the other entry.
4. Commit locally; do not push. Move the ticket to `4-in-review/`.

## Review

Reviewed 2026-12-29 at 89c9d3e; the inline fixes are folded into the final commits dbbf6f1 and 3d9505b.
**Verdict: done, no blocking findings.**

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | non-blocking | spec-unclear | fixed inline | Two statements in §0 still treated every in-tree child as the one at `.`, so acceptance item 3 was only partly met | `skill/resources/tickets-README.md` §0: "as they would to an in-tree child", and the first bullet's choice between "its own git repo" and "that project" | Name the child at `.`; say that one of the children may be the overarching project |
| F2 | non-blocking | docs-gap | fixed inline | The manual still said that any child's branches can fork the board under in-tree. The branch corrects this claim elsewhere and missed this place | `docs/user-manual/cli-project.adoc`, "Why the choice matters": "Under the in-tree layout, they can" | "the branches of the child at `.` can" |
| F3 | non-blocking | docs-gap | fixed inline | The help text for `run` lists its requirements without the new one | `internal/cli/cli.go`, `run` | Add "with no child besides the one at "."" |
| F4 | non-blocking | docs-gap | fixed inline | The changelog did not say that a setup that works today stops working (T-165 decision 1) | `CHANGELOG.md`, second T-165 entry | Add the sentence |

Dispositions: 4 fixed inline (F1 to F4), 0 noted, 0 folded, 0 new tickets.
cost: estimated S, actual S

- [x] Reviewer independence (step 0): delegated to a fresh sub-agent with the fixed prompt, because this session wrote the branch. All four findings confirmed against the files; none discarded
- [x] In-tree stale-branch check (step 0a): rebased onto `main` after the move to review; `pickle doctor` then 0 errors, 0 warnings
- [x] Implementation audit (step 2): tasks 1 to 4 done, decisions 1 to 4 honoured. Build, all tests, lint and docs check pass, again after the inline fixes. Both tests fail without their half of the fix. The throwaway install behaves as written
- [x] Correctness hunt (step 3): host code-review tool at level low, run by the top-level session, 0 findings. Angle 7 run separately by the delegated reviewer, 0 findings
- [x] Consistency audit (step 4): F1 to F3
- [x] Documentation audit (step 4a): F2 to F4; docs build passes
- [x] Docs-readability pass (step 4b): skipped, the changed prose is a few sentences
- [x] Findings recorded with severity, class and disposition (step 5)
- [x] Ticket moved to `6-done/` (step 6)
- [x] Governing documents (step 7): `DESIGN.md`, `AGENTS.md` and `tickets/NOTES.md` say nothing this branch made false
- [x] Impact sweep (step 8): T-156, T-159, T-160 and T-161 mention `pickle run` or the layout; none assumes a child count or a run with nested children
- [ ] Commit message and merge-request approval (step 9): presented to the user, publishing waits for approval

## History

- 2026-12-29 — created (TO DO). source: chat: a documentation review found the manual and the skill disagreeing on extra in-tree children; the user asked which is right, and the code, T-108 decision 7 and a throwaway install all say the skill sentence is wrong
- 2026-12-29 — TO DO → READY: plan complete
- 2026-12-29 — plan amended inline: applicability check, no blocking findings; G1, G2 and G4 (manual pages and install help with the same one-child wording) and G3 (error text untrue for a plain directory) fixed inline, G5 (umbrella run reports the child, not the layout) noted
- 2026-12-29 — READY → IN DEVELOPMENT: picked up
- 2026-12-29 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-29 — IN REVIEW → DONE: no blocking findings; 4 fixed inline (F1 to F4)
- 2026-12-29 — merged to main (5a7318c, https://github.com/codcod/pickle/commit/5a7318c)
