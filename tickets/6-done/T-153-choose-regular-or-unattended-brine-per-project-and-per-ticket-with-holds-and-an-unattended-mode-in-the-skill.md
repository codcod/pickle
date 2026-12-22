---
id: T-153
title: choose regular or unattended brine per project and per ticket, with holds and an unattended mode in the skill
project: pickle
depends-on: []
spawned-by: []
impact: high
complexity: high
cost: L
---

# T-153 — choose regular or unattended brine per project and per ticket, with holds and an unattended mode in the skill

## Outcome

After this ships, you can mark a project or a single ticket as unattended, and an agent given a trigger
such as `implement ticket T-NNN, unattended` finishes that one phase without asking questions. A ticket
that needs a human carries a question you can answer from the CLI. Projects that set nothing keep today's
flow unchanged.

## Description

Build step 1 of unattended brine. `tickets/design/2026-12-22-unattended-brine.md` owns the design. This ticket
covers its sections *Choosing the process*, *What the human gates do today*, *One session per phase*, *The
certifying review* and *When a ticket is held*. Nothing here starts a session, pushes or merges; that is
T-155.

### Scope

- **The choice.** `process = "regular" | "unattended"` in `pickle.toml` (a missing key means `regular`), an
  optional `process:` frontmatter field that overrides it, and `pickle ticket set T-NNN --process <value>`.
  Switching to `unattended` is refused once a ticket has been picked up; switching to `regular` works in any
  state. Pickup writes `process: unattended` into a ticket that has it only from the project default.
- **Holds.** `pickle ticket hold T-NNN "<question>"` sets a `hold:` field, and `pickle ticket answer T-NNN
  "<text>"` clears it and records question and answer in `## History`. A hold also moves the ticket from
  `3-in-development/` to `2-ready/` and from `4-in-review/` to `5-rework/`, so that it does not fill a WIP
  slot. A held ticket cannot move forward until it is answered.
- **The skill.** A new `resources/unattended.md` with the replacement for each human stop, the rules for
  setting a hold, the `(agent decision)` mark and the certifying review. It is read only when the trigger
  says `unattended`. A plain trigger on an unattended ticket first sets it to `regular`.
- **The board and `pickle serve`** mark held tickets and tickets whose process differs from the project
  default.
- **Payload wording.** "Merging is always the human's" becomes the rule for regular brine in
  `skill/SKILL.md`, `TEMPLATE.md`, `review-protocol.md`, `tickets-README.md` and the marker block in
  `internal/install/install.go`. Until T-156 ships a human still merges every ticket.

The `[unattended]` section of `pickle.toml` is not part of this ticket: only the loop reads it.

### Found at refinement (2026-12-22)

- **A hold from `4-in-review/` can be refused.** `5-rework/` requires a non-empty `## Review`, so a review
  session that stops before recording a finding could not free its slot. Reproduced with pickle 1.5.0.
  Decision 6 closes it.
- **A question containing ` #` is cut there.** The frontmatter parser treats ` #…` as a comment for every key
  except `title`: `hold: Keep issue #12` reads back as `Keep issue`. Decision 5 closes it.
- **A `claude -p` session can run the host's code-review tool.** One run on a two-commit scratch repository
  with Claude Code 2.1.354 invoked it and reported both bugs in the diff. The session was started with
  `--allowedTools "Skill,Read,Grep,Glob,Bash(git *),Agent,ReportFindings"`; other permission settings were not
  tried. The certifying review can therefore use the other hunt, as the design intends.
- **`pickle board state --json` needs no new field.** `front_matter` already carries every key. The loop is
  part of the same binary and calls the Go functions directly.

### Constraints

`resources/unattended.md` is payload, so it must pass the foreign-workspace test in `AGENTS.md`. The marker
block of this repository is changed by hand in the same diff, per the self-modify policy.

T-154 replays the certifying review written here, and T-155 builds the loop on the field, the holds and the
end state of each phase.

## Implementation Plan

### 0. Feature branch (mandatory)

The child is this repository (`path = "."`):

```
git checkout main && git pull --ff-only
git checkout -b feat/T-153-unattended-mode
```

Commit code locally on this branch as you go. Ticket and board bookkeeping goes on `main`. Do not push or
open a pull request without the user's approval.

### Prerequisite gate (hard)

None. `depends-on:` is empty.

### Confirmed design decisions (do not deviate without asking)

1. **Holding and answering are their own commands: `pickle ticket hold T-NNN "<question>"` and `pickle ticket
   answer T-NNN "<text>"`.** The user chose this on 2026-12-22 over flags of `ticket set`. `ticket set` keeps
   its guarantee that it changes one field and nothing else (T-102 decisions 3, 5 and 8) and gains only
   `--process`.
2. **The effective process is the ticket's `process:` field; without one, the project default up to and
   including `2-ready/`, and `regular` from pickup on.** One function computes it, and the board, the
   dashboard, `ticket set` and pickup all call it. "Up to pickup" is derived from the lifecycle order in
   `internal/flow`, never from directory names written elsewhere.
3. **Pickup writes the field only when the effective process is `unattended` and the field is missing.** A
   project that never sets `process` therefore gets no new line in any ticket.
4. **`ticket set --process unattended` is refused from pickup on, terminal states included. `--process
   regular` works in every state.** Later states may depend on a branch that exists only in one checkout.
5. **A question is one line of at most 300 characters, and is stored as written, ` #` included.** The limit
   keeps the History line under the audit's 400-character warning. `→` is replaced by `->`, as `ticket move
   --reason` does, so that a question can never read as a status transition. A quote character at either end
   is dropped when the value is read, which is how `title:` behaves today.
6. **A hold and its move are one write.** `hold` changes the text and moves the file in the same step under
   the tree lock, so no state exists in which a ticket is held but still fills its slot. Out of
   `4-in-review/`, when `## Review` has no content, `hold` also writes `Held before any finding was recorded:
   <question>` there, because `5-rework/` requires that section.
7. **A held ticket cannot make a forward move.** `ticket move` refuses and names the question and the
   `answer` command. Backward moves, the move to rework and dropping stay legal. This keeps an open question
   out of `6-done/`.
8. **Every hold and every answer leaves a dated History line.** A hold that moves the ticket uses the
   transition line (`IN REVIEW → REWORK: held: <question>`); one that does not writes `held: <question>`. An
   answer writes `hold answered: "<question>" — <text>`. T-155 counts its limits from the last of these.
9. **`hold` is refused on a ticket that is already held, and in a terminal state. `answer` is refused on a
   ticket that is not held.** An open question is never overwritten.
10. **Board marks go in the title cell, in front of the title: `**held** · **unattended** · <title>`.** A new
    column would change every row, so every existing board would fail its audit after an upgrade. Unmarked rows
    stay byte-identical. Terminal tickets carry no marks.
11. **The word `unattended` in a trigger governs that session only.** It does not write the `process:` field.
    The one exception is "make it a ticket, unattended", which sets it on the new ticket.
12. **An unattended review with no blocking finding leaves the ticket in `4-in-review/`.** The session records
    its verdict in `## Review` and a dated `review clean at <sha>` History line. It does not run the
    protocol's publish step. `6-done/` is reached after the merge. Until T-155 exists, a plain "validate
    ticket" takes the ticket over and publishes it the regular way.
13. **`resources/unattended.md` states replacements only.** It refers to the procedures and the protocol for
    everything it does not replace. It names no loop, no `pickle run` and no `run:` line, because none of them
    exist yet; T-155 adds them.

### Tasks

#### Task 1 — The process: config, frontmatter and lifecycle helpers

- `internal/config/config.go`: constants `ProcessRegular` and `ProcessUnattended`; `Process string` with
  `toml:"process,omitempty"` next to `Flow`; `ProcessName()` with the fallback, in the shape of `FlowName()`.
  `Validate` rejects any other value and names the two legal ones. `Render` writes the key only when it is set.
- `internal/flow/flow.go`: `BeforePickup(dir string) bool` (the state comes before `Pickup()` in `States()`
  order) and `HoldTarget(dir string) (State, bool)`. For a WIP-limited state, `HoldTarget` returns the one
  allowed target that is neither terminal nor WIP-limited: `2-ready/` from `3-in-development/` and
  `5-rework/` from `4-in-review/`. It returns false for every other state.
- `internal/ticket/ticket.go`: `(*Ticket).Process(def, projectDefault string) string` per decision 2,
  `(*Ticket).Hold() string`, and `ValidateQuestion` per decision 5 (reuse the newline check in
  `ValidateTitle`). `parseFrontmatter` stops cutting ` #…` from `hold` as well as `title`.
- `internal/ticket/setfield.go`: `process` joins `SettableFields`. The insert-when-absent branch, today only
  for `family`, serves `family`, `process` and `hold`. Add `RemoveField(text, key)`, with the same two checks
  as the setter: only that line is gone, and the result parses without the key. `hold` is not in
  `SettableFields`.
- `internal/audit/audit.go`: `optionalKeys` gains `process` and `hold`. An illegal `process:` value is an
  error.

#### Task 2 — `ticket set --process`, `ticket hold`, `ticket answer`

- `internal/ticketset/ticketset.go`: refuse `process` = `unattended` when `BeforePickup` is false, after the
  existing no-op check. The message says why and names the ticket's state.
- `internal/move/move.go`: extract the write, remove, regenerate and audit tail of `move()` into one helper,
  keeping its partial-failure contract. The helper removes the old file only when the path changed (otherwise
  a hold that does not move, and every answer, would delete the ticket). Add the pickup write (decision 3) and the refusal of forward moves on
  a held ticket (decision 7).
- `internal/move/hold.go` (new): `Hold` and `Answer`, each under `lock.WithExclusive`, reusing `sanitizeReason`
  and the helper. The answer text goes through `sanitizeReason` too, and `ValidateQuestion` also rejects a
  question that is empty once surrounding quotes and spaces are trimmed. Split `appendHistory` so that a plain note and a transition share the insertion code. Both
  refuse on duplicate frontmatter keys, as `ticket set` does.
- `internal/cli/ticket.go`: `hold` and `answer` subcommands with usage strings, printing the same `stage:` line
  as `move` (with the removed path when the ticket moved). Add `--process` to `ticket set`, its usage string
  and its "exactly one of" message. `process` joins `valueByField`, and the CLI accepts only `regular` or
  `unattended`.
- `internal/cli/cli.go` and `internal/cli/completion.go`: the usage text and the completion table.
  `TestCompletionSpecMatchesUsage` and `TestCompletionSpecMatchesHelpFlags` check both.

#### Task 3 — Board and dashboard marks

- `internal/board/board.go`: pass the project default into `renderRow` and `cellFor`, and put the marks in the
  title cell per decision 10. The marks come first, so the 120-character cap cannot cut them.
- `internal/serve/view.go`: `Hold` and `ProcessMark` on `Entry`, set in `newEntry` from the same functions.
  `templates/board.html` shows both on the row, with the question as text. `templates/ticket.html` gets a
  `process` row, and a `held` row when there is a question. Reuse the existing badge style in `styles.css`.

#### Task 4 — `skill/resources/unattended.md`

Write it for an agent that has read `SKILL.md` and is about to run one phase. Contents, in this order:

1. **When it applies.** The trigger ends in `, unattended`: "make it a ticket", "refine", "implement",
   "rework", "validate" and the new "certify ticket T-NNN". It replaces only the stops listed here.
2. **The rules for every phase.** Do not ask the user anything: decide, or hold. Do one phase and stop, without
   continuing into review or rework. Never push, open a merge request or merge. Commit code on the ticket's
   branch and bookkeeping on the base branch, both locally. Never clear a hold and never change a ticket's
   process.
3. **The replacements**, as a table: the stop in the regular procedure, what to do instead, and the state the
   phase ends in.
   - Refine, open decisions: decide, and record the choice with the rejected option as a numbered decision
     marked `(agent decision)` straight after its bold statement.
   - Refine, a new `depends-on:`: allowed when the target exists and the new link closes no cycle.
   - Implement, the applicability gate: non-blocking findings take their default disposition. A blocking one
     moves the ticket back to `1-to-do/` with the finding as the reason. If the History already has such a
     move since the last answered hold, hold instead.
   - Rework that contradicts a confirmed decision: hold if a human made it. An `(agent decision)` may change,
     with the `plan amended inline:` line.
   - Validate: always the angle hunt. Reviewer independence is met by the fresh session; record that. The end
     state is decision 12, or `5-rework/` with blocking findings.
4. **When to hold.** The choice cannot be undone after release (a removed or changed flag, config key or output
   field); the work contradicts a decision a human confirmed, or an approach that `tickets/NOTES.md` records as
   rejected; it involves credentials, deleting user data or spending money; or the ticket should be dropped,
   split, or has nothing to build. The question names the options and a recommendation, and must be
   answerable without opening the code. Then stop.
5. **After an answer.** Read the `hold answered:` line first. In `5-rework/`, when the answer needs no code
   change, record `no commits this round — <why>` and move on to review. In `2-ready/`, when a `feat/T-NNN-*` branch
   already exists (the ticket was held in development), check it out and continue on it.
6. **The certifying review.** Precondition: the ticket is in `4-in-review/`, and the last review was clean. Run
   the protocol's steps 1 to 5 with these differences: always read the whole branch diff, never a scoped
   re-review; read Outcome and Description first and the plan last;
   treat an `(agent decision)` as a claim to test, while a human's decision still binds; use the host's
   code-review tool when there is one (the protocol's step 3, with angle 7 where the tool does not cover
   security), otherwise the angle hunt; every `correctness` finding blocks, whatever its severity; every
   non-blocking finding is `noted`; and the branch stays exactly as it is. If the diff is larger than the
   ticket's `complexity` says, raise the grade with `ticket set` and say so; never lower it. A clean result
   stays in `4-in-review/` with a `certifying review clean at <sha>` History line. Otherwise the ticket goes to
   `5-rework/`.

#### Task 5 — The rest of the skill, and the marker block

- `skill/SKILL.md`: list the new resource and the `, unattended` and "certify" triggers under *When to use*, and
  add "certify ticket T-NNN" to the `description` frontmatter. Add
  a short section before the procedures for a **plain trigger on an unattended ticket**. The agent reads the
  effective process (decision 2) from the ticket and `pickle.toml`. If it is unattended, it runs `pickle ticket
  set T-NNN --process regular` first and says so. If the ticket is held, it puts the question to the user and
  records the reply with `ticket answer` before going on.
- `skill/resources/tickets-README.md`: §1 (the two History notes), §2 (held tickets do not move forward) and §3
  (`process` and `hold`, next to *Families*).
- `skill/resources/review-protocol.md` §1: when the last move into `5-rework/` was a hold (`IN REVIEW →
  REWORK: held:`), the next review is a full one, not a scoped re-review. Otherwise a hold set before any
  finding would let the code pass unread.
- `skill/resources/TEMPLATE.md`: commented-out `# process:` and `# hold:` lines.
  `TestFrontmatterKeysMatchTemplate` requires them.
- In `SKILL.md`, `TEMPLATE.md`, `review-protocol.md` (step 9), `tickets-README.md` (§4 item 1) and both policy
  branches of `MarkerBlock` in `internal/install/install.go`, replace "merging is always the human's" with "in
  regular brine, merging is always the human's". Leave the two "merging is the human's and may lag" sentences:
  they explain the lag, and stay true.
- Regenerate `internal/install/testdata/markerblock.golden` with `UPDATE_GOLDEN=1 go test ./internal/install/`,
  and make the same edit by hand inside the marker block of this repository's `AGENTS.md`.
- Add `skill/resources/unattended.md` to the file list in `TestPayloadDispositionVocabulary`.

#### Task 6 — Tests

Extend the existing test file of each package. Cover at least:

- **config**: a missing key, both values, an illegal value, and a `Render` round trip with and without the key.
- **flow**: `BeforePickup` and `HoldTarget` for all seven states.
- **ticket**: the effective process for field × default × state; `hold` keeps ` #12`; insert, replace and
  remove leave every other byte alone; newline and length refusals.
- **ticketset**: `unattended` accepted in the first two states and refused in the other five; `regular`
  accepted in all seven.
- **cli**: `ticket set --process` refuses any other value.
- **move**: pickup writes the field only in the case of decision 3; every forward move refused while held;
  hold from each of the seven states; hold from review with an empty and with a filled `## Review`; hold when
  held; answer when not held; a question containing `→ DONE:` leaves the ticket's History status unchanged,
  and so does an answer containing it; a question of only quotes and spaces is refused.
  After each successful call `audit.Audit` reports no errors.
- **board**: an unmarked tree renders as before; each mark; a terminal ticket in an unattended project has none.
- **serve**: the question is shown and HTML-escaped.

### Acceptance test

1. `just build`, `just test`, `just lint` and `just docs-check` all pass.
2. The CLI, in a throwaway install. The script stops at the first failed check and ends with `ALL OK`:

```bash
set -eu
D=$(mktemp -d); cp pickle "$D/pickle-test"; cd "$D"; git init -q -b main
./pickle-test install --in-tree --project demo >/dev/null
p() { ./pickle-test "$@"; }
no() { if "$@" >/dev/null 2>&1; then echo "should have been refused: $*"; exit 1; fi; }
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
# a project that sets nothing: no process line, no mark
p ticket new "plain" --project demo; fill T-001
p ticket move T-001 ready; p ticket move T-001 in-development
no grep -rq '^process:' tickets/3-in-development
no p ticket set T-001 --process unattended
# a hold in development frees the slot and blocks pickup until it is answered
p ticket hold T-001 'Keep issue #12 open?'
grep -q '^hold: Keep issue #12 open?$' tickets/2-ready/T-001-*.md
grep -q 'T-001 | \*\*held\*\* · plain' tickets/BOARD.md
no p ticket hold T-001 'another question'
no p ticket move T-001 in-development
p ticket answer T-001 'yes'
grep -q 'hold answered: "Keep issue #12 open?" — yes' tickets/2-ready/T-001-*.md
no grep -q '^hold:' tickets/2-ready/T-001-*.md
no p ticket answer T-001 'again'
# a hold in review with nothing recorded yet
p ticket move T-001 in-development; p ticket move T-001 in-review
p ticket hold T-001 'Ship → DONE: or not?'
ls tickets/5-rework/T-001-*.md
p board audit
# the project default reaches a ticket at pickup
python3 -I -c 's=open("pickle.toml").read(); open("pickle.toml","w").write(s.replace("[commit]","process = \"unattended\"\n\n[commit]",1))'
p board sync
p ticket new "auto" --project demo; fill T-002
p ticket move T-002 ready; p ticket move T-002 in-development
grep -q '^process: unattended$' tickets/3-in-development/T-002-*.md
p ticket set T-002 --process regular
grep -q 'T-002 | \*\*regular\*\* · auto' tickets/BOARD.md
p board audit; echo "ALL OK"
```

3. The skill, with real sessions in two separate throwaway installs (`install --in-tree --agent claude`) of a
   small shell script that takes a name and a `--shout` flag. Commit everything first. In each directory run
   `mkdir bin && ln -s ../pickle-test bin/pickle` and prefix the command with `PATH="$PWD/bin:$PATH"`, so that
   the session runs this build and not an installed `pickle`. Then run
   `claude -p "refine ticket T-001, unattended" --permission-mode acceptEdits --allowedTools
   "Bash,Read,Edit,Write,Skill,Agent" --max-budget-usd 3 < /dev/null` in each:
   - T-001 asks for a new `--quiet` flag. Expected: the ticket ends in `2-ready/`, at least one decision is
     marked `(agent decision)`, no branch exists, and the reply asks nothing.
   - T-001 asks to remove `--shout`. Expected: the ticket carries a `hold:` question and stays in `1-to-do/`.

   Record both outcomes in the summary. If one fails, fix the wording of `unattended.md` and run it again.

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-reference.adoc`: sections for `ticket hold` and `ticket answer`; `--process` under
  `ticket set`; under `ticket move`, the pickup write and the refusal while held; the overview table; and the
  two lists of commands that write.
- `docs/user-manual/configuration.adoc`: the `process` key.
- `docs/user-manual/concepts/tickets.adoc`: `process` and `hold` in the frontmatter table, and the hold and
  answer lines under `## History`.
- `docs/user-manual/concepts/lifecycle.adoc`: a section *Regular and unattended brine* covering how to choose,
  what a hold does, how to answer it, and how a plain trigger takes a ticket over. It says that nothing runs
  sessions by itself yet, and that you push and merge. *Done ≠ merged* gets "in regular brine".
- `docs/user-manual/concepts/agent-session-workflow.adoc`: one note on running a single phase with the
  `, unattended` trigger, linking to that section.
- `docs/user-manual/your-first-project.adoc`, *Merge it — yours*: "in regular brine, merging is always the
  human's".
- `DESIGN.md` §6: the merge rule becomes "in regular brine".
- `CHANGELOG.md`, `[Unreleased]` → `Added`: the process choice, `ticket hold` and `ticket answer`, and the
  unattended triggers, each with `(T-153)`.
- `README.md` does not change here. T-156 owns its line about pushing and merging.

### Finish (mandatory)

1. Acceptance test green; `just build`, `just test`, `just lint` and `just docs-check` clean.
2. Run `graphify update .`.
3. Summarise the files touched, the decisions made and anything deferred, with the outcome of both sessions in
   acceptance step 3.
4. Tidy the branch into a few atomic commits, for example `feat(config)` for the process choice, `feat(cli)`
   for holds, `feat(serve)` for the marks, `feat(skill)` for the unattended mode and `docs` for the manual.
   Suggested message for the main one:

   ```
   feat(cli): choose regular or unattended brine, and hold tickets (T-153)

   A project or a ticket can be marked unattended. A held ticket leaves its WIP
   slot and cannot move forward until its question is answered.
   ```

5. Commit locally, do not push, and move the ticket to `4-in-review/`.

## Review

Review 1, 2026-12-22, of `main...feat/T-153-unattended-mode` at 7cc4939.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | `ticket hold`/`answer` with `--help` changes the ticket; `answer` clears a real hold and records `--help` as the human's answer | reproduced: `held T-002: TO DO`, `hold: --help`, then `hold answered: "--help" — --help`; `runTicketNote` checks only the id for a leading `-` | print usage for a help flag |
| F2 | blocking | spec-unclear | — | a ticket held from review cannot be resumed as documented: the manual says "run the phase again", validate refuses `5-rework/`, and regular rework has no path when no finding was recorded | `lifecycle.adoc` § Holds; `procedure-rework.md` step 2; only `unattended.md` §5 has the no-commit path | say that a review hold resumes with rework, and give `procedure-rework.md` that path |
| F3 | blocking | spec-unclear | — | a plain trigger on a held ticket whose process is regular never raises the question: the step sits under the unattended-ticket section, and `, unattended` does not write `process:` | `skill/SKILL.md`, section "A plain trigger on an unattended ticket" | make the held check apply to every plain trigger |
| F4 | blocking | spec-unclear | — | "certify ticket T-NNN" without `, unattended` is advertised in the skill description but has no procedure, so an agent may run a normal validate and ask to publish | `skill/SKILL.md` description and *When to use* | route the plain form to `unattended.md` §6 |
| F5 | non-blocking | correctness | folded T-155 | a picked-up ticket that returns to `2-ready/` with no `process:` field follows the project default again, so a later default change can turn started work unattended (follows decisions 2 and 3) | reproduced: hold after `process = "unattended"` was added, next pickup wrote `process: unattended` | T-155 decides before the loop can act on it |
| F6 | non-blocking | docs-gap | fixed inline | the manual says changing the project default does not touch work in progress, which F5 makes false | `lifecycle.adoc` § Choosing | narrow the sentence |
| F7 | non-blocking | correctness | noted | a 300-rune question full of `→` doubles when sanitised and exceeds the History warning limit (decision 5's rationale) | reproduced: `History entry 2026-12-22 is 630 runes (limit 400)` | validate after sanitising |
| F8 | non-blocking | correctness | noted | after a review hold is answered, the REWORK "open findings" cell still shows `held: <question>` until the next move | `Answer` adds a note line; the cell reads the last transition's reason | skip an answered `held:` reason |
| F9 | non-blocking | docs-gap | fixed inline | the second list of writing commands (under `pickle serve`) omits `ticket hold` and `ticket answer` | `cli-reference.adoc` | add both |
| F10 | non-blocking | stale-xref | fixed inline | "every settable field renders on the board" is no longer true of `process` | `cli-reference.adoc` under `ticket set` | reword |
| F11 | non-blocking | docs-gap | fixed inline | changing `process` in `pickle.toml` changes board rows, so `board audit` errors until `board sync`; undocumented | board marks read the project default | say to run `pickle board sync` |
| F12 | non-blocking | docs-gap | fixed inline | the manual says a question is stored as written, but a quote at either end is dropped on read | `parseFrontmatter` quote trim (decision 5) | add the clause |
| F13 | non-blocking | spec-unclear | fixed inline | the take-over step runs `ticket set` before the procedures switch to the base branch | `skill/SKILL.md`; rules §0 already requires the base branch | say "on the base branch" |
| F14 | non-blocking | stale-xref | fixed inline | the design document still says "proposal, nothing built" | `tickets/design/2026-12-22-unattended-brine.md` | update the status line |

Dispositions: fixed inline 7 (F6, F9–F14), folded 1 (F5 → T-155), noted 2 (F7, F8), new ticket 0.
cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated; none of the delegated findings discarded
- [x] In-tree stale-branch check (step 0a): branch rebased, `./pickle doctor` 0 errors, 0 warnings
- [x] Implementation audit: `just build`, `test`, `lint`, `docs-check` and acceptance step 2 re-run by the delegated reviewer (`ALL OK`); step 3 was run by the authoring session only and not repeated
- [x] Correctness hunt (step 3): host code-review tool at high, run by the orchestrator (no findings discarded); angle 7 by the delegated reviewer, no security finding
- [x] Consistency audit (step 4)
- [x] Documentation audit (step 4a): F6, F9–F12
- [x] Docs-readability pass (step 4b): skipped, optional and not run
- [x] Findings recorded with severity, class and disposition
- [ ] Verdict: `5-rework/`; steps 7–9 run on the re-review

### Rework fix record — round 1 (commits 6d888f9..e665e5c)

- F1: `ticket hold` and `ticket answer` print usage for a help flag in the text position; test added.
- F2: `procedure-rework.md` covers a ticket held before any finding; the manual says to ask for rework.
- F3: the held check now applies to every plain trigger.
- F4: "certify ticket T-NNN" routes to `unattended.md` §6 with or without the word.
- Inline: F6, F9–F13 (F14 on `main`).

`just build`, `test`, `lint`, `docs-check` and acceptance step 2 pass.

Review 2, 2026-12-22, scoped to the round 1 fix diff `6d888f9..e665e5c`. F1–F4 closed for the cases they named.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F15 | blocking | docs-gap | — | the manual says to resume a review hold with "rework ticket T-12", a plain trigger that turns an unattended ticket regular, which cannot be undone after pickup | `lifecycle.adoc` § Holds against `SKILL.md`'s take-over rule | name the `, unattended` form |
| F16 | blocking | spec-unclear | — | a rework after a hold during a re-review can drop the human's answer: the answer path applies only when no finding is recorded, and otherwise findings are "the entire scope" (raised from the delegated reviewer's non-blocking) | `procedure-rework.md` step 2 | put a newer `hold answered:` line in scope beside the findings |
| F17 | blocking | correctness | — | `--h` is still stored as the question or the answer (rest of F1) | reproduced: `answer T-001 --h` cleared a real hold | add `--h` |
| F18 | non-blocking | docs-gap | fixed inline | "one that returns to `2-ready/` follows the default again" is false for a ticket that pickup marked `unattended` | `lifecycle.adoc` § Choosing | say "without the field" |
| F19 | non-blocking | spec-unclear | fixed inline | the skill's resource list says to read `unattended.md` only for `, unattended`, but a bare certify routes there | `SKILL.md` | add certify |
| F20 | non-blocking | spec-unclear | fixed inline | `procedure-rework.md` calls the next review scoped, but after a hold it is full | step 6 against `review-protocol.md` §1 | say so in step 6 |
| F21 | non-blocking | spec-unclear | fixed inline | the held and unattended checks run before the ticket is read from the base branch | `SKILL.md` | say to read it there |
| F22 | non-blocking | spec-unclear | fixed inline | a delegated reviewer's `validate ticket` prompt reads as a plain trigger, which would change the ticket | review protocol step 0 | exempt delegated reviewers |
| F23 | non-blocking | docs-gap | fixed inline | every quote at either end of a question is dropped on read, not one | `cli-reference.adoc` | say "quotes" |

Dispositions: fixed inline 6 (F18–F23), folded 0, noted 0, new ticket 0.
cost: estimated L, actual L

- [x] Delegated (step 0), none discarded; `./pickle doctor` clean; build, test, lint, docs-check and acceptance step 2 pass
- [x] Host code-review tool over the fix diff, by the orchestrator; angle 7 delegated, no security finding
- [x] Docs-readability pass: skipped, optional and not run

### Rework fix record — round 2 (commits 787cdca..a12d77a)

- F15: the manual keeps `, unattended` on the trigger when resuming a hold.
- F16: a `hold answered:` line newer than the last move into `5-rework/` is in the rework scope.
- F17: `--h` prints usage; test added.
- Inline: F18–F23.

`just build`, `test`, `lint`, `docs-check` and acceptance step 2 pass.

Review 3, 2026-12-22, scoped to the round 2 fix diff `787cdca..a12d77a`. F15 and F17 closed; F16 closed in `procedure-rework.md` step 2 only.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F24 | blocking | spec-unclear | — | `unattended.md` §5 sends a reworked ticket back to review when the *answer* needs no code change, even with blocking findings still open; it overrides the regular step | `unattended.md` §5 last bullet against `procedure-rework.md` step 2; traced by reading | require that neither the answer nor an open finding needs a change, or point to step 2 |
| F25 | blocking | spec-unclear | — | a hold answer can still be dropped: step 2 puts it in scope, but step 3 fixes "only the listed findings", step 5 records only findings, and a scoped re-review checks only findings and diff (raised from the delegated reviewer's non-blocking, as F16 was) | `procedure-rework.md` steps 3 and 5; `review-protocol.md` §1 and §6a | name the answer in steps 3 and 5 and in the scoped re-review's scope; check the same wording in `tickets-README.md` §5 and `lifecycle.adoc` |

Dispositions: fixed inline 0, folded 0, noted 0, new ticket 0.
cost: estimated L, actual L

- [x] Delegated (step 0), none discarded; `./pickle doctor` clean; build, test, lint, docs-check and acceptance step 2 pass
- [x] Host code-review tool over the fix diff, by the orchestrator; angle 7 delegated, no security finding
- [ ] Acceptance step 3 not repeated since the later skill wording changes
- [x] Docs-readability pass: skipped, optional and not run
- Two rework rounds used in this session, so it stops here.

### Rework fix record — round 3 (commit 95dcad0)

- F24: `unattended.md` §5 defers to `procedure-rework.md` step 2; the code change is skipped only
  when neither the answer nor an open finding needs one.
- F25: a hold answer in scope is now named in `procedure-rework.md` steps 3 and 5, in
  `review-protocol.md` (scoped re-review scope in §1, and §6a), in `tickets-README.md` §5 and in
  `lifecycle.adoc`.

`just build`, `test`, `lint`, `docs-check` and acceptance step 2 pass (`ALL OK`). Acceptance step 3
was run again with this build and both sessions met their expectation: `--quiet` ended in `2-ready/`
with three `(agent decision)` marks and no branch; removing `--shout` set a `hold:` and stayed in
`1-to-do/`.

Review 4, 2026-12-22, scoped to the round 3 fix diff (`95dcad0`). F24 and F25 closed; no blocking
finding.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F26 | non-blocking | spec-unclear | fixed inline | the full review that follows a review hold was not told to check that the answer was carried out | `review-protocol.md` §1, hold bullet | check each `hold answered:` line |
| F27 | non-blocking | spec-unclear | fixed inline | the new §6a sentence can be read as the hold answer recording the commits | `review-protocol.md` §6a | parenthesise the answer |
| F28 | non-blocking | stale-xref | fixed inline | the manual still said a rework covers blocking findings only | `agent-session-workflow.adoc` | add the hold answer |

Dispositions: fixed inline 3 (F26–F28, commit d19a7da), folded 0, noted 0, new ticket 0.
cost: estimated L, actual L

- [x] Delegated (step 0), none discarded; `./pickle doctor` clean (step 0a)
- [x] Implementation audit: build, test, lint, docs-check and acceptance step 2 pass (`ALL OK`); step 3 was run by the authoring session in round 3 (both outcomes as expected) and not repeated by the reviewer
- [x] Host code-review tool at low over the fix diff, by the orchestrator, no finding; angle 7 delegated, no security finding
- [x] Consistency and documentation audits (steps 4, 4a): F28
- [x] Docs-readability pass: skipped, optional and not run
- [x] Governing documents: `DESIGN.md` updated on the branch; the design document's status line stays true until the merge
- [x] Impact sweep: F5 is already recorded in T-155; nothing changes for T-154 or T-156
- [x] Verdict: no blocking finding, `6-done/`

## History

- 2026-12-22 — created (TO DO). source: chat: build step 1 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
- 2026-12-22 — TO DO → READY: plan complete; hold and answer get their own verbs, two design gaps closed
- 2026-12-22 — plan amended inline: applicability gate, 2 blocking (a hold in review left the next review scoped to nothing; acceptance step 3 ran the installed pickle) and 6 small gaps, all fixed in the plan
- 2026-12-22 — READY → IN DEVELOPMENT: picked up
- 2026-12-22 — acceptance step 3: both `claude -p` sessions met their expectation (`--quiet` ended in 2-ready with three `(agent decision)` marks and no branch; removing `--shout` set a `hold:` and stayed in 1-to-do)
- 2026-12-22 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-22 — IN REVIEW → REWORK: review 1: 4 blocking findings (F1-F4)
- 2026-12-22 — REWORK → IN REVIEW: findings fixed
- 2026-12-22 — IN REVIEW → REWORK: review 2: 3 blocking findings (F15-F17)
- 2026-12-22 — REWORK → IN REVIEW: findings fixed
- 2026-12-22 — IN REVIEW → REWORK: review 3: 2 blocking findings (F24, F25); two-round limit reached
- 2026-12-22 — REWORK → IN REVIEW: findings fixed
- 2026-12-22 — IN REVIEW → DONE: review 4 clean; 3 non-blocking findings fixed inline
- 2026-12-22 — merged to main (0674cbb, https://github.com/codcod/pickle/commit/0674cbb)
