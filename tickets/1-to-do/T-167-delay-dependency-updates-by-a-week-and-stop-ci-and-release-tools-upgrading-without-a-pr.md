---
id: T-167
title: delay dependency updates by a week and stop CI and release tools upgrading without a PR
project: pickle
depends-on: []
spawned-by: []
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

- **Cooldown.** Both entries in `.github/dependabot.yml` (`gomod`, `github-actions`) set
  `cooldown: default-days: 7`. With the weekly schedule, updates arrive roughly 7-14 days after release.
- **Actions pinned to commits.** Every `uses:` in `.github/workflows/` (`ci.yml`, `release.yml`,
  `manual-smoke.yml`) names a full commit SHA with a `# vX.Y.Z` comment. Today they use `@v7`, a moving
  tag: new 7.x releases run at once and Dependabot sees only major versions.
- **GoReleaser pinned.** `version: '~> v2'` becomes one exact version in both `ci.yml` and
  `release.yml`. Today the newest 2.x is installed at release time, in a step that holds
  `HOMEBREW_TAP_GITHUB_TOKEN`. Dependabot does not track this value, so it is bumped by hand, and
  `RELEASING.md` says so, including the one-week wait.
- **Security updates on.** Dependabot alerts and Dependabot security updates are both off for
  `codcod/pickle` (checked 2026-12-30). Security updates skip the cooldown, but only when enabled. This
  is a repository setting, not a file: it needs the user's go-ahead when the ticket is implemented.

**To settle at refinement.**

1. Which versions to pin. Each should itself be at least a week old on the day it is pinned.
2. Whether a check should fail CI when a `uses:` is not pinned to a SHA, or whether review is enough.

**Not in this ticket.**

- *The user-manual build.* `.github/scripts/build-manual.sh` fetches Homebrew, Ruby and npm packages
  unpinned, in the same job that publishes the release. Moving it to a job with a read-only token is a
  larger change.
- *The Go version.* `go.mod` says `go 1.26.0` and `setup-go` reads it from there, so releases are built
  without the standard library fixes in later 1.26 patches. It is the opposite problem, being too
  old, and needs its own bump.
- *`cloudsmith-cli`.* Already pinned to an exact version; its own dependencies are not (T-147, F1).

Related: T-088 (static checks on the workflows), T-147 (the Cloudsmith step).

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-30 — created (TO DO). source: chat: exploring a one-week delay on dependency upgrades showed that the riskiest ones never go through Dependabot
