---
id: T-159
title: README and the brine skill tell single-repo users to run plain pickle install, which picks the umbrella layout
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: medium
complexity: low
cost: S
---

# T-159 — README and the brine skill tell single-repo users to run plain pickle install, which picks the umbrella layout

## Outcome

After this ships, a new user with one repository who follows the README gets the in-tree layout
with their project registered, instead of an umbrella install with no child that takes
`pickle uninstall --purge` to undo. An agent that has the brine skill and is asked to install
brine gives the right command for the project, or asks which case applies.

## Description

Two places still give plain `pickle install` as *the* install command:

- `README.md`, § "Install", the block under "Then, inside any project". The README's opening also
  says "Run `pickle install` in a project and a coding agent understands requests like…".
- `skill/SKILL.md`, § "When to use": "Install / scaffold brine" → run `pickle install`. This ships
  in the payload, so agents in every project read it.

Plain install writes `layout = "umbrella"` and registers no child, which is right only for a
project spanning several repositories. The quickstart, *Your first project* and the installation
page (§ "Set up a project", since da7c051) already show `pickle install --in-tree` for one
repository, so the docs disagree with each other.

Reproduced again on `main` (9128c7c) in a throwaway directory: after plain `pickle install`,
`pickle install --in-tree` exits 2 (`layout is "umbrella", but --in-tree was given`), and the way
out it names is `pickle uninstall --purge` followed by a fresh install.

This changes prose only. The default layout of `pickle install` stays as it is, and so does its
output.

Out of scope, noted and closed: `DESIGN.md` §1 shows plain `pickle install` as the goal, and its
"Single-child is just the degenerate case" paragraph says `pickle install` registers the initial
child, which plain install no longer does. That document opens by saying tickets win over it, and
no new user is sent there to install.

Related: T-160 (`pickle install -i`, merged) added the README sentence about `-i` right after the
block, which stays; T-149 put the install flags in `pickle help`.

## Implementation Plan

### 0. Feature branch (mandatory)

```
cd /path/to/pickle          # the child at "."
git checkout main && git pull --ff-only
git checkout -b feat/T-159-install-layout-docs
```

Commit locally on this branch. No push and no pull request without the user's approval.

### Prerequisite gate (hard)

None. T-160, which touched the same README lines, is merged (2860e95).

### Confirmed design decisions (do not deviate without asking)

1. **The skill is corrected too, and the agent asks when the layout is unclear.** The user chose
   this at refinement over naming the commands only, and over leaving the skill alone. An install
   refuses to switch layout afterwards, so a wrong guess costs the user a purge.
2. **Prose only.** No change to the install command, its default layout, its flags or its output.
3. **The README shows the same two cases as the installation page**, one repository first. It does
   not explain the layouts further.
4. **The README's `-i` sentence stays**, directly after the two cases.

### Tasks

#### Task 1 — `README.md`

In the opening, replace "Run `pickle install` in a project and a coding agent understands requests
like" with:

```
Once brine is installed in a project, a coding agent understands requests like
```

In § "Install", replace "Then, inside any project:" and its code block (including the
`pickle version` line, which is not part of setting up a project) with:

````
Then set up a project. For a project in one repository, run this in its root:

```sh
pickle install --in-tree
```

For a project that spans several repositories, run this in the directory that will hold the
board, then register each repository:

```sh
pickle install
pickle project add <name> <path>
```

An install refuses to switch between the two afterwards, so pick the right one first.
````

Leave the "Or run `pickle install -i`…" paragraph that follows unchanged.

#### Task 2 — `skill/SKILL.md`

In § "When to use", replace the "Install / scaffold brine" bullet with:

```
- **"Install / scaffold brine"** → for one repository, run `pickle install --in-tree`; for
  several, run `pickle install` in the directory that will hold the board, then
  `pickle project add <name> <path>` for each. If the user has not said which, ask before
  installing: an install refuses to switch layout afterwards. See *Install & register*.
```

`.agents/skills/brine/` is a symlink to `skill/`, so there is no second copy to edit. Do not run
`pickle upgrade` here. § "Install & register" already describes both layouts and stays as it is.

### Acceptance test

From the repository root, on the feature branch:

```bash
flat() { tr -s '\n ' ' ' < "$1"; }
flat README.md | grep -qF 'For a project in one repository, run this in its root: ```sh pickle install --in-tree ```' && echo ok1
flat README.md | grep -qF '```sh pickle install pickle project add <name> <path> ```' && echo ok2
flat README.md | grep -qF 'Or run `pickle install -i`' && echo ok3
grep -qE 'Run `pickle install` in a project|pickle install +# lay down brine' README.md || echo ok4
flat skill/SKILL.md | grep -qF '"Install / scaffold brine"** → for one repository, run `pickle install --in-tree`;' && echo ok5
flat skill/SKILL.md | grep -qF 'If the user has not said which, ask before installing' && echo ok6
git diff --name-only main...HEAD
```

Expected: `ok1` to `ok6`, and only `CHANGELOG.md`, `README.md` and `skill/SKILL.md` in the diff.
On `main` before the change, only `ok3` prints.

The documented commands work in throwaway directories:

```bash
just build
D=$(mktemp -d) && cp pickle "$D/pickle-test" && mkdir -p "$D/one" "$D/many/child"
(cd "$D/one" && git init -q && ../pickle-test install --in-tree && ../pickle-test doctor)
(cd "$D/many" && ../pickle-test install && ../pickle-test project add kid child && ../pickle-test project list)
```

Expected: `one` ends with `pickle doctor: 0 error(s), 0 warning(s)`; `many` lists the child `kid`.

`just build`, `just test` (its payload lint covers the skill text), `just lint` and
`just docs-check` pass.

### Docs update (mandatory when user-facing)

The README and the skill are the change itself. The manual already shows both cases, so it needs
nothing. Add to `CHANGELOG.md` under `[Unreleased]`, in a new `### Fixed` section after `### Added`:

```
- The README and the brine skill no longer give plain `pickle install` as the command for every project. For
  one repository they give `pickle install --in-tree`, and the skill tells the agent to ask which case applies
  if you haven't said (T-159).
```

### Finish (mandatory)

1. Acceptance test green; build, test, lint and docs-check clean.
2. Changelog entry added.
3. Tidy into one commit and write a summary of what changed. Suggested message:

   ```
   docs: give single-repository users the in-tree install command (T-159)

   The README and the brine skill gave plain `pickle install` for every
   project. That picks the umbrella layout with no child, and an install
   refuses to switch layout afterwards. Show both cases, and have agents
   ask when the user has not said which applies.
   ```

4. Commit locally; do not push or open a pull request. Move the ticket to `4-in-review/` from
   `main`.

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: found while exploring an interactive installer; the README's own first command leads single-repo users to the wrong layout
- 2026-12-30 — description updated from T-160's impact sweep: the installation page half is already done (da7c051), and T-160 adds its own `-i` line in both places
- 2026-12-30 — TO DO → READY: plan complete; user chose to correct the skill too, with the agent asking when the layout is unclear
- 2026-12-30 — plan amended inline: Outcome and changelog wording narrowed, since the skill only reaches an agent once brine is installed somewhere it can read (applicability gate, non-blocking); its second finding, that only umbrella → in-tree is refused outright, noted and closed because neither direction switches
- 2026-12-30 — READY → IN DEVELOPMENT: picked up; applicability gate found nothing blocking
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
