---
id: T-166
title: point the docs and release workflow at the renamed Cloudsmith apt repository codcod/pickle
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: high
complexity: low
cost: S
---

# T-166 — point the docs and release workflow at the renamed Cloudsmith apt repository codcod/pickle

## Outcome

After this ships, a Debian or Ubuntu user can install pickle with the commands in the manual again,
a user of the old apt repository can read how to switch, and the next release's `.deb` packages
reach the repository users install from.

## Description

The Cloudsmith apt repository was renamed from `codcod/pickle-cli` to `codcod/pickle`. Checked on
2026-12-30:

- `codcod/pickle` serves versions 1.4.3 to 1.6.1 for amd64 and arm64.
- Every `codcod/pickle-cli` URL (setup script, key, package index, API) returns 404, with no
  redirect. The install commands in the manual are therefore broken.
- `.github/workflows/release.yml` still pushes to `codcod/pickle-cli`. The step soft-fails, so the
  next release would publish no `.deb` to apt and show only a warning.
- On a machine that still has the old source, `apt update` exits 100. The new `setup.deb.sh` fails
  there too and removes its own source again, because it runs `apt-get update` itself. The old
  source file has to go first (reproduced in an `ubuntu:24.04` container).

The `.deb` package was always named `pickle`, so `.goreleaser.yaml` does not change. T-147 chose
the old slug only because Cloudsmith still reserved `pickle`; its decision 2 foresaw this move.

## Implementation Plan

### 0. Feature branch (mandatory)

```
git checkout main
git checkout -b feat/T-166-cloudsmith-repo-rename
```

### Prerequisite gate (hard)

`curl -s -o /dev/null -w '%{http_code}' https://dl.cloudsmith.io/public/codcod/pickle/setup.deb.sh`
prints `200`. Nothing else blocks the work.

Not a gate, but a human check before the next tag: the key in the `CLOUDSMITH_API_KEY` repository
secret (set 2026-11-04) must have write access to `codcod/pickle`.

### Confirmed design decisions (do not deviate without asking)

1. **The repository is `codcod/pickle` everywhere it is current.** This supersedes the slug in T-147
   decision 2; the rest of that decision (`any-distro/any-version`, one `env:` value) stands.
2. **History keeps the old name.** The 1.5.0 changelog entry, T-147 and the retros are not edited.
3. **The migration note says to remove the old source file before adding the new repository.** In the
   other order the setup script fails.
4. **The local file names in the by-hand instructions become `pickle.gpg` and `pickle.list`.** They
   follow the repository name, as before.

### Tasks

#### Task 1 — `.github/workflows/release.yml`

Set `CLOUDSMITH_REPO: codcod/pickle`. Drop "and why the slug is pickle-cli" from the step comment.

#### Task 2 — `docs/user-manual/installation.adoc`, *Debian and Ubuntu (apt)*

Use `codcod/pickle` in the prose and all URLs, and `pickle.gpg` / `pickle.list` in the by-hand
commands. Add a short paragraph for users of the old repository: the symptom (`apt update` reports a
404 for `codcod/pickle-cli`), then the command that removes both possible source files,
`codcod-pickle-cli.list` (setup script) and `pickle-cli.list` (by hand), then add the repository
as above.

#### Task 3 — `README.md` and `RELEASING.md`

Replace the repository name in `README.md` and in `RELEASING.md` (intro, push step, secret, re-push
command, retention URL). Delete the *Why `pickle-cli`* bullet.

#### Task 4 — `CHANGELOG.md`

Under `[Unreleased]` / *Changed*, add an entry naming the new repository and the one action old apt
users must take.

### Acceptance test

1. `rg -n --hidden 'pickle-cli' .github README.md RELEASING.md DESIGN.md docs CHANGELOG.md` prints
   only the migration note, the new changelog entry and the 1.5.0 changelog entry.
2. In a throwaway `ubuntu:24.04` container, first install `sudo curl gnupg ca-certificates`, then
   write both old source files by hand (the old setup script is gone), `codcod-pickle-cli.list` and
   `pickle-cli.list`. The manual's remove command followed by its setup commands installs pickle,
   and `pickle version` prints a version. In a second container without old source files, the
   by-hand commands do the same.
3. `just build`, `just test`, `just lint` and `just docs-check` pass.

The push itself cannot be tested before a release; check the *Publish .deb to Cloudsmith* log after
the next tag.

### Docs update (mandatory when user-facing)

Tasks 2 to 4 are the docs update, changelog entry included.

### Finish (mandatory)

Summarise, and tidy the branch into two commits, no push:

- `ci(release): push .deb packages to codcod/pickle (T-166)`
- `docs: point apt users at the renamed Cloudsmith repository (T-166)`

## Review

## History

- 2026-12-30 — created (TO DO). source: chat: the user renamed the Cloudsmith repository from pickle-cli to pickle and asked what the project needs; the old URLs return 404
- 2026-12-30 — TO DO → READY: plan complete
- 2026-12-30 — plan amended inline: applicability check, no blocking findings; G1 (acceptance step 2 lacked its container prerequisites) and G2 (it tested only one of the two old source files) fixed inline; G3 (Cloudsmith's own metadata and key user id still say pickle-cli), G4 (the 1.6.1 PDF and EPUB keep the old commands until the next release) and G5 (T-159 edits other parts of the same two files) noted
- 2026-12-30 — READY → IN DEVELOPMENT: picked up
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
