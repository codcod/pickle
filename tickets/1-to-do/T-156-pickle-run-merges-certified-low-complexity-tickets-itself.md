---
id: T-156
title: pickle run merges certified low-complexity tickets itself
project: pickle
depends-on: [T-158]
spawned-by: []
impact: medium-high
complexity: medium
cost: M-L
---

# T-156 — pickle run merges certified low-complexity tickets itself

## Outcome

After this ships, a project that sets `merge = "auto"` gets its certified low-complexity tickets merged
without anyone watching, and a merge that breaks `main` is reverted. All other tickets still wait for you.

## Description

Build step 4 of unattended brine: `merge = "auto"` in `pickle run`.
`tickets/design/2026-12-22-unattended-brine.md` owns the design, in *The certificate* and *Evidence before
automatic merge*.

### Not to be started before the evidence exists

`depends-on:` cannot express this condition, so check it when refining and again at pickup:

1. The replay in T-154 met its threshold: the certifying review finds at least as many recorded `correctness`
   findings as a regular review. **Met on 2026-12-26, by a tie:** 28 of 40 each, accepted by the user. Without
   T-109 F2 it is one short, 26 to 27 (`tickets/retros/2026-12-22-t154-replay.md`).
2. With `merge = "human"`, you merged 10 certified pull requests in a row at the certified commit. The count is
   recorded in `tickets/retros/`.

If either fails, this ticket stays in `1-to-do/`.

### Scope

- **Merge.** Only when `merge = "auto"`, the ticket is `complexity: low`, no protected path changed, and the
  branch rules require at least one check. It uses `gh pr merge --match-head-commit <sha>`, so GitHub refuses
  any other commit.
- **Refusal.** `merge = "auto"` does not start when the probe shows that the sandbox can push or is signed in
  to `gh`.
- **Protected paths.** The `protected` list in `[unattended]`: a pull request that changes the rules its own work is
  judged by always waits for your merge (confirmed by the user on 2026-12-26). The design has the default list. This
  repository must also name `skill/` and `justfile`.
- **Revert.** When the commands fail on `main` after the loop's own merge, it opens a revert pull request and
  merges it once the commands pass on it. The ticket goes to `5-rework/` with a hold, and the run stops.
  Since T-158 a merged pull request counts as merged even after a revert, and merging `main` into the branch can
  remove the reverted change there. So the loop has to record its own revert, and the rework has to restore the
  change first. Otherwise the ticket can be finished without it.
- **README.** § *Is brine right for you?* says brine does not fit if "You want agents to merge on their
  own". That line becomes wrong and changes here.

- **Agent.** T-162 lets `pickle run` use Copilot CLI. The replay in T-154 was measured with Claude Code only, so settle here
  whether `merge = "auto"` is refused with `agent = "copilot"`.

### Expected use in this repository

29 of the 119 done tickets were `complexity: low` and changed no protected path, so about a quarter would have
merged automatically. Ten clean pull requests show, at 95% confidence, only that fewer than about 26% would
have needed a change. A human still cuts every release.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-22 — created (TO DO). source: chat: build step 4 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
- 2026-12-26 — impact sweep (T-154 review): condition 1 is met, by a tie that the user accepted; condition 2 is still open
- 2026-12-26 — T-155 was split: this ticket now depends on T-158, and the `protected` paths moved here (user decisions)
- 2026-12-28 — impact sweep (T-158 review, F14): the README line it changes now reads "You want agents to merge on their own"
- 2026-12-28 — impact sweep (T-158 review 6): § Scope says what a revert needs now that a reverted merge counts as a merge
- 2026-12-28 — refinement stopped, stays in TO DO: condition 2 is not met, 0 of 10 certified pull requests recorded (T-158, which opens them, merged the same day; no ticket here has a `run:` line and `tickets/retros/` has no trial record)
- 2026-12-29 — impact sweep (T-162 refinement): § Scope asks whether automatic merge is allowed with Copilot, which the T-154 replay did not cover
