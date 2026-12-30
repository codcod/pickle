---
id: T-167
title: delay dependency updates by a week and stop CI and release tools upgrading without a PR
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: medium
complexity: low
cost: S
---

# T-167 — delay dependency updates by a week and stop CI and release tools upgrading without a PR

## Outcome

After this ships, a new version of a Go module, GitHub Action or GoReleaser reaches pickle's CI and
releases only through a reviewed change. Dependabot proposes module and action versions once they are
at least a week old, and proposes fixes for known vulnerabilities without that wait.

## Description

A compromised release is often spotted within days, so waiting a week before adopting a new version
avoids many of them. Dependabot already waits 3 days by default, but several upgrades reach CI and the
release job with no PR at all, so the delay alone would miss the riskiest ones.

**Expected behaviour.**

- **Cooldown.** Both entries in `.github/dependabot.yml` (`gomod`, `github-actions`) wait 7 days. With
  the weekly schedule, updates arrive roughly 7-14 days after release.
- **Actions locked to commits.** Today every `uses:` in `.github/workflows/` names `@v7`, a moving tag:
  new 7.x releases run at once and Dependabot sees only major versions. Instead, each names an exact
  version, and GitHub's workflow lockfile, `.github/workflows/actions.lock`, records the commit that
  runs. Dependabot updates the version and the lockfile in the same PR.
- **GoReleaser pinned.** `version: '~> v2'` in `ci.yml` and `release.yml` installs the newest 2.x each
  time, and at release time that step holds `HOMEBREW_TAP_GITHUB_TOKEN`. It becomes one exact version.
  Dependabot does not track this value, so it is bumped by hand.
- **Security updates on.** Dependabot alerts and Dependabot security updates are both off for
  `codcod/pickle` (checked 2026-12-30). Security updates skip the cooldown, but only when enabled.
- **Unlocked actions refused.** The repository setting "Require actions to be pinned to a full-length
  commit SHA" makes GitHub reject a workflow whose actions are neither locked nor pinned.

**Not in this ticket.**

- *The user-manual build.* `.github/scripts/build-manual.sh` fetches Homebrew, Ruby and npm packages
  unpinned, in the same job that publishes the release. Moving it to a job with a read-only token is a
  larger change.
- *The Go version.* `go.mod` says `go 1.26.0` and `setup-go` reads it from there, so releases are built
  without the standard library fixes in later 1.26 patches (1.26.12 on 2026-12-30). It is the opposite
  problem, being too old, and needs its own bump.
- *`cloudsmith-cli`.* Already pinned to an exact version; its own dependencies are not (T-147, F1).

Related: T-088 (static checks on the workflows), T-147 (the Cloudsmith step).

## Implementation Plan

### 0. Feature branch (mandatory)

```
git checkout main
git checkout -b feat/T-167-delay-dependency-updates
```

### Prerequisite gate (hard)

- `gh auth status` succeeds for github.com, and `actionlint`, `shellcheck` and `goreleaser` are on `PATH`.
- GitHub's lockfile extension is installed: `gh extension install github/gh-actions-lock --pin v0.5.1`.

### Confirmed design decisions (do not deviate without asking)

1. **The cooldown is 7 days for both ecosystems, with no exceptions and no per-severity values.**
   `semver-*-days` does not work for `github-actions`, and the user asked for one week.
2. **Actions are locked with GitHub's lockfile, not SHA pins in the workflow files** (user decision,
   2026-12-30). GitHub recommends the lockfile over SHA pins, and does not raise Dependabot alerts for
   actions pinned to a SHA.
3. **The lockfile is only ever written by `gh actions-lock` or Dependabot,** never by hand.
4. **GoReleaser is pinned to `v2.20.7`,** the same in both workflows, so CI checks the version that
   releases. It was published 2026-12-22. Keep it even if a newer one exists at pickup.
5. **Each action is locked at the version its `@v7` tag already runs,** provided that version is at least
   7 days old at pickup. On 2026-12-30: checkout v7.0.1 (2026-07-20), setup-go v7.1.0 (2026-11-17),
   upload-artifact v7.0.2 (2026-10-07), goreleaser-action v7.3.0 (2026-10-12). If a tag has moved to a
   younger release, use the version listed here.
6. **Unlocked actions are refused by the repository setting, with no CI job of our own** (user decision,
   2026-12-30). It is switched on only after the merge: before that, every workflow on `main` would fail.
7. **Repository settings are changed only with the user's explicit go-ahead,** given when they are about
   to be changed. Approval to push the branch does not cover them.

### Tasks

#### Task 1 — Cooldown

In `.github/dependabot.yml`, add to both `updates` entries, after `schedule`:

```yaml
    cooldown:
      default-days: 7
```

#### Task 2 — Pin GoReleaser

In `.github/workflows/ci.yml` (job `goreleaser-check`) and `.github/workflows/release.yml` (job
`goreleaser`), change `version: '~> v2'` to `version: 'v2.20.7'`. Above it in each file, add a one-line
comment: Dependabot does not track this; see RELEASING.md for how to bump it.

#### Task 3 — Lock the actions

From the repository root run `gh actions-lock`. It rewrites each `uses:` in the three workflows to the
exact version and creates `.github/workflows/actions.lock`. Check the versions against decision 5 and
commit all four files. In a trial on 2026-12-30 it changed only the `uses:` lines and locked four actions.

#### Task 4 — Document it

In `RELEASING.md`, add a section `## Updating CI and release dependencies` before `## Validating locally
(no publish)`. It says:

- Dependabot proposes Go modules and actions once a version is 7 days old. Security updates skip
  the wait, when Dependabot security updates are enabled in the repository settings.
- After adding or changing a `uses:` by hand, run `gh actions-lock` and commit the lockfile. Give the
  pinned install command from the prerequisite gate.
- A changed `owner_id` or `repo_id` in a lockfile diff means the action's repository is not the one
  locked before: investigate before merging.
- GoReleaser is bumped by hand, in both workflows together, to a version at least 7 days old.

#### Task 5 — Repository settings (user go-ahead needed, decision 7)

Ask when presenting the branch for approval. These two can be turned on at once:

```sh
gh api -X PUT repos/codcod/pickle/vulnerability-alerts
gh api -X PUT repos/codcod/pickle/automated-security-fixes
```

This one only after the merge, once `ci` is green on `main`:

```sh
gh api -X PUT repos/codcod/pickle/actions/permissions \
  -F enabled=true -f allowed_actions=all -F sha_pinning_required=true
```

Afterwards, check that the next `ci` run and the next Dependabot run still start. A branch cut before the
merge must be updated from `main` before its CI can run. To undo, send the same command with
`sha_pinning_required=false`. Until each setting is changed, the summary lists it as pending, and a dated
`## History` line records it when done.

### Acceptance test

```sh
gh actions-lock --verify      # "All 3 workflows valid", exit 0
just lint                     # exit 0, with no "not installed" warning
just dist-check               # exit 0 (it prints the known `brews` deprecation)
just build && just test       # exit 0
grep -n 'uses:' .github/workflows/*.yml | grep -vE '@v[0-9]+\.[0-9]+\.[0-9]+$'   # no output
grep -n '~> v2' .github/workflows/*.yml                                          # no output
cat .github/workflows/ci.yml .github/workflows/release.yml | grep -c "version: 'v2.20.7'"   # 2
grep -A1 'cooldown:' .github/dependabot.yml | grep -c 'default-days: 7'          # 2
```

After the push, `manual-smoke` is green on the branch; once the PR is open, `ci` is green on it (it does
not run on a branch push). That is the only proof that GitHub accepts the lockfile and that the pinned
GoReleaser installs. `release.yml` itself runs first at the next
tag.

After each setting is changed:

```sh
gh api -i repos/codcod/pickle/vulnerability-alerts | head -1                  # 204
gh api repos/codcod/pickle/automated-security-fixes --jq .enabled             # true
gh api repos/codcod/pickle/actions/permissions --jq .sha_pinning_required     # true, after the merge
```

### Docs update (mandatory when user-facing)

No user-facing surface: the binary and the user manual do not change. `RELEASING.md` gets the maintainer
section in Task 4. Deliberately no `CHANGELOG.md` entry, as for T-088.

### Finish (mandatory)

1. Acceptance test green.
2. Tidy the WIP commits, then suggest:

   ```
   ci: delay dependency updates by a week and lock actions and goreleaser (T-167)

   Dependabot waits 7 days before proposing a version. Actions are locked to commits in
   actions.lock and GoReleaser to an exact version, so neither changes without a PR.
   ```

3. Write a summary: files touched, versions locked, and each repository setting as done or pending.
4. Commit locally; do not push or open a PR without approval. Move the ticket to `4-in-review/`.

## Review

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | non-blocking | docs-gap | fixed inline | The new `RELEASING.md` section said every new version waits a week. The user-manual build does not, and two other hand-bumped pins were not mentioned | `.github/scripts/build-manual.sh` runs `brew update`, `brew install codcod/tap/snowball` and `snowball setup` without versions; `actionlint@v1.7.12` in `ci.yml`, `cloudsmith-cli==1.30.0` in `release.yml` | limit the claim, name the manual build as not covered, add the two pins |
| F2 | non-blocking | docs-gap | fixed inline | The steps for changing a `uses:` by hand did not mention the 7-day minimum | `gh actions-lock --help`, "REF NARROWING": a partial tag is locked to the highest matching version, whatever its age | say "an exact version at least 7 days old" |
| F3 | non-blocking | stale-xref | noted | A comment in `release.yml` says "cask" and `homebrew-taps`; the project publishes a formula to `homebrew-tap`. It was there before this branch | `release.yml`, the comment above `HOMEBREW_TAP_GITHUB_TOKEN` | correct it when that step is next edited |

Dispositions: 2 fixed inline (F1, F2), 1 noted (F3).
cost: estimated S, actual S

Verdict: no blocking findings.

**Pending.** Task 5's three repository settings are not changed; each needs the user's go-ahead (decision
7), and `sha_pinning_required` waits for the merge. `manual-smoke` and `ci` have not yet run on the pushed
branch.

- [x] Reviewer independence (step 0): audits delegated to a fresh sub-agent, because the orchestrator wrote the branch. No delegated finding discarded; F1 and F2 re-verified by hand
- [x] Stale-branch check (step 0a): `pickle doctor`, 0 errors and 0 warnings
- [x] Implementation audit: tasks 1-4 met, decisions 1-7 honoured, locked commits and repository ids match the GitHub API; acceptance test re-run by the reviewer, and again after the inline fixes
- [x] Correctness hunt: angle hunt, one pass over all eight angles by the delegated reviewer, no further sub-agents; no correctness findings. `gh actions-lock --verify` was shown to fail on a mismatched `uses:` and on an altered commit
- [x] Consistency audit: no `@v7` or `~> v2` left outside tickets
- [x] Documentation audit: `just docs-check` green; no user-facing surface
- [x] Docs-readability pass: a fresh sub-agent on `RELEASING.md`; 4 suggestions applied with the user's approval, 0 fabricated, 2 outside the diff discarded
- [x] Findings recorded with severity, class and disposition
- [x] Other references: no governing document made false
- [x] Impact sweep: no open ticket depends on or refers to this one

## History

- 2026-12-30 — created (TO DO). source: chat: exploring a one-week delay on dependency upgrades showed that the riskiest ones never go through Dependabot
- 2026-12-30 — TO DO → READY: plan complete; lockfile and repository-setting enforcement confirmed by the user
- 2026-12-30 — plan amended inline: `ci` runs on the PR, not on a branch push, and RELEASING.md states that security updates depend on a repository setting (both from the pickup applicability audit)
- 2026-12-30 — READY → IN DEVELOPMENT: picked up, branch feat/T-167-delay-dependency-updates
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-30 — IN REVIEW → DONE: review clean; 3 non-blocking, all dispositioned (2 fixed inline, 1 noted)
- 2026-12-30 — repository settings: Dependabot alerts and security updates turned on with the user's go-ahead; `sha_pinning_required` still pending, after the merge
- 2026-12-30 — merged to main (PR #127, 5242b62, https://github.com/codcod/pickle/commit/5242b62)
- 2026-12-30 — repository settings: `sha_pinning_required` turned on after the merge with the user's go-ahead; `ci` was green on main first
