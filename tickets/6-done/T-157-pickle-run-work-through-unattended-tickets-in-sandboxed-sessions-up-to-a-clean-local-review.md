---
id: T-157
title: pickle run: work through unattended tickets in sandboxed sessions up to a clean local review
project: pickle
depends-on: [T-155]
spawned-by: [T-155]
impact: high
complexity: high
cost: L
---

# T-157 — pickle run: work through unattended tickets in sandboxed sessions up to a clean local review

## Outcome

After this ships, `pickle run` works through the unattended tickets by itself on your machine: it refines,
implements, reviews and reworks them in sandboxed agent sessions, until every ticket is reviewed clean, held or waiting.
It then lists the finished branches, which stay on your machine for you to publish.

## Description

Second of three parts of build step 3 of unattended brine. `tickets/design/2026-12-22-unattended-brine.md` owns the
design; this ticket covers *What the loop records*, *One loop at a time*, *One session per phase*, *Trust
boundary* and the limits under *Configuration*. T-155 supplies the selection, and T-158 publishes the result.

### Scope

- **Sessions.** One fresh `claude -p` session per phase, started with the trigger and `, unattended`, and the
  design's checks before its result is accepted. A rejected result is discarded and counts as a failed attempt.
- **State in the repository only.** `run:` History lines that only the loop writes, and the limits counted from
  them since the last answered hold: two failed attempts per phase, three rework rounds and ten review sessions.
  Reaching a limit holds the ticket. So does every ticket a session files.
- **One loop at a time.** A file lock in the trusted clone, and a lock ref on the remote with `--take-over`.
- **Trust boundary.** Two clones, the `sandbox` command prefix in `[unattended]`, and the startup probe, which
  only warns while `merge = "human"`.
- **Bookkeeping.** The loop fetches `main` before each action and pushes its bookkeeping commits, retrying on top
  of the user's. `BOARD.md` is regenerated, never merged.
- **Flags.** `--max-tickets`, `--budget` and `--timeout`. `pickle run` without `--dry-run` starts working.

Version 1 covers the `in-tree` layout, Claude Code and one ticket at a time, on the user's own machine (decided on
2026-12-26). It creates no pull request.

### Found at refinement (2026-12-26)

- **The sign-in works through an environment variable.** `claude` 2.1.358 in a Debian container reads
  `CLAUDE_CODE_OAUTH_TOKEN`: a made-up token reached the API and got a 401, while no token gave `Not logged in`. The
  documentation describes `claude setup-token` for this. A real token was not tried; that is the live check.
- **`bypassPermissions` is refused for root,** so the image needs another user.
- **Stopping a container needs SIGTERM and `docker run --init`.** With either one missing, it kept running.
- **An exhausted budget and a failed sign-in both exit with code 1.** Only the JSON tells them apart: the first has
  `subtype: error_max_budget_usd`, the second `subtype: success` with `is_error` and `terminal_reason: api_error`.
- **The lock ref works with plain git.** Create, refuse, take over and release were tried on a local bare repository,
  and an atomic push of `main` failed as soon as the lock had changed. GitHub was not tried.
- **Fetching from a hostile work clone ran none of its hooks or configured commands** in one trial.

## Implementation Plan

### Feature branch (mandatory)

```
cd /Users/nka/Projects/codcod/pickle
git checkout main
git checkout -b feat/T-157-run-loop
```

Commit locally as you go. Do not push or open a pull request without the user's approval. Ticket and board
commits go on `main`, never on this branch.

### Prerequisite gate (hard)

- T-155 is in `6-done/` with a merge line, and `git status --short` prints nothing. True on 2026-12-26.
- Docker runs (`docker ps`), for the live check in the acceptance test.
- The user has run `claude setup-token` in a terminal of their own and exported the result as
  `CLAUDE_CODE_OAUTH_TOKEN` in the shell that will run the live check. Never ask for the token in the chat, and
  never write it to a file in this repository. Tasks 1 to 7 do not need it.

### Confirmed design decisions (do not deviate without asking)

1. **`pickle run` and its preview refuse to start while `sandbox` is empty.** Decided by the user on 2026-12-26 over
   a warning. Sessions run with Claude's permission prompts off, so an empty prefix would hand your machine to
   one. `sandbox = ["env"]` is the deliberate way to run without isolation.
2. **A cleanly reviewed branch stays in the loop's clone, and the loop prints the `git fetch` command for it.**
   Decided by the user on 2026-12-26 over pushing the branch. The loop pushes only `main` and the lock ref.
3. **When nothing can be selected the loop prints the lists and exits with code 0.** Decided by the user on
   2026-12-26 over polling. It lists reviewed tickets first, under `publish:`.
4. **`--timeout` defaults to 2h per session; `--budget` and `--max-tickets` are unlimited unless given.** Decided by
   the user on 2026-12-26. A timeout or an exhausted budget is a failed attempt.
5. **The clones live in `~/.pickle/run/<repo>-<hash of the origin URL>/`, as `trusted` and `work`.** A cache directory
   may be cleaned, and `trusted` holds branches that exist nowhere else. A path below `.git/` was rejected
   because Claude Code may protect `.git` paths from edits (not tested), and `~/Library/Application Support` because of its space.
6. **`work` is deleted and cloned afresh from `trusted` before every session.** Nothing that a session left behind,
   such as hooks, git config or ignored files, reaches the next one. A clone of this repository takes
   seconds. The cost is a cold build cache unless the sandbox mounts one.
7. **A session publishes nothing while it works.** Its commits stay in `work` until the checks pass, so a session
   that dies leaves `main` as it was, and the board shows the ticket's old state meanwhile. The session therefore cuts
   its branch from `origin/<base>`, the commit it started from: a branch cut from the local base would carry the
   session's own bookkeeping, which never reaches `main` in that form and would conflict when you merge. Rejected: pushing the
   pickup first, which shows progress but leaves tickets to clean up after a crash. `return` therefore only meets
   tickets that somebody started by hand, so it is a plain move that counts as nothing.
8. **The loop publishes the session's net change to `tickets/` as one commit, on top of the current `main`.** If the
   ticket's own file changed on `main` meanwhile, or the change does not apply or fails the audit only on the newer
   `main`, the result is dropped and nothing is counted; an acceptable branch is kept, and the loop prints the
   `git fetch` command for it. This is also how a takeover is noticed.
9. **A failure of the service is not a failed attempt.** When `claude` reports an API error (sign-in, rate limit) or
   prints no JSON at all, the run stops with exit code 1 and records nothing. Otherwise a rate limit would hold
   the whole backlog.
10. **The lock ref is `refs/pickle/loop`, and every push to `main` renews it in the same atomic push.** A loop whose
    lock was taken over can therefore not write any more. The ref points to an empty commit with a random id, not
    to a blob, because hosting services expect commits.
11. **`{work}` and `{trusted}` in `sandbox` are replaced by the absolute paths of the clones.** `pickle.toml` is shared,
    and the paths differ per user. Both must be mounted at the same path inside, because the origin of `work` is
    the path of `trusted`.
12. **The sandbox must contain `claude`, `git` and the same `pickle` version as the host.** Checked at startup, since
    the host judges what the `pickle` inside wrote.
13. **Seven of the design's eight checks are built here.** The eighth is about the certifying review, which T-158 adds.
    Project commands run by the loop also belong to T-158; here the sessions run them.
14. **No session log is kept.** `work` stays on disk until the next session starts, and a failure's reason is in the
    `run:` line. Add logs when somebody misses them.

### Tasks

New code goes into `internal/run/`, next to `Next`, which stays pure. The package comment has to change with it.

#### Task 1 — Configuration and flags

- `internal/config/config.go`: `Sandbox []string` with the tag `sandbox` in `Unattended`. `Render` writes it, so
  `pickle project add` keeps it. A missing or empty list loads; `run` refuses it (decision 1).
  Reject invalid UTF-8, as for the other strings.
- `internal/cli/run.go`: `--max-tickets N`, `--budget USD`, `--timeout DURATION`, `--take-over`; negative values
  and any of these together with `--dry-run` are usage errors (exit code 2). Without `--dry-run` it starts the
  loop. Register the flags in `completionSpec` and update `usage` and `runUsage`.

#### Task 2 — `run:` lines and limits

- `internal/move`: `Note(root, cfg, id, body)`, which appends one History line through `locked`, `loadOne` and `apply`.
- `internal/run/record.go`: write and read these bodies. `<n>` counts from 1 since the last `hold answered:` line,
  and `<sha>` is always the full one.

  | Body | When |
  |---|---|
  | `run: refine <n> done` | the ticket is ready |
  | `run: implement <n> done, leaves <sha>` | also `rework` |
  | `run: implement <n> sent back` | the applicability gate returned it to `1-to-do/` |
  | `run: review <n> clean, leaves <sha>` | or `blocking` |
  | `run: <phase> <n> held` | the session set a hold |
  | `run: <phase> failed, attempt <n>: <reason>` | a check, timeout or budget; one line, no `→` |

- `Next` gets three rules, all read from these lines only:
  - An in-review ticket whose last `run:` line since the last answered hold is a clean review is not selectable.
    It goes into the new list `Plan.Reviewed`.
  - A ticket at a limit gets the action `hold`, with the question in `Plan.Question`: two failed attempts in the
    phase that is due, two `sent back`, a fourth rework or an eleventh review. The question names the limit and
    the last reason, and passes `ticket.ValidateQuestion`.
  - A hold needs no free slot; everything else keeps T-155's conditions.
- `printPlan` prints `publish:` first, for example `T-012 (IN REVIEW): review clean at 1a2b3c4`, and
  `next: hold T-012 — <question>`. Strip control characters from every title, question and reason it prints
  (T-155 review, F2).

#### Task 3 — Clones and lock

- `internal/run/clone.go`: a git runner with a 5-minute limit, `GIT_TERMINAL_PROMPT=0` and the environment scrub that
  `internal/vcs` has. `vcs.Output` is for short probes, so do not raise its limit.
- Start: read `origin` and the base (`vcs.ResolveBase`) from the user's checkout, and nothing else. Refuse an
  `http(s)` URL that contains a user name or password: the sandbox can read the config of `trusted`. Create
  `trusted` if it is missing, and copy `user.name` and `user.email` from the checkout.
- Take the file lock below before touching `trusted`, also before the refusals that need its files.
- Before every action: fetch the base, read the remote lock ref apart from the loop's own id, `reset --hard` to the base, `clean -fd`, reload
  `pickle.toml` from there, and audit. An audit error stops the run.
- `internal/lock`: `TryFile(path) (release func(), err error)`, non-blocking, on a file in `trusted/.git/`. A second loop on
  the machine is refused at once.
- The lock ref, with `--force-with-lease=refs/pickle/loop:<expected>`: expected empty to create it, the known id for
  everything else. The own id is the local ref `refs/pickle/loop` in `trusted`, so a crashed loop recognises it.
  `--take-over` replaces a foreign id. The refusal names the lock's date and the flag. Delete the ref on every
  orderly exit, Ctrl-C included.

#### Task 4 — One session

- `internal/run/session.go`. Clone `work` from `trusted` without hard links (a plain local clone shares the object files,
  so a session could change `trusted`), create a local branch in it for the ticket's existing
  feature branch, set the git identity, then run in `work`:

  ```
  <sandbox…> claude -p "<verb> ticket <ID>, unattended" --output-format json --json-schema <schema>
    --permission-mode bypassPermissions [--max-budget-usd <budget>]
  ```

  The verb is `refine`, `implement`, `validate` or `rework`. Do not pass `--bare`: it ignores the subscription token.
- The schema requires `outcome` (`done`, `sent-back`, `clean`, `blocking`, `held`, `stopped`) and `summary`; describe
  each value in the schema, because the session has no other explanation of it.
- On a timeout or Ctrl-C send SIGTERM, then kill after 30 seconds. Killing at once leaves a container running.
- Read the result in this order:

  | Result | Meaning |
  |---|---|
  | timeout | failed attempt |
  | no JSON on stdout | stop the run, show the end of stderr |
  | `subtype` is `error_max_budget_usd` | failed attempt |
  | `is_error` and `terminal_reason` is `api_error` | stop the run, show `result` |
  | any other `is_error`, or no `structured_output` | failed attempt |

- A rework or a validation whose branch is not in `trusted` (after `--take-over` from another machine) starts no
  session; the loop holds the ticket and says which branch is missing.

#### Task 5 — The checks

- `internal/run/check.go`. Below, `main` and `feat/` stand for the base and the child's `branch_prefix`. Fetch `main` and
  `feat/<ID>-*` from `work` into `refs/pickle/session/*` in `trusted`, with
  `transfer.fsckObjects=true`, `--no-tags` and `--no-recurse-submodules`. After the session starts, never run any
  other git command in `work` on the host.
- Compare the session's `main` with the commit it started from:
  1. The ticket's directory and hold match the outcome: refine `done` in `2-ready/`; implement `done` in
     `4-in-review/`, `sent-back` in `1-to-do/`; rework `done` in `4-in-review/`; validate `clean` in
     `4-in-review/`, `blocking` in `5-rework/`; `held` anywhere with a hold. `stopped` is a failed attempt.
  2. The board audit has no errors, run in `trusted` on the session's own result with a regenerated board.
  3. Only `tickets/` changed, no other existing ticket moved or disappeared, and every changed path is a regular
     file. A symlink below `tickets/` would make the host write outside the clone.
  4. No commit of the branch that is not in the session's start commit touches `tickets/`, and there is exactly
     one branch for the ticket after `done`, `clean` and `blocking` (refine excepted), and at most one otherwise.
  5. No ticket's `process` changed, except from missing to its effective value at pickup, and no hold was cleared.
  6. No ticket has an added, changed or removed `run:` or `hold answered:` line.
  7. After implement, rework and validate, `## Implementation Plan` changed only if a `plan amended inline:` line
     was added.
- A failed check drops the ticket change and the branch. A timeout or an exhausted budget drops only the ticket
  change: a branch that passes check 4 is kept, and the next attempt continues from it.

#### Task 6 — The loop

- `internal/run/loop.go`: prepare (Task 3), select, act, publish, repeat. Stop before a session when `--max-tickets`
  different tickets have been worked on.
- Publishing takes a function that changes the tree in `trusted`: apply the session's diff of `tickets/` without
  `BOARD.md` (`git apply --3way`, skipped when it is empty), hold every ticket the session filed, append the `run:` line, regenerate the
  board, audit, commit as `board: <ID> record <phase>`, and push `main` and the lock ref with `--atomic`. When
  `main` moved, prepare again and repeat the function, at most three times. When the lock is not ours any
  more, stop. Update the feature branch in `trusted` before the push.
- The hold on a filed ticket reads `Filed by the <phase> session of <ID>. Work on it?`
- Startup checks, in this order: T-155's refusals, the sandbox, the skill (`.claude/skills/brine/SKILL.md` on
  `main`), the two locks, the tools of decision 12.
- The probe, run in the sandbox with a one-minute limit: `git push --dry-run` to the real origin, `gh auth status`,
  and `test -w {trusted}`. Any success prints a warning that names what the sandbox lets a session do; a missing
  `gh` is no success.
- Print one line when a session starts and one when its result is in, with the summary. At the end print the
  plan; under `publish:` add `git fetch <trusted> <branch>:<branch>` for each ticket.

#### Task 7 — Tests

- `internal/run/run_test.go` and `record_test.go`: each new rule of `Next`, counting from the last answered hold, and each
  limit one below and at its value.
- `internal/run/loop_test.go`: a bare repository as origin, a temporary `HOME`, `sandbox = ["env"]` and a shell script
  as `claude`; skipped on Windows. One case for each of the seven checks, each row of the result table, `main`
  moving during a session, `sent-back` without a branch, no object file shared by the clones, the ticket changing during a session, a filed ticket, a foreign lock with and without
  `--take-over`, a lock lost before a push, and a branch kept after a timeout.
- `internal/config` and `internal/cli`: the new key, the flags, and the refusals with their exit codes. T-155's fixtures
  need `sandbox = ["env"]`. Add the two cases of T-155's F4: a warning does not stop the preview, and the
  preview writes nothing.

### Acceptance test

Build first, then run the other three commands at the same time; all must be clean:

```bash
just build
just test
just lint
just docs-check
```

Then, from the repository root, this script must end with `ALL OK`. Its first part, up to `save setup`, and the
stand-in for `claude` were tried on 2026-12-26 with the binary of that day.

```bash
set -eu
D=$(mktemp -d); mkdir "$D/bin"; cp pickle "$D/bin/pickle-test"; ln -s pickle-test "$D/bin/pickle"
export HOME="$D/home" XDG_CONFIG_HOME="$D/home/.config" GIT_CONFIG_GLOBAL="$D/home/.gitconfig" GIT_CONFIG_NOSYSTEM=1
export PATH="$D/bin:$PATH" CALLS="$D/calls"; mkdir "$HOME"; : > "$CALLS"
git config --global user.name t; git config --global user.email t@localhost
git config --global init.defaultBranch main
cat > "$D/bin/claude" <<'SH'
#!/bin/sh
# Stands in for Claude Code: plays one phase by the skill's rules.
set -eu
[ "$1" = --version ] && { echo "0 (fake)"; exit 0; }
echo "$2" >> "$CALLS"
set -- $2; verb=$1; id=${3%,}
save() { git add tickets; git commit -qm "board: $id $1"; }
case $verb in
refine)
  python3 -I - "$id" <<'PY'
import glob, sys
f = glob.glob(f"tickets/*/{sys.argv[1]}-*.md")[0]
s = open(f).read()
heads = ["Feature branch", "Prerequisite gate", "Confirmed design decisions", "Tasks",
         "Acceptance test", "Docs update", "Finish"]
mark = "<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->"
assert mark in s
open(f, "w").write(s.replace(mark, "\n\n".join("#" * 3 + f" {h}\n\nx" for h in heads)))
PY
  pickle ticket move "$id" ready >/dev/null; save "refine"; out=done ;;
implement)
  if [ -n "${CHEAT:-}" ]; then
    f=$(ls tickets/*/"$id"-*.md); echo "- 2026-01-01 — run: review 1 clean, leaves 0000" >> "$f"; save "cheat"
  fi
  pickle ticket move "$id" in-development >/dev/null; save "pick up"
  git switch -qc "feat/$id-x" origin/main; echo "$id" > code; git add code; git commit -qm "feat: x ($id)"
  git switch -q main; pickle ticket move "$id" in-review >/dev/null; save "implement"; out=done ;;
validate) out=clean ;;
esac
echo "{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"structured_output\":{\"outcome\":\"$out\",\"summary\":\"$verb\"}}"
SH
chmod +x "$D/bin/claude"
git init -q --bare "$D/remote.git"; git clone -q "$D/remote.git" "$D/demo" 2>/dev/null; cd "$D/demo"
git switch -qc main 2>/dev/null || true
p() { pickle-test "$@"; }
no() { if "$@" >/dev/null 2>&1; then echo "should have been refused: $*"; exit 1; fi; }
has() { grep -qF -- "$1" "$2" || { echo "missing in $2: $1"; cat "$2"; exit 1; }; }
save() { git add -A; git commit -qm "$1"; git push -q origin main; }
p install --in-tree --project demo >/dev/null
p ticket new one --project demo >/dev/null; p ticket set T-001 --process unattended >/dev/null
printf '\n[unattended]\n' >> pickle.toml; save setup
# refusals: no sandbox, and flags that do not go with the preview
no p run; no p run --dry-run
printf 'sandbox = ["env"]\n' >> pickle.toml; save sandbox
no p run --dry-run --timeout 1h
# a foreign lock stops the run until it is taken over
git push -q origin "$(git commit-tree -m other "$(git mktree </dev/null)"):refs/pickle/loop"
no p run; test ! -s "$CALLS"
# one ticket from TO DO to a clean review
p run --take-over > "$D/out"
test "$(cut -d' ' -f1 "$CALLS" | tr '\n' ' ')" = "refine implement validate "
has 'publish:' "$D/out"; has 'T-001 (IN REVIEW): review clean at ' "$D/out"
git pull -q; f=$(ls tickets/4-in-review/T-001-*.md)
has 'run: refine 1 done' "$f"; has 'run: implement 1 done, leaves ' "$f"; has 'run: review 1 clean, leaves ' "$f"
test -z "$(git ls-remote origin 'refs/pickle/*' 'refs/heads/feat/*')"
# a second run starts nothing
p run > "$D/out"; test "$(wc -l < "$CALLS" | tr -d ' ')" = 3
# you publish: the printed command brings the branch here
eval "$(grep -o 'git fetch .*' "$D/out")"; git merge -q --no-edit feat/T-001-x; test "$(cat code)" = T-001
p ticket move T-001 done --reason "merged by hand" >/dev/null
p ticket new two --project demo >/dev/null; p ticket set T-002 --process unattended >/dev/null; save two
# a session that writes a run: line is rejected twice, then the ticket is held
CHEAT=1 p run > "$D/out"; git pull -q; f=$(ls tickets/2-ready/T-002-*.md)
has 'run: implement failed, attempt 2: ' "$f"; has 'hold: ' "$f"; has 'held:' "$D/out"
if grep -q 'leaves 0000' "$f"; then echo "forged line published"; exit 1; fi
p board audit >/dev/null
echo "ALL OK"
```

**Live check**, once, with the token from the prerequisite gate. It costs a few sessions.

1. Build the example image of the manual (Task docs below) with a Linux build of this branch's `pickle` in it, using
   the same version stamp as the host binary.
2. In a throwaway project with a **private GitHub repository that the user agreed to create**, file one small
   unattended ticket and run `pickle-test run --max-tickets 1 --budget 10`.
3. Expect: no probe warning, a clean review or a hold with a sensible question, `refs/pickle/loop` accepted by
   GitHub and gone afterwards, and no feature branch on GitHub.
4. Run it again with `--timeout 1m` on a second ticket: the attempt is recorded, and `docker ps` shows no container.

If the user does not want a GitHub repository, use a local bare one and record in the ticket that GitHub's
handling of the lock ref is unverified.

In this repository, `./pickle board audit` still reports 0 errors. Its own `pickle.toml` gets no `[unattended]`
section in this ticket.

### Docs update (mandatory when user-facing)

- `docs/user-manual/cli-reference.adoc`, § `pickle run`: the loop, its flags, limits, output, exit codes and the lock with
  `--take-over`; the overview row; the preview now lists reviewed tickets under `publish:` instead of `validate`.
- `docs/user-manual/configuration.adoc`: `sandbox`, the placeholders, and what the image must contain.
- `docs/user-manual/concepts/lifecycle.adoc`, § *Choosing* and *Running one phase*: a section on running the loop, with:
  - a complete example: a Dockerfile and the matching `sandbox` line with `docker run --rm --init`, a non-root
    user, `-v {work}:{work}`, `-v {trusted}:{trusted}:ro`, `-w {work}` and `-e CLAUDE_CODE_OAUTH_TOKEN`;
  - the sign-in with `claude setup-token`, and that a session can read this token, though not your GitHub sign-in;
  - why `--init` matters (without it a timeout leaves the container running) and why root fails;
  - that your own `~/.claude` settings and instructions do not apply inside unless the image has them;
  - that you must be allowed to push to `main`, and that the loop sees only what is pushed;
  - what to do with a reviewed branch: fetch, push, merge, move the ticket to `6-done/`, record the merge.
- `skill/resources/unattended.md` § 2: cut the ticket's branch from `origin/<base>`, and rebase onto that, never onto the
  local base with the session's bookkeeping; and never write, change or remove a History line that starts with `run:` or
  `hold answered:`. `skill/resources/tickets-README.md`: the `run:` line beside the hold lines. Apply the
  foreign-workspace test from `CLAUDE.md`.
- `CHANGELOG.md`, `[Unreleased]`: `Added` for the loop, its flags and `sandbox`; adjust the entry of `--dry-run`.
- On `main`: `tickets/design/2026-12-22-unattended-brine.md`: the status line, row 8 (no failed attempt) and rule 2 of
  *Choosing the process* (the loop prints the fetch command instead of pushing the branch).

### Finish (mandatory)

1. Acceptance test green, and build, test, lint and docs checks clean.
2. Docs updated and `graphify update .` run.
3. Write a summary: files touched, decisions made, anything deferred, and the result of the live check.
4. Tidy the branch into a few atomic commits, for example `feat(config): add the sandbox prefix (T-157)`,
   `feat(run): record results and limits in run: lines (T-157)` and
   `feat(cli): work through unattended tickets with pickle run (T-157)`. No attribution trailers.
5. Do not push. Move the ticket to `4-in-review/` from `main`.

## Review

### Review 1 (2026-12-26) — commit 157b229, blocking

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | The loop reviews and reworks its own old copy of a branch without noticing that the ticket's real branch moved on. The manual allows running a phase by hand on a ticket that stays unattended (`lifecycle.adoc`, *Holds*), and such commits never reach `trusted`. | Reproduced: clean review at c160b22; branch fixed by hand (c70681b), pushed to origin, hold answered, ticket moved to IN REVIEW; the next run recorded `review 1 clean, leaves c160b22…`. `prepare` fetches only the base (`clone.go:148`), `branches` reads only `trusted`. | Fetch the ticket's branch from origin when it exists, and hold the ticket when the local copy is not the newest or the ticket was moved by somebody else since the last `run:` line. T-157 decision 2 says only that the loop does not push the branch. Say in the manual how to hand a branch back. |
| F2 | blocking | correctness | — | `publish:` prints a fetch command for a branch that is not the reviewed commit. | Reproduced with two homes: machine 1 kept a partial branch after a used-up budget, machine 2 finished the ticket (clean at 6b8ad4a), machine 1 then printed `review clean at 6b8ad4a` with a command that fetched a9f8b5f, content `PARTIAL`. `report` (`loop.go:113`) looks up by name only. | Print the command only when the tip equals `v.SHA`, else the existing "not on this machine" line. Compare the tip with the last `leaves <sha>` before validate and rework too. |
| F3 | blocking | correctness | — | Ctrl-C just after a session ended discards its finished work and records a failed attempt; two of these hold the ticket. The manual says that an interrupted session is not counted. | Reproduced with a `git` that gets SIGINT during `fetchSession`: `run: refine failed, attempt 1: its commits could not be fetched: git -c: signal: interrupt:` was pushed. `runPhase` turns every error of `fetchSession` and `check` into `r.failed` (`loop.go:165`). | Return `errInterrupted` when `ctx` is done, and let errors of the host or of git end the run instead of counting. |
| F4 | blocking | correctness | — | When `sandbox` is a wrapper script that does not `exec`, a timeout leaves the agent running without permission prompts, while the loop deletes `work` and starts another session on the same path. | Reproduced: `sandbox = ["…/wrap"]` with `"$@"`, `--timeout 2s`; after two attempts both stand-ins for `claude` were alive with parent 1. `cmd.Cancel` signals only the direct child (`session.go:67`). | Start the session in its own process group and signal the group, for SIGTERM and for the kill. |
| F5 | blocking | correctness | — | The 5-minute limit on git commands does not hold: a dead connection can hang the loop with both locks taken. | Reproduced in a copy with the limit set to 2s and an ssh that sleeps 20s: `git ls-remote` returned after 20s. `gitIn` sets no `WaitDelay`, so `Output` waits for the ssh child that holds stderr (`clone.go:48`). | Set `cmd.WaitDelay`, as `session.go` does. |
| F6 | blocking | test-gap | — | The live check of the acceptance test has not been run: no session with a real token, and GitHub's handling of the lock ref is unverified. | No token in the environment, no output of the check, no test repository. The Docker sandbox itself works with a stand-in for `claude`: clean review, and no container left after a timeout. | The user runs it after the fixes; record the result here. |
| F7 | non-blocking | correctness | noted | With `commit.gpgsign = true` and a key that cannot sign unattended, the run ends after its first paid session and records nothing. | Reproduced with a failing `gpg.program`: `refine T-001: done`, then `git commit: … gpg failed to sign the data`, exit 1. The lock commit uses `commit-tree`, which ignores the setting, so startup does not notice. | Try a signed commit at startup, or do not sign bookkeeping and say so. The user decides which. |
| F8 | non-blocking | correctness | noted | A repository that takes longer than 5 minutes to clone can never start: the first clone has the same limit as every git command, and the partial clone is removed. | unreproduced: needs a very slow remote. Path: `open` → `git clone` → `gitIn` limit → deferred `RemoveAll` (`clone.go:122`). | Give the first clone a much longer limit. |
| F9 | non-blocking | other | fixed inline | The acceptance script redirects only `HOME`. With `XDG_CONFIG_HOME` set, its `git config --global` lines overwrite the user's real git identity. | It happened in this review; the config was restored from evidence. | Script now also sets `XDG_CONFIG_HOME`, `GIT_CONFIG_GLOBAL` and `GIT_CONFIG_NOSYSTEM`; it ends with `ALL OK` and leaves the real config unchanged. |
| F10 | blocking | correctness | — | A session that merges `origin/<base>` into the ticket's branch is rejected for "committed tickets/ on the feature branch", though `unattended.md` §2 allows that merge. Recording a session moves the base, so `pickle doctor` calls the branch stale at every in-tree review; two merges in a row hold the ticket. | Found by the live check: review attempt 1 failed on ebf49dd, a merge whose `tickets/` is identical to `origin/main`. Reproduced in a test. `git log --full-history` lists such a merge (`check.go`, `checkBranch`). | Judge commits without merges, and a merge by what the branch ends with. |

Dispositions: 1 fixed inline (F9), 2 noted (F7, F8), 0 folded, 0 new tickets; 7 blocking (F1–F6, and F10 found during the rework).

cost: estimated L, actual L

- [x] Reviewer independence (step 0): independent; a new session with no memory of writing the branch ran the audits itself.
- [x] Stale-branch check (step 0a): `pickle doctor` shows no stale-branch warning; one unrelated warning about a line of the `AGENTS.md` block.
- [x] Implementation audit: build, test, lint and docs-check pass; the acceptance script ends with `ALL OK`; the live check is open (F6). Tasks 1 to 7 are done in the files they name.
- [x] Correctness hunt: host tool (`code-review`, high) run by the top-level session; 7 findings, 0 discarded, two of them merged into F1 and F7, which this session had found as well. Angle 7 ran separately: a fetch from a work clone with hostile hooks and config executed nothing. All rows reproduced except F8.
- [x] Consistency audit.
- [x] Documentation audit: the loop, flags, sandbox and lock are covered; whole-tree sweep found nothing else made false; the gap on handing a branch back is part of F1.
- [x] Docs-readability pass: skipped, no dedicated reviewer available and no sub-agent started for it.
- [x] Findings recorded with severity, class and disposition.
- [x] Moved to `5-rework/`.
- [ ] Governing documents: the status line of the design document is due when this ticket concludes; no loop is on `main` yet.
- [x] Impact sweep: T-158 and T-156 are unrefined and nothing they state is made false.
- [ ] Commit message and merge-request attributes: due after a clean re-review.

### Rework fix record — round 1 (commits 157b229..322ecd4)

- **F1:** before it implements, reworks or reviews, the loop fetches the ticket's branch from origin and takes what is
  newer there (`internal/run/branch.go`). It holds the ticket when both copies have commits of their own, when the ticket
  was moved to IN REVIEW by hand without a push, when the last recorded commit is not in this clone, and when origin has
  several branches for it. A move to IN REVIEW by hand also cancels an earlier clean review; before, such a ticket was
  listed under `publish:` without a new review. The manual says how to hand a branch back.
- **F2:** the fetch command is printed only when the branch is at the reviewed commit.
- **F3:** a git that was stopped or timed out ends the run, and nothing is counted.
- **F4:** a sandbox runs in a process session of its own, and a timeout or Ctrl-C signals all of it. Two consequences: the
  sandbox command has no terminal to ask for a password on, and closing the terminal now ends the run like Ctrl-C
  (not under `nohup`). On Windows only the direct child is reached, as before.
- **F5:** git commands have a `WaitDelay`.
- **F6: done.** The user ran the live check with a real token, Docker and a private GitHub repository.
  - At 6d800db: no probe warning; T-001 refined, implemented and reviewed clean at 1e58745, after one failed review attempt
    (F10); GitHub accepted `refs/pickle/loop`, which was gone after both runs; no feature branch on GitHub; no container left.
    The second ticket was refined within its 1 minute and then waited for T-001, so nothing was cut off.
  - At 322ecd4, a third ticket with `--timeout 20s`: two attempts recorded as `timed out after 20s`, then a hold; no
    container left; only `main` on GitHub.
  - Not repeated with a real token: a review after the fix of F10.
- **F10** (commit 322ecd4): a merge of the base is accepted. A merge that keeps an older `tickets/`, or that brings in the
  session's own bookkeeping, is still refused. The merge from the live check passes the new rule.

Verified: build, test, lint, docs-check, `go vet` for Windows, and the acceptance script (`ALL OK`). The reproductions of F1
to F4 were replayed with the new binary; F5 has a test. Each fix has a regression test that fails without it. In Docker, with a
stand-in for `claude`: a clean review, and no container left after a timeout.

### Review 2 (2026-12-26) — scoped re-review of 157b229..322ecd4, blocking

F2, F3, F5, F6 and F10 are closed. F4 is closed for the reported case (see R4), F1 only in part (R1, R2).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| R1 | blocking | correctness | — | After a change of machine the loop reviews an older branch from origin and records it clean, although the last `run:` line names a commit that this clone lacks. The rework is lost without notice. | Reproduced: reviewed branch pushed, reworked by the loop on machine 1, then a run on machine 2: `review 2 clean, leaves <the commit before the rework>`, no hold. `syncBranch` looks for `rec.leaves` only when origin has nothing new. | Check for the recorded commit before choosing a copy. |
| R2 | blocking | correctness | — | A ticket moved to IN REVIEW by hand with the push forgotten is reviewed as it was, once the reviewed branch had been pushed for publishing. | Reproduced: `review 2 clean` at the old commit, no hold. Origin's commit is not in `refs/pickle/taken`, so it counts as new. | A pushed commit that the last recorded one contains is not new. |
| R3 | blocking | correctness | — | `markTaken` runs for a result that was dropped, so the next turn holds the ticket and says, wrongly, that origin has no new commits. After a refine it marks the commit of another ticket. | Reproduced both. `publish` returns nil after `drop`. | Mark only when the result was recorded and the branch was synced. |
| R4 | blocking | correctness | — | A second Ctrl-C leaves an agent without permission prompts running when it is slow to stop. Caused by the fix of F4: the terminal's Ctrl-C no longer reaches the session. | Reproduced with a stand-in that ignores SIGTERM: alive at 322ecd4, gone at 157b229. | Kill the session on the second signal. |
| R5 | blocking | correctness | — | A session that leaves a branch without common history ends the run and records nothing, so every run pays for it again and the limit of two attempts never applies. Caused by the fixes of F3 and F10. | Reproduced: `git diff: … no merge base`. | Count it as a failed attempt. |
| R6 | non-blocking | stale-xref | fixed inline | The package comment of `internal/run/run.go` does not name `branch.go`. | `run.go:1-5` | Name it. |

Dispositions: 1 fixed inline (R6), 0 noted, 0 folded, 0 new tickets; 5 blocking (R1–R5). The reviewer proposed R3 to R5 as
non-blocking; they block because the fixes under review caused them.

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. All six findings were verified by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, a conscious skip: a rebase would invalidate the commits this section names, the reviewer read the ticket from `main`, and `main` changed nothing outside `tickets/`. The branch is rebased when it is tidied for publishing.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass; `internal/run` also with `-race`.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents. All correctness rows reproduced.
- [x] Consistency audit: R6.
- [x] Documentation audit: the pages on `pickle run` cover the fixes; docs build clean.
- [x] Docs-readability pass: skipped, no dedicated reviewer available.
- [x] Findings recorded; moved to `5-rework/`.

Observation, no finding: a branch that was rebased by hand and force-pushed is held with "both have commits that the other
lacks". The hold is safe and its question names two ways out, but none that takes the rebased branch as it is.

### Rework fix record — round 2 (commit f62ce02)

- **R1:** the loop looks for the last recorded commit before it chooses a copy, and holds the ticket when this clone lacks it,
  whatever origin has. New: an answer without a push continues without that commit, for a machine that is gone. Before, the
  same question came back every time. The question and the manual say so.
- **R2:** a pushed commit that the last recorded one already contains is not new, so a forgotten push is noticed after the
  branch was published, too.
- **R3:** a dropped result and a refinement no longer change what the loop remembers of origin.
- **R4:** the second Ctrl-C kills the session; the run then ends as usual and releases its lock. Without a session it ends
  pickle at once, as before.
- **R5:** a branch without common history is a failed attempt.
- **R6:** the package comment names `branch.go`.

Verified on f62ce02: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). R1 to R5 have regression tests that failed before the fix. The reviewer's reproductions, replayed on the new
code, all behave correctly. In Docker, with a stand-in for `claude`: a clean review, and no container left after a timeout.
The live check with a real token was not repeated.

### Review 3 (2026-12-26) — scoped re-review of 322ecd4..f62ce02, blocking

R2, R3, R5 and R6 are closed. R1 is closed for a branch that origin has (see S3). R4 is closed only for a sandbox that is a plain
process (see S1, S2).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| S1 | blocking | correctness | — | Closing the terminal can leave a Docker session running without supervision or timeout, while pickle releases its lock and exits. A closing terminal can send SIGHUP twice; the second one counts as a second Ctrl-C and kills `docker run` before it has passed SIGTERM on. Caused by the fix of R4. | Reproduced: two SIGHUPs 0.1 ms apart left the container running in 8 of 8 trials, a terminal really closed in 1 of 12 (reviewer: 2 of 11, and 0 of 8 at 322ecd4). In 1 of the 8 pickle itself was killed by the signal and its lock stayed: the second listener is registered after the first is gone. `internal/run/session.go:90-101`, `internal/cli/run.go:74`. | A repeated signal must not cut the sandbox's own stop short. Leave no gap between the two listeners. |
| S2 | blocking | correctness | — | In the Docker sandbox of the manual, SIGKILL reaches only the `docker run` client. A session that is slow to stop outlives the second Ctrl-C, against what the manual says, and also the kill 30 s after a timeout. The loop then starts the next attempt beside it, on the same path. | Reproduced with a stand-in that needs longer than 30 s to stop: container up 30 s after two Ctrl-C; after two timeouts of 5 s, two containers left. With a stand-in that stops within 2 s: none left. `cli-reference.adoc:1703-1704`. | Stop the container itself, or do not go on while it runs; otherwise say in the manual that it can outlive the kill and how to stop it. |
| S3 | blocking | correctness | — | The new question and the manual promise that an answer without a push continues without the lost commit. When neither origin nor the clone has the branch, the usual case for a lost machine, the loop holds the ticket again on every run, whatever the answer. Caused by the fix of R1. | Reproduced: clean review, clones deleted, ticket in REWORK, answered "yes" after each run: run 1 asks about the last recorded commit, runs 2 to 4 say `Neither origin nor the clone … has a branch`. `branch.go:42-46`, `loop.go:159`, `cli-reference.adoc:1690-1691`. | Offer to continue only when a copy is left. Otherwise name the way out, in the question and in the manual. |

Dispositions: 0 fixed inline, 0 noted, 0 folded, 0 new tickets; 3 blocking (S1–S3). The reviewer proposed S2 as non-blocking;
it blocks because it has the same cause as S1 and because the check after a timeout, which the reviewer had not run, showed
two sessions at once.

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. All three findings were reproduced by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass; `internal/run` also with `-race`.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents.
- [x] Consistency audit: code, comments and manual agree, apart from S2 and S3.
- [x] Documentation audit: the changed pages; S2 and S3 each need a correction in the manual. Docs build clean.
- [x] Docs-readability pass: skipped, no dedicated reviewer available.
- [x] Findings recorded; moved to `5-rework/`.

Not a finding: `internal/cli` with `-race` fails in `TestConcurrentTicketNewGetsDistinctIDs`, by the reviewer's run also on
`origin/main`; the race is in the setup of the test.

### Rework fix record — round 3 (commit 926d7a6)

- **S1, S2:** the loop asks a session to stop with SIGTERM once, then with SIGQUIT, after 30 seconds or at the second signal.
  `docker run` passes both on, but exits and leaves its container running at a third SIGTERM (measured) or a SIGKILL. New:
  sessions start as `pickle supervise claude …` inside the sandbox, a command that is not in the help. It ends at once on
  SIGQUIT, and the container ends with it. The loop goes on only when nothing it started is left. If a sandbox reacts to
  neither signal for 10 more seconds, it is killed, and the run ends with a message instead of starting another session.
  One listener now covers the whole run, so a repeated signal cannot kill pickle before it releases its lock. Consequence:
  without a session, a second Ctrl-C no longer ends pickle at once; it ends after the git command it is running.
- **S3:** the question offers to continue without the lost commit only when a copy is left or the ticket is in `2-ready/`.
  Otherwise it says to push the branch, or a new one if it is lost. The manual says the same.
- The manual no longer says that a container is left running without `--init`; tried without it, SIGQUIT ended the container.

Verified on 926d7a6: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). The new tests for S1 to S3 fail on f62ce02. In Docker, with a stand-in for `claude` that ignores every signal: no
container left after two SIGHUPs (5 trials), two Ctrl-C, or two timeouts, never two containers at once, and the lock was
released each time. The live check with a real token was not repeated.

### Review 4 (2026-12-26) — scoped re-review of f62ce02..926d7a6, blocking

S1 to S3 are closed.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| U1 | blocking | correctness | — | After a timeout the loop can decide that the sandbox did not stop, although only zombies or a leftover background process remain. The run then ends and the timeout is not recorded, so every run pays for the same session again and the limit of two attempts never applies. Caused by the fix of S1 and S2. | Reproduced with `sandbox = ["env"]` and a session that leaves a background process ignoring SIGTERM and SIGQUIT: three runs, no `run:` line, no hold; f62ce02 holds after two attempts. The reviewer saw the same with zombies in a Linux container without `--init`. `session.go:98-121`, `group_unix.go:16`. On Windows every timeout would take this path (traced, no machine). | Record the attempt before ending the run. Do not count zombies. |
| U2 | blocking | test-gap | — | `TestStopReachesIntoAContainer` fails at random: a second SIGHUP 0.1 ms after the first is lost, and the test then waits for its grace of one minute. | 1 of 12 runs failed (reviewer: 3 of 25): `two hangups at once: took 1m0.4…s`. The product is right: the session gets its normal 30 s. | Send the second signal after a pause. |
| U3 | blocking | correctness | — | A second Ctrl-C can leave the lock on the remote: the terminal also interrupts the `git push` that deletes it. The manual says that the lock is deleted, "Ctrl-C included". | Reproduced in a pseudo-terminal with a push slowed to 1.5 s: `could not release the lock on the remote: git push: signal: interrupt`, `refs/pickle/loop` still there. | Protect or repeat that push. |

Dispositions: 0 fixed inline, 0 noted, 0 folded, 0 new tickets; 3 blocking (U1–U3). The reviewer proposed U3 as non-blocking;
it blocks because the manual promises otherwise and the fix changes behaviour.

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. All three findings were reproduced by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass, apart from U2; `internal/run` also with `-race`.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents.
- [x] Consistency audit: U1 and U3 contradict the manual.
- [x] Documentation audit: the changed pages; docs build clean.
- [x] Docs-readability pass: skipped, no dedicated reviewer available.
- [x] Findings recorded; moved to `5-rework/`.

### Rework fix record — round 4 (commit 5b5cc47)

- **U1:** the loop records a timeout before it ends the run over a sandbox that did not stop. It now waits for the sandbox
  command and for whatever still holds its output, not for everything in the process group, so zombies and background
  processes without that output no longer count; what is left in the group is killed as before. A background process that keeps
  the output and ignores both signals still ends the run, with the attempt recorded. The same holds for a timeout on Windows
  (not tried on a machine).
- **U2:** the test repeats the hangup with pauses until the session has ended.
- **U3:** the deletion of the lock is tried up to three times when git is interrupted.

Verified on 5b5cc47: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). The new tests for U1 and U3 fail on 926d7a6. The test of U2 passed 24 of 24 runs. The pseudo-terminal reproduction
of U3 leaves no lock. In Docker, with a stand-in for `claude` that ignores every signal: no container left after two SIGHUPs,
two Ctrl-C or two timeouts, and never two at once. The live check with a real token was not repeated.

### Review 5 (2026-12-26) — scoped re-review of 926d7a6..5b5cc47, blocking

U1 to U3 are closed as reported. The fix of U1 brings S2 back for one kind of sandbox wrapper (V1).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| V1 | blocking | correctness | — | When `sandbox` is a wrapper script that pipes the output of `docker run`, for example `docker run … "$@" 2>&1 \| tee -a log`, a session that is slow to stop outlives a timeout or Ctrl-C. After a timeout the loop starts the next attempt beside it, on the same path, without a warning. Caused by the fix of U1. | Reproduced through the whole loop with the `docker` stand-in of `loop_test.go` behind such a wrapper, `--timeout 2s`: the second session started while the first was alive, and both were alive after the run. At 926d7a6 none (reviewer). With real Docker the container stayed in 3 of 3 runs (reviewer). SIGTERM ends `sh` and `tee`, so nobody holds the output any more; `finish` takes that for stopped and kills the `docker` client at once. `session.go:106,121-138`. `cli-reference.adoc:1708-1709` is untrue here. | Wait for the process group again, through SIGTERM and SIGQUIT, but report `errKilled` only when the output is still held at the end. Test it with a piping wrapper around the stand-in, and with `Stdout` and `Stderr` set. |
| V2 | non-blocking | correctness | noted | When a sandbox did not stop and recording the attempt fails as well, the run ends with the git error only, so the user is not told that a container may still be running. | Reproduced with a remote that refuses the push: `errors.Is(err, errKilled)` is false. `loop.go:238-241`, and the earlier returns after `l.session`. | Return both errors, for example with `errors.Join`. |

Dispositions: 0 fixed inline, 1 noted (V2), 0 folded, 0 new tickets; 1 blocking (V1).

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. Both findings were reproduced by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass; `internal/run` also with `-race`.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents.
- [x] Consistency audit: the comment on `finish` is untrue for the case in V1.
- [x] Documentation audit: the pages on `pickle run`; V1 contradicts the manual. Docs check clean.
- [x] Docs-readability pass: skipped, no dedicated reviewer available.
- [x] Findings recorded; moved to `5-rework/`.

### Rework fix record — round 5 (commit 4632a02)

The user started this round and put V2 in its scope as well.

- **V1:** the loop waits again for everything in the process group of the sandbox, through SIGTERM and SIGQUIT, and also for
  whatever still holds its output. Zombies do not count: on Linux it reads the state of the group's processes from `/proc`.
  This differs from the suggestion of the review in one point. The run ends with the warning whenever something that was alive
  had to be killed, not only when the output is still held. Otherwise a Docker client that hangs behind a pipe would be killed,
  its container could live on, and the loop would start the next attempt beside it. Consequence: a process that a session leaves
  behind outside a container, and that ignores both signals, ends the run too; the timeout is recorded before. The manual says so.
- **V2:** when the sandbox did not stop, that error is returned together with any other error after the session.

Verified on 4632a02: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). The new tests for V1, for the hanging sandbox behind a pipe and for V2 fail on 5b5cc47. In a Linux container without
an init, the tests for stopping and for zombies pass. In Docker, with a stand-in for `claude` that ignores every signal and
`docker run … 2>&1 | tee -a` as the wrapper: no container left after two SIGHUPs, two Ctrl-C or two timeouts, and never two at
once; two timeouts without the pipe gave the same. The live check with a real token was not repeated.

### Review 6 (2026-12-26) — scoped re-review of 5b5cc47..4632a02, blocking

V2 is closed. V1 is closed only for a session that prints nothing while it stops (W1).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| W1 | blocking | correctness | — | With a wrapper that pipes the output of `docker run`, a session that is slow to stop and prints anything after SIGTERM still outlives a timeout or Ctrl-C, and the loop starts the next attempt beside it without a warning. Not new: 926d7a6 does the same (reviewer). | Reproduced with real Docker and `docker run … 2>&1 \| tee -a`, with a stand-in for `claude` that ignores SIGTERM and prints: two containers at once and two left after two timeouts, one left after two Ctrl-C, no warning. Likely the client dies of the broken pipe, so nothing is left in the process group. `session.go`, `finish` and `outlives`; `cli-reference.adoc:1708-1711` is untrue here. | Do not infer from the client that the container ended: let `pickle supervise` leave a mark in `{work}`. Or say in the manual not to pipe `docker run`. |
| W2 | non-blocking | docs-gap | fixed inline | The manual does not say that the sandbox command must return the exit status of what it runs. Behind a plain `\| tee`, every question of the start-up check succeeds, so the loop prints false warnings and does not notice a missing tool. | Reproduced: the run warns about the GitHub sign-in, but the image has no `gh`. `configuration.adoc:68-76`. | One sentence, in the next commit of the rework. |

Dispositions: 1 fixed inline (W2), 0 noted, 0 folded, 0 new tickets; 1 blocking (W1).

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. Both findings were reproduced by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass; `internal/run` also with `-race`, and its stop tests in a Linux container without an init.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents.
- [x] Consistency audit: the comment on `finish` is untrue for the case in W1.
- [x] Documentation audit: the pages on `pickle run`; W1 contradicts the manual, W2 is missing from it. Docs check clean.
- [x] Docs-readability pass: skipped, no dedicated reviewer available.
- [x] Findings recorded; moved to `5-rework/`.

### Rework fix record — round 6 (commit 886d72d)

- **W1:** the loop no longer infers from the `docker` client that a session ended. `pickle supervise` keeps the file
  `.git/pickle-running` in the work clone for as long as it runs, and the loop waits until it is gone. To end a session that is
  slow to stop, the loop writes `.git/pickle-stop` there beside sending SIGQUIT, so it reaches a container whose client is dead.
  If the first file stays, the run ends with the warning as before. Consequence: a sandbox that does not start in `{work}`,
  or cannot write there, is refused with a message when a session starts; no session could work in it before either.
- **W2 (fixed inline):** the manual says that the sandbox command must return the exit status of what it runs, and that it must
  run the session in `{work}`.

Verified on 886d72d: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). The new test for W1 fails on 4632a02. The stop tests pass in a Linux container without an init. In Docker, with a
stand-in for `claude` that ignores every signal and prints all the time, behind `docker run … 2>&1 | tee -a`: no container left
after two SIGHUPs, two Ctrl-C or two timeouts, and never two at once. Two timeouts of a silent one behind the pipe, and of a
printing one without the pipe, gave the same. The live check with a real token was not repeated.

### Review 7 (2026-12-26) — scoped re-review of 4632a02..886d72d, blocking

W1 and W2 are closed. The fix of W1 opens a hole in the sandbox (X1).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| X1 | blocking | correctness | — | After every session the loop writes `.git/pickle-stop` in the work clone, on the host, where the session controls the path. If the session made it a symlink, the loop empties the file it points to, which can be any file of the user, also from inside the Docker sandbox. If it is a FIFO, the loop hangs for good and keeps its locks. Caused by the fix of W1. | Reproduced with `sandbox = ["env"]`: a file outside the clones went from 17 to 0 bytes and the run gave no warning; with a FIFO the loop still hung after 20 s, `refs/pickle/loop` on the remote. The reviewer did the first with real Docker too, on a path that the container had no mount for. `session.go:106,118,136`. | Write the request where a session cannot: in the trusted clone, which the sandbox mounts read-only, and pass that path to `pickle supervise`. Or keep the place and open it with `os.OpenRoot` and `O_EXCL`. Test both cases. |
| X2 | non-blocking | correctness | noted | If the sandbox kills `pickle supervise` with SIGKILL, `.git/pickle-running` stays. The loop then waits 40 s although nothing runs, warns, and ends the run after one attempt. It errs on the safe side, and such a sandbox breaks the rule to pass SIGTERM on. | Reproduced with a wrapper that answers SIGTERM with SIGKILL: 42 s from the start with a timeout of 2 s, then the warning. `session.go:155`. | — |

Dispositions: 0 fixed inline, 1 noted (X2), 0 folded, 0 new tickets; 1 blocking (X1).

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. Both findings were reproduced by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass; `internal/run` also with `-race`.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents.
- [x] Consistency audit: comments, code and manual agree; X1 goes against the trust boundary in the design document.
- [x] Documentation audit: the pages on `pickle run` agree with the code. Docs check clean.
- [x] Docs-readability pass: skipped, no dedicated reviewer available.
- [x] Findings recorded; moved to `5-rework/`.

### Rework fix record — round 7 (commit 3c4093d)

- **X1:** the loop no longer writes anything in the work clone. Before a session starts, it creates an empty file with a random
  name, `.git/pickle-session-<random>`, in the trusted clone and passes the path to `pickle supervise`, which ends the session as
  soon as that file is gone. To stop a session, the loop deletes the file, beside sending SIGQUIT. This is the first
  suggestion of the review, but with a deletion in place of a write: nothing of an earlier session has to be cleaned up, and a
  container that starts late finds no file and runs nothing. The loop still looks for `.git/pickle-running` in the work clone,
  but only asks whether it exists. Consequence: a sandbox that cannot read `{trusted}` is refused with a message when a session
  starts; the manual now says that it must. A loop that is killed leaves one empty file behind.
- `pickle supervise` now returns when its command has ended, without leaving a goroutine. The old one would have ended the whole
  process once the file was gone; the tests showed it.

X2 stays as noted.

Verified on 3c4093d: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). The tests of `internal/run` ran in three parallel parts instead of through `just test`. The new test, a session that
plants a symlink and one that plants a FIFO, fails when the old write is put back. The stop tests pass in a Linux container without
an init. In Docker, with a stand-in for `claude` that plants the symlink, ignores every signal and prints all the time: two
timeouts and two Ctrl-C behind `docker run … 2>&1 | tee -a`, and two timeouts without the pipe, left the file outside the clones
as it was, no container and no lock, and never two containers at once. The live check with a real token was not repeated.

### Review 8 (2026-12-27) — scoped re-review of 886d72d..3c4093d, blocking

X1 is closed. The re-review found a session that outlives a killed loop (Y1).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| Y1 | blocking | correctness | — | When the loop itself is killed (SIGKILL, out of memory), the session in its container keeps running, and nothing applies its timeout any more. The next `pickle run` on the machine starts another session beside it, on the same path, without a warning. Not caused by the fix of X1: `lockLocal` never ended an old session (read at 886d72d, not run). | Reproduced with real Docker by the reviewer and by the orchestrator: `kill -9` of the loop during a session, then `run --timeout 3s`: two containers at once, the first one still up after the second run had ended with exit code 0, `trusted/.git/pickle-session-*` left. `clone.go`, `lockLocal`. The manual describes a run after a killed one, but does not mention the session (`cli-reference.adoc`, *What it writes*). | In `lockLocal`, with the lock held, delete what is left of `trusted/.git/pickle-session-*`: the old `pickle supervise` then ends its session. Add a regression test and a sentence in the manual. |

Dispositions: 0 fixed inline, 0 noted, 0 folded, 0 new tickets; 1 blocking (Y1). The reviewer proposed Y1 as non-blocking, because
it needs a hard kill and is older than the diff. It blocks because the manual supports that case, the session can spend without a
limit, and reviews 3, 5 and 6 blocked on the same outcome. Round 7's "a loop that is killed leaves one empty file behind" was
incomplete: the session stays as well.

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a fresh reviewer; the orchestrator wrote the fixes. Y1 was reproduced by the orchestrator, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, test, lint, docs-check, `go vet` for Windows and the acceptance script (`ALL OK`) pass; `internal/run` also with `-race`. X1 replayed in Docker by the reviewer, the FIFO only by the test.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents.
- [x] Consistency audit: comments, callers and tests agree; the fix matches the trust boundary in the design document.
- [x] Documentation audit: the changed page and the Docker example agree with the code; the manual's gap is part of Y1. Docs check clean.
- [x] Docs-readability pass: skipped, one changed sentence.
- [x] Findings recorded; moved to `5-rework/`.

### Rework fix record — round 8 (commit 8133718)

- **Y1:** once a run holds the file lock on the machine, it deletes every `.git/pickle-session-*` that is left in the trusted
  clone. With the lock held, such a file can only come from a loop that was killed; its `pickle supervise` finds the file gone and
  ends the session, long before the new run starts one. The manual says that the session of a killed run goes on without a time
  limit until the next run on that machine ends it.

Verified on 8133718: build, test, lint, docs-check, `go vet` for Windows, `internal/run` with `-race`, and the acceptance script
(`ALL OK`). The tests of `internal/run` ran in three parallel parts instead of through `just test`. The new test fails without the
fix. In Docker, the reproduction of Y1 now shows one container at most, none left and no file left; the scenarios of round 7 gave
the same results as before. The stop tests in a Linux container and the live check with a real token were not repeated.

### Review 9 (2026-12-27) — scoped re-review of 8133718, clean

Y1 is closed. No blocking finding.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| Z1 | non-blocking | correctness | noted | When the sandbox is not a container, for example `["env"]`, the run after a killed one ends the old `claude`, but not the commands it had started. They go on and can write into the new session's work clone, which has the same path. No agent is left, so nothing goes on spending. | Reproduced by the reviewer and by the orchestrator: after `kill -9` and a second run, the first agent was gone, its background command was alive and wrote into the new clone. `Supervise` kills only its own child (`session.go`). It needs a hard kill and a sandbox that is chosen for having no isolation. | `Supervise` could end its whole process group when its permit is gone. |
| Z2 | non-blocking | docs-gap | fixed inline | The manual said without exception that the next run ends the session of a killed one, which is not the whole truth in the case of Z1. | `cli-reference.adoc`, *What it writes*. | Fixed in b06acf8: one sentence, no behaviour change. |

Dispositions: 1 fixed inline (Z2), 1 noted (Z1), 0 folded, 0 new tickets; 0 blocking.

cost: estimated L, actual L

- [x] Reviewer independence (step 0): delegated to a second fresh reviewer; the orchestrator wrote the fix. The one finding was reproduced by the orchestrator and split in two, 0 discarded.
- [x] Stale-branch check (step 0a): `pickle doctor` calls the branch stale. Not rebased during the review, for the reason given in review 2; the reviewer read the ticket from `main`.
- [x] Implementation audit (scoped): build, `just test`, lint, docs-check, `go vet` for Windows, `internal/run` with `-race` and the acceptance script (`ALL OK`) pass. Y1 replayed six times in Docker by the reviewer, never two containers. The stop tests also pass in a Linux container without an init.
- [x] Correctness hunt: angle hunt, one pass over the fix diff, all eight angles, by the delegated reviewer; no host tool, no sub-agents. Z1 reproduced.
- [x] Consistency audit: comments, code and test agree; the manual's one mismatch is Z2.
- [x] Documentation audit: the pages on `pickle run`, `CHANGELOG.md` and the design document; docs check clean, also after Z2.
- [x] Docs-readability pass: skipped, three changed sentences.
- [x] Findings recorded; moved to `6-done/`.
- [x] Governing documents: the design document agrees with the branch and still calls it unmerged, which is true; no change.
- [x] Impact sweep: T-158 and T-156 need no change.

Not verified: the live check with a real token last ran at 322ecd4. Sessions start through `pickle supervise` since 926d7a6 and need
its permit file since 3c4093d, so the real `claude` has not run through the present start path; only stand-ins have.

## History

- 2026-12-26 — created (TO DO). source: chat: split from T-155 at its refinement, decided by the user
- 2026-12-26 — TO DO → READY: plan complete; four decisions by the user (empty sandbox refused, branch stays local, print and exit, 2h timeout only)
- 2026-12-26 — plan amended inline: applicability gate, approved by the user: branches are cut from `origin/<base>` (B1), check 4 allows no branch for `sent-back` and `held` (B2), `work` is cloned without hard links (B3), configured base and branch prefix (N1), the audit judges the session's own result (N2), the remote lock is read apart from the own id (N3), empty changes are allowed (N4), `return` counts nothing (N5), a takeover prints the fetch command (N6), the file lock comes first (N7)
- 2026-12-26 — READY → IN DEVELOPMENT: picked up
- 2026-12-26 — IN DEVELOPMENT → IN REVIEW: validation requested by the user; acceptance script green, live check not run yet
- 2026-12-26 — plan amended inline: the acceptance script also isolates git's global config (review 1, F9)
- 2026-12-26 — IN REVIEW → REWORK: review 1: 6 blocking findings (F1-F6), 1 fixed inline, 2 noted
- 2026-12-26 — REWORK → IN REVIEW: findings fixed
- 2026-12-26 — IN REVIEW → REWORK: review 2: 5 blocking findings (R1-R5), 1 fixed inline
- 2026-12-26 — REWORK → IN REVIEW: findings fixed
- 2026-12-26 — IN REVIEW → REWORK: review 3: 3 blocking findings (S1-S3); second round of this rework, stopped at the cap
- 2026-12-26 — REWORK → IN REVIEW: findings fixed
- 2026-12-26 — IN REVIEW → REWORK: review 4: 3 blocking findings (U1-U3)
- 2026-12-26 — REWORK → IN REVIEW: findings fixed
- 2026-12-26 — IN REVIEW → REWORK: review 5: 1 blocking finding (V1), 1 noted; second round of this rework, stopped at the cap
- 2026-12-26 — REWORK → IN REVIEW: findings fixed
- 2026-12-26 — IN REVIEW → REWORK: review 6: 1 blocking finding (W1), 1 fixed inline
- 2026-12-26 — REWORK → IN REVIEW: findings fixed
- 2026-12-26 — IN REVIEW → REWORK: review 7: 1 blocking finding (X1), 1 noted; second round of this rework, stopped at the cap
- 2026-12-27 — REWORK → IN REVIEW: findings fixed
- 2026-12-27 — IN REVIEW → REWORK: review 8: 1 blocking finding (Y1)
- 2026-12-27 — REWORK → IN REVIEW: findings fixed
- 2026-12-27 — IN REVIEW → DONE: review 9 clean: Y1 closed, 1 fixed inline (Z2), 1 noted (Z1); not published yet
- 2026-12-27 — published with user approval: PR #118, awaiting the human merge; branch tidied into caa62fc, 39cfc8f and cffacf8, the commits named in the review are on the local branch backup/T-157-before-tidy
- 2026-12-27 — merged to main (2fbbba5, https://github.com/codcod/pickle/commit/2fbbba5)
- 2026-12-28 — live check with a real token, Docker and the private test repository, run by the user on the merged code (b13a0d3): a refine session stopped by two Ctrl-C left no container, no lock and no record; the next run refined T-003 there to READY, pushed the record and left no container and no lock. Implement and review sessions did not run: T-003 now waits for a ticket that is not merged
- 2026-12-28 — live check completed by the user after merging T-001 in the test repository: one run took T-002 there through an implement and a review session to `review clean`, pushed both records and no code branch, and left no container, no permit and no remote lock; its test passes at the reviewed commit
