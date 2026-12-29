---
id: T-159
title: README and installation page tell single-repo users to run plain pickle install, which picks the umbrella layout
project: pickle
depends-on: []
spawned-by: []
impact: medium
complexity: low
cost: S
---

# T-159 — README and installation page tell single-repo users to run plain pickle install, which picks the umbrella layout

## Outcome

A new user with one repository who follows the README or the manual's installation page gets the
in-tree layout with their project registered, instead of an umbrella install with no child that
takes `pickle uninstall --purge` to undo.

## Description

`README.md` ("Then, inside any project") and `docs/user-manual/installation.adoc` (§ "Then, inside
any project") both give plain `pickle install` as the first command. Plain install writes
`layout = "umbrella"` and registers no child, which is right only for a project spanning several
repositories. The quickstart and *Your first project* pages already use `pickle install --in-tree`
for one repository, so the docs disagree with each other.

Reproduced on `main` (e92b351) in a throwaway directory: after plain `pickle install`, running
`pickle install --in-tree` exits 2 ("layout is "umbrella", but --in-tree was given"), and the way
out is `pickle uninstall --purge` followed by a fresh install.

Both places should show the two cases side by side: `pickle install --in-tree` for one repository,
and plain `pickle install` followed by `pickle project add <name> <path>` for several. The
installation page should link to the CLI reference's layout section rather than restate it.

To settle at refinement: `skill/SKILL.md` § "When to use" gives agents the same advice
("Install / scaffold brine" → run `pickle install`). It ships in the payload, so decide whether to
correct it here. Its § "Install & register" already describes both layouts.

This changes documentation only; the default layout of `pickle install` stays as it is. Soft
coupling: T-160 (`pickle install -i`) would add a line to the same two places, so this one is
better done first. Related: T-149, which put the install flags in `pickle help`.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: found while exploring an interactive installer; the README's own first command leads single-repo users to the wrong layout
