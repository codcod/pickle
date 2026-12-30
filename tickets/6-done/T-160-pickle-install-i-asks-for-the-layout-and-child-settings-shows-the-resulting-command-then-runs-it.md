---
id: T-160
title: pickle install -i asks for the layout and child settings, shows the resulting command, then runs it
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: low
complexity: low
cost: S
---

# T-160 — pickle install -i asks for the layout and child settings, shows the resulting command, then runs it

## Outcome

After this ships, someone setting up pickle can run `pickle install -i`, answer a few questions,
see the exact `pickle install` command their answers produce, and confirm it, without first
reading up on layouts and flags.

## Description

Add an explicit interactive mode, `pickle install -i`. It asks questions, turns the answers into
ordinary arguments, prints the resulting command or commands, and on confirmation runs them
through the existing `runInstall` and `runProjectAdd` in `internal/cli`. Validation and
installation logic stay there; the prompts add no second path.

**Questions.** One repository or several (→ `--in-tree` or umbrella); for one repository, the
project name (default: directory name), ticket prefix (default `T`) and build/test/lint/docs
commands (each skippable); which agents (default `claude`); whether to install the guard hooks
(default no). For several repositories, it asks for each child's name and path instead, and
registers them with `pickle project add` after the umbrella install.

**Expected behaviour.**

- An existing `pickle.toml` stops it before the first question, since install never rewrites one.
- End of input, or "no" at the confirmation, exits with nothing written.
- Without `-i`, `pickle install` behaves exactly as today and never prompts.
- Prompts are plain lines read with the standard library. Arrow-key menus would need a new
  dependency and are out of scope.

**Why an explicit flag.** `tickets/NOTES.md` § "Install-experience triage (2026-11-07)" declined a
wizard until T-148, T-149 and T-150 had shipped and flag regret still showed up in field use, and
said that if built it should prompt only on a TTY with no flags given. Those tickets shipped in
1.5.0. No new regret report is on record: this is filed by human direction, not because that
condition was met. The TTY trigger is not used because plain `pickle install` already means "umbrella layout,
no child" and `skill/SKILL.md` tells agents to run it, so an agent with a terminal attached could
hang at a prompt. The simple `os.ModeCharDevice` check also reports `/dev/null` as a terminal
(tested on macOS).

**Also touched.** `DESIGN.md` §13.4 records install as "flags only" and calls the missing prompt a
feature; amend it to say that the default stays non-interactive and `-i` is opt-in. `pickle help`,
shell completion (`internal/cli/completion.go`) and the manual's `pickle install` section
(`docs/user-manual/cli-project.adoc`) need the new flag.

Standing cost: each new install flag will need a decision on whether `-i` asks for it. Soft
coupling: T-159 corrects the README's first command, next to where `-i` would be mentioned.
Either order works; the manual's installation page already shows both layouts (da7c051).

## Implementation Plan

### 0. Feature branch (mandatory)

```
cd .                          # the pickle child is the repo root
git checkout main && git pull --ff-only
git checkout -b feat/T-160-interactive-install
```

Commit locally as you go. Follow this repo's self-modify policy: never run
`pickle install|upgrade|uninstall` against this repo; test installs go to a throwaway dir with the
binary copied in as `pickle-test`. `layout = "in-tree"`: before pushing, run
`git fetch origin main && git diff --name-only origin/main...HEAD | grep '^tickets/'`, which must
print nothing. No push and no PR without explicit user approval. Merging is always the human's.

### Prerequisite gate (hard)

None. T-159 is a soft coupling only.

### Confirmed design decisions (do not deviate without asking)

1. **`-i` and `--interactive` are the same opt-in flag.** Both spellings, like `doctor
   --verbose`/`-v`. Without it, `pickle install` behaves exactly as today and never prompts, whether
   or not a terminal is attached.
2. **`-i` refuses any other install flag or argument.** Exit `2` before the first question, with a
   message saying that `-i` asks for these settings itself. (User, 2026-12-30.)
3. **Everything is collected before anything is written.** One confirmation covers the whole list of
   commands, for both layouts. (User, 2026-12-30.)
4. **The answers become argument lists, and those lists are what runs.** Each command is a
   `[]string` such as `{"project", "add", "api", "api"}`. The same value is printed (shell-quoted,
   prefixed with `pickle `) and passed to `Run(Payload, Version, args)`, which reaches `runInstall`
   and `runProjectAdd`. `-i` never calls `install.Run` itself.
5. **An answer equal to the default adds no flag.** The printed command stays as short as one a
   person would type: accepting every default in one repository prints `pickle install --in-tree`.
6. **The layout question has no default.** An empty answer asks again. T-108 decision 1 says the
   layout is always the one the caller stated.
7. **A bad answer is asked again, using the checks that already exist.** `install.ParseAgents` for
   agents; `AddProject` on a scratch `config.Config` for names and prefixes (as `install.Run` does
   before writing). For a child path: resolved the way `project add` resolves it
   (`filepath.Join(root, path)`), it must be an existing directory and not the root itself. Compare
   the joined path, not `vcs.IsRepoRoot`, which misses `/`: `project add` accepts `.` under the
   umbrella layout but `doctor` then reports an error. Anything else `project add` accepts, such as
   `../sibling`, is accepted here too. A child name or path starting with `-` is also asked again, since
   `project add` rejects it.
8. **An existing `pickle.toml` in the current directory exits `2` before the first question.** The
   message points at plain `pickle install` (re-attach), `pickle project add` (another child) and
   `pickle uninstall --purge` (start over). Any `os.Stat` error other than "not exist" also stops.
9. **"No" at the confirmation, or end of input at any question, exits `1` with nothing written.** So
   `pickle install -i && next` does not carry on as if installed. The confirmation defaults to yes
   on an empty line; end of input is never a yes.
10. **If a command fails, stop there.** Print the commands that did not run, so they can be run by
    hand, and return the failing command's exit code. Nothing is rolled back.
11. **Prompts are plain lines, standard library only.** Read `os.Stdin` through one `bufio.Scanner`
    and trim each answer. No terminal check: piped answers work, and `/dev/null` is end of input.
12. **The skill payload is untouched.** `skill/SKILL.md` instructs agents, and agents should keep
    using flags.

### Tasks

#### Task 1 — Share the quoting helper
`shellQuote` in `internal/run/clone.go` already does what decision 4 needs, and `internal/cli`
already imports `internal/run`. Export it as `run.ShellQuote` and update its callers in `clone.go`,
`loop.go` and `loop_test.go`. Do not write a second one. It returns nothing for an empty string; decision 5 means
`-i` never passes one.

#### Task 2 — The questions (`internal/cli/interactive.go`, new)
`runInstallInteractive() int` checks decision 8, asks, prints the commands, confirms, runs them.
Use one ask helper taking the question, the default (shown in brackets) and an optional check, which
repeats until the check passes or input ends. The questions, in this order:

1. Layout: `1` one repository, `2` several repositories (decision 6).
2. For `1`: project name (default: the directory's name → `--project`), ticket prefix (default `T` →
   `--ticket-prefix`), then build, test, lint and docs commands (empty skips → `--build`, `--test`,
   `--lint`, `--docs`).
   For `2`: a child's path, then its name (default: the last element of the path), repeated until
   the path is left empty. No children is legal: it is today's plain `pickle install`.
3. Agents, comma-separated (default `claude` → `--agent`).
4. Guard hooks, y/n (default no → `--hooks`).
5. The commands, one per line, then `Run this? [Y/n]`.

Flags appear in the command in question order. Put running the list in its own function
(`runSteps(steps [][]string) int`), so decision 10 can be tested directly.

#### Task 3 — Wire the flag
- `internal/cli/install.go` `runInstall`: register `i` and `interactive` on one variable. Right
  after `fs.Parse`, when set, refuse if any other flag was given (`fs.Visit`) or `fs.NArg() > 0`,
  else return `runInstallInteractive()`. Leave the handling of stray arguments without `-i` alone.
- `internal/cli/completion.go`: add `--interactive` and `-i` to `install`.
- `internal/cli/cli.go` `usage()`: add `-i, --interactive  ask for the settings, then run the
  command` as the first flag under `install`, aligned with the others.

#### Task 4 — Tests (`internal/cli/interactive_test.go`, new)
Use `withStdin`, `captureStdout` and `t.Chdir(t.TempDir())`, with `os.DirFS(repoRoot)` as payload:
- One repository, all defaults: prints `pickle install --in-tree` and no other flag; the config has
  the in-tree layout and one child named after the directory.
- One repository, every answer given, one command containing a space and a `'`: the printed line is
  quoted, and `pickle.toml` holds the exact values.
- Several repositories, two children: three commands printed; both children registered.
- Asked again: empty layout, prefix `abc`, agent `foo`, a missing child path, `.` as child path, a
  duplicate child name. Each is followed by a valid answer and ends in a successful install.
- Nothing written: input ending after each question in turn, and `n` at the confirmation. Exit `1`,
  directory still empty.
- Existing `pickle.toml`: exit `2`, no question printed, file unchanged.
- `-i --agent pi`, `-i --in-tree` and `-i extra`: exit `2`, nothing written.
- `runSteps` with a failing middle command: returns its exit code and prints the one after it as not
  run.

Add `--interactive` to the list in `TestInstallFlagsAreAdvertised`. `TestCompletionSpecMatchesHelpFlags`
already covers the completion change.

### Acceptance test

```
just build && just test && just lint && just docs-check

# one repository
D=$(mktemp -d) && cp pickle "$D/pickle-test" && cd "$D" && git init -q
printf '1\n\nABC\njust build\n\n\n\n\nn\ny\n' | ./pickle-test install -i; echo "exit=$?"
    # shows: pickle install --in-tree --ticket-prefix ABC --build 'just build'      exit=0
grep -E '^(layout|ticket_prefix|build)' pickle.toml     # in-tree, ABC, just build
./pickle-test doctor                                    # 0 error(s)
./pickle-test install -i </dev/null; echo "exit=$?"     # exit=2, pickle.toml exists, no question

# several repositories (back in the pickle repo)
D2=$(mktemp -d) && cp pickle "$D2/pickle-test" && cd "$D2" && git init -q && git init -q api && git init -q web
printf '2\napi\n\nweb\nfront\n\n\n\ny\n' | ./pickle-test install -i; echo "exit=$?"
    # shows: pickle install / pickle project add api api / pickle project add front web   exit=0
./pickle-test project list                              # api at api, front at web

# nothing written (back in the pickle repo)
D3=$(mktemp -d) && cp pickle "$D3/pickle-test" && cd "$D3"
./pickle-test install -i </dev/null; echo "exit=$?"                                # exit=1
printf '1\n\n\n\n\n\n\n\n\nn\n' | ./pickle-test install -i; echo "exit=$?"         # exit=1
./pickle-test install -i --agent pi; echo "exit=$?"                                # exit=2
ls -A                                                                              # pickle-test only
```

Also run `./pickle-test install -i` once by hand in a terminal in an empty directory, and check that
the questions read clearly.

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-project.adoc` § `pickle install`: add `pickle install -i` as a second
  synopsis line, and a short subsection saying what it asks, that it shows the commands and writes
  nothing before you confirm, that it takes no other flags, and that `--path`, `--claude-symlink` and
  the children's own commands and prefixes are not asked for.
- `docs/user-manual/cli-reference.adoc`: add `[-i]` to the `pickle install` row.
- `docs/user-manual/installation.adoc` § "Set up a project" and `README.md` ("Then, inside any
  project"): one line each, saying that `pickle install -i` asks and shows the command. Leave the
  rest of the README block to T-159.
- `DESIGN.md` §13.4: the default stays flags-only and non-interactive; `-i` is an opt-in that only
  builds a command line (T-160). Match the three sentences that say there is no prompt (§5, "there is
  no interactive prompt"; §6, "non-interactively"; and the paragraph saying the registration wizard "was never built").
- `CHANGELOG.md` `[Unreleased]`, *Added*: `pickle install -i` asks for the layout and settings, shows
  the resulting commands and runs them once you confirm (T-160).

### Finish (mandatory)

1. Acceptance test green; `just build`, `just test`, `just lint`, `just docs-check` clean. Run
   `graphify update .`.
2. Docs and the `CHANGELOG.md` entry above in place.
3. Write a summary: files touched, decisions made, anything deferred.
4. Suggested commit, Conventional Commits with the id at the end of the subject:
   - `feat(install): add -i to ask for the settings and run the resulting command (T-160)`
5. Root-path child: before presenting, tidy the WIP commits into that one, or split Task 1 off as
   `refactor(run): export ShellQuote (T-160)`.
6. Commit locally. Do not push. `pickle ticket move T-160 in-review --reason "acceptance green"`.

## Review

Reviewed 2026-12-30 at a9dea1b. **Verdict: rework, one blocking finding (F1).**

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | Control characters in an answer are accepted and printed raw, so the command shown at the confirmation can look different from the one that runs, and the bytes are saved in `pickle.toml`. An arrow key pressed at a plain-line prompt is enough | Reproduced: `printf '1\napp\033[D\033[Dx\n\njust tset\033[D\n\n\n\n\n\ny\n' \| ./pickle-test install -i` succeeds and writes `name = "app\u001b[D\u001b[Dx"` and `build = "just tset\u001b[D"`. Against decision 4's purpose: what is shown is what runs | `ask` in `internal/cli/interactive.go`: ask again when the answer holds a control character, with a test |
| F2 | non-blocking | correctness | noted | The check that a child is not the root compares path text, so a symlink to the root, or its name in other letter case on a case-insensitive disk, gets through | Reproduced: `ln -s . self`, child path `self`, is registered. Follows T-160 decision 7; plain `project add` accepts the same paths, and `doctor` reports `self` when the root is not a git repository | none needed; `os.SameFile` if it ever comes up, which changes decision 7 |
| F3 | non-blocking | spec-unclear | fixed inline | The command table showed `-i` as combinable with the other flags | `docs/user-manual/cli-reference.adoc:41` at a9dea1b; `install -i --agent pi` exits 2 | done in 31383cc: `-i` has its own form |
| F4 | non-blocking | stale-xref | fixed inline | NOTES.md still said the wizard was declined and would prompt only on a TTY with no flags | `tickets/NOTES.md` § "Install-experience triage (2026-11-07)" | done on `main`: dated follow-up under that entry |
| F5 | non-blocking | docs-gap | noted | DESIGN.md §5 says install auto-detects agents; it does not. Wrong before this branch | `DESIGN.md:162-164` against the `Agents` comment in `internal/install/install.go` | drop the clause next time that section is edited |
| F6 | non-blocking | stale-xref | fixed inline | DESIGN.md §13.4 still opened with "resolved as **flags only**", which this branch made false | `DESIGN.md:333` at a9dea1b; raised by the readability pass | done in 31383cc: "flags by default" |

Dispositions: 3 fixed inline (F3, F4, F6), 2 noted (F2, F5), 0 folded, 0 new tickets. F1 is blocking and takes none.
cost: estimated S, actual S

- [x] Reviewer independence (step 0): delegated to a fresh sub-agent with the fixed prompt, because this session wrote the branch. Its five findings were checked by hand and kept (F1 to F5), none discarded. It rated F1 non-blocking; raised to blocking here
- [x] In-tree stale-branch check (step 0a): branch rebased on `main`, then `pickle doctor` gave 0 errors, 0 warnings
- [x] Implementation audit: tasks 1 to 4 done in the files they name, decisions 1 to 12 honoured. All three acceptance blocks give the expected commands, exit codes and files. `just build`, `just test`, `just lint` and `just docs-check` pass. The by-hand terminal run was done through a pseudo-terminal
- [x] Correctness hunt (step 3): host code-review tool at level low, run by the top-level session, no findings, none discarded. Angle 7 run separately by the delegated reviewer (F1, F2, both reproduced)
- [x] Consistency audit (step 4): F3 to F6
- [x] Documentation audit (step 4a): coverage present in the manual, README and changelog; docs build passes
- [x] Docs-readability pass (step 4b): fresh sub-agent, worktree clean and HEAD unmoved after it. 9 suggestions, all quotes found in the files; 8 applied in 31383cc, 1 lay outside the diff and became F6
- [x] Findings recorded with severity, class and disposition (step 5)
- [x] Ticket moved to `5-rework/` (step 6)
- [x] Governing documents (step 7): DESIGN.md updated by the branch (F6); NOTES.md follow-up added (F4)
- [x] Impact sweep (step 8): T-159 updated (its installation-page half is already done, and `-i` has shipped its lines); T-161 mentions `pickle install` but relies on nothing changed here; `2-ready/` is empty
- [ ] Commit messages and pull request approval (step 9): waits for a clean re-review

### Rework fix record — round 1 (commit 319eac6)

- F1: `ask` in `internal/cli/interactive.go` asks again when an answer holds any character that does
  not print. That covers control characters, so an arrow key, and also invisible formatting ones.
  `TestInteractiveAsksAgain` now sends an arrow key in the project name and in the build command; it
  fails without the fix.
- Acceptance test re-run, all three blocks as expected; build, test, lint and docs-check pass.
- F3 and F6 were fixed inline during the review, in 31383cc, before this round.
- Commit ids here are those after the branch was rebased on `main` for this re-review.

### Scoped re-review — round 1 (2026-12-30)

**Verdict: clean, no blocking findings.** F1 is closed: the original reproduction is asked again, and
the shown command and `pickle.toml` hold the clean values.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F7 | non-blocking | correctness | noted | A child path holding invalid UTF-8 passes the path question, then every name for it is refused, so the only way out is to end the input. Nothing is written | Reproduced: `printf '2\n\377/../api\n\nfoo\n' \| ./pickle-test install -i` with `api/` present prints "field path is not valid UTF-8" for each name | none needed; `!utf8.ValidString(v)` in `ask` if it is ever touched |
| F8 | non-blocking | correctness | noted | The default in brackets is printed raw, so control characters in the current directory's name reach the terminal. They cannot reach the command: that default is refused when accepted | Reproduced in a directory named `ev<ESC>[31mil`. Plain `pickle install --in-tree` prints the same name raw | none needed |

Dispositions over both rounds: 3 fixed inline (F3, F4, F6), 4 noted (F2, F5, F7, F8), 0 folded, 0 new tickets. F1 was blocking and is fixed.
cost: estimated S, actual S

- [x] Reviewer independence: delegated to a fresh sub-agent with the fixed prompt, because this session wrote the fix. Both observations were reproduced by hand and kept (F7, F8); none discarded
- [x] Fix diff read for new defects: host code-review tool at level low over the fix commit, no important findings, none discarded; angle 7 by the delegated reviewer
- [x] `pickle doctor` clean; build, test, lint, docs-check and all acceptance blocks pass
- [x] Docs-readability pass: not repeated, the fix changed no `.adoc` or `.md` file

## History

- 2026-12-29 — created (TO DO). source: chat: user asked for an installer that asks questions and then runs the matching pickle command; overrides the 2026-11-07 decline in NOTES.md
- 2026-12-30 — refined: user chose to refuse other flags with `-i`, to offer `--interactive` too, and to collect every child before writing; coupling to T-159 updated, since da7c051 already corrected the installation page
- 2026-12-30 — TO DO → READY: plan complete
- 2026-12-30 — plan amended inline: applicability gate (independent sub-agent, no blocking findings): the child-path check compares the joined path, so `/` is caught too and `../sibling` stays legal as in `project add`; decision 4 names `install.Run`, not the whole package; DESIGN.md §6 added to the docs list. Noted, no change: `pickle install extra -i` never reaches `-i`, since Go's flag parsing stops at the first positional; NOTES.md still records the 2026-11-07 decline, which this ticket's Description already says it overrides
- 2026-12-30 — READY → IN DEVELOPMENT: picked up
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-30 — IN REVIEW → REWORK: F1 blocking: control characters in an answer make the shown command differ from the one that runs
- 2026-12-30 — REWORK → IN REVIEW: findings fixed
- 2026-12-30 — IN REVIEW → DONE: re-review clean; 3 fixed inline, 4 noted, 0 new tickets
- 2026-12-30 — merged to main (PR #129, 2860e95, https://github.com/codcod/pickle/commit/2860e95)
