---
id: T-170
title: pickle run --check reports everything that still keeps the loop from starting
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: high
complexity: medium
cost: M
---

# T-170 — pickle run --check reports everything that still keeps the loop from starting

## Outcome

After this ships, `pickle run --check` lists everything that still keeps `pickle run` from working in a
project, each with how to fix it, before anything is pushed or an agent session is paid for. It changes nothing in the
repository.

## Description

Setting a project up for `pickle run` is trial and error, because no command says what is still missing.

**What happens today (read in the code on 2026-12-30, not run).**

- `pickle run` returns at the first problem, so each attempt shows one. `Run` in `internal/run/loop.go` checks
  GitHub access, the configuration on the base branch, the skill and the sandbox's tools one after another.
- It checks the sandbox only after it has taken the lock on the remote (`lockRemote`, then `checkTools`).
- `pickle run --dry-run` checks the local `pickle.toml` (`run.Supported`) and the board. It does not look at `gh`, the
  sandbox, the skill or what is pushed. The comment on `runRun` in `internal/cli/run.go` still says that "a project that
  passes the preview is set up".
- An outdated skill is not noticed. `Run` checks that the skill's `SKILL.md` exists on the base branch, not that the
  skill has `resources/unattended.md`. The manual admits this ("`pickle run` does not check that").
- Empty `build`, `test`, `lint` or `docs` commands are skipped silently, although certification relies on them.
- The project's commands first run in the sandbox when a ticket is certified (`certify` in `internal/run/certify.go`). By
  then, up to three agent sessions for that ticket were paid for. An image that lacks a tool is noticed only then.

**Expected behaviour.**

- `pickle run --check` runs every check it can and prints all results in one run, each failure with its fix. A check
  that depends on a failed one is shown as not checked, not as passed.
- It judges the files in the checkout first, so a setup can be fixed before anything is pushed. At the end, it makes the
  same checks on the remote's base branch, which is what the loop reads, and says what still has to be pushed.
- It covers what `pickle run` refuses today: the configuration, the board audit, GitHub access, the locks, the skill, and the
  sandbox's tools and versions. It also covers push access to the base branch, and a sandbox that cannot use the two clones.
- It warns about empty project commands, `rick = true`, `sandbox = ["env"]` and what `probe` finds.
- Once those checks pass, it runs the project's commands in the sandbox, on the base branch as pushed.
- It names what it cannot check: the agent's sign-in, and whether branch protection allows a direct push.
- It exits with 1 when something would stop the loop, and with 0 when only warnings are left.
- It starts no agent session, takes no lock on the remote and pushes nothing.
- `pickle run` itself also refuses a skill without `resources/unattended.md`.
- The error for a missing `sandbox` no longer offers `sandbox = ["env"]`, which means no isolation, as the way out.
- The comment on `runRun` no longer claims that the preview proves the setup.

**Impact is high** because the setup is what stands between a project and the loop, the main feature of the last releases.

**Considered and rejected.** Extending `pickle doctor`: it works offline, on the installed files, while most of these
checks need the network and the sandbox. Extending `--dry-run`: it is a quick look at the board. Checking only the
remote, as the loop does: every attempt at a sandbox setting would have to be pushed first. A flag for the project's
commands: it would be easy to miss, and the late failure is the expensive one.

Related: T-171 (its trigger uses this command to tell when the setup is finished), T-155 (`--dry-run` and
`Supported`), T-157 (the sandbox checks), T-158 (the GitHub checks), T-161 (`pickle doctor` compares the skill files).

## Implementation Plan

### 0. Feature branch (mandatory)

```
git checkout main && git pull --ff-only
git checkout -b feat/T-170-run-check
```

Commit locally as you go. Do not push and do not open a merge request without the user's approval. Before pushing, run
`git fetch origin main && git diff --name-only origin/main...HEAD | grep '^tickets/'`, which must print nothing.
The bookkeeping commits on `main` must be pushed first, with the user's approval, or the check lists them.

### Prerequisite gate (hard)

None. The working tree is clean and `go test ./internal/run ./internal/cli` passes on `main`. No Docker, GitHub sign-in or
token is needed: the tests use the stand-ins that `internal/run` already has.

### Confirmed design decisions (do not deviate without asking)

1. **It is a flag of `pickle run`, not a command of its own.** `--check` accepts `--timeout` and no other flag. Together
   with any other flag it is a usage error, like `--dry-run`.
2. **It checks the local files first and the remote last.** (user, 2026-12-30) The local `pickle.toml` decides which agent,
   sandbox and commands are tried. The remote check answers only one question: what still has to be pushed.
3. **The project's commands run last, without a flag of their own.** (user, 2026-12-30) They run only when nothing before
   them failed. Something that only has to be pushed does not count as a failure here, because the remote check comes after
   the commands. `--timeout` limits each command, 2 hours by default as for the loop.
4. **It calls the loop's own functions.** `Run` and `--check` share `Supported`, `auditErr`, `open`, `checkGitHub`,
   `lockLocal`, `identity`, `prepare`, `checkSkill`, `foreignLock`, `freshWork`, `checkTools`, `probe` and `tryCommands`. No
   check is written twice. There is no table of checks that both walk through, because the order and the reaction differ. A
   comment in `Run` says that a new startup check also belongs in `CheckSetup`.
5. **`Supported` and `checkTools` report all their problems at once,** joined with `errors.Join`. `pickle run` and `--dry-run`
   gain from this too.
6. **It may create the loop's clones below `~/.pickle/run/`,** as `pickle run` would. It holds the local lock while it uses them.
   When a loop is running on this machine, that is an error, and everything that needs the clones is not checked.
7. **It takes no lock on the remote and pushes nothing.** Push access is tried with `git push --dry-run`. A lock that another loop holds
   is an error, because `pickle run` would refuse to start.
8. **There are four kinds of line, all on stdout:** `ok:`, `warning:`, `error:` and `not checked:`. The last line counts errors
   and warnings. The exit code is 1 with at least one error and 0 otherwise.
9. **An empty command is a warning, never an error.** Many projects have no `docs` command.
10. **A skill without `resources/unattended.md` stops `pickle run`.** Its sessions would get a trigger that the skill does not
    know. This is a new refusal, but such a project could not work before either.
11. **It does not check the version of Git,** as `pickle run` does not either.

### Tasks

#### Task 1 — make the loop's startup checks reusable

- `internal/run/run.go`, `Supported`: collect the problems and return `errors.Join(...)`. Without an `[unattended]` section, still
  check the layout and the children, and skip the sandbox check. Shorten the message about a missing sandbox so that it
  asks for the command that isolates the sessions and no longer mentions `sandbox = ["env"]`.
- `internal/run/loop.go`: move the check for the skill out of `Run` into
  `func checkSkill(root string, cfg *config.Config) error`. It looks for the agent's `SKILL.md` (fix: the agent's
  `install` command) and then for `resources/unattended.md` beside it (fix: `pickle upgrade`). `Run` calls it for
  `l.trusted` and keeps the prefix `on origin/<base>` and the advice to push. Add the comment of decision 4.
- `internal/run/clone.go`: move the first half of `lockRemote`, up to the refusal, into
  `func (l *loop) foreignLock() (id string, err error)`, which only reads. It returns the id and, unless `l.TakeOver`, the
  refusal. `lockRemote` calls it, and sets `old = ""` when `!l.owns(id)`, so `TakeOver` works as before.
- `internal/run/session.go`, `checkTools`: try all three tools and join the errors. When a tool fails for exactly the same
  reason as the one before, leave it out: with Docker stopped, one line is enough. Return at once when `ctx` is done.
- `internal/run/certify.go`: split `func commandsOf(child config.Project) []string` out of `projectCommands`.

#### Task 2 — `CheckSetup` in a new file `internal/run/setup.go`

`func CheckSetup(ctx context.Context, o Options) (ok bool, err error)` prints each line to `o.Out` as soon as it is known,
because the commands can take long. `err` is only for an interruption. A joined error becomes one `error:` line per problem:
split `err.Error()` at newlines before `OneLine`, because `prepare` wraps the joined error and a type assertion then fails.
In step 7, every problem gets the prefix `on origin/<base>:`, not only the first. The order:

1. **Local files.** Load `pickle.toml` from `o.Root` (`config.ErrNoDirectory` becomes `errNestedChild`, as in `prepare`). Then
   `Supported`, `auditErr` under `lock.WithShared`, and `checkSkill`. Without an `[unattended]` section, use an empty
   `config.Unattended` from here on, so that the default agent applies and nothing dereferences nil. Warn about
   empty commands in one line per child that names both, about `rick = true` (every ticket of that child would wait), and about a
   sandbox that is exactly `["env"]`.
2. **GitHub.** `open`, then `checkGitHub`. When `open` fails, everything from step 3 on is not checked.
3. **Clones.** `lockLocal`, `identity`, `prepare`. Keep an error of `prepare` for step 7, unless it is a `gitError`: then
   the clone is not current and everything after it is not checked. Afterwards set `l.cfg` to the local configuration.
4. **Remote.** `foreignLock`, then `git push --dry-run origin HEAD:refs/heads/<base>` in the trusted clone.
5. **Sandbox.** Only with a local configuration that names a sandbox: `freshWork(nil)`, then `checkTools`. Only when that found
   no error, `runCommand` with the command `:`, which proves that the sandbox can read `{trusted}`, write `{work}` and start
   `sh`. Only when that passes, `probe`, whose warnings must reach stdout as `warning:` lines and count. Print a
   `not checked:` line for what was skipped.
6. **Project commands.** Only without an error so far: print on stderr that they run and how long each may take, then
   `tryCommands(ctx, l.head, commandsOf(child))` for each child in `l.cfg.Projects`, up to the first failure: the configuration
   may have no child, or several at `.`. A failure names the command, the reason and the `tail` of its output.
7. **What is pushed.** Only when step 1 found no error. Report the error kept from `prepare`, and run `checkSkill` on the
   trusted clone for the local configuration's agent. Then compare the two `pickle.toml` files, ignoring `\r`. Each
   difference is an error that ends in "commit and push it, or pull", because the checkout may be the older one.
8. **What it cannot check.** Always two `not checked:` lines: the agent's sign-in in the sandbox, with `pickle run --max-tickets 1`
   as the way to try it, and whether branch protection on GitHub allows a direct push to the base branch.

#### Task 3 — the flag

- `internal/cli/run.go`: add `--check`, the usage line and the usage error of decision 1. Use `projectRoot`, not `loadConfig`,
  so that a broken `pickle.toml` is a finding and not the end. Share the `signal.NotifyContext` code with the loop. Correct the
  comment on `runRun`: the preview shares only the refusals about the configuration and the board.
- `internal/cli/cli.go`: add `run --check` to the help.
- `internal/cli/completion.go`: add `--check` to the flags of `run`. `completion_test.go` fails without it.

#### Task 4 — tests

- The fixtures need the new file: `newProject` in `internal/run/loop_test.go` and `setUp` in `copilot_test.go` write
  `resources/unattended.md` next to `SKILL.md`. Look for other places that write a `SKILL.md`.
- New `internal/run/setup_test.go`, with `isolate` and `newProject`. After each case, `p.unlocked()` holds (the
  case with a foreign lock compares the id of its ref instead), the origin's `main` has not moved, and no session has started. Cases:
  - A complete setup: no `error:` line, `ok` is true, and the warning about `["env"]` is there.
  - No `[unattended]` section and an outdated skill, both only local: both errors in one run, and the sandbox is not checked.
  - `claude` missing and another version of `pickle` in the sandbox: both errors in one run. Overwrite the stand-in for
    `claude` with one that exits with 1, in a test with its own `isolate`: a real one may be on `PATH`.
  - A sandbox command that always fails with the same message: one error, not three.
  - A sandbox that cannot write to the work clone: an error from the `:` command. Use a wrapper script as the sandbox.
  - A test command that fails on the base: an error with its name and output. With an earlier error, it does not run.
  - A change of `sandbox` that is only local: the commands run, and the only error says to commit and push.
  - A lock of another loop on the remote, and a held local lock: an error each. The lock on the remote is unchanged.
  - `permission` set to `READ`: the error of `checkGitHub`, and the later checks still run.
- `internal/run/loop_test.go`: `Run` refuses a skill without `resources/unattended.md` and names `pickle upgrade`.
- `internal/cli/run_test.go`: `--check` with `--dry-run` and with `--budget` is a usage error. In a test of its own, `TestRunCheck`,
  because `TestRunRefusals` wants an empty stdout: without an origin, the exit code is 1 and stdout has both the missing section
  and the missing origin.

### Acceptance test

1. The project's commands pass. They are independent, so run them at the same time. `just test` needs about 3 minutes,
   almost all of it in `internal/run`:

   ```
   just build
   just test
   just lint
   just docs-check
   ```

2. The new tests pass on their own:

   ```
   go test ./internal/run -run 'TestCheckSetup' -v
   go test ./internal/cli -run 'TestRunRefusals|TestRunCheck|TestCompletion' -v
   ```

3. The real binary, in a throwaway directory without a remote:

   ```
   just build
   D=$(mktemp -d) && cp pickle "$D/pickle-test" && cd "$D" && git init -q
   ./pickle-test install --in-tree
   ./pickle-test run --check; echo "exit $?"
   ./pickle-test run --check --dry-run; echo "exit $?"
   ```

   The first check prints an `error:` line for the missing `[unattended]` section and another for the missing origin, a
   `warning:` line for the empty commands, `not checked:` lines for the rest, and `exit 1`. The second prints the usage
   and `exit 2`. `ls ~/.pickle/run` shows no new directory, because there is no origin to clone.

Only the user can try it against a real Docker image and GitHub. Without that, the review records it as not verified.

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-run.adoc`: the synopsis, the option, and a section `[#run-check]` after the one on `--dry-run`, with an
  example of the output, what it runs in the sandbox, and what it cannot check. Also correct the requirements in the
  section on `--dry-run`, which does not check the skill either, and add `--check` to the exit codes and to what is written: it can
  create both clones and replaces `work`.
- `docs/user-manual/cli-reference.adoc`: a row in the table of commands, and the list of commands that take only the shared lock.
- `docs/user-manual/concepts/running-the-loop.adoc`: the sentence that `pickle run` does not check the skill is no longer
  true. Add `pickle run --check` before the first run. Leave the order of the guide alone: that is T-171.
- `CHANGELOG.md`, under `[Unreleased]`: *Added* for `--check`. *Changed* for the refusal of an outdated skill and for reporting
  several problems at once.

### Finish (mandatory)

1. The acceptance test is green and the docs are updated.
2. Run `graphify update .`.
3. Summarise what was done, the files touched and anything deferred.
4. Tidy the WIP commits into a few atomic ones. Suggested subjects, without any attribution trailer:
   - `refactor(run): make the startup checks reusable (T-170)`
   - `feat(cli): add pickle run --check, which reports what a setup still lacks (T-170)`
   - `docs(manual): document pickle run --check (T-170)`
5. Move the ticket to `4-in-review/` from the base branch. Push nothing without approval.

## Review

First review, 2026-12-30, on `feat/T-170-run-check` at c891f8a.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | After Ctrl-C, a sandbox that had to be killed is no longer reported, in `--check` and in `pickle run`. The user does not learn that a container may still run. The branch introduced it. | Reproduced: with a sandbox that ignores every signal and a cancelled context, `CheckSetup` returns only "the check was interrupted". `checkTools` returns `errInterrupted` before it looks at `errKilled` | Let `errKilled` through, as `session` and `runCommand` do |
| F2 | blocking | correctness | — | A sandbox that hangs is tried three times, so the refusal takes three times as long, and each try can leave a container. The branch introduced it. | Reproduced: with `gitTimeout` at 2 seconds, the hanging sandbox starts 3 times. Before, `checkTools` returned at the first failure. The real limit is 5 minutes per try | Stop at a timeout or `errKilled`. Collect only ordinary failures |
| F3 | blocking | correctness | — | Without a git identity, `--check` finds no error, but `pickle run` cannot start | Reproduced: with `user.useConfigOnly` and no name or email, `ok` is true, and `Run` fails with "git commit-tree: … Please tell me who you are" | Check `git var GIT_AUTHOR_IDENT` and `GIT_COMMITTER_IDENT` |
| F4 | blocking | correctness | — | `checkTools` hides a tool that fails with the same text as an earlier one, also when a tool in between worked. T-170 decision 5 wants all problems at once | Reproduced by the delegated reviewer: a sandbox that prints "command not found in image" for `claude` and `pickle` but runs `git` reports only `claude` | Forget the last error when a tool runs |
| F5 | non-blocking | spec-unclear | fixed inline | When `pickle.toml` does not load, the output says that it names no sandbox, although it may | `sandbox` in `setup.go` uses one message for both cases | Word it so that it is true for both |
| F6 | non-blocking | docs-gap | fixed inline | The configuration page says that `pickle run` never reads `[unattended]` from the checkout, which `--check` does. The manual does not say that this runs the checkout's sandbox command on your machine | `configuration.adoc`, end of the `[unattended]` entry; `cli-run.adoc`, `[#run-check]` | Say both |
| F7 | non-blocking | docs-gap | fixed inline | Step 5 of `[#run-check]` says "commit and push", but the checkout may be the older one | The error itself says "commit and push it, or pull" | Add "or pull" |

Dispositions: 3 fixed inline (F5, F6, F7). 4 blocking, to rework.
cost: estimated M, actual L — three rework rounds

### Rework fix record — round 1 (commits e3195cf..87056fa)

- **F1, F2:** `checkTools` stops at the first tool that hangs or had to be killed, and lets `errKilled` through after Ctrl-C.
  `CheckSetup` prints it before it says that it was interrupted. `ask` now names a timeout. Test:
  `TestCheckSetupWithASandboxThatHangs`.
- **F3:** `identity` asks git who commits, so `pickle run` also refuses before it takes the lock. `--check` reports it and goes on.
  Test: `TestCheckSetupNeedsAnIdentity`.
- **F4:** `checkTools` forgets the last error when a tool runs. Test: `TestCheckSetupRepeatsAReason`.
- The three tests fail without the fix (2fd7cc0).
- F5 to F7 were fixed inline in 370f1cf. 87056fa applies the 13 suggestions of the docs-readability pass, which the user approved.

### Scoped re-review — round 1 (2026-12-30, 87056fa)

F1 to F7 are fixed as recorded. New findings in the fix:

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F8 | blocking | test-gap | — | `TestCheckSetupWithASandboxThatHangs` is flaky and can fail the acceptance test. The stand-in writes its mark before it ignores the signals | The delegated reviewer's first `just test` failed on it. With `sleep 0.2` between the two, it failed 2 of 2 | Set the trap first |
| F9 | blocking | correctness | — | F4 is only fixed when the tool that works runs between the two that fail. T-170 decision 5 | Reproduced by the delegated reviewer: a sandbox that prints the same text for `git` and `pickle` reports only `git` | Report one error only when all three tools fail alike |
| F10 | blocking | correctness | — | F1 is not fixed for `probe`, which drops `errKilled`. `pickle run` did this before the branch; `--check` now does it too | Reproduced by the delegated reviewer: Ctrl-C while the push probe hangs prints nothing about `docker ps` | Let `probe` return `errKilled` |
| F11 | non-blocking | docs-gap | fixed inline | The manual does not say that the loop needs a git identity | No match for `user.name` or "identity" in `docs/` | Add it to the requirements and to `[#run-check]` |
| F12 | blocking | correctness | — | F3 is only half fixed. Git on the host also takes an identity from the environment or guesses one, but a session in a container gets only a configured one. `--check` passes, and the paid session cannot commit | Reproduced: with the identity only in `GIT_AUTHOR_*` and `GIT_COMMITTER_*`, `ok` is true and the work clone has no `user.name` | Write the identity that git resolved to the clone's configuration |

Dispositions: 1 fixed inline (F11). 4 blocking, to rework.

### Rework fix record — round 2 (commits f536431..92c033e)

- **F8:** the stand-in sandbox ignores the signals before it writes its mark. 20 runs, 5 at a time, all passed.
- **F9:** `checkTools` names every tool that fails, and gives one error only when all three fail alike. Test:
  `TestCheckSetupRepeatsAReason`, now with each pair of tools.
- **F10:** `probe` returns `errKilled`. `--check` prints it as an error, and `pickle run` ends with it, as it does for a session.
  Test: a third case in `TestCheckSetupWithASandboxThatHangs`.
- **F12:** `identity` asks git in the checkout who commits, and writes the answer to the trusted clone, from where `freshWork` passes it
  on. Test: `TestIdentityFromTheEnvironmentReachesASession`.
- The three tests fail without the fix (92c033e). F11 was fixed inline in 74f22e9.

### Scoped re-review — round 2 (2026-12-31, 92c033e)

F8, F9, F11 and F12 are fixed. F10 is fixed for Ctrl-C. The fixes for F10 and F12 brought two regressions in `pickle run`:

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F13 | blocking | correctness | — | `pickle run` refuses to start when a question of `probe` times out and its process has to be killed. Before the branch, it went on. This hits a sandbox without `--init` whose network drops packets, on every run. The message names neither the question nor a fix | Reproduced by the delegated reviewer with a real `docker run --rm` without `--init` and an unreachable address, and by the orchestrator with a script: on `main` the ticket is worked on, on the branch `Run` returns "no answer in time (1m0s): the sandbox did not stop when asked and was killed" | Return `errKilled` only when the caller's `ctx` is done. On a timeout, warn, name the question, and go on. Test the timeout |
| F14 | blocking | correctness | — | Sessions commit under the author's address instead of the configured `user.email` when the two differ. The fix for F12 reads only `GIT_AUTHOR_IDENT` and writes it to `user.*`, which git also uses for the committer | Reproduced: with `user.email=me@corp` and `GIT_AUTHOR_EMAIL=bot@corp`, the work clone gets `bot@corp`. On `main` it gets `me@corp` | Copy a configured `user.*` as before. Use what git resolved only for a value that is not configured |
| F15 | non-blocking | docs-gap | fixed inline | The list of reasons for exit code 1 lacks the missing git identity | `cli-run.adoc`, "Exit codes" | Add it |

Dispositions: 1 fixed inline (F15). 2 blocking, open: this was the second rework round of the session, so the next one needs
"rework ticket T-170".

### Rework fix record — round 3 (commit d4bfad4)

The branch was rebased onto `main` first, because `pickle doctor` found its copy of the ticket stale. 92c033e is now 3c4e15b.

- **F13:** `probe` returns `errKilled` only after an interruption. When a question gets no answer in time, killed or not, it warns, names the
  question, and goes on. Test: `TestProbeThatHangs`, for `--check` and for `pickle run`.
- **F14:** `identity` copies a configured `user.name` or `user.email` as `main` does. It uses what git resolved only for a value that is not
  configured. Test: `TestAConfiguredIdentityWins`.
- Both tests fail without the fix. F15 was fixed inline in f528e2c (2df45a9 before the rebase).

### Scoped re-review — round 3 (2026-12-31, d4bfad4)

F13, F14 and F15 are fixed. No blocking finding:

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F16 | non-blocking | other | noted | A warning about a probe question without an answer ends in a stray colon when the command printed nothing | Reproduced by the delegated reviewer: "no answer in time (2s): signal: terminated:". `ask` always appends the output, also before this branch | Append it only when it is not empty, as `withOutput` does |
| F17 | non-blocking | design | noted | When only one of `user.name` and `user.email` is configured and `GIT_AUTHOR_*` names somebody else, sessions commit with one person's name and the other's address | `TestAConfiguredIdentityWins` asserts it: `Bot` with `me@localhost`. In that setup git has no committer, so `main` cannot commit at all | Take the missing value from `GIT_COMMITTER_IDENT` first |

Dispositions: 2 noted (F16, F17).

Checklist for the whole review:

- [x] Reviewer independence settled (step 0): delegated to a fresh sub-agent in each of the four reviews. No delegated finding was discarded. F10 and F9 were raised from non-blocking to blocking, because they were leftovers of blocking findings.
- [x] In-tree stale-branch check (step 0a): `pickle doctor` clean before each review.
- [x] Implementation audit (steps 1, 2): acceptance test re-run by the delegated reviewer each time. A full run against a real agent image and GitHub is not verified.
- [x] Correctness hunt (step 3): host code-review tool at level medium, run by the top-level session over the branch and each fix diff: 3, 1, 2 and 4 findings. Three of the last four were discarded, because `main` behaves the same and F13 and F14 asked for that: the loop goes on after a killed probe question, the probe asks its other questions after one that hangs, and sessions do not get `GIT_AUTHOR_*` beside a configured `user.*`. Angle 7 run separately by the delegated reviewer, no finding. Every correctness row is reproduced.
- [x] Consistency and documentation audits (steps 4, 4a): F5, F6, F7, F11, F15. `just docs-check` passes.
- [x] Docs-readability pass (step 4b): sub-agent, 13 suggestions, none fabricated, none outside the diff, all approved by the user and applied. Skipped for the two short documentation fixes after it (F11, F15).
- [x] Findings recorded, with dispositions and cost (step 5); ticket moved to `6-done/` (step 6).
- [x] Governing documents (step 7): none describes the startup checks, so nothing to reconcile.
- [x] Impact sweep (step 8): T-171 depends on this ticket, and its assumptions about `--check` hold.
- [x] Commit messages and merge request presented and approved (step 9). `origin/main` was pushed first, and the branch carries no `tickets/` path.

## History

- 2026-12-30 — created (TO DO). source: chat: the user found the change from regular to unattended not obvious; comparing ways to ease it showed that no command says what is still missing
- 2026-12-30 — TO DO → READY: plan complete
- 2026-12-30 — plan amended inline: the applicability gate found nothing blocking; its 9 non-blocking findings corrected the sandbox and child handling, error splitting, `foreignLock`, tests, docs list and pre-push check
- 2026-12-30 — READY → IN DEVELOPMENT: picked up, branch feat/T-170-run-check
- 2026-12-30 — plan amended inline: the remote's skill is checked for the local agent, so it is also reported beside a broken remote configuration; the progress note goes to stderr, because it is none of the four kinds of line
- 2026-12-30 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-30 — IN REVIEW → REWORK: 4 blocking findings: F1 to F4
- 2026-12-31 — REWORK → IN REVIEW: findings fixed
- 2026-12-31 — IN REVIEW → REWORK: 4 blocking findings in the re-review: F8, F9, F10, F12
- 2026-12-31 — REWORK → IN REVIEW: findings fixed, round 2
- 2026-12-31 — IN REVIEW → REWORK: 2 blocking findings in the second re-review: F13, F14; round cap reached
- 2026-12-31 — REWORK → IN REVIEW: findings fixed, round 3
- 2026-12-31 — IN REVIEW → DONE: review clean after round 3; F16, F17 noted; not pushed, waiting for approval
- 2026-12-31 — published after approval: https://github.com/codcod/pickle/pull/132, waiting for the human merge
- 2026-12-31 — merged to main (PR #132, 5c64d54, https://github.com/codcod/pickle/commit/5c64d54)
- 2026-12-31 — released in v1.8.0 (8139085, https://github.com/codcod/pickle/releases/tag/v1.8.0): GitHub, Homebrew and apt all serve 1.8.0, and the macOS and Linux archives match `checksums.txt`
