---
id: T-170
title: pickle run --check reports everything that still keeps the loop from starting
project: pickle
depends-on: []
spawned-by: []
impact: medium-high
complexity: medium
cost: M
---

# T-170 — pickle run --check reports everything that still keeps the loop from starting

## Outcome

After this ships, `pickle run --check` lists everything that still keeps `pickle run` from starting in a
project, each with how to fix it. It starts no agent session and changes nothing in the repository.

## Description

Setting a project up for `pickle run` is trial and error, because no command says what is still missing.

**What happens today (read in the code on 2026-12-30, not run).**

- `pickle run` returns at the first problem, so each attempt shows one. `Run` in `internal/run/loop.go` checks
  GitHub access, the configuration on the base branch, the skill and the sandbox's tools one after another.
- It checks the sandbox only after it has taken the lock on the remote (`lockRemote`, then `checkTools`).
- `pickle run --dry-run` checks the local `pickle.toml` (`run.Supported`) and the board. It does not look at `gh`, the
  sandbox, the skill or what is pushed. The comment on `runRun` in `internal/cli/run.go` still says that "a project that
  passes the preview is set up".
- An outdated skill is not noticed. `Run` checks that the skill's `SKILL.md` exists on the base branch, not that the
  skill has `resources/unattended.md`. The manual admits this ("`pickle run` does not check that").
- Empty `build`, `test`, `lint` or `docs` commands are skipped silently, although certification relies on them.

**Expected behaviour.**

- `pickle run --check` runs every check it can and prints all results in one go, each failure with its fix. A check
  that depends on a failed one is shown as not checked, not as passed.
- It covers what `pickle run` refuses today: the configuration (`[unattended]`, `sandbox`, layout, a single child at
  `.`), GitHub access, the skill and the sandbox's tools and versions. It also reports a skill without
  `resources/unattended.md`, empty project commands, and the three warnings of `probe`.
- It names what it cannot check, such as whether branch protection allows a direct push to the base branch.
- It says so when `sandbox = ["env"]` runs sessions without isolation, and does not suggest that value as a fix.
- It exits with an error when something would stop the loop, and with success when only warnings are left.
- It starts no agent session, takes no lock on the remote and pushes nothing.
- `pickle run` itself also refuses a skill without `resources/unattended.md`.
- The comment on `runRun` no longer claims that the preview proves the setup.

**To settle at refinement.**

1. Which configuration to check. The loop reads the base branch on the remote, while somebody setting up has local edits.
   Leaning towards the local files, plus a finding when they differ from the remote.
2. How `Run` and `--check` share the checks, so that they cannot drift apart. There should be one list, which `Run`
   stops on and `--check` collects.
3. Whether it may create the loop's clones below `~/.pickle/run/`. The sandbox checks run in the work clone, and
   the sandbox command can mount both clones.
4. What happens when a loop is already running in those clones.
5. Whether `--check` also runs the project's commands in the sandbox. That is the only proof that the image has the right
   tools, but it can take long.
6. Whether an empty project command is a warning or only a note, since a project may have no `docs` command.

**Considered and rejected.** Extending `pickle doctor`: it works offline, on the installed files, while most of these
checks need the network and the sandbox. Extending `--dry-run`: it is a quick look at the board.

Related: T-171 (its trigger uses this command to tell when the setup is finished), T-155 (`--dry-run` and
`Supported`), T-157 (the sandbox checks), T-158 (the GitHub checks), T-161 (`pickle doctor` compares the skill files).

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-30 — created (TO DO). source: chat: the user found the change from regular to unattended not obvious; comparing ways to ease it showed that no command says what is still missing
