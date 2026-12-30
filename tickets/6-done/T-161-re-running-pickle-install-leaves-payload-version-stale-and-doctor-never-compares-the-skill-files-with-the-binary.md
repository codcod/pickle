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

Reviewed 2026-12-30 at e15a9e4. **Verdict: rework, two blocking findings (F1, F2).**

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | The new `doctor` warning prints names of extra skill entries raw, so a file name from a cloned repository can forge an output line or send escape codes to the terminal | Reproduced: `touch "$K/$(printf 'a\nERROR: forged\033[31mred')"`, then `doctor` prints a line starting `ERROR: forged` and a raw escape code | `checkSkillDrift` in `internal/doctor/doctor.go`: quote a name that holds unprintable characters |
| F2 | blocking | correctness | — | If install is killed while it swaps the Claude copy, the next install without `claude` in `--agent` finds no view, skips the refresh and stamps the new version. The view stays missing and `doctor` reports nothing | Reproduced: with the copy parked at `.claude/.brine.pickle-old` and no view, `install --in-tree --agent opencode` leaves both as they are; `doctor` gives 0 errors, 0 warnings. `Upgrade` checks for the parked copy, `Run` does not | `Run` in `internal/install/install.go`: use the same check as `Upgrade` |
| F3 | non-blocking | design | fixed inline | `return res, stampVersion(…, &res)` relied on an evaluation order the Go spec leaves open | `Run` and `Upgrade` at e15a9e4; no wrong output seen | done in cd045b8: two statements |
| F4 | non-blocking | test-gap | fixed inline | No test covered decision 2, that the stamp is written last | Moving the stamp earlier in `Run` failed no test | done in cd045b8: `TestRunStampsLast` |
| F5 | non-blocking | stale-xref | fixed inline | The `config.go` package comment still said install only ever writes `pickle.toml` when it does not exist | `internal/config/config.go:12-14` at e15a9e4 | done in cd045b8 |
| F6 | non-blocking | correctness | noted | With `core.autocrlf=true`, `doctor` lists every skill text file as changed, and the warning can return when git checks those files out again | Follows T-161 decision 5, settled at refinement: four such warnings exist today, and one `pickle upgrade` clears them all | none needed; a shipped `.gitattributes` would fix all five |

Dispositions: 3 fixed inline (F3, F4, F5), 1 noted (F6), 0 folded, 0 new tickets. F1 and F2 are blocking and take none.
cost: estimated S, actual S

- [x] Reviewer independence (step 0): delegated to a fresh sub-agent with the fixed prompt, because this session wrote the branch. Its four findings were checked by hand and kept (F1, F3, F4, F5), none discarded. It rated F1 non-blocking; raised to blocking here
- [x] In-tree stale-branch check (step 0a): branch rebased on `main`, then `pickle doctor` gave 0 errors, 0 warnings
- [x] Implementation audit: tasks 1 to 4 done in the files they name, decisions 1 to 8 honoured. Acceptance test gives `ok1` to `ok8`; `just build`, `just test`, `just lint` and `just docs-check` pass
- [x] Correctness hunt (step 3): host code-review tool at level low, run by the top-level session, two findings (F2, F6), none discarded. Angle 7 run separately by the delegated reviewer (F1)
- [x] Consistency audit (step 4): F5
- [x] Documentation audit (step 4a): manual, `DESIGN.md` and changelog cover the change; docs build passes
- [x] Docs-readability pass (step 4b): fresh sub-agent, worktree clean and HEAD unmoved after it. 6 suggestions, all quotes found and inside the diff, all applied
- [x] Findings recorded with severity, class and disposition (step 5)
- [x] Ticket moved to `5-rework/` (step 6)
- [x] Governing documents (step 7): `DESIGN.md` § 9 updated by the branch
- [ ] Impact sweep (step 8) and approval of the commit messages and pull request (step 9): wait for a clean re-review

### Rework fix record — round 1 (commit 3187fbe)

- F1: `checkSkillDrift` quotes a name that holds unprintable characters. New case "unprintable name" in
  `TestCheckSkillDrift`.
- F2: `Run` also refreshes the view when only the parked copy is left, the check `Upgrade` uses.
  `TestRunWithoutClaudeRefreshesExistingCopy` now covers it.
- Acceptance test gives `ok1` to `ok8`; build, test, lint and docs-check pass.
- Commit ids here are those after the branch was rebased on `main` for this re-review.

### Scoped re-review — round 1 (2026-12-30)

**Verdict: rework, one blocking finding (F7), caused by the F2 fix.** F1 and F2 are closed.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F7 | blocking | correctness | — | A leftover parked copy makes an install without `claude` in `--agent` act on whatever is at the view path. It fails partway on a user's own directory, replaces a user's own symlink, and writes through a `.claude/skills` that links outside the project | Reproduced for all three at 3187fbe: exit 1 with "exists and is not a symlink; refusing to replace"; the link points at pickle's skill afterwards; a `brine` link appears in the outside directory. At f30f162 install left all three alone | `Run` in `internal/install/install.go`: act on the parked copy only when the view is missing and its parent is inside the project |
| F8 | non-blocking | correctness | noted | An extra file with a printable name can still imitate the warning's own wording within that line | Reproduced with a file named ``x) — run `other` (now`` | none needed: it cannot start a line or send an escape code |

Dispositions: 0 fixed inline, 1 noted (F8), 0 folded, 0 new tickets. F7 is blocking and takes none.

- [x] Reviewer independence: delegated to a fresh sub-agent with the fixed prompt, because this session wrote the fix. Both findings were checked by hand and kept (F7, F8), none discarded. It rated F7 non-blocking; raised to blocking here, because the branch introduced it
- [x] Fix diff read for new defects: host code-review tool at level low over the fix commit, one finding, the same as F7; angle 7 by the delegated reviewer
- [x] `pickle doctor` clean; build, test, lint, docs-check and the acceptance test pass
- [x] Docs-readability pass: not repeated, the fix changed no `.adoc` or `.md` file

### Rework fix record — round 2 (commit 66a34ce)

- F7: install without `claude` in `--agent` acts on the parked copy only when nothing is at the view path
  and `.claude/skills` is inside the project (`claudeRefreshKilled`).
  `TestRunWithoutClaudeLeavesForeignViewAlone` covers the three reproduced cases.
- Acceptance test gives `ok1` to `ok8`; build, test, lint and docs-check pass.
- Commit ids above are again those after the rebase on `main`.

### Scoped re-review — round 2 (2026-12-30)

**Verdict: clean, no blocking findings.** F7 is closed: all three reproduced cases exit 0 and leave the
user's path alone. F1 and F2 still hold.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F9 | non-blocking | correctness | noted | `pickle upgrade` still writes through a `.claude/skills` that links outside the project when a parked copy is left over. It did so before this branch | Reproduced: `upgrade` creates `brine` in the outside directory. Same condition in `Upgrade` on `origin/main` | `claudeRefreshKilled(root)` in `Upgrade` if it is ever touched |
| F10 | non-blocking | correctness | noted | Install over a `pickle.toml` that is a symlink to a file outside the project now edits that file's `payload_version` line | Reproduced. Follows T-161 decision 1; `upgrade` does the same, and following the link is deliberate (`TestSetPayloadVersionInPlaceFollowsSymlink`) | none needed |

Dispositions over all rounds: 3 fixed inline (F3, F4, F5), 4 noted (F6, F8, F9, F10), 0 folded, 0 new tickets. F1, F2 and F7 were blocking and are fixed.
cost: estimated S, actual M — two rework rounds over the Claude copy case added at pickup

- [x] Reviewer independence: delegated to a fresh sub-agent with the fixed prompt, because this session wrote the fix. Both findings were checked by hand and kept (F9, F10), none discarded
- [x] Fix diff read for new defects: host code-review tool at level low over the fix commit, no important findings; angle 7 by the delegated reviewer
- [x] `pickle doctor` clean; build, test, lint, docs-check and the acceptance test pass
- [x] Docs-readability pass: not repeated, the fix changed no `.adoc` or `.md` file
- [x] Impact sweep (step 8): no ticket in `1-to-do/` or `2-ready/` mentions `pickle install` or `payload_version`, and none depends on T-161
- [ ] Commit message and pull request presented for approval (step 9). The branch's five commits were then folded into one with the same tree, so the commit ids in this section no longer resolve on the branch

## History

- 2026-12-29 — created (TO DO). source: chat: exploring whether to version the skill files; testing that idea showed the existing stamp can be wrong and unchecked
- 2026-12-30 — TO DO → READY: plan complete; user decision 2026-12-30: install updates the payload_version line of an existing pickle.toml (narrows T-148 decision 1)
- 2026-12-30 — plan amended inline: applicability gate, no blocking findings. Install also refreshes an existing Claude copy without `claude` in `--agent` (else the new stamp would hide a stale copy); the wording in `config.go` and `cli.go` added; three `CompareSkill` details pinned. Noted, no change: a version line install cannot edit is reported before any flag mismatch; a `.DS_Store` in the skill directory counts as extra
- 2026-12-30 — READY → IN DEVELOPMENT: picked up
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-30 — IN REVIEW → REWORK: 2 blocking findings: F1 raw file names in the doctor warning, F2 parked Claude copy missed
- 2026-12-30 — REWORK → IN REVIEW: findings fixed
- 2026-12-30 — IN REVIEW → REWORK: 1 blocking finding: F7 the parked-copy check acts on a view that is not pickle's
- 2026-12-30 — REWORK → IN REVIEW: finding F7 fixed
- 2026-12-30 — IN REVIEW → DONE: clean re-review; 3 fixed inline, 4 noted, 0 folded, 0 new tickets; publish pending approval
- 2026-12-30 — merged to main (PR #131, 27916b1, https://github.com/codcod/pickle/commit/27916b1)
