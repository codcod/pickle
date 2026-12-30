---
id: T-168
title: build with Go 1.26.12 so releases get the standard library security fixes
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: high
complexity: low
cost: S
---

# T-168 — build with Go 1.26.12 so releases get the standard library security fixes

## Outcome

After this ships, the released pickle binaries and CI are built with Go 1.26.12, and a scan of pickle no
longer reports known vulnerabilities in the Go standard library. A weekly check tells you when a new one
affects pickle.

## Description

`go.mod` says `go 1.26.0`, and CI and the release workflow install exactly that version
(`actions/setup-go` with `go-version-file: go.mod`). Every release therefore ships the February 2026
standard library, without the security fixes in later 1.26 patches. The released 1.6.1 and 1.6.2 binaries
both report `go1.26.0` (`go version -m`).

**Evidence (2026-12-30, `govulncheck` v1.11.0 on `main`).**

| built with | known vulnerabilities in code pickle calls |
|---|---|
| Go 1.26.0 | 32, all in the standard library (`net/http`, `crypto/tls`, `crypto/x509`, `html/template` and others) |
| Go 1.26.12 | 0 |

Most traces go through `pickle serve`. It listens on `127.0.0.1` by default, which limits who can reach
it, but `--addr` can expose it. The scan shows that the code is reachable, not that each problem can be
exploited: several concern TLS or HTTP/2, and `serve` speaks plain HTTP.

**Why it went unnoticed.** Nothing watches the Go version. Dependabot's `gomod` updater reads only the
`require` entries of `go.mod` (`go_modules/lib/dependabot/go_modules/file_parser.rb`), so it never
proposes a new `go` line, and Dependabot alerts report nothing for this repository although 32
vulnerabilities are reachable.

**Expected behaviour.**

- CI and releases build with Go 1.26.12. It was released on 2026-12-08, so it meets the one-week wait
  from T-167.
- `govulncheck ./...` with that version reports no vulnerabilities.
- A scheduled workflow runs `govulncheck` on `main` every week and fails when pickle calls code with a
  known vulnerability. It never runs on pull requests.
- `RELEASING.md` says what to do when it fails. The user manual says what happens when the reader's Go is
  older than the version pickle needs.
- `CHANGELOG.md` has an entry, since released binaries change.

**Not in this ticket.** Moving to Go 1.27. Cutting the release is a separate human-approved step after the
merge (decision 5).

Related: T-167, whose refinement found this and left it out. Its week-long wait is for new versions; this is the
opposite problem, a version that is too old.

## Implementation Plan

### 0. Feature branch (mandatory)

```sh
git checkout main && git pull --ff-only
git checkout -b feat/T-168-build-with-go-1-26-12
```

Do all work on this branch and commit locally. Ticket and board changes stay on `main`. Do not push or
open a PR without the user's approval. Before pushing,
`git fetch origin main && git diff --name-only origin/main...HEAD | grep '^tickets/'` must print nothing.

### Prerequisite gate (hard)

- Clean working tree on an up-to-date `main`.
- T-167 is merged (it is: PR #127, `5242b62`). This plan edits its lockfile and its `RELEASING.md` section.
- The lockfile extension: `gh extension list | grep gh-actions-lock` shows v0.5.1. If it is missing, ask the
  user before installing it.
- Go 1.26.12 is still the newest 1.26 patch
  (`curl -s 'https://go.dev/dl/?mode=json&include=all' | grep -oE 'go1\.26\.[0-9]+' | sort -uV | tail -1`).
  If a newer one exists, use it only if it is at least 7 days old or fixes something the scan reports with
  1.26.12, and amend this plan.

### Confirmed design decisions (do not deviate without asking)

1. **Raise the `go` line to `1.26.12`; add no `toolchain` line.** People who run `go install` then get the
   fixes too. With `toolchain`, their minimum would stay 1.26.0. The cost: with `GOTOOLCHAIN=local`, an
   older Go stops with an error instead of downloading 1.26.12.
2. **A weekly scheduled workflow watches for new vulnerabilities, and it never runs on pull requests.** Chosen
   by the user over a line in the release steps and over a scan in `ci.yml`. A finding published overnight
   must not turn an unrelated PR red.
3. **`govulncheck` is pinned to `v1.11.0` and run with `go run`.** That is the version the evidence comes
   from (released 2026-12-10). A pinned version follows T-167; its vulnerability data is still fetched fresh
   on every run.
4. **Raising the Go version stays manual.** The weekly check says when; a person edits one line. A version that
   fixes a reported vulnerability does not wait 7 days, the same as Dependabot security updates.
5. **A 1.6.3 release follows the merge.** Confirmed by the user, because users get the fixes only from a new
   release. It is not part of the branch: after the merge, prepare the changelog per `RELEASING.md` and ask
   the user before pushing the tag.

### Tasks

#### Task 1 — raise the Go version

In `go.mod`, change `go 1.26.0` to `go 1.26.12` (`go mod edit -go=1.26.12`), then run `go mod tidy`. The diff must be
that one line, with `go.sum` unchanged.

#### Task 2 — add the weekly check

Create `.github/workflows/vulnerability-check.yml`:

```yaml
name: vulnerability-check

# Scans pickle's code, its modules and the Go standard library for known vulnerabilities (T-168).
# Weekly, and never on pull requests: a newly published vulnerability must not turn an unrelated PR red.
# When it fails, RELEASING.md says what to do.
on:
  schedule:
    - cron: '17 6 * * 1'
  workflow_dispatch:

permissions:
  contents: read

jobs:
  govulncheck:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7.0.1
      - uses: actions/setup-go@v7.1.0
        with:
          go-version-file: go.mod
          cache: true
      # Pinned and bumped by hand, like actionlint in ci.yml.
      - name: govulncheck
        run: go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
```

If `ci.yml` uses newer action versions by then, use those. Run `gh actions-lock` and commit
`.github/workflows/actions.lock` with the workflow: the repository refuses workflows whose actions are neither
locked nor pinned to a commit. The lockfile diff must only add the new workflow's entry (3 lines).

#### Task 3 — say how to keep Go current

In `RELEASING.md` § "Updating CI and release dependencies":

- Add this bullet after the goreleaser one:

  > - **Go.** Dependabot does not track the `go` line in [`go.mod`](go.mod), which sets the Go version for CI and
  >   releases. The [`vulnerability-check`](.github/workflows/vulnerability-check.yml) workflow scans `main` every
  >   week and fails when pickle calls code with a known vulnerability. If the problem is in the standard
  >   library, raise the `go` line to the patch release that fixes it, without waiting 7 days, and cut a
  >   release: users get the fix only from new binaries. If it is in a module, update that module instead.

- In the goreleaser bullet, change the last sentence to: "`actionlint` in `ci.yml`, `cloudsmith-cli` in
  `release.yml` and `govulncheck` in `vulnerability-check.yml` are pinned and bumped by hand in the same way."

#### Task 4 — user manual and changelog

See *Docs update* below.

### Acceptance test

Run from the repository root on the branch. The blocks are independent, so run them in parallel; `just test` takes
about three and a half minutes.

```sh
# 1. The version, and a build with exactly that version (a newer local Go would otherwise be used)
grep -x 'go 1.26.12' go.mod && ! grep '^toolchain' go.mod
T=$(mktemp -d) && GOTOOLCHAIN=go1.26.12 go build -o "$T/pickle-test" . && go version "$T/pickle-test"   # go1.26.12
git diff --stat main -- go.sum                                    # prints nothing

# 2. The scan passes with 1.26.12: "No vulnerabilities found.", exit 0
GOTOOLCHAIN=go1.26.12 go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

# 3. The same scan fails on the old version, so the weekly check can catch a problem. It must print "Your code is
#    affected by 32 vulnerabilities" (or more) and "exit status 3"; exit 1 alone can also mean the scan did not run
O=$(mktemp -d) && git archive 90caba1 | tar -x -C "$O" && (cd "$O" && \
  GOTOOLCHAIN=go1.26.0 go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...); echo "exit $?"

# 4. Workflows
gh actions-lock --verify                                          # All 4 workflows valid
actionlint                                                        # prints nothing
! grep -n 'pull_request\|push:' .github/workflows/vulnerability-check.yml

# 5. The child's commands, with the Go version CI uses
GOTOOLCHAIN=go1.26.12 just lint
GOTOOLCHAIN=go1.26.12 just build && GOTOOLCHAIN=go1.26.12 just test
just docs-check
```

Scan results depend on the day: if step 2 reports something published after 2026-12-30, stop and tell the user.

**After the merge** (record both in History):

- `gh workflow run vulnerability-check.yml`, then confirm that the run passes and its log shows Go 1.26.12. A new
  workflow can only be started by hand once it is on `main`.
- After the 1.6.3 release: download one archive and confirm `go version -m pickle` reports `go1.26.12`.

### Docs update (mandatory when user-facing)

- `docs/user-manual/installation.adoc`, § "go install": keep "Go 1.26+, any platform:". After the code block, add: "If
  your Go is older than the version pickle needs, it downloads that version for the build. With
  `GOTOOLCHAIN=local` set, it stops with an error instead." No patch number, so the page does not go stale at
  every bump. § "From source" keeps "Go 1.26+"; the same Go behaviour applies.
- `RELEASING.md`: Task 3.
- `CHANGELOG.md`, `[Unreleased]`, new heading `### Security`:

  > - Release binaries are built with Go 1.26.12 instead of 1.26.0, which brings the security fixes made to Go's
  >   standard library since February 2026. Installing with `go install` or building from source now needs
  >   that version; an older Go downloads it by default (T-168).

### Finish (mandatory)

1. Acceptance test green.
2. Docs and changelog updated as above.
3. Summarise the files touched, the decisions and anything deferred.
4. Suggested commit, one for the whole branch:

   ```
   build: build with Go 1.26.12 and check for vulnerabilities weekly (T-168)

   go.mod pinned Go 1.26.0, so releases shipped a standard library with 32 known
   vulnerabilities in code pickle calls. Go 1.26.12 has none. Dependabot does not
   track the go line, so a weekly govulncheck run now reports new ones.
   ```

5. Commit locally, do not push, and move the ticket to `4-in-review/`. Approval, push and the PR come at the end
   of the review; merging is the human's.

## Review

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | non-blocking | docs-gap | fixed inline | The manual and the changelog said an older Go downloads the exact version pickle needs. `go install` picks the newest patch instead | Go 1.24.3 with `GOTOOLCHAIN=auto`, installing a module that requires 1.26.0: `switching to go1.26.12` | say "a new enough one" |
| F2 | non-blocking | docs-gap | noted | `RELEASING.md` does not say that GitHub disables schedules in a public repository after 60 days without activity | GitHub platform behaviour, not reproduced; same as audit A3 | add a sentence if the repository goes quiet |
| F3 | non-blocking | correctness | noted | The weekly scan runs as Linux, so it cannot see calls made only from Windows-only files | reproduced in a scratch module: a vulnerable call in a `_windows.go` file gives exit 0 with `GOOS=linux` and exit 3 with `GOOS=windows`. In pickle that is `lock_windows.go` and `group_windows.go`. All six released platforms scan clean with 1.26.12, and Dependabot alerts cover `golang.org/x/sys` | install the scanner and run it once per `GOOS` if Windows-only code grows; this changes decision 3 |
| F4 | non-blocking | test-gap | noted | `TestCertify` can fail on a race with git's own maintenance. It was there before this branch | failed once under parallel load: `git clone` could not copy `.git/objects/maintenance.lock`, which had just been removed. Passed in the full `just test` | turn off automatic git maintenance in the test repositories if it fails again |

Dispositions: 1 fixed inline (F1), 3 noted (F2, F3, F4).
cost: estimated S, actual S

Verdict: no blocking findings.

**Pending.** The user's approval to push. After the merge: start `vulnerability-check` by hand once, then the 1.6.3 release
(decision 5).

- [x] Reviewer independence (step 0): audits delegated to a fresh sub-agent, because the orchestrator wrote the branch. Its F1 was reproduced again by hand. No delegated finding discarded
- [x] Stale-branch check (step 0a): `pickle doctor`, 0 errors and 0 warnings
- [x] Implementation audit: tasks 1-4 met, decisions 1-4 honoured, decision 5 follows the merge; acceptance test re-run by the reviewer. After the F1 wording fix, `just docs-check` and `just lint` re-run
- [x] Correctness hunt: host code-review tool, run by the top-level session; angle 7 run separately by the delegated reviewer, no findings. The tool's one finding was half right: its claim that a Linux scan skips vulnerabilities listed as Windows-only was disproved (GO-2025-3750 is reported with `GOOS=linux`) and discarded; the rest is F3
- [x] Consistency audit: no stale Go version left outside tickets
- [x] Documentation audit: `just docs-check` green; coverage in the manual, `RELEASING.md` and the changelog
- [x] Docs-readability pass: a fresh sub-agent; 4 suggestions, 0 fabricated, 0 outside the diff; one is covered by the F1 fix, three await the user
- [x] Findings recorded with severity, class and disposition
- [x] Other references: no governing document made false
- [x] Impact sweep: no open ticket depends on or refers to this one

## History

- 2026-12-30 — created (TO DO). source: chat: refining T-167 showed that releases are built with Go 1.26.0; a scan found 32 reachable standard library vulnerabilities, none with 1.26.12
- 2026-12-30 — TO DO → READY: plan complete; user chose a weekly govulncheck workflow and a 1.6.3 release after the merge
- 2026-12-30 — plan amended inline: acceptance step 3 now checks the scan's own output, because `go run` exits 1 for any failure (applicability audit A1). A2 noted: push `main` before the feature branch. A3 noted: GitHub disables schedules in a public repository after 60 days without activity
- 2026-12-30 — READY → IN DEVELOPMENT: picked up, branch feat/T-168-build-with-go-1-26-12; applicability audit: 0 blocking, 1 fixed inline, 2 noted
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green with Go 1.26.12, full test suite included
- 2026-12-30 — IN REVIEW → DONE: review clean; 4 non-blocking (1 fixed inline, 3 noted); not yet pushed
- 2026-12-30 — review follow-up: the user approved the three remaining readability suggestions; applied before the push, `just docs-check` green, all five PR checks passed
- 2026-12-30 — merged to main (PR #128, 3e45315, https://github.com/codcod/pickle/commit/3e45315)
- 2026-12-30 — first `vulnerability-check` run on `main`, started by hand: passed with Go 1.26.12, no vulnerabilities (https://github.com/codcod/pickle/actions/runs/52759439659). Still open: the 1.6.3 release (decision 5)
- 2026-12-30 — released in v1.6.3 (6718fbd, https://github.com/codcod/pickle/releases/tag/v1.6.3): all six downloaded binaries report `go1.26.12` and match `checksums.txt`. Decision 5 is done
