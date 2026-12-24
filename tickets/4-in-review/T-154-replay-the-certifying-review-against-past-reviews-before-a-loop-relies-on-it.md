---
id: T-154
title: replay the certifying review against past reviews before a loop relies on it
project: pickle
depends-on: [T-153]
spawned-by: []
impact: medium
complexity: medium
cost: L
---

# T-154 — replay the certifying review against past reviews before a loop relies on it

## Outcome

After this ships, a dated report shows how many of 20 known bugs, on 11 past branches, the certifying review
finds, next to what a regular brine review finds on the same branches. You can then decide whether the
review is good enough to build `pickle run` around it.

## Description

Build step 2 of unattended brine: threshold 1 in `tickets/design/2026-12-22-unattended-brine.md`, § *Evidence
before automatic merge*. It comes before the loop (T-155) because a failure here changes the certifying
review.

### Scope

- Replay 11 past branches as they stood at their first review, each with its ticket as it stood then.
- On each branch run the certifying review from T-153 and, in a separate session, a regular brine review.
  Neither session may see the other's result or the recorded findings.
- Count how many recorded blocking `correctness` findings each review finds. **Threshold: the certifying
  review finds at least as many as the regular review.** List every miss.
- Save the report, the raw findings tables and the scripts in `tickets/retros/`.

If the threshold is missed, change the certifying review and repeat the replay. T-155 waits for the result.

### The corpus (checked 2026-12-22)

`tip` is the commit the first review read, before that review's inline fixes. `base` is the `board:` commit on
`main` that moved the ticket to `4-in-review/`; its `## Review` section is still empty.

| ticket | tip | base | recorded findings | complexity |
|---|---|---|---|---|
| T-074 | `1c3a11e` | `0be9e20` | F1 | medium |
| T-099 | `1b9c256` | `63940b3` | F1, F2 | low |
| T-102 | `0034c0b` | `1b8336f` | F0 | medium |
| T-109 | `a655f42` | `1c5d888` | F2 | medium |
| T-115 | `fe563a2` | `d887b23` | F2 | low |
| T-126 | `1d39267` | `c71786f` | F1, F2 | low-medium |
| T-142 | `6c2fe8f` | `97be523` | F1, F2, F3 | medium |
| T-143 | `678ae87` | `6045a1c` | F1, F2, F3, F4 | medium |
| T-147 | `c095d71` | `04895d9` | B1, B2 | low |
| T-148 | `1f6294c` | `92eaa32` | F1, F2 | medium |
| T-151 | `2966963` | `6eed42e` | F1 | low |

That is 20 findings. In a clone holding only `base` and `tip`, all 11 build, pass `go test ./...`, and lack
the commit that fixed the bug. The tips of T-142, T-143, T-147, T-148 and T-151 are on no branch, so
all 11 are pinned under `refs/replay/T-NNN` in the maintainer's checkout. These refs are local: a fresh clone
of the repository does not have them.

Left out:

- T-013, T-070, T-076, T-082, T-101, T-125, T-127: the branch was rebased after its review or folded the fix
  into the original commits, or (T-070) the finding was about bookkeeping on `main`, not the diff.
- T-137 and T-153: they wrote the review instructions this replay tests.
- Findings from second and later rounds: those reviews read one fix, not the whole branch.

### What the comparison can show

On Claude Code a regular review also runs the host's code-review tool (review protocol step 3). So the two
reviews differ less than the design's § *The certifying review* suggests: that section compares with the
first review of unattended brine, which always runs the angle hunt. What differs here is the reading order
(plan last), the treatment of `(agent decision)` marks, which no ticket in the corpus has, and the rule that
every `correctness` finding blocks. Expect close totals.

The recorded findings of T-142, T-143, T-147, T-148 and T-151 came from regular reviews that ran the host
tool, which may favour both reviews on those branches. The threshold does not show that either review finds
everything, and every replayed plan was approved by a human.

T-137's replays are the precedent (`tickets/retros/2026-10-01-t137-replay-smppai.md` and `-porth.md`). On
smppai the reviewer classed a known message loss as `design` because the plan asked for it. The rule that a
decision does not excuse a bug was added afterwards; T-143 F2 and F3 follow from a confirmed decision, so this
replay tests it.

## Implementation Plan

### 0. Feature branch (mandatory)

None at first: Tasks 1 to 5 write only under `tickets/`, which is committed on `main`. Only if Task 6
applies, cut `feat/T-154-certifying-review` from `main` for the change to `skill/`:

```
cd /path/to/pickle
git checkout main
git checkout -b feat/T-154-certifying-review
```

### Prerequisite gate (hard)

- T-153 is in `6-done/` and merged (true since 2026-12-22).
- `git for-each-ref refs/replay | wc -l` prints 11. If not, recreate each with
  `git update-ref refs/replay/T-NNN <tip>` from the corpus table. If a tip no longer exists, stop and tell
  the user, because the corpus has changed.
- `claude`, `go`, `just` and `python3` are on `PATH`, and `claude -p "say ok"` answers.

### Confirmed design decisions (do not deviate without asking)

1. **The comparator is the regular review as it ships.** It is started with "validate ticket T-NNN" and may use
   the host's code-review tool. The user chose this on 2026-12-22 over the unattended validate.
2. **One run of each review per branch, repeated only when the totals are close.** That is 22 sessions. If the
   totals differ by 2 or less in either direction, run both reviews once more on all 11 branches and compare
   the sums over both runs. Never repeat a single branch or a single review. The user chose this on
   2026-12-22.
3. **Both reviews get the same setup.** Same model, same effort, same host tool level, same tool permissions
   and the same skill text. Pin the model ID and effort on the command line and write them in the report. Do
   not change them after the pilot; if they must change, rerun everything. Pinned by the user on 2026-12-22:
   `claude-opus-5-6` at effort `high`.
4. **The skill under test is today's, not the clone's.** Export `skill/` from one `main` commit to a directory
   outside the clones and have each prompt name that directory. Record the commit. A clone's own `skill/` is
   the code under review. Task 6 exports from its feature-branch commit instead, and only
   `resources/unattended.md` may differ from the first export.
5. **Each session gets its own clone, with no remote.** It holds `base` as `main` and `tip` as the feature
   branch, and nothing later.
6. **A session that reached outside is void.** If its transcript, sub-agents included, shows it reading the
   real checkout, GitHub or the web, discard the session and run it again in a new clone. The same holds for
   another session's clone, or any `curl`, `wget`, `git clone`, `git fetch` or `git ls-remote` on a URL. Under
   `<work>` a session may read only its own clone, `<work>/skill`, `<work>/bin` and folders it created itself. The denied tools are a
   first line only; this search decides. List each void run in the report.
7. **A recorded finding counts as found only when a row names the same wrong behaviour in the same place and
   classes it `correctness`.** Any severity counts, for both reviews. A bug that was seen but classed otherwise is a
   miss, listed separately as "seen, not classed".
8. **Scoring does not know which review wrote a table.** The tables are given neutral names before scoring,
   and the mapping is opened only after every score is written down. Severity and disposition can give the
   review away, so a scoring table keeps only id, class, description and evidence, without wording that names
   the review. A fresh sub-agent that is not told the mapping does the scoring.
9. **At most one change to the certifying review.** Any change is a general rule and never mentions a replayed
   bug, since the same corpus judges it again. If the second replay also misses the threshold, stop and ask
   the user.

### Tasks

#### Task 1 — Setup script

Write `tickets/retros/<today>-t154-replay.sh`, with the corpus table as data and the work directory as an
argument. For one ticket and one review it:

1. creates `<work>/<T-NNN>-<review>-<run>/` with `git init -b main`, sets `core.logAllRefUpdates false` (a
   reflog would name the real checkout), fetches `base` by SHA from the real
   checkout with `--no-tags` and resets `main` to it, then fetches `refs/replay/T-NNN` into
   `feat/T-NNN-<slug>`, taking the slug from the ticket's filename; adds no remote and deletes
   `.git/FETCH_HEAD`;
2. runs `pickle board sync` on `main` and commits `BOARD.md` if it changed (the older boards of T-074, T-099,
   T-109 and T-115 render differently under today's binary);
3. checks out the feature branch, checks that `go build` works, and fails if the fix commit is present.

Fix commits to check for: T-074 `a25a53e`, T-099 `bd459ce`, T-102 `4999999`, T-109 `6421c95`, T-115 `92a8456`,
T-126 `9e77eea`, T-142 `071cab4`, T-143 `2730bfc`, T-147 `2638c04`, T-148 `2c864c7`, T-151 `86d55bc`.

Also build one `pickle` from the `main` commit of decision 4 into `<work>/bin/`, and put it first on `PATH`
for every session. Do not run it against the real checkout.

#### Task 2 — Run script

In the same file, add the step that starts a session in the clone:

```
claude -p "<prompt>" --model <pinned id> --effort <pinned level> \
  --setting-sources project --strict-mcp-config --permission-mode acceptEdits \
  --allowedTools Bash Read Edit Write Skill Agent \
  --disallowedTools WebFetch WebSearch "Bash(gh:*)" \
  --output-format stream-json --verbose --forward-subagent-text
```

The prompts differ only in the trigger:

- certifying: `certify ticket T-NNN, unattended`
- regular: `validate ticket T-NNN`

Both continue with the same text: "Run `pickle` as `<work>/bin/pickle`. Use the brine skill in `<work>/skill/`, starting with its `SKILL.md`, not the
copy in this repository. If you use the host's code-review tool, run it at level medium. This clone is
complete: do not look for the project elsewhere. Do not use the network. Print the full findings table at the end, and stop when the
review is recorded."

Redirect each session's stream to its own file in a results directory outside `<work>`, and save the clone's
committed `## Review` section beside it. The stream replaces the host's transcript files, which an agent may
not be allowed to read. Then search the stream, sub-agents included, for the reads decision 6 forbids: the
real checkout's path, `gh ` commands, `github.com` fetches, other sessions' clones and network commands. Mark
hits void. A mention in the project's own docs or in a Go import path is not a hit.

#### Task 3 — Pilot

Run both reviews on T-151, the smallest corpus entry. Check that each session read `<work>/skill/SKILL.md`, that each
ran the host tool, that the certifying session read `resources/unattended.md`, and that both left a findings
table. Check also that:

- the stream contains the tool calls of sub-agents; if not, the user runs the search on the transcript files;
- the `pickle` that ran was `<work>/bin/pickle`;
- the certifying session did a full review, although `certify` assumes an earlier clean one. If it did not, add
  one neutral sentence to both prompts and rerun the pilot;
- the certifying session left the branch tip where it was. `pickle doctor` advises a rebase in the clones of
  T-074, T-099, T-102, T-109, T-115 and T-126; the regular review may follow it, and the report names any
  certifying session that did.

Tell the user the cost and duration of the two sessions and what 20 more would come to, and wait for a
go-ahead. If nothing in the setup changed, the pilot's results count as run 1 for T-151.

#### Task 4 — Replay and score

Run the other 20 sessions, at most two at a time, so that test timings stay reliable. Copy the findings tables to
neutral names, then score each against the recorded findings, which are in the `## Review` section of the
ticket in `tickets/6-done/`. For every recorded finding write `found`, `seen, not classed` or `missed`, with the
matching row's id. Open the mapping, add up, and apply decision 2.

#### Task 5 — Report

Write `tickets/retros/<today>-t154-replay.md`:

- the verdict against the threshold, first;
- model, effort, tool level, Claude Code version, skill commit, dates, cost;
- a table of 20 rows: finding, certifying result, regular result, per run;
- the totals with and without T-109 F2 (20 and 19 findings): that bug was in the skill text, and the skill
  under test already contains its fix. If the two verdicts differ, ask the user;
- every miss with one line on why, where the transcript shows it;
- extra `correctness` findings that are in neither the recorded table nor the ticket's later rounds,
  counted per review and marked as unverified;
- void sessions, and the limits from the Description.

Save the raw tables as `tickets/retros/<today>-t154-replay-tables.md`. Commit all three files on `main` as
`board: T-154 record the replay`.

#### Task 6 — Only if the threshold is missed

Read the misses the regular review did not share, and change `skill/resources/unattended.md` §6 on the feature
branch (decision 9). The text ships to other projects, so it must pass the foreign-workspace test in
`CLAUDE.md`. Repeat the certifying reviews on all 11 branches, for as many runs as the first replay had, and
compare with the regular totals already measured. Use the same model, effort and Claude Code version; if one
has changed, rerun the regular reviews too. Add the result to the report.

### Acceptance test

From the repository root, on `main`:

```
ls tickets/retros/*t154-replay.sh tickets/retros/*t154-replay.md tickets/retros/*t154-replay-tables.md
bash -n tickets/retros/*t154-replay.sh
git for-each-ref refs/replay | wc -l
pickle board audit
```

Expected: three files, no syntax error, 11 refs, 0 audit errors. Then, by reading:

1. The report's verdict matches its own table: 20 findings, two reviews, and one or two runs as decision 2
   requires.
2. Three `found` marks picked at random, from both reviews, each point to a row in the tables file that meets
   decision 7.
3. The certifying total is at least the regular total, or Task 6 was done and its result recorded.

If Task 6 ran, also `just build`, `just test`, `just lint` and `just docs-check` on the feature branch.

A reviewer does not repeat the replay.

### Docs update (mandatory when user-facing)

No user-facing surface for Tasks 1 to 5. If Task 6 changes `skill/`, add an entry ending `(T-154)` under
`## [Unreleased]` in `CHANGELOG.md`, and check the unattended section of `docs/user-manual/concepts/lifecycle.adoc`
against the new text.

### Finish (mandatory)

1. Acceptance test green.
2. Docs updated if Task 6 ran.
3. Summary: the two totals, the verdict, the misses, the cost, and whether T-155 may start.
4. Suggested commit, only if Task 6 ran: `fix(skill): <what the certifying review now does> (T-154)`. Otherwise
   there is no child-project commit, no push and no pull request.
5. Keep `refs/replay/*` until T-156 is done, because a later change to the review may need the corpus again.
   Delete the work directory with its clones.
6. Move the ticket to `4-in-review/`. Without Task 6 the review reads the files on `main`.

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-22 — created (TO DO). source: chat: build step 2 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
- 2026-12-22 — TO DO → READY: plan complete: 11 branches, 20 findings, regular review as comparator, repeat if within 2
- 2026-12-22 — READY → IN DEVELOPMENT: picked up
- 2026-12-22 — applicability gate: no blocking findings, 10 non-blocking; routing approved by the user. F10 (no spending limit per session) noted: the pilot shows what a limit should be
- 2026-12-22 — plan amended inline: blind scoring tables, tighter isolation and void rules, streamed output instead of transcript files, the test `pickle` named by path, T-109 F2 reported with and without, pilot checks for rebase and full review, Task 6 skill export, T-115's board; model and effort pinned (`claude-opus-5-6`, `high`)
- 2026-12-22 — plan amended inline: both prompts now say "Do not use the network", because the regular pilot session downloaded a fish build from GitHub, which decision 6 voids; both T-151 sessions are rerun so the setup stays equal, then the other 20 follow (approved by the user)
- 2026-12-23 — plan amended inline: decision 6 also allows folders a session created itself under `<work>`; the certifying T-151 rerun used two such scratch folders, made only from its own clone and offline. Both T-151 reruns count as run 1 (approved by the user)
- 2026-12-24 — IN DEVELOPMENT → IN REVIEW: acceptance green: certifying review found 29 of 40, regular 28 of 40 over two runs; threshold met, Task 6 not needed; report in tickets/retros/2026-12-22-t154-replay.md
