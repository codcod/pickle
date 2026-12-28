# Unattended brine

Status (2026-12-28): steps 1 and 2 of the build are done (T-153, T-154). Step 3 is built: the preview (T-155) and
the loop up to a clean local review (T-157) are merged, and pull requests with the certificate (T-158) are done and wait for the merge.

A ticket goes through one of two processes. **Regular brine** is today's flow, unchanged and the default.
**Unattended brine** needs no human between filing the ticket and a certified PR, unless the ticket is held.
Low-complexity tickets can also be merged without one. The choice is made per project and can be overridden
per ticket, so both can run on one board.

`pickle run` works through the unattended tickets with nobody watching. It is a deterministic loop in the Go
binary. Each turn reads the board, picks one action, and starts at most one fresh agent session, with a
trigger brine already has ("refine", "implement", "validate", "rework") or the new "certify".
The loop itself pushes, checks CI and merges. Agent sessions never hold a credential that can publish.

A ticket that needs a human gets a `hold:` question, leaves its WIP slot, and the loop moves on to the
next ticket. Automatic merging starts with low-complexity tickets only, and only after the evidence in
*Evidence before automatic merge* exists.

## Choosing the process

| Level | How | Effect |
|---|---|---|
| Project | `process = "regular"` or `"unattended"` in `pickle.toml` | The default for every ticket. A missing key means `regular`, so existing projects do not change. |
| Ticket | "make it a ticket, unattended", or `pickle ticket set T-NNN --process unattended` | An optional `process:` frontmatter field that overrides the project default. |

Both processes use the same tickets, directories, gates, review protocol and board. They differ in who
starts each phase and who approves at each stop:

| | Regular | Unattended |
|---|---|---|
| Starts each phase | You, with a trigger | `pickle run` |
| Decisions during refinement | You | The agent, recorded in the ticket, or a hold |
| Reviews before merge | One, plus one after each rework | The same, plus a certifying review |
| Push and merge | You approve the push, and you merge | The loop pushes. It merges certified low-complexity tickets under `merge = "auto"`, and leaves every other merge to you. |

Four rules keep the two apart on a shared board:

1. **The loop acts only on unattended tickets.** It never moves, reviews or merges a regular one.
2. **A plain trigger takes the ticket over.** "implement ticket T-153" without the word `unattended`, on an
   unattended ticket, first sets it to `regular`. You can do this in any state. The loop fetches `main`
   before each action and before it accepts a session's result. When it sees the change it prints the
   command that fetches the ticket's branch, so you can continue from it, and leaves the ticket alone. It sees the change only once
   your bookkeeping commit is pushed.
3. **Switching to unattended works only in `1-to-do/` and `2-ready/`.** Later states may depend on a branch
   that exists only in your checkout. `pickle ticket set` refuses the switch there.
4. **Pickup writes the process into the ticket,** `regular` included (from T-155 on). Changing the project default later does not affect work
   already in progress. A ticket past `2-ready/` with no `process:` field counts as regular.

Regular tickets count towards the WIP limits. With the default limit of one, a regular ticket in
development or review stops the loop from implementing, and the reverse. A project that mixes both
can set `wip_in_development` and `wip_in_review` to 2, which leaves room for one of each. The board marks
tickets whose process differs from the project default.

## What the human gates do today

Every human stop in regular brine needs a replacement in unattended brine, because the flow depends on
them. The corpus (119 done tickets, `pickle board state --json`, 2026-12-22) shows the risk:

- 45 of 119 done tickets (38%) went through rework at least once, and 13 went through it twice or more.
- Reviews recorded 116 blocking findings. 38 are classed `correctness`; 29 predate the class column.
- 59 of all 152 tickets (39%) were spawned by another ticket.
- PR #54 merged a stale commit: three review rounds were fixed locally and never pushed
  (`NOTES.md` § *T-109 partial merge (2026-08-18)*).

| Human stop today | Unattended replacement |
|---|---|
| Refine step 3: open decisions | The agent decides, and records the choice and the rejected option under *Confirmed design decisions*, marked `(agent decision)`. It holds only for the cases in *When a ticket is held*. |
| Refine step 6: sign-off on a new `depends-on:` | Allowed when the target exists. `board audit` reports a dependency cycle as an error (T-155). |
| Implement step 3: approval of the applicability gate's routing | Non-blocking findings take their default disposition. A blocking finding sends the ticket back to `1-to-do/` once, and holds it the second time. |
| Rework that contradicts a confirmed decision | Hold when a human made the decision. An `(agent decision)` may be changed, with the `plan amended inline:` line the rules already require. |
| Dropping a ticket | Hold, with the recommendation and its reason. An agent never drops a human's ticket. |
| Rework cap (two rounds per invocation) | Three rounds per ticket, then hold. 118 of 119 done tickets needed three or fewer. |
| Publish approval | The certificate (below). |
| Merge | The loop merges the certified commit and no other, or leaves it to you. |
| Cutting a release | Unchanged. A human pushes the tag, so nothing the loop merges reaches users by itself. |

## The loop

The loop keeps no state outside the repository. It derives everything from ticket directories, `## History`
lines, git and the PR, so a crash or Ctrl-C is resumed by running it again. It looks only at unattended
tickets and takes the first row that applies:

| # | Board state | Action |
|---|---|---|
| 1 | In review, and a merged PR contains the branch tip, or the branch adds nothing more to `main` after a merge | Run the commands on `main`, record the merge, move to `6-done/` |
| 2 | In review, and since the last answered hold a PR was closed without a merge, or the branch on the remote was moved back | Hold |
| 3 | In review, certified, and the loop may merge it | Merge |
| 4 | In review, certified, and the merge is yours | Leave it, and look at the next ticket |
| 5 | In review, last review clean, branch tip is the commit that review left | Merge `main` in if it gained code, run the commands, start the certifying review. Then push, open the PR and wait for CI |
| 6 | In review, anything else | "validate ticket" |
| 7 | In rework, fewer than three rounds, review slot free | "rework ticket" |
| 8 | In development (somebody started it by hand) | Move back to `2-ready/` and keep the branch. The loop's own sessions never leave a ticket here, so nothing is counted |
| 9 | Ready, dependencies done and merged, development and review slots free | "implement ticket" |
| 10 | To do, dependencies done and merged, development and review slots free | "refine ticket" |
| 11 | Nothing selectable | Stop, and list open PRs, held and blocked tickets, and any regular ticket that fills a WIP slot |

**A ticket stays in review until its PR is merged**, whoever merges it. The WIP limit therefore also limits
open PRs. If the ticket moved to `6-done/` with its PR open, the loop would build the next ticket from a
`main` without it, and nothing would bring the waiting PR up to date. That matters here: for 76 pairs of
consecutive merged PRs, the later one was replayed without the earlier one, and 35 conflicted outside
`tickets/`, 22 of them in more than `CHANGELOG.md`.

**The PR opens after the certifying review**, decided on 2026-12-28 over opening it first: an open PR with green
checks is then ready to merge. The cost is a repeated certifying review when only CI finds a failure.

**You push a branch that changes `.github/`**, also decided on 2026-12-28. A changed workflow can run with the
repository's secrets as soon as it is pushed, which neither the sandbox nor the `protected` paths prevent. The loop
prints the commands and goes on once the commit is on the remote.

**Row 1 comes first** because it also covers a crash between the merge and its record, and a merge you made
yourself. The loop never merges a PR without reading its state first. An answered
hold settles a merged PR that lacks the rework's commits, and that one closing of a closed PR. Row 5 then opens a
new PR when none is open. An open PR is never settled. A merge that was reverted on `main`
still counts as a merge, decided on 2026-12-28: neither content nor commit messages tell a revert reliably.

**A squash merge is recorded in the branch.** Git cannot tell that `main` has the changes of a squashed or rebased PR.
If the branch goes on after it, the loop first merges the PR's merge commit into the branch, compared with what both
sides have in common, and every later merge is an ordinary one.

**Reviews end.** A review may fix small things inline, which moves the branch tip. The loop records the
commit the review left behind, so those fixes do not call for another ordinary review: the certifying review
reads them. A ticket gets at most ten review sessions, certifying ones included, and is then held. Three
rework rounds use eight, which leaves two for updates from `main`.

**`main` gaining code** means commits that touch anything outside `tickets/`. The loop makes the merge
commit itself and records the new tip. If the merge conflicts, the ticket goes to `5-rework/` with the
conflict as a blocking finding, and that counts as a round.

**Refining needs free slots and comes last.** A plan is written only when nothing can be built, so it
describes the code as it is when work starts. Without the slot condition, one occupied slot would make the
loop refine the whole backlog.

Implementing needs both slots free, because a session that finishes must be able to move its ticket to
review. When the ticket already has a branch, the session continues from it.

Within a row the order is the board's existing order: impact, then cost, then id. There is no new score, so
T-063's rejection stands. The dependency test is the pickup gate already in `internal/move/move.go`,
extracted so that both callers share it.

### What the loop records

After each session, and for each merge, the loop writes one `## History` line that starts with `run:`, for
example `run: review 2 clean, leaves <sha>` or `run: implement failed, attempt 1`. Failed attempts, rework
rounds, review sessions and certificates are counted from these lines alone, starting after the last
answered hold.

Only the loop writes them. It takes the outcome from the session's structured output
(`claude --output-format json --json-schema`) and rejects a session that added or changed such a line. The
ticket text is otherwise open to sessions, so a certificate a session could write would prove nothing.

### One loop at a time

A second loop would read the first one's ticket in development as a dead session. Two locks prevent it: a
file lock in the trusted clone, for one machine, and a lock ref on the remote holding a random id, for
several. The ref is created only if it does not exist. After a crash the same clone recognises its own id
and carries on; any other clone needs `--take-over`.

## One session per phase

Each phase is a separate process that ends when its phase ends. The review is therefore independent of
the author by construction, where today it depends on the orchestrator copying a spawn prompt verbatim
(T-138's live chains show a run where it did not).

The trigger carries one extra word: `implement ticket T-153, unattended`. That word makes the skill read
a new file, `resources/unattended.md`, which holds the replacement table above and one rule: stop at the
end of this phase. Regular brine never reads that file. You can also use the phrase by hand to run one
phase without questions.

After every session the loop checks the result before accepting it:

1. The ticket is in a state this phase may end in.
2. `pickle board audit` reports no errors.
3. The session's own commits on `main` touch only `tickets/`, and move no other ticket.
4. The feature branch contains no `tickets/` path.
5. No ticket switched process, and no `hold:` was cleared. Only you do either. Pickup writing down the
   process a ticket already had is not a switch.
6. No `run:` line was added or changed.
7. After pickup, `## Implementation Plan` changed only together with a `plan amended inline:` line. The plan
   includes the acceptance test, so a session cannot quietly weaken the test it has to pass.
8. A certifying review left the branch tip where it was.

If a check fails, the loop discards that session's work and counts a failed attempt. Two failed attempts
in the same phase hold the ticket.

## The certificate

A commit is certified when all of these hold for the same SHA:

1. **Commands pass.** The loop runs the child's `build`, `test`, `lint` and `docs` commands itself and
   reads the exit codes. It runs them in a new checkout of that SHA, in a new sandbox, because the work clone
   may contain ignored files, caches or tools that a session left there. An agent's claim that they passed
   does not count. A failure sends the ticket to `5-rework/` as a blocking finding.
2. **A certifying review is clean** (below).
3. **CI is green.** Every check the branch rules require is present, and every check that ran has passed,
   required or not. A required check that is missing is not a pass. A failed check is re-run once, because
   the red `goreleaser-check` run on PR #111 was an HTTP 503. If it is still red, the ticket goes to
   `5-rework/` with the check recorded as a blocking finding.
4. **The PR merges cleanly**, and `main` has gained no code since the review.

The loop may merge a certified commit when `merge = "auto"`, the ticket is `complexity: low`, no protected
path changed (next section), and the branch rules require at least one check. Otherwise the PR waits for you.

The merge uses `gh pr merge --match-head-commit <sha>`, so GitHub refuses any other commit. That closes
the PR #54 failure.

After any merge the loop runs the commands again on `main`. If they fail, the ticket goes to `5-rework/`
with a hold and the whole run stops. When the loop made the merge, it also opens a revert PR and merges it
once the commands pass on it. The rework then starts by restoring the reverted change.

### The certifying review

The certifying review is a second full review in a new session. It leaves the branch unchanged and records
its non-blocking findings as `noted`. It exists for two reasons: the first review still fixes small things
inline (324 of 720 non-blocking findings so far) and something has to read the result, and in unattended
brine an agent wrote the plan that the first review checks against.

A second pass by the same kind of reader with the same instructions would share the first one's blind spots,
so it differs in three ways:

- **It judges against the ticket's Outcome and Description.** It reads the plan last. An `(agent decision)`
  is a claim to test, not an authority. A decision a human made still binds it.
- **It uses the other hunt.** The first review runs the protocol's angle hunt; the certifying review runs the
  host's code-review tool, when there is one. Before the angle hunt existed, 10 of the 11 such runs whose
  result could be classified reported a bug after a brine review (34 runs in all, T-137).
- **Any `correctness` finding blocks**, whatever its severity. It also checks that the `complexity` grade
  fits the diff, since an agent may have set it and it decides who merges.

A session started with `claude -p` can run that tool: one run on a scratch repository did (Claude Code 2.1.354,
2026-12-22), with the `Skill` and `Agent` tools allowed on the command line.

The protocol already says that a decision does not excuse a bug. That rule was added after T-137's smppai
replay, where the reviewer saw messages being acknowledged and dropped but classed it `design` because the plan
asked for it. The same replay missed the real review's blocking finding and three other known bugs, and it
has not been repeated with the new rule.

## Trust boundary

Sessions run code and read the web without a human approving each command, so the design assumes a
session can go wrong.

- **Two clones.** Sessions work in a work clone, made afresh for each session, whose only remote is a local
  trusted clone. Nothing a session does reaches `main` before its result is accepted. The loop
  fetches commits by SHA into the trusted clone and pushes from there. It never runs git hooks, git
  config or project commands from the work clone outside the sandbox. The trusted clone is mounted read-only
  in the sandbox. Your own checkout is not used.
- **A sandbox prefix.** `sandbox` in `pickle.toml` is a command prefix, for example a `docker run` line.
  Agent sessions and project commands both run behind it. While it is empty, `pickle run` refuses to start;
  `["env"]` is the deliberate way to run without isolation (decided on 2026-12-26).
- **A probe.** At startup the loop tries `git push --dry-run` to the real remote and `gh auth status` from
  inside the sandbox. If either succeeds, `merge = "auto"` is refused, and `merge = "human"` starts with a
  warning.
- **Protected paths.** A PR that changes the rules its own work is judged by is certified and left
  open for a human to merge. The default list is `.github/`, `pickle.toml`, `AGENTS.md`, `CLAUDE.md` and the
  installed skill directory.

GitHub cannot be the backstop in this repository. The `protect main` ruleset lets the admin role bypass
it. #109 merged after the required `goreleaser-check` had failed, and #111 merged before it finished. The
loop also needs that bypass, because bookkeeping commits go straight to `main`. This is why the loop reads
every check itself.

## When a ticket is held

`hold: "<question>"` is a new frontmatter field, written with `pickle ticket hold T-NNN "<question>"`.
The loop skips held tickets in every row.

**A hold frees the WIP slot.** WIP counts every ticket in a directory, so with a limit of one a ticket held
in development or review would stop the whole loop. Setting the hold therefore also moves the ticket: from
`3-in-development/` to `2-ready/`, and from `4-in-review/` to `5-rework/`. Both moves exist today, and
neither target has a WIP limit. The branch and any open PR are kept. In other states the ticket stays where
it is. `5-rework/` requires a non-empty `## Review`, so a hold set before any finding is recorded writes the
question there too. A held ticket cannot move forward until it is answered.

`pickle ticket answer T-NNN "<text>"` clears the hold and records the answer in `## History`. The next
session reads it, and the caps start again from zero.

A session sets a hold when:

- the choice cannot be undone after release: a removed or changed CLI flag, config key or JSON field;
- the work would contradict a decision a human confirmed, or an entry in `NOTES.md` § *Rejected outright, so
  they are not re-proposed*;
- the ticket involves credentials, deleting user data, or spending money;
- the ticket should be dropped, split, or has nothing to build (an umbrella).

The loop sets it when a cap is reached, when you close a PR without merging it, when `main` fails after a
merge, and on every ticket a session files. Without that last rule the loop would feed itself: 39% of tickets
here came from other tickets.

## Configuration

```toml
process = "regular"    # default for tickets without a `process:` field; or "unattended"

[unattended]           # how unattended tickets run; needed only if you use them
merge = "human"        # "human": stop at a certified, open PR. "auto": merge it if complexity is low.
sandbox = []           # command prefix for sessions and project commands
protected = [".github/", "pickle.toml", "AGENTS.md", "CLAUDE.md", ".agents/skills/brine/"]
```

The loop reads this from `main`, never from a feature branch. Without the `[unattended]`
section, `pickle run` refuses to start, whatever `process` says. Limits are flags: `--max-tickets`,
`--budget` (per session, passed to `claude --max-budget-usd`) and `--timeout`. `--dry-run` prints the next
action and the held list. No model is pinned, per `NOTES.md` § *Decisions constraining any future ticket in
this theme*.

In this repository the skill directory is a link to `skill/`, and `justfile` defines the commands, so the
list must name both.

## Where the loop runs

Your own machine for version 1, decided on 2026-12-26. GitHub Actions stays a possible later host; it would
replace part of the trust boundary.

| | Own machine | GitHub Actions |
|---|---|---|
| Runs while you are away | Only while the machine is awake | Yes, on a schedule or an event |
| Isolation | Two clones, a sandbox prefix and a probe, all to be built | A new virtual machine per job, with token permissions set per job |
| One loop at a time | The two locks above | A concurrency group |
| Credentials | Your `gh` and Claude sign-ins; the first stays outside the sandbox | A GitHub App or personal token as well, because pushes with the default token do not start CI runs; Claude's credential as a repository secret |
| Shape of a turn | One process | Agent work and publishing in separate jobs that hand over commits, at most 6 hours each |
| Setup per project | `pickle.toml` | Workflow files in every project |

The own machine wins for version 1 because you still merge every PR during the trial, so a sleeping laptop
delays work without losing any. The loop keeps its state in the repository, so moving it later does not
change the flow. The Actions column comes from GitHub's documentation
([token](https://docs.github.com/en/actions/concepts/security/github_token),
[limits](https://docs.github.com/en/actions/reference/limits)); nothing was tried.

## Costs and limits

- **About five sessions per ticket**, estimated from past rework: refine, implement, review and certify,
  plus 0.53 rework rounds of two sessions each. Extra rounds caused by the certifying review are not
  included.
- **Most merges stay human in this repository.** Of 119 done tickets, 29 were `complexity: low` and changed
  no protected path, so about a quarter would have merged automatically. About half changed `skill/`,
  `.github/`, `pickle.toml`, `justfile`, `AGENTS.md` or `CLAUDE.md`. Other projects should see far fewer of
  those, since most of this repository's product is the skill. Emptying `protected` removes the stop and the
  protection.
- **A PR waiting for you stops new work.** With `wip_in_review = 1` the loop implements nothing until you
  merge or close it. A higher limit allows more open PRs and brings more conflicts and repeated certifying
  reviews.
- **Held tickets pile up.** Every ticket a session files waits for you to release it, and at the past rate
  that is about two for every five tickets.
- **A misworded ticket gets built as worded.** The applicability gate tests whether a ticket is worth
  doing, but no step asks its author what they meant.
- **A mixed board has two writers on `main`.** You and the loop both push bookkeeping commits, so you pull
  before each trigger, and the loop retries its own commit on top of yours. If `BOARD.md` conflicts, it is
  regenerated with `pickle board sync`, never merged. A regular PR that you merge also voids the certificate
  of an open unattended one.
- **Version 1 is limited** to the `in-tree` layout, Claude Code, GitHub, and one ticket at a time.
  Children with `rick = true` are skipped, because rick's approvals are human by design (T-075, invariant 1).

## Evidence before automatic merge

`merge = "auto"` is not built until two measurements exist. Both go in `tickets/retros/` with their scripts.

1. **Replay.** Check out past branches as they stood before a rework round. Run the certifying review and, in
   a separate session, a regular brine review on each, and count how many of the recorded `correctness`
   findings each one finds. Threshold: the certifying review finds at least as many as the regular review.
   Every miss is listed. T-137's replays are the precedent, and this needs no new tickets.
2. **Trial with `merge = "human"`.** Count certified PRs that you merge at the certified SHA. Threshold: 10 in
   a row. PRs of any complexity and on protected paths count.

This evidence is modest. The replay shows that the gate is no worse than today's review, not that it finds
everything, and it runs on plans a human approved. Ten clean PRs show, at 95% confidence, only that fewer than
about 26% would have needed a change. Two limits compensate: only low-complexity tickets merge automatically,
and a human still cuts every release.

A stricter bar was considered: every recorded `correctness` finding, and 20 PRs in a row, which would lower
26% to about 14%. T-137's smppai replay already fails the first part. The second would take most of a quarter
here: 15 PRs merged in October and November 2026, not counting Dependabot's.

The trial needs a project with a backlog. This board has three open tickets. If all three were set to
unattended, T-075 would be selected first and held as an umbrella, which leaves T-078 and T-079.

## Build order

1. **The choice, and unattended mode in the skill.** The `process` key and field, the takeover and switching
   rules, `resources/unattended.md` with the certifying review, the `(agent decision)` mark, the `hold:` field
   with its moves and `ticket answer`, the board marks, and payload wording that makes "merging is always the
   human's" the rule for regular brine rather than for every ticket. Useful alone: one phase can be run with
   `claude -p`.
2. **The replay**, as a retro. It needs only step 1, and a failure here changes the certifying review before
   the loop is built around it.
3. **`pickle run` with `merge = "human"`.** Selection, `run:` lines, locks, clones, sandbox and probe, session
   checks, commands, PR, CI, certifying review, the check of `main` after a merge. Split on 2026-12-26 into the
   selection with `--dry-run` (T-155), the sessions up to a clean local review (T-157), and pull requests with the
   certificate (T-158).
4. **`merge = "auto"`** (T-156). Merge, revert and the `protected` paths. Starts after both thresholds are met.

Step 3 overrides the entry in `NOTES.md` § *Field-finding triage (2026-09-20)* that rejected a GitHub
dependency; there the evidence was one incident, and here the loop cannot work without it. Step 4 makes the
README line "You want agents to push and merge on their own" wrong, so it changes that section too.

## Alternatives rejected

- **A second flow, `flow = "brine-unattended"`.** The `flow` key selects a state machine, and both processes
  use the same one. It is also set for the whole project, so one board could not hold both.
- **A project setting only.** One risky ticket would then force the whole project back to regular brine.
- **One long agent session that runs the flow itself** (a `/loop` prompt). It needs no Go code, but the
  agent that wrote the code would also decide that it may merge, and would hold the credential to do it.
- **GitHub auto-merge.** It waits only for required checks, and knows nothing about reviews in the ticket.
- **A separate plan-review gate.** The applicability gate at pickup already does this in a fresh sub-agent,
  with 4 to 5 blocking results in 44 runs (`NOTES.md` § *Session review and the 1.x release plan*).
- **Parallel tickets.** The WIP limit is one, and concurrent PRs have already caused a forced rebase
  (`NOTES.md` § *Field-finding triage (2026-09-20)*).
- **A new "certified" status directory.** A dated History line carries the same fact without changing the
  state machine.

## Open checks

- Closed on 2026-12-28: the ruleset's `require_extra_approval_for_unattributed_changes` concerns PRs that Copilot opens
  without a person, and has no effect when no approval is required, as here (GitHub's documentation, not tried).
- Claude Code's sign-in inside a container: the token variable is read there (tried on 2026-12-26 with a made-up
  token). A run with a real one is part of T-157's acceptance test.
