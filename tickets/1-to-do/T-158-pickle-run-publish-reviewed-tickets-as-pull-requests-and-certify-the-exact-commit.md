---
id: T-158
title: pickle run: publish reviewed tickets as pull requests and certify the exact commit
project: pickle
depends-on: [T-157]
spawned-by: [T-155]
impact: high
complexity: high
cost: L
---

# T-158 — pickle run: publish reviewed tickets as pull requests and certify the exact commit

## Outcome

After this ships, `pickle run` leaves each finished unattended ticket as an open pull request whose exact commit
passed the project's commands, CI and a second review. You merge the pull requests and answer the held tickets.

## Description

Last of three parts of build step 3 of unattended brine. `tickets/design/2026-12-22-unattended-brine.md` owns the
design; this ticket covers rows 1, 2, 4 and 5 of *The loop* and the section *The certificate*, with
`merge = "human"` as the only accepted value. Row 3, merging, is T-156.

### Scope

- **Pull requests.** The loop pushes the branch from the trusted clone and opens the pull request through `gh`.
- **The certificate**, for one commit: the child's commands in a fresh checkout and sandbox, a clean certifying
  review, every CI check read by the loop with one re-run of a failed one, and a clean merge with `main`.
- **`main` gaining code** is merged into the branch by the loop. A conflict sends the ticket to `5-rework/`.
- **After you merge**, the loop runs the commands on `main`, records the merge and moves the ticket to `6-done/`. A
  failure holds the ticket and stops the run.
- **A pull request closed without a merge** holds the ticket.
- **T-156's trial** counts pull requests merged at the certified commit, so the `run:` lines must carry that commit.

### To settle at refinement

- **The GitHub dependency.** `NOTES.md` § *Field-finding triage (2026-09-20) — messgr dogfooding session review*
  rejected one, on the evidence of a single incident. This ticket overrides that entry and has to record the
  reason there.
- **The ruleset's `require_extra_approval_for_unattributed_changes`** is on in this repository. Its effect on the
  loop's identity is unknown and must be tested.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-26 — created (TO DO). source: chat: split from T-155 at its refinement, decided by the user
