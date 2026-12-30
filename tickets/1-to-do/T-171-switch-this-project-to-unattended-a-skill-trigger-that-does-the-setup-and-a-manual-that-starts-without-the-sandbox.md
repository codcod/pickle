---
id: T-171
title: switch this project to unattended: a skill trigger that does the setup, and a manual that starts without the sandbox
project: pickle
depends-on: []
spawned-by: []
impact: medium-high
complexity: low-medium
cost: S-M
---

# T-171 — switch this project to unattended: a skill trigger that does the setup, and a manual that starts without the sandbox

## Outcome

After this ships, you can tell your agent "switch this project to unattended". It does the setup it can do, and stops
for the steps only you can take. The manual first shows how to run a single phase unattended, which needs no
sandbox, and then how to set up the loop.

## Description

"Unattended" covers two changes of very different size, and the manual's guide shows only the larger one:

- **One phase without questions**, for example `implement ticket T-012, unattended`. It needs a skill that knows
  unattended brine. It needs no sandbox, no `gh` and no `[unattended]` section.
- **The loop, `pickle run`.** It needs a GitHub origin, push rights on the base branch, a sandbox image with the
  project's tools, tokens and an `[unattended]` section, all pushed to the remote.

The section "Switch an existing project to unattended" in `docs/user-manual/concepts/running-the-loop.adoc` starts
with the requirements of the loop. A reader has to work through all of them by hand, and the skill has no trigger for it.

**Expected behaviour: the manual.**

- The guide first gets the reader to one unattended phase: upgrade the project, then use the trigger. The loop
  is the second step, for those who want it.
- It names the new trigger, and uses `pickle run --check` in place of the checks that the command makes.

**Expected behaviour: the skill.**

- "Switch this project to unattended" is a trigger in `skill/SKILL.md`. Its steps are in a resource file of their own, read
  only then, like the other less-frequent procedures.
- The agent asks first whether the user wants single phases or the loop. For single phases, it checks the skill,
  explains the trigger and stops.
- For the loop, it writes the Dockerfile with the tools that the project's commands need, proposes the `[unattended]`
  section, and repeats `pickle run --check` until only the user's steps are left.
- It stops for what belongs to the user: signing in to GitHub, creating tokens, looking at branch protection, and
  approving the `[unattended]` section, because that section allows the loop to push branches and open pull requests.
- It never asks for a token in the chat and never writes one to a file.
- It never sets `sandbox = ["env"]` to make a check pass. That value means no isolation, so only the user may choose it.
- It ends with one small ticket set to unattended. It does not change the default for the whole project.
- It works in any project that uses pickle. The manual is not installed there, so the procedure must stand on its own.

**To settle at refinement.**

1. How to avoid two copies of the sandbox example, one in the manual and one in the skill.
2. Where the Dockerfile goes in the project, and whether it is committed.
3. Whether the marker block in `AGENTS.md` lists the trigger. If so, `MarkerBlock()` and this repository's own block
   change together.
4. What the agent does when the project cannot use the loop, for example with an origin on GitLab or the `umbrella`
   layout. Leaning towards saying so at once and offering single phases.
5. How a project with an outdated skill finds the trigger. It has to run `pickle upgrade` first, so the manual, and
   perhaps the error of `pickle run` without an `[unattended]` section, should say that.

**Considered and rejected.**

- **A command that prints a prompt, such as `pickle unattended-prompt`.** The agent already reads the skill, so a trigger
  needs no copying, and a prompt cannot verify the result. Its one advantage is that it works with an outdated
  skill, but `pickle upgrade` is needed anyway.
- **A setup wizard like `pickle install -i`.** It cannot know which tools the project's commands need, so the
  Dockerfile, the hardest part, would stay unsolved.
- **A published base image** with pickle, git and the agent. It would help, but it has to be maintained with every
  release. Reconsider it if the sandbox is still where people get stuck.

**Order.** Build T-170 first: without `pickle run --check`, the agent cannot tell when the setup is finished. This
is not recorded as a `depends-on:`, because that needs the user's approval; decide it at refinement. The
manual's new order does not need T-170.

Related: T-170 (`pickle run --check`), T-153 (unattended mode in the skill), T-157 (the sandbox example), T-162 (GitHub
Copilot), T-160 (`pickle install -i`).

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-30 — created (TO DO). source: chat: the user found the change from regular to unattended not obvious and asked for alternatives to a prompt-printing command
