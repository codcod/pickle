---
id: T-168
title: build with Go 1.26.12 so releases get the standard library security fixes
project: pickle
depends-on: []
spawned-by: []
impact: high
complexity: low
cost: S
---

# T-168 — build with Go 1.26.12 so releases get the standard library security fixes

## Outcome

After this ships, the released pickle binaries and CI are built with Go 1.26.12, and a vulnerability scan
of pickle no longer reports known problems in the Go standard library.

## Description

`go.mod` says `go 1.26.0`, and CI and the release workflow install exactly that version
(`actions/setup-go` with `go-version-file: go.mod`). Every release therefore ships the February 2026
standard library, without the security fixes in later 1.26 patches. The released 1.6.1 binary reports
`go1.26.0` (`go version -m`).

**Evidence (2026-12-30, `govulncheck` v1.11.0 on `main`).**

| built with | known vulnerabilities in code pickle calls |
|---|---|
| Go 1.26.0 | 32, all in the standard library (`net/http`, `crypto/tls`, `crypto/x509`, `html/template` and others) |
| Go 1.26.12 | 0 |

Most traces go through `pickle serve`. It listens on `127.0.0.1` by default, which limits who can reach
it, but `--addr` can expose it. The scan shows that the code is reachable, not that each problem can be
exploited: several concern TLS or HTTP/2, and `serve` speaks plain HTTP.

**Expected behaviour.**

- CI and releases build with Go 1.26.12. It was released on 2026-12-08, so it meets the one-week wait
  that T-167 introduces.
- `govulncheck ./...` with that version reports no vulnerabilities.
- The user manual still states the Go version needed to build from source correctly
  (`docs/user-manual/installation.adoc` says "Go 1.26+" twice).
- `CHANGELOG.md` has an entry, since released binaries change.

**To settle at refinement.**

1. Which line changes. Raising `go` to `1.26.12` also covers people who run `go install`, whose Go must
   then be at least that version or download it. Adding `toolchain go1.26.12` leaves the minimum at 1.26.0
   and changes only our own builds; `setup-go` reads either line. The first looks better, because
   `go install` users get the fixes too.
2. How the version stays current. Nothing raised it in ten months. Check whether Dependabot can update
   it. If not, choose between a `govulncheck` step in CI, which would also fail unrelated PRs when a new
   vulnerability is published, and a line in the `RELEASING.md` steps.
3. Whether to cut a release straight after the merge. Users get the fixes only from a new release.

**Not in this ticket.** Moving to Go 1.27.

Related: T-167, whose refinement found this and left it out. Its week-long wait is for new versions; this is the
opposite problem, a version that is too old.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-30 — created (TO DO). source: chat: refining T-167 showed that releases are built with Go 1.26.0; a scan found 32 reachable standard library vulnerabilities, none with 1.26.12
