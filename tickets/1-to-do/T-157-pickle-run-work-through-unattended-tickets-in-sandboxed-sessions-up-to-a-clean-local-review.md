---
id: T-157
title: pickle run: work through unattended tickets in sandboxed sessions up to a clean local review
project: pickle
depends-on: [T-155]
spawned-by: [T-155]
impact: high
complexity: high
cost: L
---

# T-157 — pickle run: work through unattended tickets in sandboxed sessions up to a clean local review

## Outcome

After this ships, `pickle run` works through the unattended tickets by itself on your machine: it refines,
implements, reviews and reworks them in sandboxed agent sessions, and stops at each ticket whose last review is
clean. You publish those branches yourself.

## Description

Second of three parts of build step 3 of unattended brine. `tickets/design/2026-12-22-unattended-brine.md` owns the
design; this ticket covers *What the loop records*, *One loop at a time*, *One session per phase*, *Trust
boundary* and the limits under *Configuration*. T-155 supplies the selection, and T-158 publishes the result.

### Scope

- **Sessions.** One fresh `claude -p` session per phase, started with the trigger and `, unattended`, and the
  eight checks before its result is accepted. A rejected result is discarded and counts as a failed attempt.
- **State in the repository only.** `run:` History lines that only the loop writes, and the limits counted from
  them since the last answered hold: two failed attempts per phase, three rework rounds and ten review sessions.
  Reaching a limit holds the ticket. So does every ticket a session files.
- **One loop at a time.** A file lock in the trusted clone, and a lock ref on the remote with `--take-over`.
- **Trust boundary.** Two clones, the `sandbox` command prefix in `[unattended]`, and the startup probe, which
  only warns while `merge = "human"`.
- **Bookkeeping.** The loop fetches `main` before each action and pushes its bookkeeping commits, retrying on top
  of the user's. `BOARD.md` is regenerated, never merged.
- **Flags.** `--max-tickets`, `--budget` and `--timeout`. `pickle run` without `--dry-run` starts working.

Version 1 covers the `in-tree` layout, Claude Code and one ticket at a time, on the user's own machine (decided on
2026-12-26). It creates no pull request.

### To settle at refinement

- **Claude Code's sign-in inside a container** is untested. Try it first, because the sandbox depends on it.
- **A ticket with a clean review stays in `4-in-review/`,** so with the default WIP limit the loop stops there until
  you publish and merge it. Decide what `pickle run` prints then.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-26 — created (TO DO). source: chat: split from T-155 at its refinement, decided by the user
