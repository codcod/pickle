---
id: T-161
title: re-running pickle install leaves payload_version stale, and doctor never compares the skill files with the binary
project: pickle
depends-on: []
spawned-by: []
impact: medium
complexity: low
cost: S-M
---

# T-161 — re-running pickle install leaves payload_version stale, and doctor never compares the skill files with the binary

## Outcome

After this ships, `payload_version` in `pickle.toml` can be trusted to name the skill files that are
actually installed, and `pickle doctor` names any skill file that is changed, missing or extra
instead of reporting a clean install.

## Description

`payload_version` records which pickle wrote the installed skill, and it is the only thing `doctor`
checks the skill against. It can be wrong, and nothing notices.

**`install` leaves the stamp behind.** Re-running `pickle install` on an existing project replaces
the skill directory (`copyPayload`) but not the stamp, because `writeConfig`
(`internal/install/install.go`) only loads an existing `pickle.toml`. Reproduced in a throwaway
directory with a 1.6.0 binary and one built from the `v1.5.0` tag: install with 1.6.0, re-run
`install --in-tree` with 1.5.0, and the tree holds the 1.5.0 skill (no `resources/unattended.md`)
while `payload_version` still says `1.6.0`. The 1.6.0 `doctor` then warns only about the `AGENTS.md`
block; with `AGENTS.md` restored it reports 0 errors and 0 warnings.

**`doctor` does not look at the files.** `checkSkill` (`internal/doctor/doctor.go`) tests that
`SKILL.md` and `resources/tickets-README.md` exist and nothing more. With a rules file edited,
`TEMPLATE.md` deleted and an unknown file added, `doctor` reports 0 errors and 0 warnings. The CLI
reference says it checks that the directory "holds every payload file", which is not true today. The
pi scaffolds and the marker blocks already get a content comparison; the skill is the exception.

**Expected behaviour.**

- After `pickle install` or `pickle upgrade`, `payload_version` matches the skill that was written.
- When `payload_version` equals the binary's version, `doctor` compares the skill directory with the
  embedded payload and warns, naming each changed, missing or extra file and pointing at
  `pickle upgrade`. `skillPayloadDiffers` already walks both trees for this answer; it returns a
  yes/no and would need to return the paths.
- When the versions differ, `doctor` gives only the version warning, since most files may then differ
  legitimately (6 of 9 changed between 1.5.0 and 1.6.0).
- The version warning covers both directions. Today a binary older than the project is told to run
  `pickle upgrade`, which downgrades the skill. Wording such as "run `pickle upgrade`, or update
  pickle if this binary is the older one" needs no version comparison.
- A self-host symlinked skill directory stays exempt (T-046).
- The CLI reference describes what `install` and `doctor` actually do.

**To settle at refinement.**

1. How `install` keeps the stamp true. T-148 decision 1 (a user decision) is that install never
   rewrites an existing `pickle.toml`, and the CLI reference says so. Either install stamps that one
   line with `config.SetPayloadVersionInPlace`, as `upgrade` does, which narrows that decision; or
   install refuses when the versions differ and points at `pickle upgrade`, which keeps it but stops
   a re-attach that works today. The first looks better; it needs the user's sign-off.
2. If install stamps: what it does when `pickle.toml` has a shape the line editor refuses (T-026).
   `config.PayloadVersionStampable` can answer that before anything is written.
3. Line endings on Windows. A checkout with `core.autocrlf` may make every skill file differ from the
   embedded copy. Not tested; the existing pi scaffold comparison has the same exposure.

**Considered and rejected.**

- *A version in each skill file.* The binary already embeds the exact files, so this adds a second
  record that can be wrong, and it cannot see a hand edit.
- *A manifest of installed file hashes.* It would tell a user's edit from an older pickle's file, but
  the skill directory is replaced wholesale by contract, so nothing would act on the answer. Worth
  revisiting if local edits must survive `upgrade`, or if files outside that directory are retired.
- *`upgrade` refusing to downgrade.* It already prints `1.6.0 -> 1.5.0`, released binaries would never
  have the guard, and it would block a deliberate rollback without a `--force`.
- *`upgrade` listing every file it replaces.* Mostly noise on a version bump.

No report of drift causing trouble in the field is on record; the `install` bug was found by testing.
Related: T-120 (the wholesale replacement and its labels), T-041 (the same check for marker blocks).

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: exploring whether to version the skill files; testing that idea showed the existing stamp can be wrong and unchecked
