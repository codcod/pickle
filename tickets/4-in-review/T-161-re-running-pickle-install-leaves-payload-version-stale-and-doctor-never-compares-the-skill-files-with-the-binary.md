---
id: T-161
title: re-running pickle install leaves payload_version stale, and doctor never compares the skill files with the binary
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: medium
complexity: low
cost: S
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
reference admits it ("`doctor` does not check the other payload files"). The pi scaffolds and the
marker blocks already get a content comparison; the skill is the exception.

**Expected behaviour.**

- After `pickle install` or `pickle upgrade`, `payload_version` matches the skill that was written.
  Install does this by changing that one line of an existing `pickle.toml`, as `upgrade` does.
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

**Settled at refinement (2026-12-30).** Both bugs were reproduced again on `b251d10`. The decisions
are in the plan; two of them need background.

- *This narrows T-148 decision 1*, a user decision that install never rewrites an existing
  `pickle.toml`. The user agreed on 2026-12-30 that install updates the `payload_version` line. The
  rest of that decision stands. Refusing when the versions differ was the alternative; it would stop
  a re-attach with a newer pickle, which works today.
- *Line endings.* Tested with a `core.autocrlf=true` clone on macOS: `doctor` already warns there about
  `AGENTS.md`, `CLAUDE.md` and both pi files, one `pickle upgrade` clears all four, and git then shows
  no change. The skill check will add a fifth warning to that state, cleared by the same command.
  Ignoring line endings only for the skill would leave the other four, so it is not done here.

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

### 0. Feature branch (mandatory)

```
cd /Users/nka/Projects/codcod/pickle
git checkout main
git checkout -b feat/T-161-payload-version-check
```

Commit locally as you go. Do not push or open a pull request without the user's approval. Never run
`pickle install`, `upgrade` or `uninstall` against this repository from the branch.

### Prerequisite gate (hard)

None. `depends-on` is empty; the only precondition is a clean worktree on `main`.

### Confirmed design decisions (do not deviate without asking)

1. **Install updates the `payload_version` line of an existing `pickle.toml`, and only that line.** User
   decision, 2026-12-30; it narrows T-148 decision 1. It uses the same line edit and the same re-read
   check as `upgrade`. No other setting changes, and a contradicting flag is still refused. Install
   does not back-fill `layout`; that stays `upgrade`'s job.
2. **The stamp is the last thing install writes.** `upgrade` does the same. If a run fails halfway, the
   old version stays recorded and `doctor` still warns.
3. **If the line cannot be edited safely, install refuses before writing anything.** It asks
   `config.PayloadVersionStampable` up front, only when the versions differ, and returns that error as
   it is (exit 1, as `upgrade` does). It is not an `ErrConfigMismatch`: no flag is wrong.
4. **`doctor` compares the skill only when `payload_version` equals the binary's version.** Otherwise the
   version warning stands alone, because most files may then differ legitimately. Two `dev` builds
   count as equal. The check is skipped for a self-host link (T-046), for a `nil` payload, and when
   `pickle.toml` does not load.
5. **The comparison is the one that picks the `(refreshed)` label.** One function serves both, so
   `doctor` warns exactly when `upgrade` would change something. It compares bytes, so different line
   endings count as a change (see the Description).
6. **Drift is one warning, never an error, and names each entry once.** The groups are `changed`,
   `missing` and `extra`; an empty group is left out. A missing or extra directory is named once with a
   trailing `/`, without its contents. An entry of the wrong kind (a symlink or a directory where a file
   belongs, or the reverse) is `changed`.
7. **The version warning covers both directions without comparing versions.** It adds "or update pickle
   if this binary is the older one".
8. **The Claude view's copy is not compared.** On systems without symlinks `.claude/skills/brine` is a
   copy; `doctor` keeps checking only that it is present. So that the stamp stays true for it too, install
   refreshes an existing copy pickle made (`IsClaudeViewCopy`) even when `--agent` leaves out `claude`,
   as `upgrade` does. It creates no view and does not touch `CLAUDE.md` in that case.

### Tasks

#### Task 1 — return the paths from the comparison (`internal/install/install.go`)

Replace `skillPayloadDiffers` with an exported function that returns the paths:

```go
// SkillDrift lists where an installed skill directory differs from the payload,
// as slash-separated paths relative to it; a directory ends in "/".
type SkillDrift struct{ Changed, Missing, Extra []string }

func (d SkillDrift) Any() bool

func CompareSkill(payload fs.FS, root string) (existed bool, drift SkillDrift, err error)
```

- `root` is the project root, as in `SkillLinked`; the function joins `SkillDir` itself. When the skill
  directory is not a directory or cannot be read, `./` goes in `Changed`.

- Payload walk: drop the early `fs.SkipAll`, since every path is now wanted. An entry that does not
  exist is `Missing`; one of the wrong kind, with other bytes or unreadable is `Changed`. When a payload
  directory is missing or of the wrong kind, record it and return `fs.SkipDir`.
- Disk walk: an entry the payload does not have is `Extra`; for a directory, return `fs.SkipDir`. Also
  skip a directory sitting where the payload has a file, which is already `Changed`.
- Keep today's rule that an unreadable entry never becomes an error (T-013 review, B4):
  `TestUpgradeSurvivesAnUnreadableSkillEntry` must pass unchanged. A `dst` that is not a directory, or
  cannot be read, still has to give the `(refreshed)` label.
- `copyPayload` calls it and passes `drift.Any()` to `labelSkillDir`. The wipe stays unconditional.
- Carry over the parts of the old doc comment that still hold (what is not compared and why), and update
  the comments elsewhere that name `skillPayloadDiffers`, tests included.

#### Task 2 — install stamps the version (`internal/install/install.go`)

- Move the end of `Upgrade` (write, `verifyStampedVersion`, `created` line) into a small helper that both
  commands call. `Upgrade` keeps passing its `StampPayloadVersion` test hook through it.
- `checkExistingConfig` gets `payloadVersion`. After loading an existing config whose version differs, it
  returns the `PayloadVersionStampable` error if there is one.
- `Run` calls the helper as its last step when `cfg.PayloadVersion != payloadVersion`. The summary then
  shows `+ pickle.toml (payload_version -> X)`.
- `writeConfig` reports `= pickle.toml (exists)` only when the version already matches, so one run never
  prints both lines.
- Correct the wording that is no longer exact: the package comment, the `ErrConfigMismatch` comment, and
  the refusal text "install never rewrites an existing pickle.toml", which becomes "install never changes
  these settings in an existing pickle.toml".
- `internal/config/config.go`: the package comment, the header `Render` writes into `pickle.toml`, and the
  comments on the in-place stamp name only `upgrade`; they now name `install` too.
- When `claude` is not in `--agent`, refresh an existing Claude copy (decision 8).

#### Task 3 — `doctor` checks the files (`internal/doctor/doctor.go`)

- After `checkSkill` passes, and under decision 4's conditions, call `install.CompareSkill`. No drift
  gives the passed line `skill payload current`. Drift gives:

  ```
  skill: .agents/skills/brine differs from this binary's copy (changed: SKILL.md; missing: resources/TEMPLATE.md; extra: mine/) — run `pickle upgrade`, which replaces the whole directory; keep your own files outside it
  ```

  Separate paths within a group with `, `. When `checkSkill` has already reported an error, do not
  compare.
- `checkVersion`: change the ending of both warnings per decision 7: "run `pickle upgrade`, or update
  pickle if this binary is the older one", and "edit payload_version by hand, or update pickle if this
  binary is the older one".
- An `err` from `CompareSkill` is an unreadable embedded payload: report it as an error, as
  `checkAgentScaffolds` does.
- Update the `Check` comment, which says the payload is used only for the agent scaffolds, and the comment
  at the top of `internal/cli/cli.go`, which says `doctor` never inspects the payload.

#### Task 4 — tests

- `internal/install/install_test.go`: `TestRunIsIdempotent` now expects `v2` and the `payload_version`
  line. Its re-run at the same version must still report `pickle.toml (exists)`. Add one test that
  comments and other lines survive install's stamp, and one that an uneditable version line is refused
  with the tree unchanged (use `snapshotTree` and `assertSameTree`).
- `CompareSkill`: one table test covering changed bytes, a missing file, a missing directory, an extra
  file, an extra directory with contents, a symlink in place of a file, and a directory in place of a
  file.
- A Claude copy is refreshed by an install without `claude` in `--agent`, and no view appears where there
  was none.
- `internal/doctor/doctor_test.go`: drift at equal versions gives one warning with the exact text; drift
  at different versions gives only the version warning; a self-host link and a `nil` payload give no
  drift warning.

### Acceptance test

From the repository root, on the branch. It uses throwaway directories only and takes a few seconds:

```sh
D=$(mktemp -d); mkdir "$D/new" "$D/old"
go build -ldflags "-X main.version=9.9.2" -o "$D/new/pickle-test" .
go build -ldflags "-X main.version=9.9.1" -o "$D/old/pickle-test" .
mkdir "$D/p"; cd "$D/p"; git init -q -b main
K=.agents/skills/brine
"$D/new/pickle-test" install --in-tree >/dev/null
"$D/new/pickle-test" doctor | grep -q '0 error(s), 0 warning(s)' && echo ok1
# install keeps the stamp true and changes nothing else
echo '# my note' >> pickle.toml; cp pickle.toml ../before.toml
"$D/old/pickle-test" install --in-tree | grep -qF '+ pickle.toml (payload_version -> 9.9.1)' && echo ok2
[ "$(diff ../before.toml pickle.toml | grep -c '^[<>]')" = 2 ] && grep -q '^payload_version = "9.9.1"$' pickle.toml && echo ok3
"$D/old/pickle-test" install --in-tree | grep -qF '= pickle.toml (exists)' && echo ok4
# versions differ: one version warning, no file list
echo x >> $K/SKILL.md
"$D/new/pickle-test" doctor > ../out; grep -q 'or update pickle if this binary is the older one' ../out && ! grep -q 'changed:' ../out && echo ok5
# versions equal: every changed, missing and extra entry is named once
rm $K/resources/TEMPLATE.md; mkdir $K/mine; touch $K/mine/a $K/mine/b
"$D/old/pickle-test" doctor > ../out
grep -qF '(changed: SKILL.md; missing: resources/TEMPLATE.md; extra: mine/)' ../out && grep -q '0 error(s), 1 warning(s)' ../out && echo ok6
"$D/old/pickle-test" upgrade >/dev/null; "$D/old/pickle-test" doctor | grep -q '0 error(s), 0 warning(s)' && echo ok7
# a version line the editor cannot change: refused before anything is written
sed -i.bak 's/^payload_version = .*/payload_version = """9.9.1"""/' pickle.toml; rm pickle.toml.bak
echo x >> $K/SKILL.md; git add -A
"$D/new/pickle-test" install --in-tree >/dev/null 2>../err; [ $? = 1 ] && grep -q 'set it by hand' ../err && git diff --quiet && [ -z "$(git ls-files -o)" ] && echo ok8
```

Expected: `ok1` to `ok8`, each on its own line. On `main` before this change only `ok1`, `ok4` and `ok7`
appear (checked on `b251d10`).

Then `just build`, `just test`, `just lint` and `just docs-check` must pass, and `./pickle doctor` in this
repository must report 0 errors and 0 warnings (it only reads, and the skill here is a self-host link).

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-project.adoc`
  - § `pickle doctor`: the skill bullet says that, when `payload_version` equals the binary's version, the
    directory is compared with the shipped skill and each changed, missing or extra entry is named in a
    warning; drop "`doctor` does not check the other payload files". The version bullet gets the new
    advice.
  - § "Re-running install": install updates the `payload_version` line and changes nothing else in an
    existing `pickle.toml`; if it cannot edit that line, it stops before writing anything.
  - § "`--agent`", the "safe to re-run" paragraph: `pickle.toml` is preserved apart from that line.
- `docs/user-manual/configuration.adoc`: the `install` bullet, and the "Existing files are rewritten only
  in the cases below" list it belongs to.
- `DESIGN.md` § 9, "Payload versioning": `install` stamps too, and `doctor` compares the files when the
  versions match.
- `CHANGELOG.md`, `[Unreleased]`, *Fixed*: one entry for the stamp and one for the `doctor` check, each
  ending in `(T-161)`.
- Nothing under `skill/` changes.

### Finish (mandatory)

1. Acceptance test and the four `just` commands green; run `graphify update .`.
2. Docs and changelog updated.
3. Write the summary: files touched, decisions made, anything deferred.
4. Tidy the WIP commits into atomic ones. Suggested message:

   ```
   fix(install): keep payload_version true and check the skill files in doctor (T-161)

   Re-running install replaced the skill but left the old payload_version in
   pickle.toml, and doctor compared nothing but that number. Install now stamps
   the line as upgrade does, and doctor names each changed, missing or extra
   skill file when the versions match.
   ```

5. No attribution lines in the commit or the pull request. Do not push or open a pull request without
   the user's approval.

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: exploring whether to version the skill files; testing that idea showed the existing stamp can be wrong and unchecked
- 2026-12-30 — TO DO → READY: plan complete; user decision 2026-12-30: install updates the payload_version line of an existing pickle.toml (narrows T-148 decision 1)
- 2026-12-30 — plan amended inline: applicability gate, no blocking findings. Install also refreshes an existing Claude copy without `claude` in `--agent` (else the new stamp would hide a stale copy); the wording in `config.go` and `cli.go` added; three `CompareSkill` details pinned. Noted, no change: a version line install cannot edit is reported before any flag mismatch; a `.DS_Store` in the skill directory counts as extra
- 2026-12-30 — READY → IN DEVELOPMENT: picked up
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
