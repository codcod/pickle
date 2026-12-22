---
id: T-155
title: pickle run: take unattended tickets from the backlog to a certified pull request
project: pickle
depends-on: [T-153, T-154]
spawned-by: []
impact: high
complexity: high
cost: L-XL
---

# T-155 — pickle run: take unattended tickets from the backlog to a certified pull request

## Outcome

After this ships, `pickle run` works through the unattended tickets by itself: it refines, implements,
reviews and reworks them, and leaves each one as an open pull request whose exact commit passed the project's
commands, CI and a second review. You merge the pull requests and answer the questions on held tickets.

## Description

Build step 3 of unattended brine: the loop, with `merge = "human"` as the only accepted value.
`tickets/design/2026-12-22-unattended-brine.md` owns the design. This ticket covers its sections *The loop*,
*The certificate*, *Trust boundary*, *Configuration* and *Where the loop runs*, and the session checks in *One
session per phase*.

### Scope

- **Selection.** The 11-row table, with the board's existing order inside a row. The pickup gate in
  `internal/move/move.go` is extracted so that the loop and `pickle ticket move` share it. Dependency cycles
  are rejected.
- **State in the repository only.** `run:` History lines that only the loop writes, and the limits counted
  from them: two failed attempts per phase, three rework rounds and ten review sessions per ticket.
- **One loop at a time.** A file lock, and a lock ref on the remote with `--take-over`.
- **Sessions.** One fresh `claude -p` session per phase, and the eight checks before its result is accepted.
- **Trust boundary.** Two clones, the `sandbox` prefix, the startup probe and the `protected` paths.
- **The certificate.** The commands in a fresh checkout, the certifying review, every CI check read by the
  loop, and a clean merge with `main`.
- **Pull requests.** The loop pushes and opens them through `gh`. After you merge one, it runs the commands on
  `main`; a failure holds the ticket and stops the run.
- **Holds set by the loop**: a limit reached, a pull request closed without a merge, a failure on `main`, and
  every ticket a session files.
- **Configuration and flags.** The `[unattended]` section, `--max-tickets`, `--budget`, `--timeout` and
  `--dry-run`. `merge = "auto"` is refused until T-156.

Version 1 covers the `in-tree` layout, Claude Code, GitHub and one ticket at a time. Children with
`rick = true` are skipped (T-075, invariant 1).

### To settle before refinement ends

- **A started ticket can become unattended again (T-153 review, F5).** A ticket picked up as regular has no
  `process:` field. After a hold or a move back to `2-ready/` it follows the project default, so a default
  changed in the meantime hands it to the loop although its branch may exist in one checkout only.
- **Where the loop runs.** The design proposes your own machine for version 1. GitHub Actions would replace
  part of the trust boundary, so the plan cannot be written before you decide.
- **Protected paths.** The design assumes that a change to brine's own rules always waits for your merge.
- **The GitHub dependency.** `NOTES.md` § *Field-finding triage (2026-09-20) — messgr dogfooding session
  review* rejected one, on the evidence of a single incident. This ticket overrides that entry and has to
  record the reason there.
- **Size.** This is the largest of the four steps. Split it only into parts that can be built and reviewed
  alone (rules §3), for example selection with `--dry-run` first.

### Untested assumptions

- Claude Code's sign-in inside a container.
- The effect of the ruleset's `require_extra_approval_for_unattributed_changes` on the loop's identity.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-22 — created (TO DO). source: chat: build step 3 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
- 2026-12-22 — folded in F5 from the T-153 review: a started ticket returning to `2-ready/` follows the project default again
