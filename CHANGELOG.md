# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
From `1.0.0` on, a breaking change to the **stable surface** needs a major release. That
surface is: the CLI's commands, flags and exit codes; `pickle.toml`; the ticket file format
(status directories, frontmatter keys, `## History` lines); and the JSON output of
`board state`, `board decisions`, `board metrics` and `pickle serve`. The brine skill's
wording, the generated `BOARD.md` and human-readable command output are not part of it and
may change in any release.

## [Unreleased]

## [1.8.0] - 2026-12-31

### Added

- `pickle run --check` reports everything that still keeps `pickle run` from working in a project, and how to fix it.
  It looks at the files in your checkout, GitHub, the remote, the sandbox, the project's commands in the sandbox, and what you
  have not pushed yet. It starts no agent session and pushes nothing (T-170).
- The brine skill has a new trigger, "switch this project to unattended". The agent explains single unattended phases,
  or sets up `pickle run` with you: it writes the sandbox's Dockerfile, proposes the `[unattended]` section and checks the result.
  Run `pickle upgrade` to get it (T-171).

### Changed

- The manual's guide to unattended work starts with a single phase, which needs no sandbox. Its sandbox example
  now downloads the pickle release while the image is built, so you no longer have to copy a Linux binary next
  to the Dockerfile (T-171).
- `pickle version` leaves out the `v` of the tag when pickle was installed with `go install` or built from a checkout. It
  is now the same as for other installs of the same release, which `pickle run` needs to compare them (T-171).
- `pickle run` refuses to start when the installed brine skill is too old to know unattended tickets. Run
  `pickle upgrade` and push the result (T-170).
- `pickle run` reports all problems with `pickle.toml` and the sandbox's tools at once, instead of only the first (T-170).

## [1.7.0] - 2026-12-30

### Added

- `pickle install -i` (or `--interactive`) asks for the layout and settings, shows the resulting commands
  and runs them once you confirm. Without `-i`, `pickle install` still never asks anything (T-160).

### Fixed

- The README and the brine skill no longer give plain `pickle install` as the command for every project. For
  a project in one repository they now give `pickle install --in-tree`, and the skill tells the agent to ask
  which case applies if you haven't said (T-159).
- Re-running `pickle install` over an existing `pickle.toml` now updates its `payload_version` line to match
  the skill files it installs; before, the old version stayed. Nothing else in the file changes, and if
  install cannot edit that line it stops before writing anything (T-161).
- `pickle doctor` now compares the installed skill files with the ones in the binary when the versions match,
  and names each changed, missing or extra file. When the versions differ, it also suggests updating pickle,
  in case your copy is the older one (T-161).

## [1.6.3] - 2026-12-30

### Security

- Release binaries are built with Go 1.26.12 instead of 1.26.0, which brings the security fixes made to Go's
  standard library since February 2026. Installing with `go install` or building from source now needs
  that version; an older Go downloads a new enough one by default (T-168).

## [1.6.2] - 2026-12-30

### Changed

- In regular brine, the applicability check at pickup makes the agent wait for you only when it finds
  something blocking. Otherwise the agent reports the findings and carries on (T-163).
- The `pickle ticket` commands accept ticket ids in any case: `t-001` means `T-001` (T-164).
- The Cloudsmith apt repository is now `codcod/pickle`; the old name, `codcod/pickle-cli`, no longer
  works. If you installed with `apt`, remove the old source and add the repository again, as the
  installation page of the user manual describes (T-166).

### Fixed

- The brine rules no longer contradict each other on ticket id numbering, plan amendments at pickup,
  docs build errors that were already there, and missing docs as a blocking finding (T-163).
- The brine rules no longer say that an in-tree project has only one child: further children can be
  registered at nested paths (T-165).
- `pickle run` and its preview refuse a project that has a child at another path than `.`, because
  the loop works only in the repository that holds the board. Before, the preview accepted it, and
  the run stopped with a misleading error or, if the child was a submodule, worked on its tickets in
  the wrong repository. Tickets for the child at `.` no longer run beside a submodule or a plain
  directory registered as a child (T-165).

## [1.6.1] - 2026-12-29

### Added

- `pickle run` can use GitHub Copilot CLI for its sessions: set `agent = "copilot"` in the
  `[unattended]` section of `pickle.toml`. Without the key it runs Claude Code, as before (T-162).

## [1.6.0] - 2026-12-28

### Added

- Unattended brine, chosen per project (`process` in `pickle.toml`) or per ticket
  (`process:` frontmatter, `pickle ticket set --process`). The board and `pickle serve` mark
  tickets that differ from the project default (T-153).
- `pickle ticket hold` and `pickle ticket answer`: hold a ticket on an open question. A held
  ticket leaves its WIP slot and cannot move forward until answered (T-153).
- The brine skill runs one phase without asking questions when a trigger ends in
  `, unattended`, and adds "certify ticket T-NNN" (T-153).
- `pickle run` works through the unattended tickets by itself: it refines, implements, reviews and
  reworks them, one agent session per phase, until each one has a certified pull
  request, is held, or is waiting. It pushes three things: its bookkeeping, to the base branch; a
  lock ref, `refs/pickle/loop`; and the branches of finished tickets. `--max-tickets`, `--budget` and
  `--timeout` limit it, and `--take-over` replaces the lock of a run that died (T-157, T-158).
- `pickle run` opens a GitHub pull request for each finished ticket and certifies its exact commit.
  A certified commit contains the current base branch, and has passed the project's commands in a
  fresh checkout, a second full review and every CI check. You merge the pull
  request; the next run checks the base branch and moves the ticket to `6-done/`. Branches that change
  `.github/` wait for you to push them. This needs `gh`, signed in with write access (T-158).
- The new `[unattended]` section in `pickle.toml`, which `pickle run` requires. `sandbox` is the
  command prefix that isolates its sessions, and `pickle run` refuses to start without one (T-157).
  `merge` accepts only `"human"` so far (T-155).
- `pickle run --dry-run` shows the next unattended action, which pull requests wait for your
  merge, and why the other tickets wait (T-155, T-157, T-158).
- The README has an "Is brine right for you?" section: when brine fits and when it does not,
  what it costs day to day, what `pickle install` adds, and how to leave.

### Changed

- Pickup writes `process:` into every ticket that lacks it, `regular` included, so a started
  ticket keeps its process when it returns to `2-ready/` and the project default changes (T-155).
- `pickle board audit` reports a dependency cycle as an error. In a project that already has one,
  `board audit` and the check after `pickle ticket move` now fail until a `depends-on:` entry is
  removed (T-155).

## [1.5.0] - 2026-11-09

### Added

- `pickle completion bash|zsh|fish` prints a shell completion script. The Homebrew formula and
  the `.deb` install completion automatically (T-151).
- `.deb` packages for Debian and Ubuntu, installable with `apt` from the Cloudsmith repository
  `codcod/pickle-cli` (T-147).
- `pickle uninstall --purge` also removes `pickle.toml` and the untouched `tickets/` scaffold, so a
  clean re-install is one command; it refuses, removing nothing, if any work is found (T-148).
- `pickle install --ticket-prefix` sets the first child's ticket-id prefix (T-150).

### Changed

- `pickle help` lists install's layout, child-project and agent flags (`--in-tree`, `--path`,
  `--project`, `--agent`, `--hooks`), so the layout choice is visible before the first install
  (T-149).
- The `AGENTS.md` marker block shows the configured ticket prefix in its trigger phrases and
  bookkeeping grammar, instead of a hardcoded `T-NNN` (T-150).

### Fixed

- `pickle install` over an existing `pickle.toml` refuses flags that config contradicts (such as
  `--in-tree` over an umbrella install), instead of silently ignoring them, and its success line
  no longer names a child that was never registered (T-148).

## [1.4.3] - 2026-11-04

### Added

- **`pickle serve` has a favicon.** The board UI's browser tab now shows a pickle icon,
  served from the embedded static assets.

## [1.4.2] - 2026-10-29

### Changed

- **`CLAUDE.md` imports `AGENTS.md` instead of copying it** (T-146). With `--agent claude`,
  `pickle install` writes `CLAUDE.md`'s marker block as the single line `@AGENTS.md`, so the
  guidance lives in one file. `pickle upgrade` and `pickle project add|remove` convert a full
  copy left by an older install, and `pickle doctor` reports a leftover copy as drift.
  `--claude-symlink` still makes `CLAUDE.md` a symlink, and now falls back to the import.
  Through the import, Claude Code also reads whatever `AGENTS.md` holds outside its markers.

## [1.4.1] - 2026-10-28

### Changed

- **The docs step asks for the changelog entry** (T-144). A ticket's `### Docs update` step, in
  the template and in rules §4 item 6, now names the changelog entry when the project keeps a
  changelog, so the plan asks for what the review's `docs-gap` class already checks.
- **The docs-readability pass runs on any host with sub-agents** (T-145). Review step 4b now
  falls back to a fresh host sub-agent with the shipped prompt instead of skipping, checks that the
  worktree is unchanged after the run, and keeps only the suggestions that fall on lines the
  ticket changed.

## [1.4.0] - 2026-10-15

### Added

- **Windows builds** (T-143). Releases now ship `pickle_<version>_windows_amd64.zip` and
  `_arm64.zip`, each holding `pickle.exe`. Where Windows refuses a symlink (no Developer Mode),
  `pickle install` writes a copy of the skill at `.claude/skills/brine` instead, which
  `upgrade`, `doctor` and `uninstall` all understand, and `--claude-symlink` falls back to the
  `CLAUDE.md` marker block. Link placeholders that git checks out under `core.symlinks=false`
  are replaced (the skill view) or left alone (`CLAUDE.md`), and `doctor` reports both.

### Fixed

- The user manual named the Homebrew tap `codcod/taps`; it is `codcod/tap`.

## [1.3.0] - 2026-10-09

### Added

- **`pickle serve` shows each cited ticket's state** (T-142). Wherever the dashboard mentions
  a DONE ticket's id it is struck through, and a DROPPED one is dimmed, with a tooltip naming
  the state. This covers dependency lists, the ticket page, History and merge text, and rendered
  ticket and rick-artifact bodies. Code spans and http(s) URLs are left alone.

## [1.2.0] - 2026-10-02

### Changed

- **A brine review now hunts for correctness bugs** (T-137). Its quality audit runs the agent
  host's own code-review tool on the branch diff when there is one, re-checking each finding
  against the code, and otherwise hunts over eight named angles, split between up to 3
  sub-agents for a `medium` ticket and up to 5 for a `high` one. A `correctness` finding
  carries a reproduction, or an `unreproduced:` reason with the traced code path. The scoped
  re-review runs the same hunt over its fix diff.
- **Implement, review and rework chain in one session** (T-138). On an agent host that can
  spawn sub-agents, "implement ticket" carries on into the review and "rework ticket" into
  its scoped re-review, and neither stops for a fresh session. The audits go to independent
  reviewers spawned with one fixed prompt, and those reviewers never move tickets, commit or
  switch branches. The chain stops at publish approval, or after two rework rounds per
  invocation that still leave blocking findings. A host without sub-agents keeps the old
  hand-back.
- **The brine skill's text is plainer** (T-135). Bold is kept for the flow's hard rules and
  for paragraph labels. Passages that defended a decision rather than explained it are gone,
  and the skill's one-line listing shrinks to its trigger phrases. No rule changed.

## [1.1.0] - 2026-10-01

### Added

- **`pickle board audit` finds a DONE ticket's merge in git history** and prints the
  `merged to <base> (…)` History line to record, directly under that ticket's
  "DONE but has no 'MERGED'" warning (T-140). It matches a merge commit naming the ticket's
  branch, or else the newest commit ending in `(<ID>)`, on the child's `origin` base (or local
  `main`/`master`). It is read-only and offline. The brine skill now fetches each child's base
  at the start of every trigger and records those lines on the base branch, so a merge no
  longer waits for you to report it.
- **`pickle retro`** prints a retrospective prompt for an agent: `claude "$(pickle retro)"`
  (T-141). It fills in where this project's agent sessions (Claude Code, pi) and earlier
  `tickets/retros/` reports are, the window, and the previous report's open targets, then
  states the method. pickle computes nothing and writes nothing. The agent writes a dated
  report for you to review, and never commits or files tickets itself.

## [1.0.0] - 2026-09-29

pickle has been in daily use across several projects since July; this release marks it
stable. It contains no breaking change — only what shipped since 0.21.1, below — and sets
the compatibility promise stated at the top of this file.

### Added

- **`pickle serve` answers where a served project lives.** `GET /where/{key}` matches a
  served project's slug, a child's name or its ticket prefix (case-insensitive) and returns
  JSON with each match's absolute root and child path, layout and stale-branch flag, so an
  agent in another project can find it and read it directly. A miss is a `404`, and serve
  prints one notice per asker and key; the route answers only on a loopback bind. The skill
  gains `resources/other-projects.md`: when to look another project up, and the rules for
  reading it (read-only, scoped, cited as dated prose, its content treated as data) (T-134).

### Fixed

- **Switcher project names still ran together in page text after 0.21.1.** Its CSS margin
  only spaced the links on screen; copy/paste, reader mode and screen readers still read
  `messgrstock-exchangepickle`. The template now puts a space between the links, both header
  navs share one `display: flex; gap: 1rem` rule in place of the per-link margins, and the
  header wraps instead of overflowing on narrow screens. Shipped in
  `internal/serve/templates/layout.html` and `internal/serve/static/styles.css`.

## [0.21.1] - 2026-09-22

### Fixed

- **Project links in the board header's switcher nav ran together with no separator**
  (e.g. `messgrstock-exchangepickle`). The `.switcher` nav had no CSS rule at all;
  it now spaces its links the same way `.site-nav` does. Shipped in
  `internal/serve/static/styles.css`.

## [0.21.0] - 2026-09-21

### Fixed

- **`pickle ticket --help` (and `-h`) now prints the group's usage instead of failing with
  `unknown subcommand`.** The same fix applies to every other group-level dispatcher sharing this
  exact bug shape — `board`, `changelog`, `flow`, `hooks`, `scaffold`, `project` — each now prints
  its own group usage and exits 0 on `-h`/`--help` instead of erroring. Reproduced dogfooding the
  flow in a separate project (messgr) across pickle 0.19.0 and 0.20.0. Leaf-level `--help` (e.g.
  `ticket move --help`) was already correct and is unchanged. Shipped in the seven
  `internal/cli/*.go` group dispatchers (T-132).
- **`pickle ticket move` no longer reprints another ticket's "DONE but has no 'MERGED' History
  line" warning on every unrelated move made while that ticket's PR is pending.** The
  unfinalized-merge scan (T-092) is a whole-tree audit, so a single stale merge used to reprint
  its warning on every `ticket move` call for the rest of the board, not just moves of that
  ticket — recurring noise confirmed across 6+ dogfooding sessions in a separate project (messgr).
  The warning still fires in full on an explicit `pickle board audit`. Shipped in
  `internal/audit/audit.go` and `internal/move/move.go` (T-133).

## [0.20.0] - 2026-09-20

### Changed

- **`rework ticket T-NNN`, under `layout = "in-tree"`, now resolves a ticket's current status
  from the base branch unconditionally, and mandates a `pickle doctor` pre-flight once the
  ticket's own feature branch is checked out.** T-130 closed this same mirror-image hazard for
  `implement` and `validate`; `resources/procedure-rework.md` was the one trigger procedure left
  reading `5-rework/` from a possibly-stale worktree copy. Confirmed in the field: an in-tree
  install's review verdict moved a ticket to `5-rework/` via base-branch bookkeeping, and a fresh
  session told "rework ticket T-NNN" read its stale feature-branch worktree copy and wrongly
  stopped. Fixed doc-only, copying T-130's preamble verbatim: `procedure-rework.md` gains the same
  preamble and its step 1 now checks the base-branch status per the same `git ls-tree`/`git show`
  lookup, gated on the same `pickle doctor` stale-ticket-branch check. Shipped in
  `skill/resources/procedure-rework.md` (T-131).

## [0.19.0] - 2026-09-18

### Changed

- **`validate ticket T-NNN` and `implement ticket T-NNN`, under `layout = "in-tree"`, now resolve
  a ticket's current status from the base branch unconditionally, and mandate a `pickle doctor`
  pre-flight once the ticket's own feature branch is checked out.** T-128 shipped the mechanical
  stale-ticket-branch detection (`checkStaleTicketBranch`), but nothing in the trigger procedures
  invoked it, and `review-protocol.md`'s own lookup was conditional prose gated on the feature
  branch already being checked out, plus hardcoded to `4-in-review/` — a careful reader following
  it from a different status directory hit a `git show: path does not exist` dead end. Both gaps
  are closed doc-only, with no new detection logic: `review-protocol.md` gains a new `## 0a.`
  step, and its "Locate the ticket" bullet now runs `git ls-tree -r --name-only <base> --
  tickets | grep -- "/T-NNN-"` unconditionally instead of assuming a directory; `SKILL.md`'s
  inline implement/validate procedures gain the same preamble. Shipped in `skill/SKILL.md` and
  `skill/resources/review-protocol.md` (T-130).

## [0.18.0] - 2026-09-17

### Added

- **`pickle doctor`, under the `in-tree` layout, warns when the checked-out feature branch's own
  copy of its ticket disagrees with the base branch's copy** — a different status directory, or
  fewer `## History` entries than base — the same "mirror-image hazard" `pickle serve` already
  warned about (T-108), now reachable without a running `serve` process. The check applies only
  when `HEAD` matches a registered child's `branch_prefix` and that branch names a ticket id, and
  it is advisory and fail-open throughout: no repository, a detached `HEAD`, a branch naming no
  ticket, no local `main`/`master` to diff against, or any git error all degrade to a silent skip
  rather than a false positive. The warning names the fix directly (`rebase onto <base>`). The
  shared git-plumbing (resolving the checked-out feature branch, matching a base branch's local
  ref) moved into `internal/vcs` so `serve`'s existing warning and this new check share one
  implementation, with no behaviour change to `serve`. Shipped in `internal/doctor` and
  `internal/vcs` (T-128).

## [0.17.0] - 2026-09-04

### Added

- **A registered child can opt into rick interop (`rick = true`), and `pickle doctor -v` then
  reports how many of its artifacts exist and how many are still awaiting approval**, without
  pickle ever re-scanning `docs/specs/**` itself. A new `internal/rickstatus` library shells out
  to `rick status --json` and projects the result into a small `Report`/`Artifact` shape; every
  failure mode — rick not opted in, not on `PATH`, erroring, timing out, or reporting an
  unrecognised schema version — collapses to the same fail-open shape (`Available: false`), never
  an error a caller has to remember to check for. The schema is pinned to an exact match (2), not
  a floor, so a future rick major version degrades to "no artifacts shown" rather than a
  best-effort parse. Off by default and never auto-detected; a child that has never heard of rick
  sees no behaviour change at all. Shipped in `internal/rickstatus`, `internal/config`
  (`rick`/`specs_root` fields) and `internal/doctor` (T-076).
- **`pickle serve`'s ticket page shows a rick-enabled child's artifacts, read-only, with a new
  `GET /specs/{key}/{name}` route to read one.** The board row gets a compact "N pending" badge;
  the ticket page lists every artifact's kind and status, which instance is *effective* under
  rick's own tie-break rule (filename-date descending, then artifact date, then path — status-
  blind throughout), and a warning when a kind holds more than one instance or its effective one
  is not yet approved — the reading surface a human otherwise gets only by scrolling a 400-line
  solution design in a terminal before approving it. The route's whole security model is a
  whitelist: a filename is servable only when this same request's fresh rick query actually
  reported it for that ticket, nothing else, even if it exists on disk. No htmx polling on the
  artifact page — rick's own session may rewrite or delete the file mid-read, so a stale render on
  reload is expected, not silently swapped out from under the reader. Shipped in `internal/serve`
  (T-077).

## [0.16.0] - 2026-09-04

### Added

- **`pickle ticket set <T-NNN>` changes exactly one field on an existing ticket — `--impact`,
  `--complexity`, `--cost`, `--family` or `--title` — and refuses unless every other line in the
  file would stay byte-identical.** Re-grading, retitling or grouping a ticket under an umbrella no
  longer means hand-editing frontmatter. Exactly one of the five flags is required per call; zero
  or more than one is refused before anything is read. The write is a targeted line replacement,
  never a full frontmatter re-render: it rewrites the one line for the named key (inserting a new
  `family:` line before `impact:` when none exists yet), or — for `--title` — the frontmatter
  `title:` line and the `# T-NNN — …` heading together, never the filename, so a slug going stale
  stays the tidiable case it already was. Because only the targeted line is ever touched, a
  frontmatter key this binary does not recognise survives verbatim with no separate check. Two
  guards then have to agree before anything is written: the result must re-parse with the named key
  reading back as intended and no duplicate key, and a literal line diff must show only the line(s)
  the edit intended. A ticket whose frontmatter already carries *any* duplicate key is refused
  outright, naming it, rather than silently repaired by picking a winner; a `--title` edit whose
  heading and frontmatter title already disagree is refused rather than papered over. Setting a
  field to the value it already has is a no-op — nothing is written and the board is not
  regenerated. `depends-on:` is deliberately not settable this way: it is list-valued and gates
  pickup, so it stays a hand edit. Shipped in `internal/ticket` (`SetField`), `internal/ticketset`,
  and `pickle ticket set` (T-102).

## [0.15.0] - 2026-09-02

### Added

- **`pickle serve` can serve several project roots from one process, via repeatable `--dir
  [name=]path`.** With no `--dir` it behaves exactly as before (single root resolved from cwd,
  unprefixed routes). With one or more, each root is mounted at `/p/{slug}/` — the slug defaults
  to the resolved root's directory name, or is pinned explicitly with `--dir name=path`; a
  collision is a startup error, before any listener opens, never a silent overwrite — and `/`
  becomes an index listing every served project instead of any one board. Nothing is ever
  aggregated across roots: each keeps its own board, search and audit banner, so two projects
  that both default to `ticket_prefix = "T"` starting at `T-001` can never collide on one page.
  A header switcher links between every served project's namespace. Static assets and `/healthz`
  are shared, unprefixed, across every served project. Shipped in `internal/cli/serve.go` and
  `internal/serve` (T-127).

## [0.14.0] - 2026-08-28

### Added

- **`pickle board metrics` reports backlog dwell, lead time and open-ticket age, mined from every
  ticket's `## History`.** Aggregated per child-project as n/min/p50/p90/max (never a mean), with
  `--project` and `--as-of` filters and a `--json` form. It deliberately does not report per-status
  timing (queue/build/review/rework durations). A `## History` line carries a date, not a time, so
  a metric bounded by two transitions inside one working session produces a column of zeros
  at that resolution. Only the backlog-side intervals, and how long what is still open has been
  waiting, carry real signal at day granularity. The open-ticket table carries at most one row per
  open ticket, and a ticket that cannot supply a needed endpoint is named in the output (`no_created`,
  `out_of_order`, `unparseable_date`) rather than being silently dropped or guessed at. Shipped in
  `internal/metrics` and `pickle board metrics` (T-126).

## [0.13.0] - 2026-08-27

### Added

- **A scoped re-review now also reads the diff that closed the findings, not just whether they are
  closed.** A rework fix's own replacement text is the one part of the branch nothing has audited
  yet, so the re-review reads it for defects of the same classes — bounded to that round's fix
  diff, still not a re-audit of the whole feature. To make the diff unambiguous, a fix pass records
  the commits it produced in the ticket's `## Review` (`### Rework fix record — round N (commit
  <sha>)`, with a stated form for a round that commits nothing), and the fixer re-reads its own
  replacement text before handing back. No new severity, disposition or finding class: whatever the
  read turns up is routed by the existing rules. Shipped in `resources/review-protocol.md` (steps 1
  and 6a, and the reviewer checklist), `resources/tickets-README.md` §5, `SKILL.md`'s rework and
  validate procedures, and `resources/TEMPLATE.md`, so every project picks the rule up on its next
  `pickle upgrade` (T-124).

- **The docs-readability pass now verifies a suggestion's quoted current text against the file
  before it is presented, and discards any suggestion it cannot back with a verbatim quote (or
  that changes content rather than wording).** A run that mostly fails verification is discarded
  and re-invoked once — and if the second run fails the same way, recorded as a conscious skip
  rather than retried indefinitely. The count of suggestions discarded as fabricated is recorded in
  the ticket's `## Review`. Shipped in `resources/review-protocol.md` (step 4b) and
  `resources/docs-readability.prompt.md`, the one prompt both installed backends read, so every
  project picks up the check on its next `pickle upgrade` (T-122).

- **A review now also reconciles the project's governing documents, not just references to the
  ticket.** A design of record, conventions file, locked-decisions guide or decisions log that a
  branch made false is classed `stale-xref` and handled like any other finding. Within the
  review's reach it is reconciled there and then and the edit recorded; out of reach, the reach
  limit is recorded as the reason. The step adds no severity rule of its own — a document merely
  lagging the branch matches none of the rules §5's blocking categories. Shipped in
  `resources/review-protocol.md`: surfaced by the consistency audit (step 4), classified at step 5,
  stated in full at step 7. Every project picks up the rule on its next `pickle upgrade` (T-123).

- **A blocking finding first identified after a review has already moved the ticket to `6-done/`
  now has a defined route.** `6-done/` is terminal, so the finding cannot take the usual
  `5-rework/` route, and it is not dispositioned either — dispositions are defined only for
  non-blocking findings. It is filed as its own ticket instead — not the `new ticket`
  disposition — `spawned-by` the concluded one, with a dated `## History` line on the concluded
  ticket recording the filed id. Shipped as step 6c in `resources/review-protocol.md` (with
  matching redirect clauses in steps 8 and 9) and a matching sentence in
  `resources/tickets-README.md` §5, so every project picks up the rule on its next
  `pickle upgrade` (T-125).

## [0.12.0] - 2026-08-25

### Added

- **`pickle scaffold release` writes a Keep a Changelog `CHANGELOG.md` and a headings-only
  `RELEASING.md`** — entirely optional and separate from the ticket flow: no workflow, no
  justfile recipes, no language detection, and no command named in either file. The two
  skeletons are exactly what `docs/user-manual/concepts/releasing.adoc` already describes an
  agent offering when either file is missing, made real (T-113).

- **The user manual documents the "cut a release" convention.** `CHANGELOG.md` and
  `RELEASING.md` are the two files an agent reads to cut a release — the first mechanically (by
  `pickle changelog check`), the second as prose it follows. The manual previously named
  `RELEASING.md` only as *pickle's own* maintainer file, so a reader had no way to learn the
  convention existed or applied to their project. It now also states what an agent does when
  either file is absent: report what it can and offer to scaffold, never infer a release
  procedure and run it (T-111).

### Changed

- **The board breaks impact ties by cost instead of by id.** Two tickets of equal impact now
  sort cheapest-first, so the TO DO group's largest tie stops being an arbitrary
  oldest-first list. Ordering remains fully deterministic: impact descending, then cost
  ascending, then id (T-103).

### Breaking

- **`pickle scaffold docs` is removed** — the subcommand, its embedded AsciiDoc docs-skeleton
  payload, and the `internal/scaffold` code that served it. Scaffolding a docs skeleton meant
  tracking `snowball`'s internal defaults and conventions from outside pickle. Its `init` output
  modeled a two-book layout pickle's scaffold never created. `asciidoctor-pdf`'s PDF theme
  loader requires a theme file's name to end literally in `-theme.yml`. The scaffolded chapter's
  heading level also had to match `snowball`'s `leveloffset` convention. Those are three
  foreign-tool facts pickle had no authority over and kept getting subtly wrong. `snowball` owns
  both sides of that contract, so the capability moves there rather than staying as a
  pickle-maintained copy that drifts (T-117). `pickle scaffold release` is unaffected and is now
  the `scaffold` verb group's only subcommand.

### Fixed

- **`doctor` and `hooks status` no longer read a probe's exit code `1` as "the guard cannot
  run".** Exit `1` is the guard *working* — it ran and found a violation — but the PATH-capability
  probe treated any non-zero exit as evidence the hook was inert, so a correctly armed guard could
  be reported as broken. Two adjacent edge cases close the same way: the warning-not-error
  assertion, and the manual now states that a **foreign** hook chaining the guard carries the same
  PATH-skew exposure but is deliberately not probed — presence alone cannot say whether a foreign
  hook chains the guard at all, so verify it yourself with `pickle hooks run pre-commit` (T-071).

- **`pickle uninstall --dry-run` now names what the real run would do to the skill directory.**
  It reported the same `(dry-run)` label whether the directory was a real tree (removed wholesale)
  or a self-host symlink (unlinked, leaving the tree it points at intact) — the one distinction a
  dry run exists to preview. The preview now distinguishes them explicitly (T-042).

- **`pickle install` and `pickle upgrade` now say what they actually did to the skill payload.**
  Both previously reported `+ .agents/skills/brine/` on every run, so a re-install or a
  byte-identical upgrade looked exactly like a fresh one. The summary now distinguishes a fresh
  copy (`+ …/`) from a genuine refresh (`+ … (refreshed)`) from a run that changed nothing
  (`= … (current)`); the `tickets/` scaffold reports `already scaffolded` on a re-run for the
  same reason. The label states the *work done*, not merely whether file contents matched: both
  commands replace the pickle-owned skill directory wholesale on every run — wiping it and
  re-copying the payload, which is what repairs a tampered tree (a stale file, a stale
  directory, a payload entry swapped for a symlink) — and `(current)` means that replacement
  would have changed nothing observable on disk. `install` now prunes exactly as `upgrade`
  always has: a stale entry an older payload left behind no longer survives an install. The
  wipe is still never gated on the comparison — it runs unconditionally, so even a run reported
  `(current)` still changes the directory's modification times (T-013, T-120).

- **`pickle uninstall <anything>` is now a usage error instead of a full uninstall.** The
  handler parsed flags but never checked for stray positional arguments, so a typo'd
  `pickle uninstall foo` silently performed a real uninstall — removing the skill directory and
  stripping the `AGENTS.md`/`CLAUDE.md` marker blocks. `upgrade` already had this guard; the
  sibling handler now has the same one (T-013).

- **`pickle help` no longer claims agent autodetection that does not exist.** The `install` line
  said the skill is installed "for detected agents"; nothing is detected — the set is exactly
  what `--agent` names, defaulting to `claude`. The `upgrade` line now also mentions that it
  stamps `payload_version` in `pickle.toml`, which is the file most users care about (T-013).

- **The same agent-autodetection claim also lived in the shipped skill payload** — the copy
  every installed project actually reads, and that `pickle upgrade` re-installs verbatim.
  `skill/SKILL.md`'s *Install & register* section said install works "for the detected agents";
  its *Notes* section separately said the skill is "symlinked for Claude Code" unconditionally.
  Both now say what T-009 decided: the agent set is exactly what `--agent` names (default
  `claude`), and the `.claude/skills/` symlink and `CLAUDE.md` marker block exist only when
  `claude` is in that set (T-119).

- **Two surfaces outside the payload said the same thing.** The `AGENTS.md` marker block
  generated into every project's own repo (and refreshed there by `pickle upgrade`) said
  "Claude Code sees it via `.claude/skills/brine`" regardless of the installed agent set — a
  throwaway `install --agent opencode` produced an `AGENTS.md` naming a directory that install
  never created. `pickle help`'s `install` summary had the same defect, pairing
  `AGENTS.md`/`CLAUDE.md` as though both were unconditional, when only `AGENTS.md` is — `CLAUDE.md`
  follows `--agent` and, with `--claude-symlink`, is not a marker block at all. Both now name the
  condition instead of asserting the view exists: the marker block reads "`pickle install
  --agent claude` adds a `.claude/skills/brine` view for Claude Code", and `pickle help` reads
  "inject the AGENTS.md marker block (and CLAUDE.md's when --agent includes claude)" (T-121).

- **`AGENTS.md`/`CLAUDE.md` keep their permissions across install, upgrade and uninstall.**
  Marker injection and stripping hard-coded `0644` on files the user owns, silently resetting a
  non-default mode. Both now write through the mode-preserving atomic writer already used for
  `pickle.toml`. Appending a marker block to a file that did not end in a newline also no longer
  produces a stray extra blank line (T-013).

- **`pickle ticket new` now rejects a title containing any of the five Unicode line terminators,
  not just `LF` and `CR`.** `U+0085` (NEL), `U+2028` and `U+2029` change nothing for pickle
  itself, which splits frontmatter on `LF` alone — but YAML 1.1 readers (Ruby Psych, PyYAML, and
  the static-site tooling built on them) treat all three as line breaks, so a title like
  `a<U+0085>project: nope` reached those readers as a truncated title plus a phantom `project:`
  key. That reaches the same duplicate-key corruption the original newline check already guards
  against, through a terminator it did not enumerate (T-038).

- **An over-long title is rejected against a stated contract instead of failing late against the
  filesystem.** Titles are now capped at 120 runes, with `title exceeds 120 runes (it becomes
  part of a filename)`. Previously the only guard was the OS's own `NAME_MAX`, which surfaced as
  a raw `open /…/T-004-aaa….md: file name too long` — platform-dependent, and leaking an
  absolute path where every other rejection names what is wrong with the input. No file or board
  row was ever written in either case; this changes the message, not the outcome (T-038).

## [0.11.0] - 2026-08-22

### Added

- **The review protocol gains a step 0, reviewer independence, and every review now records who ran
  the audits.** When the reviewing agent also authored the branch in the same session, it must
  delegate the implementation/quality/consistency/docs audits to an independently spawned reviewer.
  It must then hand-verify every delegated finding and record in the checklist what happened
  (independent, delegated, or a conscious skip). Classification, dispositions, and the ticket move
  still stay with the reviewer. Shipped in `resources/review-protocol.md`, `SKILL.md`'s
  validate-a-ticket summary, and a cross-reference from the rules' pickup-gate clause, so the flow
  names implementer bias in both the places it can occur (T-112).

- **`pickle scaffold docs` writes a minimal AsciiDoc docs skeleton, a best-effort `snowball
  init`, additive `justfile` `docs-check`/`docs-build` recipes, and a standalone GitHub Action
  that attaches the built manual to a release.** This is entirely optional and separate from the
  ticket flow: `pickle install` still scaffolds brine only, and `pickle doctor` and
  `pickle board audit` do not read anything this command writes (T-110).

### Fixed

- **The Pi guardrail's staging-discipline rule (`git add -A` / `git add .` / `git commit -a`)
  now prompts for confirmation instead of hard-blocking**, matching the publish gate and
  self-modify guard it ships alongside. Previously, a command could be refused just for
  *mentioning* one of those phrases in its own text, such as inside a documentation heredoc.
  It now prompts instead, while an unattended session (no UI) keeps today's strictness. Shipped
  identically in `agents/pi/extensions/pickle-guardrails.ts` (the installed payload) and this
  repo's own `.pi/extensions/workspace-guardrails.ts` (T-050).

- **`docs/user-manual/cli-reference.adoc` documents every flag the CLI actually accepts.**
  The manual mentioned neither `pickle ticket new --family` nor `pickle project add`'s
  `--build`/`--test`/`--lint`/`--docs`/`--branch-prefix`/`--wip-dev`/`--wip-review`, though both
  existed. `pickle flow show|list` had no section at all. The shipped rules also pointed to a
  `pickle ticket renumber` command that was never built. Re-homing a ticket to a
  differently-prefixed child is now documented as what it always was: a manual, one-time
  migration. A markup bug that opened an unconstrained bold span at a glob (`` `.pi/extensions/*.ts` ``)
  and swallowed the next two lines of the rendered PDF/EPUB is also fixed (T-066).

- **A merge line wrapped across a continuation line no longer truncates the board's `merged`
  cell.** `MergeLine` had its own private walk over the `## History` section. Unlike every other
  reader of a ticket's history, it never folded a continuation line back into the entry above it.
  As a result, a merge note that wrapped onto a second physical line (routine once the
  recommended form grew a full commit URL, T-089) silently showed only its first line in
  `pickle board`'s DONE `merged` column, `pickle serve`'s ticket view, and `pickle state`'s
  `merged` field. `MergeLine` now reads through the same shared `HistoryEntries` walk the other
  readers already use. A related bug is fixed alongside it: if a hand-written transition had a
  continuation line that happened to contain its own `OLD → NEW: reason`, `LastHistoryReason`
  could report that unrelated reason instead of the transition's own (or none at all). Resolving
  a transition's target and reason from the same arrow, in one pass, closes that gap (T-070).

## [0.10.0] - 2026-08-18

### Added

- **`pickle install --in-tree` explicitly selects the layout where the board lives inside its
  sole child's own repository**, recording the choice as `layout` (`"umbrella"` or `"in-tree"`)
  in `pickle.toml` instead of inferring it. `pickle doctor` errors when the recorded layout
  contradicts the registered children, and `pickle upgrade` back-fills `layout` for existing
  projects by the same inference `install` used to apply, so no migration command is needed.
  `pickle serve` states the resolved layout on its startup line and shows a persistent banner
  when an in-tree board is read from a branch that looks like a feature branch (or a detached
  `HEAD`) — the one situation in which the dashboard can show a ticket status that is silently
  out of date, since bookkeeping only ever lands on the base branch (T-108).
- **`pickle board decisions` queries every ticket's confirmed design decisions, already in
  citable `<ID> decision <N>` form** — filterable by registered child-project (`--project`),
  status directory (`--status`) and a topic regex over each decision's full text, statement and
  rationale alike (`--grep`), with `--json` for a machine-readable form. The same answer
  previously needed a hand-written `awk`. It re-solved two parsing traps every time (frontmatter
  scoping, subsection bounding), and got the child filter wrong on any workspace whose ticket
  prefix was not `T-`. A decision with no leading bold statement is reported as unstructured,
  carrying its raw first line rather than an inferred one; an unregistered child, an unknown
  status directory, or an uncompilable `--grep` pattern are each an error, while a registered
  child or filter combination with simply nothing to report is exit `0` with an empty result
  (T-105).

### Changed

- **Breaking: `pickle install`'s `--path` no longer defaults to `"."`.** Omitting both
  `--in-tree` and `--path` now installs the umbrella layout with *no* child registered;
  `pickle project add` registers the first one afterward. The previous single-repo default is
  reached explicitly with `--in-tree` (T-108).
- **The shipped skill now states the confirmed-decision shape and its citation form**, previously
  learned only by imitation: a confirmed design decision is a numbered item whose leading bold
  run is the decision statement, numbered in one unbroken list that is never renumbered, and cited
  from another ticket as `<ID> decision <N>` (T-106).
- **The base-branch bookkeeping rule, in both the rendered `AGENTS.md`/`CLAUDE.md` marker block
  and the shipped skill, now states which repository it binds instead of naming a layout that
  never enforces it.** Previously the rule read as universal law, instructing an `umbrella`
  project (the default) to follow a base-branch discipline that only ever matters for the
  repository holding `tickets/` — the overarching project under `umbrella`, the sole child under
  `in-tree`. `install`/`upgrade`/`project add` render the marker block's "Where commits land"
  bullet accordingly, and the user manual documents what choosing `in-tree` costs beyond the
  stale-board read: a stale worktree can never show `DONE` for a ticket that is not, though a
  ticket sent backward can show through it as further along than it now is; a CI run per
  bookkeeping push; and interleaved release history (T-109).

## [0.9.0] - 2026-08-16

### Added

- **`pickle board state --json` prints the whole ticket tree as one versioned JSON document** — every
  registered child-project, every ticket's frontmatter, parsed `## History` and dispositioned
  `## Review` findings, per-child WIP counts and their caps, and an audit-health summary. As a
  result, a programmatic consumer (an agent-harness extension, a CI step, a git hook) no longer has
  to scrape the other commands' prose or re-implement the tree walk and grading/WIP/audit rules.
  `--json` is mandatory; a bare `pickle board state` prints usage and exits 2 rather than dumping
  the document. The findings projection is a best-effort read across the corpus's historical table
  shapes, keyed by column name, and carries only the closed-vocabulary columns (`id`, `severity`,
  `class`, `disposition`) — never the free-prose ones. The whole read runs behind the same shared
  tree lock `pickle serve` uses, and the output is a pure function of the tree (no timestamp), so
  two runs against an unchanged tree are byte-identical (T-065).

- **The `pickle serve` board page lays the active statuses out as side-by-side columns, and gains a
  search box.** READY, IN DEVELOPMENT, IN REVIEW and REWORK now render as a row of columns per
  registered child-project — the work actually in flight, visible together — while TO DO, DONE and
  DROPPED keep the stacked, full-width sections below them. The column set is derived from the
  flow definition (`Definition.ActiveStates()`: every non-terminal state except the initial one),
  so no status name is hardcoded in the dashboard and a future flow inherits the layout. A search
  field above the board filters it live by ticket id or title, composing with the existing
  child-project filter; like that filter it lives outside the polled fragment, so both the typed
  query and the selected child survive the five-second refresh. Ordering is untouched: every
  column and section is still sorted by the same code `BOARD.md` uses (T-104).

- **Every write to the ticket tree is now atomic, and concurrent `pickle` commands (including
  `pickle serve`) no longer race each other.** `BOARD.md` is written via a temp-file-and-rename.
  As a result, a concurrent reader — notably `serve`, which re-reads the tree on every request and
  on its 5-second poll — can never observe a truncated or half-written board. `ticket new`, `ticket
  move` and `board sync` each take an exclusive lock on the tree spanning their full
  load-check-write, and `project add`/`project remove` take it while they re-render the board,
  so two of them running at once always serialise instead of racing; `ticket new` additionally
  allocates the new ticket's id under that same lock, so two concurrent invocations can never
  land on the same id. `pickle serve` takes only a
  shared read lock, so any number of dashboards can stay open, and is confirmed safe to leave
  running beside the CLI. A command that cannot acquire the lock within 10 seconds refuses with a
  message naming the lock file rather than hanging (T-101).

### Fixed

- **The board's at-limit WIP badge is now actually highlighted.** `.count` was declared after
  `.wip-full` at equal specificity, so a `class="count wip-full"` badge rendered muted and the
  at-limit warning never showed; `.count.wip-full` now wins by specificity rather than source
  order (T-104, absorbing T-055).

- **The `pre-push` guard decides the pushed branch from the push's destination ref, not its
  source.** It previously tried the source ref (`LocalRef`) first, so `git push origin
  main:refs/heads/feat/T-NNN-x` (a base branch carrying unpushed bookkeeping, pushed to a feature
  branch) escaped the guard entirely, and `git push origin feat/T-NNN-x:refs/heads/main` (a
  feature branch's bookkeeping pushed to the base) was wrongly refused. `RemoteRef` alone now
  decides it, with no fallback, in every case — the guard's invariant is about what a merge
  request built from the *destination* would carry, and a tag destination stays skipped either
  way. The rejection's `range:` line now names a short commit SHA instead of the destination
  branch when the two sides of the refspec disagree, since that branch need not exist locally.
  Also unifies the degraded-guard stderr line on `pickle: <hook> guard skipped (…)` (it
  previously read `pickle: bookkeeping guard skipped (…)` at the binary's own call sites while
  the installed shims already said `<hook-name>`), and gives `doctor`'s PATH-capability line
  (`hooks: the pickle on PATH can run the installed guards`) back its dropped antecedent (T-100).

## [0.8.0] - 2026-08-14

### Added

- **`pickle hooks` gains a `pre-push` guard** alongside the existing `pre-commit` one. It refuses
  a push of a feature branch whose range against the remote base (`<remote>/<base>...<local>`,
  the same three-dot form a forge diffs) still carries a `tickets/` path — the one gap the
  `pre-commit` hook and the existing `origin/<base>...HEAD` prose check both left open at publish
  time. `internal/hook` generalized from a single hook to a `Name`-keyed set (`Names()`,
  `StatusAll`/`InstallAll`/`UninstallAll`/`RefreshAll`), sharing one `ShimVersion` (2 → 3). The
  base is resolved from remote-tracking refs already on disk, with no network I/O, so a stale ref
  only ever widens the checked range. Fail-open contract, marker-prefix ownership and the
  `--no-verify` bypass are unchanged (T-082).

## [0.7.0] - 2026-08-13

### Added

- **The review findings table gains a `class` column** — one of eight closed values
  (`correctness`, `test-gap`, `docs-gap`, `stale-xref`, `plan-wrong`, `spec-unclear`, `design`,
  `other`) naming what *kind* of defect a finding was, alongside its severity and disposition.
  The table now has one canonical, pasteable skeleton in `review-protocol.md`, replacing two
  drifting prose restatements of its column list. The review's disposition-summary line now has
  a companion `cost: estimated …, actual …` line. A ticket's `created … source:` History line
  now leads with a provenance class (`field-use`/`self-host`/`review`/`audit`/`chat`). The
  previously unspecified `plan amended inline` History line is now defined and required whenever
  `## Implementation Plan` is edited after a ticket leaves `2-ready/`. Prose-only: no new `board
  audit` check, no backfill of existing findings (T-085).

- **`pickle ticket move`** and **`pickle ticket new`** now print a ready-to-paste `git add`
  line naming every path they wrote. For a move, that means both the new and the removed
  ticket path plus `tickets/BOARD.md`. Rules §0 requires bookkeeping commits to use explicit
  pathspecs, and the old path is the one most easily omitted from memory — letting a rename's
  add land without its delete, and corrupting git history in a way the worktree-based
  `board audit` cannot see (T-091).

### Changed

- **BREAKING: the installed skill directory is renamed `ticket-flow` → `brine`** (pre-1.0), so
  the tool (`pickle`), the flow (`brine`) and the on-disk skill id are not three different
  names for two things. The skill now installs at `.agents/skills/brine/`
  (`.claude/skills/brine`), and `SKILL.md`'s `name:` frontmatter — the agent-visible discovery
  name — is now `brine`, so the invocation is `/skill:brine`. **There is no migration**: an
  existing install is fixed by running `pickle upgrade`, which now *sweeps away* the old
  `.agents/skills/ticket-flow/` directory and `.claude/skills/ticket-flow` symlink before
  refreshing the new-name payload (a legacy path that was itself a self-host symlink is
  re-linked at the new name, not deleted-and-recopied); `pickle uninstall` sweeps the same
  legacy paths, so a current binary can still fully remove an old install. `pickle doctor` now
  **errors** — not warns — while either legacy path is still present, naming `pickle upgrade`
  as the fix, so a partially-upgraded project carrying both names is never reported as healthy.
  One thing the sweep does not fix: a user-edited `opencode.jsonc` that still hardcodes the old
  `.agents/skills/ticket-flow/resources/docs-readability.prompt.md` prompt path is user-owned
  after creation and must be edited by hand to the `brine` path — `doctor` performs no
  opencode checks and this change adds none (T-074).

- **`pickle doctor`** no longer warns about `payload_version` in a self-hosting checkout
  (`.agents/skills/brine` is a symlink to the payload source): the comparison is skipped
  and reported as an informational passed line under `--verbose` instead, since the payload
  is the linked source, not an installed copy. `pickle upgrade` keeps stamping
  `payload_version` in that mode — it still refreshes everything else it owns (T-046).

### Fixed

- **The installed skill no longer addresses its reader as though they were pickle's own repo.**
  The review protocol's worked examples pointed into a `tickets/6-done/` for ticket ids that
  exist only here, and justified the findings-table skeleton with a header-variant count from a
  corpus the reader cannot see; the `field-use`/`self-host` provenance classes were defined as
  "another project" versus "this repo's own flow", which is unassignable in any project that does
  not host this flow itself — leaving the two busiest classes to be filled inconsistently. The
  examples are now self-contained and say *why* each maps to its class. The skeleton's warrant
  states the mechanism rather than a number. The two classes are defined as using the flow to
  ship something else versus working on the flow itself. Prose only: the five provenance tokens
  and the eight `class` values are byte-identical, and the legitimate uses of a ticket id (syntax
  filler, provenance tags) are deliberately kept (T-098).

- **`pickle changelog check`** no longer mistakes an id-shaped non-ticket token (`SHA-256`,
  `UTF-8`, `RFC-7231`, `CVE-2024`, ...) for a ticket id. Every id-recognition site now shares
  one predicate, restricted to the ticket-id prefixes the project actually registers in
  `pickle.toml`. As a result, a `board:` bookkeeping subject mentioning `SHA-256` no longer
  silences the `(+N with no ticket id)` drift alarm, and a child-project commit ending in
  `(RFC-7231)` no longer prints as a fabricated shipped candidate that no changelog entry
  could ever clear (T-097).

## [0.6.0] - 2026-08-12

### Added

- **`pickle changelog check`** reports tickets that shipped since the last release (by
  Conventional Commit subject, excluding `board:` bookkeeping commits) but aren't named in
  `CHANGELOG.md`'s `[Unreleased]` section, pointing at each candidate's ticket file so you
  can add an entry or confirm the ticket already records a decision to have none
  (T-093, T-094, T-095). Read-only and advisory: it always
  exits `0`, even with candidates, and is never wired into `board audit`, CI, or
  `ticket move`. `--since`, `--until`, `--changelog` and `--section` override the defaults
  (the last tag before `--until`, `HEAD`, `CHANGELOG.md`, `Unreleased`); when `--until` has
  no parent commit at all to describe, the `--since` default falls back to `--until` itself
  instead of erroring. A squash-merge's trailing `(#31)`/`(!31)` is tolerated after the
  ticket id; the excluded `board:` commits summarize to one line, naming every id any
  excluded subject mentions, unless `--show-excluded`; a tagged `--until` with the default
  `--section` gets an advisory note pointing at the section it probably means.

### Changed

- **The docs-readability reviewer's default model is now `github-copilot/gpt-5.4`**, in both
  backends `pickle install` scaffolds — the pi extension (`docs-readability.ts`) and the
  opencode subagent (`opencode.jsonc`) — replacing `github-copilot/gemini-2.5-pro` (T-096).
  The old pin was unreachable through GitHub Copilot: every recorded attempt to invoke it
  failed to reach the model (`model_not_supported` / `Model not found`), forcing a conscious
  skip of review protocol Step 4b in
  eleven reviews (T-019, T-022, T-026, T-040, T-041, T-057, T-068, T-089, T-092, T-093,
  T-094). Same provider and same shared prompt, so no new login or plumbing; the
  `DOCS_READABILITY_PROVIDER`/`DOCS_READABILITY_MODEL` env-var overrides are unaffected.
  The reviewer's user-facing wording is now vendor-neutral, so the next model swap is a
  one-line default change rather than a repo-wide text hunt.

- **`pickle board audit` now warns on every `6-done/` ticket with no `merged to <base>` History
  line, not only those named in another ticket's `depends-on:`.** The prior check only fired on
  the *dependent* ticket's ref; the common case — a done ticket nobody depends on — was never
  visited. It stays a warning, never an error: merging is the human's and may lag. CI now runs
  `pickle board audit` in the `build-test` job, so the board's error class (duplicate ids, a
  stale generated render, …) is checked on every push/PR instead of only when a human remembers
  to run it locally. (T-092)

## [0.5.0] - 2026-08-12

### Added

- **Each flow status now declares, as data, which ticket sections it requires — and `pickle
  ticket move`/`board audit` enforce it** (T-081). Previously the READY gate's seven
  Implementation Plan steps (rules §4) were prose an agent judged by eye; `internal/flow`'s
  `State.Requires` is a per-status gate table (`flow.Requirement`: a `##` section, an optional
  `###` sub-heading, a severity), so `2-ready/` … `5-rework/` now mechanically require the plan
  section plus its seven READY-gate headings (feature branch, prerequisite gate, confirmed
  decisions, tasks, acceptance test, docs update, finish), and `5-rework/` additionally requires
  `## Review`. A **blocking** row unmet refuses `ticket move` outright, before anything is
  written, and is an *error* from `board audit` for a ticket already sitting past the gate; an
  **advisory** row unmet only ever warns. The check is structural (a named heading present with
  a non-empty body, HTML-comment placeholders stripped) — it proves a step is present, never
  that its content is *good*. Terminal statuses (`6-done/`, `7-dropped/`) declare nothing, so an
  archived ticket is never flagged, however incomplete. Folds in T-080's review finding N6:
  `flow.Spec` gains an explicit `Pickup` state (the state the dependency+merge gate guards entry
  into) instead of `internal/move`/`internal/audit` inferring it from
  `config.WIPKeyInDevelopment`, which silently skipped the gate on a lookup miss.

- **`pickle serve` now renders a URL in a merge or History line as a clickable link** (T-089).
  A bare URL in a ticket's `## Description`/body already linked itself on the ticket page
  (goldmark's GFM `Linkify` extension), but the board's `merged` cell, the ticket page's
  `merged` summary line, and the activity timeline's per-entry text did not — those three
  render as plain, escaped strings rather than through the markdown renderer. A new `linkify`
  template helper closes that gap in all three, HTML-escaping the text and wrapping any bare
  `http(s)` URL in an anchor. The board's `merged` cell is still capped at 120 runes, so a long
  commit URL can be clipped there; the ticket page and the timeline show it in full.

### Changed

- **T-083's `## Outcome`-presence check is now one row of the new per-status gate table
  (T-081), not a hand-rolled `internal/audit` branch** — wording and severity (a warning, never
  a gate) are unchanged, but it now lives as `internal/flow` data alongside every other
  requirement instead of a `!st.Terminal` special case. `ticket.OutcomeMissing` is removed;
  `ticket.SectionMissing(text, heading)` is its generalisation, along with new
  `ticket.SubsectionMissing` and `ticket.GateViolations` for evaluating a status's whole table.
  **Upgrade note:** a ticket already sitting in `2-ready/` … `5-rework/` whose Implementation
  Plan predates the seven-heading gate now reports a **blocking** `board audit` error until the
  missing heading is written (even "none" satisfies a Prerequisite gate/Docs update row); from
  `2-ready/` specifically, moving the ticket back to `1-to-do/` also clears it, but no single
  move does from `3-in-development/`, `4-in-review/` or `5-rework/`, so writing the heading in
  place is the only way out there. Like any other `board audit` error, it also makes
  **`pickle upgrade` and `pickle install` themselves fail** (both run this same audit self-check
  and exit non-zero on it) — what is specific to this one is that clearing it means writing prose
  into each affected ticket, not re-running a command. It also makes every subsequent `ticket move` — even of an unaffected
  ticket — report a post-move audit error too, until the offending ticket is fixed. Note that
  `board sync` will usually *not* surface this on its own: it only re-runs its own audit
  self-check when it actually rewrites `BOARD.md`, and nothing in a ticket's plan body feeds any
  board column — run `board audit` directly, before upgrading, to find every affected ticket.
  There is no migration flag — see the user manual's `board audit` NOTE for detail.

- **The merge History line can now carry a commit reference** (T-089).
  `merged to <base> (<MR ref>)` stays free text — no new parser, no new ticket field — but the
  flow's rules and ticket template (the `ticket-flow` skill payload) and the user manual now
  recommend appending a commit reference alongside the MR ref: a short SHA, and a full commit
  link where the remote resolves to a known hosting URL, e.g.
  `merged to main (MR !12, a1b2c3d, https://github.com/org/repo/commit/a1b2c3d…)`. Keep the
  short SHA even when adding the link — it is what still reads in the board's capped `merged`
  cell.

- **Brine's lifecycle — its seven statuses, their transitions, and the terminal/WIP flags and
  gate targets derived from them — now comes from one declarative definition** (T-080),
  `internal/flow`, instead of being scattered as Go literals across board rendering, move
  validation, the audit checks, install/sync and the CLI. Output and behaviour are unchanged:
  the board renders byte-identical, `pickle board audit`'s checks fire on the same conditions at
  the same severities, and every move/gate refusal message reads the same. A project-authored
  flow is still unsupported — `flow = "brine"` remains the only legal value in `pickle.toml`.

## [0.4.0] - 2026-08-09

### Added

- **Every ticket now carries a `## Outcome` section, and `pickle board audit` warns when it's
  missing** (T-083). The section sits above `## Description` and states, in 1–3
  user-observable sentences, what changes when the ticket ships — descriptive, not
  evaluative; it makes no worth claim and gates nothing. `board audit` reports a *warning*
  (never an error, never a block on `ticket move`) when a non-terminal ticket's (`1-to-do/`
  through `5-rework/`) Outcome is absent, empty, or still the `TEMPLATE.md` placeholder;
  `6-done/` and `7-dropped/` are permanent archives and are never checked.

### Changed

- **Bookkeeping commits (ticket/board state changes) use their own `board: T-NNN <verb
  phrase>` form instead of Conventional Commits** (T-084), scoped to commits whose staged
  paths are limited to ticket files and `BOARD.md`. A root-path child (`path = "."`) now
  defaults to preserving commits on merge (rebase or keep-history) instead of squashing, with
  a Finish-step tidy-up (interactive rebase into atomic, correctly typed/scoped commits)
  before the sequence is presented for approval.

### Fixed

- **The release workflow's Homebrew install could fail on a stale runner image** (T-086).
  `ubuntu-latest`'s preinstalled Homebrew is a point-in-time snapshot; when homebrew-core ships a
  bottle using a newer post-install-step DSL than that snapshot understands (observed: `node`'s
  `"remove"` step), the stale `brew` aborts with `unknown install step: remove` — a
  version-mismatch failure the existing 3-attempt retry loop (written for transient broken-pipe
  downloads) can never clear, since all three attempts fail identically. The "Build user manual"
  step now runs `brew update --quiet` once before that retry loop.
- **The release workflow's user-manual build (PDF/EPUB) had been failing invisibly since
  `v0.2.2`** (T-087): `v0.2.2` and `v0.3.0` both shipped with no manual attached, each for a
  different toolchain reason. The build step's deliberate soft-fail (a broken manual must not
  block publishing the binaries) exited silently on a miss, so nobody noticed. A missing manual
  is now annotated on the release run, and the toolchain (`.github/scripts/build-manual.sh`) can
  be exercised from a new `manual-smoke` workflow without cutting a release.

## [0.3.0] - 2026-08-07

### Added

- **`pickle board audit` now validates ticket frontmatter, status directories and
  History-line shape** (T-040). Five checks land in `internal/audit`, the one component that
  sees every ticket however it was authored: a duplicate frontmatter key (e.g. two `impact:`
  lines) is now an error instead of silently last-wins; a ticket listing itself in `depends-on`
  is now an error, mirroring the existing `spawned-by`/`family` self-reference guards; the
  audit's required/optional key set is checked against `TEMPLATE.md` by a new test so the two
  can no longer drift apart silently; all seven status directories are validated directly — a
  missing one is an error, an empty one with no tracked `.gitkeep` is a warning; and a
  status-transition or merge `## History` line over 400 runes now warns (free-form dated notes
  and `created` lines are exempt, and the threshold was picked by measuring this repo's own 303
  History entries).
- **`pickle doctor` and `pickle project add` now warn when a registered child is
  stageable** (T-051). Registering a second child-project at a nested path
  (`pickle project add <name> <path>`, `path` other than `.`) leaves it as an
  ordinary, untracked directory of the overarching repo until a `.gitignore`
  entry (or an index entry, for a deliberate submodule/gitlink) says
  otherwise — a staging accident waiting for whoever forgets that hand edit.
  `project add` now names the missing entry right after registering, and
  `pickle doctor` repeats the same check on every run, so a child that drifts
  into this state later (an entry deleted, or a child registered before the
  check existed) is still caught, as a warning (never an error — a deliberate
  submodule/gitlink is reported as fine). pickle asks git directly
  (`git check-ignore`, `git ls-files`) rather than parsing `.gitignore`, and,
  as with every other file it does not own, never writes to it itself.
- **`pickle hooks` — a pre-commit guard for ticket bookkeeping** (T-057). New verb
  `pickle hooks install [--force] | uninstall [--dry-run] | status | run pre-commit`, plus
  `pickle install --hooks`. The installed hook refuses a commit that stages `tickets/` paths
  while a feature branch is checked out: the flow puts code on `feat/T-NNN-<slug>` and ticket +
  board bookkeeping on the base branch, and a squash-merge of a branch carrying bookkeeping
  folds or drops it, leaving `BOARD.md` disagreeing with the tickets it indexes. The hook is a
  shim calling back into the binary, so the rule reads each child's live `branch_prefix` instead
  of baking it into a script, and ownership is a `# pickle:hook v2` marker in the file — a
  `pre-commit` hook pickle did not write is never modified without `--force`. The hooks directory
  comes from git, so an existing `core.hooksPath` (Husky, Lefthook) is honoured. It **fails
  open**: no `pickle` on `PATH`, no `pickle.toml`, no git, or an older `pickle` on `PATH` all
  skip the check rather than block the commit (`hooks run` exits `1` for a violation and only
  for a violation). `pickle upgrade` refreshes a stale shim but never arms an absent one,
  `pickle uninstall` removes a pickle-owned hook, and `pickle doctor` reports the state — absent
  is not a finding, since hooks are per-clone and never cloned.
- **A PATH-capability probe for the pre-commit guard (T-068).** A `pre-commit` hook that is
  present and current on disk was still measured as silently inert: the shim resolves `pickle`
  from `PATH` at commit time, and an older release there (Homebrew lag, a second clone,
  `go install` next to a packaged copy) exits `2` on the once-unknown `hooks` verb and degrades
  correctly — but nothing said so. `pickle hooks install`, `pickle hooks status` and
  `pickle doctor` now probe the PATH `pickle` (the shim's own call, run in an empty directory) and
  warn, naming the incapable binary's path and best-effort version, when it cannot run the guard;
  a same-file or otherwise-capable PATH `pickle` stays silent.
- **The rule the guard enforces is now written into the payload** (T-057). The rules (§0), the
  review protocol, `SKILL.md` and the `AGENTS.md` marker block all state where commits land; the
  review protocol also fixes the mirror-image hazard the split creates — a reviewer on a feature
  branch must read the ticket and board from the base branch (`git show <base>:tickets/…`),
  because a branch cut before the bookkeeping landed shows a stale ticket.
- **A named flow: `flow` key and `pickle flow show|list`** (T-073). `pickle.toml` gains an
  optional `flow` key (shape-validated, defaults to `"brine"`) naming the ticket-based flow
  pickle installs — cheap to add now, and the seam a second flow would later select. `pickle
  flow show` prints the configured flow (or the default when the key is absent), and `pickle
  flow list` currently prints that one entry. Elsewhere the rename is prose-only: the flow is
  now called **brine** throughout `skill/SKILL.md`, the review protocol, the
  `AGENTS.md`/`CLAUDE.md` marker block, this repo's own self-hosted files, and the docs
  (a new `:flow:` attribute). **Nothing on disk moves** — the installed skill directory, the
  `.claude/skills/` symlink and `SKILL.md`'s own `name:` frontmatter still say `ticket-flow`,
  so no existing install needs migrating.

### Changed

- **`pickle upgrade` no longer refuses legal `pickle.toml` files it used to misdiagnose**
  (T-026). The `payload_version` line scanner tracked no notion of being inside a multi-line
  string or array, so a continuation line that merely looked like a table header (or began with
  `[`) was read as ending the top-level scope — silently and permanently refusing to stamp four
  legal shapes: a multi-line string containing a `[`-leading line, a `nan` value anywhere in the
  file, the quoted spelling `"payload_version"`, and a multi-line array on the insert path. The
  scanner now carries state (multi-line delimiter, bracket depth) across lines, and the
  parse-back safety gate treats two `NaN`s as equal instead of reporting them as changed. Every
  refusal that remains by design (the key's own value being multi-line or an array — pickle
  never writes either) now names the line and the cause instead of a generic message, and
  `pickle doctor` probes before recommending `pickle upgrade`, so it no longer sends the user to
  a command that is going to fail.
- **The `AGENTS.md`/`CLAUDE.md` marker block stays in step with `pickle.toml`, and drift from it
  is now detected** (T-041). `pickle project add`/`pickle project remove` now re-inject the
  marker block through one shared refresh path immediately after they mutate the config, so it
  no longer keeps describing yesterday's set of children — previously invisible, and capable of
  making an agent refuse legitimate work on a project it was never told about, or build with a
  stale WIP limit or command. `pickle doctor` gained the other half: it now warns (never errors)
  when the installed block differs from what today's `pickle.toml` would render, including a
  block that predates a payload change, and the branch-name bullet it renders now honours each
  child's configured `ticket_prefix`.
- **The pre-commit shim bumps to `# pickle:hook v2`** (T-068). Its guard-absent branch now prints
  one stderr notice (`pickle: bookkeeping guard skipped (pickle not found on PATH)`) instead of
  degrading silently — the same reasoning that already made an unexpected exit code speak — and a
  cosmetic doubled `#` in the v1 marker line is fixed. `pickle upgrade` refreshes an owned v1 shim
  in place; the fail-open contract is unchanged (exit `1` still means a violation, and only that).
- **An unrecognised top-level command answers in one line** (T-068), pointing at `pickle help`,
  instead of printing the full usage text ahead of it. `pickle` with no arguments still prints the
  whole usage summary.
- **`pickle board audit` (and hence `pickle upgrade`'s post-check) no longer errors on a board
  that is merely out of date in its generated layout** (T-052). The documented onboarding
  sequence — `pickle project add <name> <path>` then `pickle upgrade` — used to end in
  `ERROR: BOARD.md is stale or hand-edited` and a non-zero exit for a workspace where nothing
  was wrong: registering a child changes the board's *generated shape* (a new per-child section
  under every status heading, a new WIP line), so a board that was in sync a second earlier no
  longer matches a fresh render. The check is now two-tiered: if every ticket row still matches
  (same status section, same child sub-group, same cell text) and only the generated scaffolding
  around them is stale, that is a *warning* — `BOARD.md is out of date in its generated layout
  only (every ticket row matches) — run pickle board sync` — and does not fail `board audit` or
  `upgrade`. If any row itself disagrees with the tickets, it is still an *error* —
  `BOARD.md does not match the ticket files (rows differ) — run pickle board sync`. Nothing can
  tell a hand-edit apart from a routine registry or renderer change, so the split is on harm, not
  cause. `pickle project add`/`pickle project remove` now also regenerate `BOARD.md` themselves
  (printing `+ tickets/BOARD.md`) right after they refresh the `AGENTS.md`/`CLAUDE.md` marker
  block, since the registered-child list feeds both — the reported sequence is now silent and
  clean end to end. `pickle upgrade` still never reads or writes anything under `tickets/`, and
  `pickle board sync --dry-run` is unaffected: it still reports layout-only drift as a pending
  change and exits non-zero.
- **`pickle.toml`'s writers are now TOML-correct and crash-durable** (T-069). `Config.Render`
  quoted every string field with Go's `%q`, which can emit escapes TOML has no equivalent for
  (`\a`, `\v`) or a byte-for-byte encoding of invalid UTF-8 that TOML reads back as a
  *different*, valid string. This was reachable end to end through `pickle project add`, whose
  values pass straight from argv: one input could brick `pickle.toml` for every later command,
  another could silently rename a registered child at exit `0`. Fixed with a `tomlQuote` helper
  (TOML's own short escapes plus `\uXXXX`) at every call site, plus a validation gate rejecting
  invalid UTF-8 before it ever reaches the file, with rollback. `Save` now fsyncs before its
  rename (crash-durable, not merely atomic), and two narrower `pickle upgrade` line-editor bugs
  — a multi-line string's escaped quote misread as ending the string, and a stray trailing `\r`
  left when nothing followed an insertion point — are also fixed.

## [0.2.2] - 2026-07-29

### Added

- **Board child-project filter buttons in `pickle serve`** (T-061). The dashboard's
  board page (`/`) gains a flat filter bar above the first status section: an **All**
  default plus one pill button per registered child-project, each with a count chip
  (per-child total; `All` shows the board total). Selecting a child collapses the board
  to just that child's blocks across every status section — the status headings and
  counts stay put. The bar lives outside the polled `#board`, so the active selection
  **survives the five-second htmx refresh** (a small script re-applies it on
  `htmx:afterSwap`); filtering is pure client-side show/hide, so the fragment routes and
  `buildBoard` output are byte-identical to a reload. Active-state styling derives from
  the existing `--accent` token via `color-mix`, so it tracks the light and dark palettes
  (T-054) rather than hardcoding colours. The chip counts refresh on a full reload, not on
  the five-second poll.

## [0.2.1] - 2026-07-29

### Added

- **PDF and EPUB user manual attached to every GitHub release.** The release
  workflow now builds the AsciiDoc user manual with
  [snowball](https://github.com/codcod/snowball) into `dist/docs/` before
  goreleaser runs, and a new `release.extra_files` entry in `.goreleaser.yaml`
  uploads `pickle-user-manual.pdf` and `pickle-user-manual.epub` as release
  assets. The docs build is soft-failing (`continue-on-error`): a broken manual
  does not block publishing the binaries — goreleaser simply finds no files to
  attach.

## [0.2.0] - 2026-07-28

### Added

- **Per-child `ticket_prefix` with per-child id counters** (T-058). A `[[project]]`
  may set `ticket_prefix` (shape `^[A-Z][A-Z0-9]{0,7}$`) so its tickets are
  numbered in their own namespace — `RICK-001`, `SB-001` — instead of one global
  `T-NNN` sequence. Absent ⇒ defaults to `T`, so existing installs are unchanged;
  the default `T` is exempt from the cross-child uniqueness check, and a non-`T`
  prefix must be unique across children. `pickle project add --ticket-prefix` sets
  it and `pickle project list` shows a `PREFIX` column.

  Ids are now unique only **within** a prefix — always qualify. A new audit
  invariant enforces that a ticket's id prefix matches its `project:`'s configured
  prefix, catching a mis-filed ticket. Id shape validation widened from `^T-\d+$`
  to `^[A-Z][A-Z0-9]*-\d+$`, and the board renders mixed prefixes in one table
  (sort is prefix-then-number).

- **`family:` — group tickets under an umbrella ticket for board ordering**
  (T-059). A ticket may set `family: T-NNN` pointing at an umbrella ticket (an
  ordinary same-child ticket — no new entity, board, or lifecycle). `TO DO`/`READY`
  rows then order by umbrella rank with the umbrella first and its members adjacent,
  breaking the wide `impact`-only ties that appear at scale. `pickle ticket new
  --family T-NNN` authors it (shape-checked at creation; existence deferred to the
  audit, same split as `--spawned-by`), and the board gains a `family` column. The
  audit validates a set `family` — must exist, be same-child, not self, and not nest
  — and gates nothing (lineage only). A ticket with no family scaffolds
  byte-identically to before, so the existing backlog needs no migration.

- **`pickle serve` — a local, read-only web view of the board** (T-053). Renders the
  board (`/`), one page per ticket (`/t/T-NNN`) with its Markdown body and *both*
  directions of its dependency/lineage edges, and an activity timeline (`/activity`)
  merging every ticket's `## History` newest-first. That timeline is something
  `BOARD.md` cannot give you: the board shows current state, while the timeline shows
  movement over time. A banner reports what `pickle board audit` would say, plus
  per-child WIP counts.

  Default address is `127.0.0.1:8745`; `--addr host:port` overrides it, and a
  non-loopback address prints a warning — **there is no authentication**.

  **It writes nothing**: no route creates, moves or regenerates anything, not even a
  stale board, so it is safe to leave running while tickets move. Pages re-read the
  ticket files per request (and refresh themselves every five seconds), so they are
  never stale.

  Two new dependencies come with it: `github.com/yuin/goldmark` v1.8.2 (ticket-body
  Markdown; raw HTML stays escaped) and a vendored, embedded copy of htmx 2.0.4
  (0BSD, licence included) for the refresh. There is no CDN reference, no npm and no
  build step — templates and assets are compiled into the binary.

  **Size note:** serving HTTP pulls `net/http` and `html/template` into what was a
  pure file-manipulating CLI. Consequently, the released binary grows from ~2.8 MB to
  ~9.5 MB. goldmark accounts for a small fraction (~0.1 MB); the stdlib server and
  template engine are the bulk.

### Changed

- **The `pickle serve` dashboard follows the system light/dark preference**
  (T-054). It honours `prefers-color-scheme` with a light palette authored for a
  light ground — not an inversion — and every text colour is verified at WCAG AA
  (≥ 4.5:1) in *both* palettes. **The dark palette is unchanged**, so a dark-mode
  reader sees exactly what the entry above describes.

  Note which way the default falls: `no-preference` was removed from
  `prefers-color-scheme` in Media Queries L5, so a browser with no expressed
  preference reports *light* and gets the light palette. Dark is the fallback only
  where the query is unsupported.

  There is deliberately **no toggle**: a read-only, stateless server has nowhere
  to persist a choice, so the OS preference is the only input.

  The page also declares `color-scheme`, so the browser paints *its own* surfaces
  — scrollbars on wide code blocks and tables, the audit banner's disclosure
  marker — in the matching scheme rather than always in light chrome.

- **Board cells are capped at 120 runes** with a trailing `…` (T-049). One
  over-long value — typically a paragraph-long `merged to …` History line on a
  ticket imported from another flow — could previously render a single table cell
  thousands of characters wide and make a whole status section unreadable. The cap
  applies to every column at the renderer's single sanitisation choke point, counts
  runes (never bytes, so multi-byte text is never cut mid-character), and preserves
  the head of the value so a `merged` cell keeps its commit/MR ref.

  It is a **rendering** bound only: the ticket file keeps the full text and remains
  the single source of truth. **Migration:** if an existing board holds a cell longer
  than 120 runes, `pickle board audit` will report `BOARD.md is stale or hand-edited`
  until you run `pickle board sync` once — expected, since the board is a generated
  artifact whose only invariant is that it matches a fresh render.

## [0.1.0] - 2026-07-27

Initial feature set. A single Go binary that installs and operates a
ticket-based, board-driven feature flow in any project, developed by
self-hosting that very flow (see `tickets/`).

### Added

- **Setup commands.**
  - `pickle install` scaffolds `tickets/` (status directories, `BOARD.md`,
    `NOTES.md`), installs the embedded ticket-flow skill into
    `.agents/skills/ticket-flow/`, wires it up for detected coding agents
    (Claude Code, opencode, Pi) via `--agent`-selectable symlinks and configs,
    injects marker blocks into `AGENTS.md`/`CLAUDE.md`, writes `pickle.toml`,
    and registers the first child-project.
  - `pickle upgrade` refreshes the installed skill payload and marker block to
    the binary's version — never touching tickets or hand-written content.
  - `pickle uninstall [--dry-run]` removes the skill, symlinks and markers,
    leaving `tickets/` and `pickle.toml` intact.
  - `pickle doctor` verifies install integrity: skill payload, agent symlinks,
    marker blocks, and child-project paths.
  - `pickle project add|list|remove` manages the registry of connected
    child-projects (removal is refused while a child has live tickets).
- **Flow commands.**
  - `pickle ticket new` allocates the next `T-NNN` id, scaffolds the ticket
    from the template, and regenerates the board. `--spawned-by` records
    review-finding lineage without ever gating pickup.
  - `pickle ticket move` transitions a ticket atomically: file move, dated
    `## History` line, and board regeneration — enforcing the status state
    machine, per-child WIP limits, and the dependency gate.
  - `pickle board audit` checks the ticket invariants and board freshness,
    exiting non-zero on any error.
  - `pickle board sync` regenerates `BOARD.md` wholesale from ticket
    frontmatter and file locations — the board is a generated artifact, never
    hand-edited.
- **Embedded ticket-flow skill** (`skill/`, shipped inside the binary): the
  flow rules, ticket template, and review protocol that teach a coding agent
  to author, refine, implement and review tickets. Review findings are
  classified by severity and dispositioned (note-and-close by default) instead
  of spawning tickets unboundedly.
- **docs-readability reviewer**: an optional, suggestions-only Gemini subagent
  for AsciiDoc/Markdown prose during ticket review, scaffolded for both
  opencode and Pi from a single shared prompt.
- **Distribution**: goreleaser config and a tag-driven GitHub release workflow
  producing `darwin`/`linux` × `amd64`/`arm64` archives with checksums, plus a
  Homebrew formula published to `codcod/homebrew-tap`
  (`brew install codcod/tap/pickle`). `go install github.com/codcod/pickle`
  works too, with the version read from build info.
- **Documentation**: an AsciiDoc user manual (`docs/user-manual.adoc`) in
  three parts — Start Here, Concepts, CLI Reference — validated with
  `just docs-check` and rendered to PDF/EPUB with `just docs-build` (both via
  [snowball](https://github.com/codcod/snowball)).

[Unreleased]: https://github.com/codcod/pickle/compare/v1.8.0...HEAD
[1.8.0]: https://github.com/codcod/pickle/compare/v1.7.0...v1.8.0
[1.7.0]: https://github.com/codcod/pickle/compare/v1.6.3...v1.7.0
[1.6.3]: https://github.com/codcod/pickle/compare/v1.6.2...v1.6.3
[1.6.2]: https://github.com/codcod/pickle/compare/v1.6.1...v1.6.2
[1.6.1]: https://github.com/codcod/pickle/compare/v1.6.0...v1.6.1
[1.6.0]: https://github.com/codcod/pickle/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/codcod/pickle/compare/v1.4.3...v1.5.0
[1.4.3]: https://github.com/codcod/pickle/compare/v1.4.2...v1.4.3
[1.4.2]: https://github.com/codcod/pickle/compare/v1.4.1...v1.4.2
[1.4.1]: https://github.com/codcod/pickle/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/codcod/pickle/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/codcod/pickle/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/codcod/pickle/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/codcod/pickle/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/codcod/pickle/compare/v0.21.1...v1.0.0
[0.21.1]: https://github.com/codcod/pickle/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/codcod/pickle/compare/v0.20.0...v0.21.0
[0.20.0]: https://github.com/codcod/pickle/compare/v0.19.0...v0.20.0
[0.19.0]: https://github.com/codcod/pickle/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/codcod/pickle/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/codcod/pickle/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/codcod/pickle/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/codcod/pickle/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/codcod/pickle/compare/v0.13.0...v0.14.0
[0.13.0]: https://github.com/codcod/pickle/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/codcod/pickle/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/codcod/pickle/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/codcod/pickle/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/codcod/pickle/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/codcod/pickle/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/codcod/pickle/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/codcod/pickle/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/codcod/pickle/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/codcod/pickle/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/codcod/pickle/compare/v0.2.2...v0.3.0
[0.2.2]: https://github.com/codcod/pickle/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/codcod/pickle/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/codcod/pickle/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/codcod/pickle/releases/tag/v0.1.0
