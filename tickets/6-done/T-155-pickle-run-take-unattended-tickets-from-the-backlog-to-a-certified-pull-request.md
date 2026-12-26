---
id: T-155
title: pickle run --dry-run: show the next unattended action and why the other tickets wait
project: pickle
depends-on: [T-153, T-154]
spawned-by: []
impact: medium
complexity: medium
cost: M
---

# T-155 — pickle run --dry-run: show the next unattended action and why the other tickets wait

## Outcome

After this ships, `pickle run --dry-run` tells you which unattended ticket the loop would work on next and
what it would do, and lists the tickets that wait for an answer, a dependency or a WIP slot. It starts no
session and writes nothing. A ticket you started as regular also stays regular when it returns to `2-ready/`.

## Description

First of three parts of build step 3 of unattended brine (`tickets/design/2026-12-22-unattended-brine.md`): the
selection, without anything that acts on it. T-157 adds the sessions, and T-158 the pull requests and the
certificate. The original ticket held all three; it was split at refinement (2026-12-26) because each part can
be built, reviewed and used alone.

### Scope

- **Selection.** The rows of the design's table that the board alone decides: 6 to 11. Rows 1 to 5 need a pull
  request or a certificate, which nothing creates before T-158.
- **One pickup gate.** The dependency check and the WIP check in `internal/move/move.go` are shared with the
  loop, so that the two cannot disagree.
- **Dependency cycles** become a `board audit` error. The audit reports only a ticket that depends on itself
  today; two tickets that depend on each other pass it and can never be picked up.
- **Configuration.** An `[unattended]` section with `merge`, for which `"human"` is the only accepted value.
- **F5 from the T-153 review.** Pickup writes the process into every ticket.

Not here: `sandbox` and the limit flags (T-157), the `protected` paths (T-156), and any session, push or write.

### Found at refinement (2026-12-26)

- **The `protected` list has no effect while a human merges every pull request.** It moved to T-156.
- **Writing the field at every pickup is safe on this corpus.** Tried in a scratch clone: `SetField` accepts all
  156 tickets, and the only test that fails is `TestPickupWritesProcess`, which asserts the old behaviour.
- **Nothing writes `run:` History lines yet,** so the limits counted from them come with their writer, T-157.

## Implementation Plan

### Feature branch (mandatory)

```
cd /Users/nka/Projects/codcod/pickle
git checkout main
git checkout -b feat/T-155-run-dry-run
```

Commit locally as you go. Do not push or open a pull request without the user's approval. Ticket and board
commits go on `main`, never on this branch.

### Prerequisite gate (hard)

- T-153 and T-154 are in `6-done/` with a merge line. True on 2026-12-26.
- `git status --short` prints nothing.

### Confirmed design decisions (do not deviate without asking)

1. **The loop runs on the user's own machine in version 1.** Decided by the user on 2026-12-26 over GitHub
   Actions. It shapes T-157 and T-158; here it means that `pickle run` is an ordinary local command.
2. **Pickup always writes the ticket's effective process, `regular` included, when the field is missing.**
   Decided by the user on 2026-12-26 over reading it from `## History`. This replaces T-153 decision 3, which
   wrote the field only for `unattended`. Tickets picked up before this change are not covered.
3. **`pickle run` without `--dry-run` is refused with exit code 2 and starts nothing.** The message says that
   only the preview exists. T-157 gives the bare command its meaning.
4. **`pickle run` is refused with exit code 1 when `pickle.toml` has no `[unattended]` section, when the layout
   is not `in-tree`, or when `board audit` reports an error.** The preview has the refusals the loop will have,
   so a project that passes it is set up correctly. An audit warning does not stop it.
5. **`merge` is the only key of `[unattended]`, and an empty section means `merge = "human"`.** `"auto"` is
   rejected when the file is loaded, with a message that it is not available yet, and any other value as
   unknown. `sandbox` is added by the ticket that reads it: a key without a reader would be a promise in the
   stable surface that nothing keeps.
6. **The next action comes from the first table row that has a ticket, and inside a row from `board.Sort`.** No
   new score, so T-063's rejection stands.
7. **Refining and implementing need every WIP slot of the child free; rework needs the review slot.** A slot
   is free when the state is below its limit, not only when it is empty. Regular tickets
   count, as in the design. The check is the one `ticket move` uses.
8. **Only unattended tickets that are not held and whose child does not set `rick = true` are candidates.** The
   process is `ticket.Process`, never the raw field.
9. **A dependency cycle is an audit error, and only tickets outside `6-done/` and `7-dropped/` are examined.** A
   ticket in a live cycle can never be picked up, so a warning would understate it, and the session checks in
   T-157 rely on "`board audit` reports no errors". The cost: in a project that already has such a cycle,
   `board audit` and the self-check of `ticket move` fail until it is broken.
10. **The command reads the ticket tree of the current checkout and does not fetch.** The loop's own clone and
    its fetching belong to T-157.

### Tasks

#### Task 1 — Pickup writes the process

- `internal/move/move.go`: drop the `ProcessUnattended` condition at pickup and write
  `t.Process(def, cfg.ProcessName())` whenever `t.Front["process"]` is empty. Update the comment.
- `internal/move/move_test.go`, `TestPickupWritesProcess`: the first two rows now want `process: regular`. Add
  the F5 case: pick up with the default `regular`, hold (back to `2-ready/`), set the default to `unattended`,
  answer, pick up again; the ticket still says `regular`.

#### Task 2 — One gate for `ticket move` and the loop

- `internal/move/move.go`: move the body of the `depends-on` loop into
  `UnmetDependency(def, t, byID) error`, which returns the first unmet dependency or nil, without the
  `cannot pick up <id>: ` prefix. `move` adds the prefix, so its messages do not change by a byte. Export
  `checkWIP` as `CheckWIP`, with the same signature.
- The existing tests of both refusals must pass unchanged.

#### Task 3 — Cycles in the audit

- `internal/audit/audit.go`: after the per-ticket checks, walk `depends-on` over the non-terminal tickets and
  report each cycle once, for example `dependency cycle: T-001 → T-002 → T-001`. Skip a self-dependency, which
  has its own error, and targets that do not exist.
- `internal/audit/audit_test.go`: two tickets, three tickets, two separate cycles, a diamond without a cycle,
  and a cycle through a done ticket, which is not reported.

#### Task 4 — The `[unattended]` section

- `internal/config/config.go`: `Unattended *Unattended` with the tag `unattended,omitempty`, nil when the
  section is absent; the struct has `Merge string`. `applyDefaults` fills `"human"`, `Validate` applies
  decision 5, and `Render` writes the section when it is not nil, so that `pickle project add` keeps it.
- `internal/config/config_test.go`: absent, empty, `"human"`, `"auto"`, unknown, and a `Render` round trip.

#### Task 5 — Selection

- New package `internal/run`: `Next(def, cfg, tickets) Plan`, a pure function without I/O. `Plan` holds the
  chosen ticket and action, if any, and the held, waiting and slot lists that Task 6 prints.
- The rows, in order. States come from `def.ByToken`, not from directory names:

  | Design row | State | Needs | Action |
  |---|---|---|---|
  | 6 | in-review | nothing | `validate` |
  | 7 | rework | review slot free | `rework` |
  | 8 | in-development | nothing | `return` |
  | 9 | ready | dependencies met, all slots free | `implement` |
  | 10 | to-do | dependencies met, all slots free | `refine` |

- `internal/run/run_test.go`, table-driven: every row; each row losing to the one above it; board order inside a
  row; regular, held and rick tickets skipped; a dropped ticket that still has a hold, in no
  list; an unmet dependency; a slot filled by a regular ticket; and an empty board.

#### Task 6 — The command

- New `internal/cli/run.go` with `runRun`, using a `flag` set as `runBoardDecisions` does; register it in `cli.go`
  (dispatch and `usage`) and in `completionSpec`. Audit and load the tickets inside one
  `lock.WithShared`, and check the layout with `cfg.ResolvedLayout()`.
- Output on stdout, exit code 0 also when nothing can be selected. Empty lists are left out:

  ```
  next: nothing to do
  held:
    T-014 (TO DO): Keep the --shout flag?
  waiting:
    T-012 (READY): WIP: child "demo" already at its IN REVIEW limit (1)
    T-015 (TO DO): dependency T-012 is in READY (must be DONE and merged)
  slots:
    IN REVIEW 1/1: T-013 (regular)
  ```

  When a row matches, the first line is for example `next: implement T-012 — quiet mode (READY)`. `held` and
  `waiting` list unattended tickets only, and never a done or dropped one. `waiting` gives the first reason that
  applies: a child with `rick = true`, an unmet dependency, or a full slot in the words of `CheckWIP`.
  `slots` lists the full WIP-limited states with the tickets in them.
- For row 8 the first line is `next: return T-012 to READY — quiet mode (IN DEVELOPMENT)`, followed by
  `  a run treats a ticket left in development as a session that died; if one is still working on it, let it
  finish`.
- A CLI test for each refusal in decisions 3 and 4, with its exit code, and one for the output above.

### Acceptance test

Build first, then run the other three commands at the same time; all must be clean:

```bash
just build
just test
just lint
just docs-check
```

Then, from the repository root, this script must end with `ALL OK`:

```bash
set -eu
D=$(mktemp -d); cp pickle "$D/pickle-test"; cd "$D"; git init -q -b main
./pickle-test install --in-tree --project demo >/dev/null
p() { ./pickle-test "$@"; }
no() { if "$@" >/dev/null 2>&1; then echo "should have been refused: $*"; exit 1; fi; }
has() { p run --dry-run > out; grep -qF -- "$1" out || { echo "missing: $1"; cat out; exit 1; }; }
sum() { find tickets pickle.toml -type f | sort | xargs shasum | shasum; }
fill() { python3 -I - "$1" <<'PY'
import glob, sys
f = glob.glob(f"tickets/*/{sys.argv[1]}-*.md")[0]
s = open(f).read()
heads = ["Feature branch", "Prerequisite gate", "Confirmed design decisions", "Tasks",
         "Acceptance test", "Docs update", "Finish"]
plan = "\n\n".join("#" * 3 + f" {h}\n\nx" for h in heads)
mark = "<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->"
assert mark in s
open(f, "w").write(s.replace(mark, plan))
PY
}
dep() { python3 -I - "$1" "$2" <<'PY'
import glob, sys
f = glob.glob(f"tickets/*/{sys.argv[1]}-*.md")[0]
s = open(f).read()
assert "depends-on: []" in s
open(f, "w").write(s.replace("depends-on: []", f"depends-on: [{sys.argv[2]}]", 1))
PY
p board sync; }
# refusals: no section, merge = "auto", no --dry-run
no p run --dry-run
cp pickle.toml base.toml
printf '\n[unattended]\nmerge = "auto"\n' >> pickle.toml; no p run --dry-run
cp base.toml pickle.toml; printf '\n[unattended]\n' >> pickle.toml
no p run
has 'next: nothing to do'
# only unattended tickets count
p ticket new "one" --project demo; has 'next: nothing to do'
p ticket set T-001 --process unattended; has 'next: refine T-001'
# a dependency waits, a hold is listed
p ticket new "two" --project demo; p ticket set T-002 --process unattended; dep T-002 T-001
has 'T-002 (TO DO): dependency T-001 is in TO DO'
p ticket hold T-001 'Keep it?'; has 'next: nothing to do'; has 'T-001 (TO DO): Keep it?'
p ticket answer T-001 yes
# the remaining rows
fill T-001; p ticket move T-001 ready; has 'next: implement T-001'
p ticket move T-001 in-development; has 'next: return T-001 to READY'
p ticket move T-001 in-review; has 'next: validate T-001'
p ticket hold T-001 'Ship it?'; p ticket answer T-001 yes; has 'next: rework T-001'
# pickup pins a regular ticket, and a regular ticket fills the review slot
p ticket new "three" --project demo; fill T-003
p ticket move T-003 ready; p ticket move T-003 in-development
grep -q '^process: regular$' tickets/3-in-development/T-003-*.md
p ticket move T-003 in-review
has 'next: nothing to do'; has 'IN REVIEW 1/1: T-003 (regular)'
# the preview writes nothing
before=$(sum); p run --dry-run >/dev/null; test "$before" = "$(sum)"
# a cycle is an audit error and stops the preview
dep T-001 T-002
p board audit > out && exit 1; grep -q 'dependency cycle' out
no p run --dry-run
echo "ALL OK"
```

In this repository, `./pickle board audit` still reports 0 errors.

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-reference.adoc`: a section `pickle run` with the anchor `cmd-run` and a row in the
  overview table; the cycle check under `pickle board audit`; the paragraph on what pickup writes under
  `pickle ticket move`; `pickle run --dry-run` in the list of commands that take only a shared lock. The section
  says that a ticket whose review came back clean is still shown as `validate`.
- `tickets/design/2026-12-22-unattended-brine.md`: `board audit` now detects cycles. Committed on `main`.
- `docs/user-manual/configuration.adoc`: the `[unattended]` table.
- `docs/user-manual/concepts/lifecycle.adoc`, § *Choosing*: pickup writes the process, so remove the sentence
  about returning to `2-ready/` and say that it can still apply to tickets picked up before this version. Mention
  the preview under *Running one phase*.
- `skill/resources/tickets-README.md`, § on `process`: pickup writes the field whenever it is missing. Apply the
  foreign-workspace test from `CLAUDE.md`.
- `CHANGELOG.md`, `[Unreleased]`: `Added` for `pickle run --dry-run` and `[unattended]`; `Changed` for the field
  written at every pickup and for the cycle error, which can make `board audit` fail where it passed before.

### Finish (mandatory)

1. Acceptance test green, and build, test, lint and docs checks clean.
2. Docs updated and `graphify update .` run.
3. Write a summary: files touched, decisions made, anything deferred.
4. Tidy the branch into a few atomic commits, for example `fix(move): write the process at every pickup (T-155)`,
   `feat(audit): report dependency cycles (T-155)` and
   `feat(cli): preview the next unattended action with pickle run --dry-run (T-155)`. No attribution trailers.
5. Do not push. Move the ticket to `4-in-review/` from `main`.

## Review

Review of 2026-12-26, branch `feat/T-155-run-dry-run` at 83853f9; the inline fixes were then squashed in (tip 276bb69).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | non-blocking | correctness | noted | a cycle is reported twice when a `depends-on:` list repeats an id | reproduced: T-001 `[T-002, T-002]` and T-002 `[T-001, T-001]` gave the same error line twice; the verdict is still right | skip repeated ids in `auditCycles` |
| F2 | non-blocking | design | noted | `run --dry-run` prints titles and hold questions with their control characters, so a crafted ticket can restyle the terminal | reproduced with ESC and OSC bytes; `board decisions` does the same, so it predates this branch | fix once for all CLI output; remember it when T-157 is refined |
| F3 | non-blocking | docs-gap | fixed inline | a workable ticket that only comes after the chosen one is in no list, and the manual did not say so | `run_test.go`, "ready beats to do"; `cli-reference.adoc` § `pickle run` | one sentence added |
| F4 | non-blocking | test-gap | noted | no Go test shows that an audit warning does not stop the preview, or that it writes nothing | only the acceptance script covers both | add a CLI case when `run` is next changed |
| F5 | non-blocking | design | noted | `slots:` lines do not name the child, which would be ambiguous with two children | in-tree means one child, and `doctor` checks that | name the child if another layout is supported |

Disposition: 1 fixed inline (F3), 4 noted (F1, F2, F4, F5), 0 folded, 0 new tickets.
cost: estimated M, actual M

- [x] Reviewer independence: audits delegated to a fresh sub-agent, because the orchestrator wrote the branch. No delegated finding discarded.
- [x] In-tree stale-branch check: `pickle doctor` warned, the branch was rebased onto `main`, then clean.
- [x] Implementation audit: tasks 1 to 6 and decisions met. Acceptance script `ALL OK`; build, test, lint and docs checks clean, and repeated after the inline fixes.
- [x] Correctness hunt: host tool (`/code-review medium`), run by the top-level session, no findings and none discarded. Angle 7 ran separately in the delegated review (F2).
- [x] Consistency audit.
- [x] Documentation audit: coverage present, search-based sweep of the docs tree, docs build clean.
- [x] Docs-readability pass: fresh sub-agent, 9 suggestions, 0 fabricated, 0 outside the diff, all 9 applied.
- [x] Findings recorded with severity, class and disposition.
- [x] Ticket moved to `6-done/`.
- [x] Governing documents: the design doc's status line and its line on cycles updated.
- [x] Impact sweep: T-156, T-157 and T-158 need no change.
- [x] Commits and pull request presented for approval; remote base check before pushing.

## History

- 2026-12-22 — created (TO DO). source: chat: build step 3 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
- 2026-12-22 — folded in F5 from the T-153 review: a started ticket returning to `2-ready/` follows the project default again
- 2026-12-26 — user decisions at refinement: split in three (T-157, T-158), the loop runs on the user's own machine, `protected` moves to T-156, and pickup always writes the process (F5)
- 2026-12-26 — re-graded: impact high to medium, complexity high to medium, cost L-XL to M, because the sessions, the pull requests and the certificate moved out
- 2026-12-26 — TO DO → READY: plan complete; split into T-155, T-157 and T-158
- 2026-12-26 — plan amended inline: output sample matched to decision 7, `waiting` covers full slots and rick, terminal tickets never listed, `runBoardDecisions` as the model, two docs places added (applicability gate F1–F5, approved by the user). F6–F8 noted and closed: unknown `[unattended]` keys are ignored like all others; `validate` repeats after a clean review until T-158; the script does not tell exit code 1 from 2, the CLI tests do
- 2026-12-26 — READY → IN DEVELOPMENT: picked up
- 2026-12-26 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-26 — IN REVIEW → DONE: review clean: 0 blocking, 5 non-blocking (1 fixed inline, 4 noted); publish pending approval
- 2026-12-26 — published with user approval: PR #117, awaiting the human merge
- 2026-12-26 — merged to main (9784f5f, https://github.com/codcod/pickle/commit/9784f5f)
