---
id: T-164
title: pickle ticket commands accept lowercase ticket ids
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: low
complexity: low
cost: S
---

# T-164 — pickle ticket commands accept lowercase ticket ids

## Outcome

After this ships, you can type a ticket id in any case: `pickle ticket set t-001 --process
unattended` does exactly what it does with `T-001`. The files, the board and the command's own
output still show `T-001`.

## Description

Today every ticket id typed at the `pickle ticket` commands must be uppercase. Checked on
2026-12-29 against a build of `main` in a throwaway install:

- `ticket set|move|hold|answer t-001 …` fails with `ticket t-001 not found`, although T-001
  exists. The lookups compare the id exactly as typed (`internal/ticketset/ticketset.go`,
  `internal/move/move.go`, `internal/move/hold.go`).
- `--family t-002` (on `ticket set` and `ticket new`) and `--spawned-by t-001` fail with
  `"t-001" is not a ticket id`, because `ticket.ValidID` is uppercase-only.

The status argument of `ticket move` already ignores case (`flow.Definition.ByToken`), so the id
beside it is the odd one out. A configured `ticket_prefix` can only be uppercase
(`ticketPrefixRE` in `internal/config/config.go`), so a lowercase id is never ambiguous.

Wanted: uppercase the id where the CLI reads it, in `internal/cli/ticket.go` — the positional id
of `set`, `move`, `hold` and `answer`, plus the values of `--family` and `--spawned-by`. Written
frontmatter, History lines and printed output carry the uppercase form.

Unchanged: what is accepted on disk. `ticket.ValidID`, the filename pattern and `board audit`
stay strict, so a hand-written lowercase id in a ticket file is still reported.

One test pins today's behaviour: the "wrong case" row of `TestTicketNewRejectsMalformedSpawnedBy`,
from T-030. T-030 was about newline injection and lists `t-001` as one malformed shape among several,
without a reason specific to case, so changing it at the CLI contradicts no recorded decision. This
corrects the `created` line below, which says nothing documents the rejection.

`pickle serve` is out of scope (decision 5): `/t/t-001` stays a 404.

## Implementation Plan

### 0. Feature branch (mandatory)

```
git worktree add -b feat/T-164-lowercase-ticket-ids <dir outside the repo> main
```

Use a separate worktree: the main checkout holds unrelated uncommitted docs changes, including a
rewrite of `cli-reference.adoc`, which must not reach this branch. Do code, docs and acceptance there.
Bookkeeping stays in the main checkout. Work on this branch, committing locally. Never push or open a merge request without explicit user
approval. This is a root-path child (`path = "."`), so tidy WIP commits into atomic ones and keep
that history on merge. Before pushing, `git fetch origin main && git diff --name-only
origin/main...HEAD | grep '^tickets/'` must print nothing.

### Prerequisite gate (hard)

None.

### Confirmed design decisions (do not deviate without asking)

1. **Ids are uppercased in `internal/cli/ticket.go`, where they are read.** Everything below the CLI
   keeps receiving canonical ids, so lookups, writers and History lines need no change.
2. **`ticket.ValidID` and `ticket.ParseIDList` stay uppercase-only.** `ValidID` also serves
   `pickle serve`, and a hand-written lowercase id on disk must still be reported. Their unit tests,
   which reject `t-001`, stay as they are.
3. **Plain `strings.ToUpper` at each place, with no helper.** A legal prefix is uppercase letters and
   digits, so uppercasing never merges two different ids.
4. **Error messages show the uppercased input.** `ticket set t-999 …` says `ticket T-999 not found`.
   Keeping the typed form as well would need a second variable for no real gain.
5. **`pickle serve` is out of scope.** pickle generates its own `/t/T-NNN` links, so nobody needs to
   type them. Noted and closed; no follow-up ticket.

### Tasks

#### Task 1 — `internal/cli/ticket.go`

Wrap six reads in `strings.ToUpper` (`strings` is already imported):

- `runTicketNote` (`hold` and `answer`) and `runTicketSet`: `id := strings.ToUpper(args[0])`.
- `runTicketMove`: `id, status := strings.ToUpper(args[0]), args[1]`.
- `runTicketSet`, `case "family"`: `value = strings.ToUpper(value)` before the `ValidID` check.
- `runTicketNew`: `ticket.ParseIDList(strings.ToUpper(*spawnedBy))` and
  `fam := strings.ToUpper(strings.TrimSpace(*family))`.

#### Task 2 — `internal/cli/cli_test.go`

- Remove the `{"wrong case", "t-001"}` case from `TestTicketNewRejectsMalformedSpawnedBy`. It is the
  only existing test this change breaks.
- Add `TestTicketCommandsAcceptLowercaseIDs`, using `newProject`, `captureStdout` and `readTicket`:
  - `ticket new` with `--spawned-by t-001,T-001 --family t-001` writes `spawned-by: [T-001]` and
    `family: T-001`;
  - `ticket set t-003 --family t-001` writes `family: T-001`;
  - `set --process unattended`, `hold`, `answer` and `move … dropped --reason test` on `t-001` exit 0
    and print `T-001`, never `t-001`;
  - `board audit` exits 0 at the end.

### Acceptance test

1. `just build`, `just test`, `just lint` and `just docs-check` pass.
2. The new test fails when `internal/cli/ticket.go` is restored from `main`.
3. In a throwaway install, from the repository root after `just build`:

```
D=$(mktemp -d) && cp pickle "$D/pickle-test" && cd "$D"
./pickle-test install --in-tree --project demo
./pickle-test ticket new parent --project demo
./pickle-test ticket new child --project demo --spawned-by t-001 --family t-001
./pickle-test ticket set t-001 --process unattended    # set T-001.process: "" → "unattended"
./pickle-test ticket hold t-001 "which way?"           # held T-001
./pickle-test ticket answer t-001 "left"               # answered T-001
./pickle-test ticket move t-001 dropped --reason test  # moved T-001: TO DO → DROPPED
grep -rn 't-001' tickets/*/                            # prints nothing
grep -E '^(spawned-by|family):' tickets/1-to-do/T-002-child.md  # [T-001] and T-001
./pickle-test ticket set t-999 --impact high           # exit 1: ticket T-999 not found
./pickle-test board audit                              # 0 error(s); one Outcome warning for T-002
```

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-reference.adoc`:
  - `pickle ticket new`: after "Repeated ids are de-duplicated.", say that ids are accepted in any
    case and written in uppercase.
  - `pickle ticket move`: beside the accepted `<status>` forms, say that the id may be typed in any
    case, as in every `pickle ticket` command.
- `CHANGELOG.md`, `[Unreleased]` → `Changed`: "The `pickle ticket` commands accept ticket ids in any
  case: `t-001` means `T-001` (T-164)."

### Finish (mandatory)

1. Acceptance test green.
2. Summary of what was done and anything deferred.
3. Suggested commit: `feat(cli): accept lowercase ticket ids in ticket commands (T-164)`, with code,
   test, docs and changelog together.
4. Commit locally; do not push. Move the ticket to `4-in-review/`.

## Review

Reviewed 2026-12-29 at 3bb974f. **Verdict: done, no blocking findings.**

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | non-blocking | correctness | noted | `strings.ToUpper` folds Unicode, so an id typed with a non-ASCII look-alike letter becomes a plain ASCII id instead of being rejected | In a throwaway install, `ticket set T-002 --family 'ſ-001'` (U+017F) prints `T-002.family: "T-001" → "S-001"`. `internal/cli/ticket.go:192`, same pattern at `:258` and `:266`. Follows T-164 decision 3 | none: what is written is always a well-formed ASCII id, and nobody is likely to type this |

Dispositions: 1 noted (F1), 0 fixed inline, 0 folded, 0 new tickets.
cost: estimated S, actual S

- [x] Reviewer independence (step 0): delegated to a fresh sub-agent, because this session wrote the branch. The fixed prompt was used, plus the path of the worktree holding the branch. Its one finding was reproduced by hand and kept; none discarded
- [x] In-tree stale-branch check (step 0a): `pickle doctor` in the branch's worktree, 0 errors, 0 warnings
- [x] Implementation audit (step 2): tasks 1 and 2 done, decisions 1 to 5 honoured. `just build`, `just test`, `just lint` and `just docs-check` pass, and the acceptance script matches its expected output. The new test fails with `ticket.go` from `main`, and when any one of the six `ToUpper` calls is removed
- [x] Correctness hunt (step 3): host code-review tool at level low, run by the top-level session, 0 findings, 0 discarded. Angle 7 run separately by the delegated reviewer: F1, reproduced
- [x] Consistency audit (step 4): no statement about letter case in the docs, skill, prompts or governing documents contradicts the change
- [x] Documentation audit (step 4a): `ticket new`, `ticket move` and `CHANGELOG.md` cover the change; the docs sweep was limited to id case, prefix and shape; docs build passes
- [x] Docs-readability pass (step 4b): skipped, three added sentences do not warrant it
- [x] Findings recorded with severity, class and disposition (step 5)
- [x] Ticket moved to `6-done/` (step 6)
- [x] Governing documents (step 7): `DESIGN.md`, `AGENTS.md` and `tickets/NOTES.md` say nothing this branch made false
- [x] Impact sweep (step 8): no ticket in `1-to-do/` mentions this ticket or id case; `2-ready/` is empty
- [ ] Commit message and merge-request approval (step 9): presented to the user, publishing waits for approval

## History

- 2026-12-29 — created (TO DO). source: chat: user asked whether `pickle ticket set t-001 --process unattended` is accepted; it is not, and nothing documents that as deliberate
- 2026-12-29 — TO DO → READY: plan complete
- 2026-12-29 — plan amended inline: the branch is cut in a separate worktree, because the main checkout holds unrelated uncommitted docs changes (applicability gate, F1). Also noted: the two docs sentences must move to `cli-tickets.adoc` if the pending split of `cli-reference.adoc` lands (F2); error text for input that is not an id is uppercased too, covered by decision 4 (F3)
- 2026-12-29 — READY → IN DEVELOPMENT: picked up; applicability gate: 0 blocking, 3 non-blocking (1 fixed inline, 2 noted)
- 2026-12-29 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-29 — IN REVIEW → DONE: review clean: 0 blocking, 1 non-blocking (noted); publishing waits for approval
- 2026-12-29 — merged to main (e5447fb, https://github.com/codcod/pickle/commit/e5447fb)
