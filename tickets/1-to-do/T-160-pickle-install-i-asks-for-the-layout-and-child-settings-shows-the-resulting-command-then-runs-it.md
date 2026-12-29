---
id: T-160
title: pickle install -i asks for the layout and child settings, shows the resulting command, then runs it
project: pickle
depends-on: []
spawned-by: []
impact: low-medium
complexity: low-medium
cost: S-M
---

# T-160 — pickle install -i asks for the layout and child settings, shows the resulting command, then runs it

## Outcome

After this ships, someone setting up pickle can run `pickle install -i`, answer a few questions,
see the exact `pickle install` command their answers produce, and confirm it, without first
reading up on layouts and flags.

## Description

Add an explicit interactive mode, `pickle install -i`. It asks questions, turns the answers into
ordinary arguments, prints the resulting command or commands, and on confirmation runs them
through the existing `runInstall` and `runProjectAdd` in `internal/cli`. Validation and
installation logic stay there; the prompts add no second path.

**Questions.** One repository or several (→ `--in-tree` or umbrella); for one repository, the
project name (default: directory name), ticket prefix (default `T`) and build/test/lint/docs
commands (each skippable); which agents (default `claude`); whether to install the guard hooks
(default no). For several repositories, it asks for each child's name and path instead, and
registers them with `pickle project add` after the umbrella install.

**Expected behaviour.**

- An existing `pickle.toml` stops it before the first question, since install never rewrites one.
- End of input, or "no" at the confirmation, exits with nothing written.
- Without `-i`, `pickle install` behaves exactly as today and never prompts.
- Prompts are plain lines read with the standard library. Arrow-key menus would need a new
  dependency and are out of scope.

**Why an explicit flag.** `tickets/NOTES.md` § "Install-experience triage (2026-11-07)" declined a
wizard until T-148, T-149 and T-150 had shipped and flag regret still showed up in field use, and
said that if built it should prompt only on a TTY with no flags given. Those tickets shipped in
1.5.0. No new regret report is on record: this is filed by human direction, not because that
condition was met. The TTY trigger is not used because plain `pickle install` already means "umbrella layout,
no child" and `skill/SKILL.md` tells agents to run it, so an agent with a terminal attached could
hang at a prompt. The simple `os.ModeCharDevice` check also reports `/dev/null` as a terminal
(tested on macOS).

**Also touched.** `DESIGN.md` §13.4 records install as "flags only" and calls the missing prompt a
feature; amend it to say that the default stays non-interactive and `-i` is opt-in. `pickle help`,
shell completion (`internal/cli/completion.go`) and the CLI reference need the new flag.

**To settle at refinement.** What `-i` does when combined with other install flags (refuse, or use
them as defaults); whether a long form `--interactive` is offered too; and whether the umbrella
flow collects every child before writing anything or registers them one by one.

Standing cost: each new install flag will need a decision on whether `-i` asks for it. Soft
coupling: T-159 corrects the two doc places that would mention `-i`, and is better done first.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: user asked for an installer that asks questions and then runs the matching pickle command; overrides the 2026-11-07 decline in NOTES.md
