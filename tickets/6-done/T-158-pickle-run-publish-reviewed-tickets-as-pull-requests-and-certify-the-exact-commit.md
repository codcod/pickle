---
id: T-158
title: pickle run: publish reviewed tickets as pull requests and certify the exact commit
project: pickle
depends-on: [T-157]
spawned-by: [T-155]
impact: high
complexity: high
cost: L
---

# T-158 — pickle run: publish reviewed tickets as pull requests and certify the exact commit

## Outcome

After this ships, `pickle run` leaves each finished unattended ticket as an open pull request whose exact commit
passed the project's commands, a second review and CI. You merge the pull requests, push the branches that change
`.github/`, and answer the held tickets.

## Description

Last of three parts of build step 3 of unattended brine. `tickets/design/2026-12-22-unattended-brine.md` owns the
design; this ticket covers rows 1, 2, 4 and 5 of *The loop* and the section *The certificate*, with
`merge = "human"` as the only accepted value. Row 3, merging, is T-156.

### Scope

- **The certificate**, for one commit that contains everything on `main`: the child's commands in a fresh checkout and
  sandbox, a clean certifying review, and every CI check, with one re-run of a failed one.
- **Pull requests.** The loop pushes the branch from the trusted clone and opens the pull request through `gh`, after
  the certifying review.
- **`main` gaining code** is merged into the branch by the loop. A conflict sends the ticket to `5-rework/`.
- **After you merge**, the loop runs the commands on `main`, records the merge and moves the ticket to `6-done/`. A
  failure holds the ticket and stops the run.
- **A pull request closed without a merge** holds the ticket.
- **T-156's trial** counts pull requests merged at the certified commit, so the `run:` lines carry that commit.

Today the loop stops at a clean review and prints a `git fetch` command (T-157). That ending is replaced.

### Found at refinement (2026-12-28)

- **The ruleset's `require_extra_approval_for_unattributed_changes` has no effect here.** GitHub documents it for pull
  requests that Copilot opens without a person, and only when at least one approval is required
  ([rules](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets)).
  This repository requires none, and the loop acts as you. That it ignores your own pushes is inferred from that text.
- **`gh -R` accepts the origin URL** in its `https`, `git@` and `ssh://` forms, also outside a checkout, and `GH_REPO`
  fills `{owner}/{repo}` in `gh api`. A local path is refused.
- **Required checks have two sources.** `rules/branches/main` lists this repository's three. `branches/main` reports
  classic branch protection, which is off here. On a private repository of a free plan the first answers 403.
- **Check suites of apps that never report stay `queued`** with `latest_check_runs_count: 0`; this repository has two.
- **`git merge-tree --write-tree` merges without a checkout** and exits with 1 on a conflict, with the file names.
  A branch merged that way has no `tickets/` change of its own.
- **A changed workflow can run with the repository's secrets as soon as its branch is pushed.** The sandbox does not
  cover that, and the `protected` paths of T-156 guard only the merge.

## Implementation Plan

### Feature branch (mandatory)

```
cd /Users/nka/Projects/codcod/pickle
git checkout main
git checkout -b feat/T-158-run-pull-requests
```

Commit locally as you go. Do not push or open a pull request without the user's approval. Ticket and board
commits go on `main`, never on this branch.

### Prerequisite gate (hard)

- T-157 is in `6-done/` with a merge line, and `git status --short` prints nothing. True on 2026-12-28.
- For the live check only: Docker runs, `gh auth status` succeeds on the host, `CLAUDE_CODE_OAUTH_TOKEN` is exported in
  the user's own shell (never ask for it in the chat), and the user agrees to pull requests and a workflow file in the
  private repository `codcod/pickle-live-check`.

### Confirmed design decisions (do not deviate without asking)

1. **The pull request is opened after the certifying review.** Decided by the user on 2026-12-28 over the design's
   order (pull request, CI, review) and over a draft. The order is: merge `main` in, commands, certifying review, push,
   pull request, CI. An open pull request with green checks is then ready to merge. The cost: a failure that only CI
   finds repeats the certifying review.
2. **The loop does not push a branch that changes `.github/`; you do.** Decided by the user on 2026-12-28 over a hold and
   over pushing it. It pushes when the commit's `.github/` is the same as the base's, or the same as that of the branch on origin.
   Otherwise it lists the ticket under `push:` with the commands. This does not cover a script elsewhere in the tree
   that an existing workflow runs with a secret; the manual says so.
3. **`pickle run` refuses to start when `gh` cannot open the origin.** Decided by the user on 2026-12-28 over keeping
   T-157's ending as a second mode. `--dry-run` does not ask GitHub.
4. **A failing command counts against the ticket only when it passes on `main`.** If it fails there too, in the same
   sandbox, the run stops and records nothing. Otherwise a missing tool or a broken `main` would send every ticket
   to rework.
5. **CI is judged by commit, not by pull request,** so a later push cannot pass for this one. The loop looks every 30
   seconds, first after 30 seconds. CI is finished when every required check is present, every check has completed, and no suite is
   open. Suites of other apps than `github-actions` count only when they have check runs.
6. **A project without any check is certified without CI.** This applies when nothing is required and nothing has appeared after two minutes. The `run:` line and
   the output say `no checks`. The design demands a required check only for `merge = "auto"`.
7. **Unfinished CI is neither a failure nor a hold.** After `--timeout` the ticket is listed under `waiting:` and
   the next run looks again. A hold would cost a rework and two reviews.
8. **The one re-run is counted by GitHub's `run_attempt`,** so a restarted loop does not re-run twice. Only GitHub Actions
   runs are re-run. Any other failed check goes to rework at once.
9. **A certificate ends when the branch moves or `main` gains code.** New commits that you push to the pull request
   need an ordinary review again. Commits that touch only `tickets/` do not count.
10. **A merged pull request finishes the ticket when it contains the last recorded commit, or when the branch adds
    nothing to the base outside `tickets/`.** Otherwise one that ends at an older commit is ignored, and a new pull request brings the rest. When neither contains the other, the ticket is held.
    After a squash or a rebase merge, `certify` first records the merge in the branch with a merge commit, so that git
    compares the two correctly from then on. A pull request that was merged counts as merged even when the base reverted
    it later; the loop does not look for reverts, and the manual says what follows.
11. **A pull request is settled by the question of an answered hold that is about it,** which `hold answered:` repeats, as T-157 does with
    `lastRecorded`. No other record of it is kept.
12. **`gh` runs only on the host, always with `-R <origin>` or `GH_REPO`.** Without it, `gh` picks the parent repository
    when origin is a fork. Pull requests from forks are ignored.
13. **The certifying review counts towards the ten reviews** (design, *Reviews end*). The loop's own findings count as nothing:
    the rework they cause does.
14. **`child_publish_gated` does not stop the loop.** The `[unattended]` section is the approval. Sessions still never push.

### Tasks

Everything is in `internal/run/` unless a path is given. `Next` stays pure. The package comment has to change with it.

#### Task 1 — `gh` (`github.go`)

- A runner like `gitIn`: `gitTimeout`, `WaitDelay`, stdin, the environment scrub, plus `GH_PROMPT_DISABLED=1`,
  `GH_NO_UPDATE_NOTIFIER=1`, `NO_COLOR=1` and `GH_REPO=<origin>`. An error carries the end of stderr through `OneLine` and ends the
  run, except while waiting for CI: there only the third failure in a row does.
- The calls. The acceptance script's stand-in knows these and no others:

  | Need | Call |
  |---|---|
  | start | `gh repo view <origin> --json nameWithOwner,viewerPermission`; below `WRITE` is a refusal |
  | pull requests | `gh pr list -R <origin> --head <branch> --base <base> --state all --limit 100 --json number,state,headRefOid,mergeCommit,isCrossRepository,url` |
  | the same without a branch | `gh pr view <url> --json …`, with the URL of the last `run: certified` line |
  | open one | `gh pr create -R <origin> --base <base> --head <branch> --title <title> --body-file -` |
  | checks | `gh api --paginate` on `repos/{owner}/{repo}/commits/<sha>/check-runs`, `…/check-suites` and `…/status`, 100 per page |
  | required | `gh api` on `repos/{owner}/{repo}/rules/branches/<base>` and `repos/{owner}/{repo}/branches/<base>`, base path-escaped |
  | an Actions run | `gh api repos/{owner}/{repo}/actions/runs/<id>`, id from the check's `details_url` |
  | re-run, log | `gh run rerun <id> -R <origin>`, `gh run view <id> -R <origin> --log-failed` |

- `--paginate` prints one JSON document after another; read them with one `json.Decoder`. For the two `required` calls a 404,
  or a 403 that does not mention a rate limit, means that nothing is required.
- `success`, `neutral` and `skipped` pass; every other conclusion fails. A failed Actions check: run not `completed` →
  still open; `run_attempt` 1 → re-run it once and go on waiting, also while GitHub still reports attempt 1; otherwise failed.

#### Task 2 — `run:` lines and selection (`record.go`, `run.go`)

- New lines; `<url>` is the pull request's, `<sha>` the full one:

  | Body | When |
  |---|---|
  | `run: update <n> done, leaves <sha>` | the loop merged `main` in |
  | `run: update <n> blocking, leaves <sha>` | that conflicted; `<sha>` is the unchanged tip |
  | `run: checks <n> blocking, leaves <sha>` | a command or CI failed |
  | `run: certify <n> clean, leaves <sha>` | or `blocking`; the certifying review |
  | `run: certified <sha> as <url>` | CI passed too; `, no checks` at the end when there were none |
  | `run: merged <sha> as <url>` | `<sha>` is the merged pull request's head |

- `record` replaces `cleanAt` by a stage and its commit, from the last line since the last answered hold: `reviewed` (review
  clean, or an update of a branch that was at least reviewed), `verified` (certify clean), `certified`. A `run: certify failed` line leaves the stage as it was. A move to
  `4-in-review/` by hand clears it, as today.
- `Next` gets one more argument, what the loop found outside the tickets, by ticket id; nil for the preview. For an in-review ticket
  the first match decides, and across tickets this order comes before the board's:

  | Found | Result |
  |---|---|
  | merged pull request that finishes it (decision 10) | action `finish` |
  | a question: closed pull request, unclear merge, or from `syncBranch` | action `hold` |
  | certified, tip unchanged, `main` without new code | list `Certified` |
  | verified, the same, `.github/` needs your push | list `Unpushed` |
  | verified, the same, CI unfinished in this run | `Waiting`, naming the checks |
  | verified, the same | action `publish` |
  | reviewed, verified or certified, tip unchanged | action `certify` |
  | anything else | `validate` |

- `limit`: `certify` has its own two failed attempts, and `maxReview` counts `review` and `certify` together. `finish` and
  `publish` have no limit, start no session and do not count for `--max-tickets`.

#### Task 3 — What happened outside (`branch.go`, `loop.go`)

- Before `Next`, for every in-review, unattended, unheld ticket with a recorded commit, in this order:
  1. List its pull requests. The branch name is the trusted clone's or, without one, origin's. Drop those of forks and
     those named as `PR #<n>` (whole number) in a `hold answered:` line, but keep a merged one that contains the last recorded commit.
  2. A merged one: fetch `refs/pull/<n>/head` and apply decision 10 to `leaves`.
  3. None open and the newest closed: the question is `PR #<n> was closed without a merge. What should change before the loop
     opens a new one?`
  4. `syncBranch`, which may return a question or take your commits; then compare the tip with the stage's commit.
  5. New code: `git rev-list --count <tip>..<base> -- . ':(exclude)tickets'` is not 0.
- `syncBranch` was written for a loop that never pushes a branch. After a push, set `takenRef` to the pushed commit, so that a
  later rebase by a rework session is not mistaken for your commits. Correct its comment.

#### Task 4 — Certify (`certify.go`)

- **Update.** With new code, merge with `git merge-tree --write-tree` and `commit-tree` (parents: tip, base; subject
  `Merge branch '<base>' into <branch>`), move the branch in `trusted`, publish the line, and end the turn. A conflict is a finding that
  names the files.
- **Commands.** `freshWork`, check out the commit detached, then run the child's non-empty `build`, `test`, `lint` and `docs`, one
  after the other, as `<sandbox…> pickle supervise <permit> sh -c <command>`, through `finish` and with `--timeout` each. Stop at
  the first failure and run the commands up to and including that one in a fresh checkout of the base; a failure of any of
  them there stops the run (decision 4). A later command may need what an earlier one produced. Remember a commit that passed
  in memory, so that a second attempt at the review does not repeat them. The end of a sandbox that did not stop (`errKilled`) stops the run.
- **Review.** `runPhase` with the new verb `certify`. `ends[Certify]`: `clean` in review, `blocking` in rework. Check 8 of the
  design: the branch is still at the commit the session started from. A failed attempt keeps nothing of the branch either. Extend the texts in `replySchema` where they name phases.
- **A finding.** `move.Block(root, cfg, id, reason, finding)` in `internal/move/hold.go`: append to `## Review` and move to
  `5-rework/` in one write, like `Hold`. The text is the heading `### pickle run, <date> — commit <sha>`, a table with the
  columns of the review protocol and one blocking row (`L<n>`, class `correctness`, or `other` for a conflict), and a
  fenced block with the end of the output: at most 40 lines and 4000 characters, without control characters or this machine's
  paths, in a fence longer than any inside it. Indent every output line by four spaces inside the fence, because the ticket parsers
  read a line that starts with `## ` as a heading even there. Escape `|` in the row.

#### Task 5 — Publish, CI and finish (`certify.go`)

- **Push** the branch and the renewed lock with `--atomic`, the branch with `--force-with-lease` on the commit that
  `syncBranch` saw there, or empty. Generalise `push`; do not write a second one. Decision 2 comes first.
- **Pull request.** Use the open one, else create it. Title: the subject of the oldest commit of the branch that ends with `(<ID>)`,
  else `<ticket title> (<ID>)`; one line, at most 256 characters. Body: the ticket's `## Outcome` without HTML comments, the path of
  the ticket, and the commands that passed. No attribution to a tool or model.
- **CI** as in decisions 5 to 8. The wait ends at once on Ctrl-C. A failed check is a finding with its name, its link and the end
  of the failed log.
- **Certified.** `prepare` again. If `main` gained code meanwhile, record nothing: the next turn updates the branch.
- **Finish.** Run the commands on the current base. Passed: in one commit, move the ticket to `6-done/`, add the merge line with
  `changelog.MergeLine`'s wording, and `run: merged …`. Failed: `run: merged …` and a hold, `<command> fails on <base> after PR #<n> was
  merged: <reason>. …`, then end the run with exit code 1. Shorten the command and the reason so that the question stays within
  300 characters.

#### Task 6 — Output (`internal/cli/run.go`)

- `publish:` is replaced by `merge:` (`T-012 (IN REVIEW): certified at 1a2b3c4 — <url>`, plus `(no checks)`) and `push:` (the
  `git fetch` command and `git push origin <branch>`, on two lines). The preview knows the stage from the lines only, and
  shows `next: certify …` or `next: publish …`.
- Update `usage` (`internal/cli/cli.go`). There are no new flags.

#### Task 7 — Tests

- Make the CI interval and the two minutes variables, so that tests shrink them. Let independent tests run in parallel where they do
  not use `t.Setenv`; put scenarios that need it in cases with a project each, as `TestRun` does.
- `run_test.go`, `record_test.go`: every row of the selection table, each new line read back, the shared review limit at 9 and 10,
  and a stage cleared by an answered hold and by hand.
- `loop_test.go`, with a stand-in for `gh` like the acceptance script's: the paths of that script, plus
  - a command that fails on `main` too; a conflict; `certify` moving the branch; `certify` blocking;
  - a required check that never appears; a check still running at the timeout; a check that fails twice; no checks at all; a queued
    suite of another app; two pages of checks; a failed status that is not from Actions;
  - two `gh` failures and a third while waiting; a 403 with and without a rate limit;
  - merged at an older commit, merged with your extra commits, merged after a rewrite, merged while the certifying review runs, and
    merged with a failing `main`; `PR #1` answered while `PR #12` is closed;
  - your commits on the pull request after the certificate; a rebase by rework after a push; a lock lost before the branch push;
  - a pull request of a fork with the same branch name; the `.github/` rule for a new file, a deleted one and a merge of `main`; a
    new branch without `.github/` changes, in a project whose base has workflows, is pushed;
  - a `test` that needs what `build` produced, failing on the branch only.
- `internal/move`: `Block`, on an empty `## Review` too; output that contains `## History` and a `run:` line adds no History
  entry and no section. `internal/cli`: the new lists. Change the tests that expect `publish:`.

### Acceptance test

Build first, then run the other three commands at the same time; all must be clean:

```bash
just build
just test & just lint & just docs-check & wait   # read each result
```

Then save this as a file and run it with `bash` from the repository root. It must end with `ALL OK`. It takes about a minute, because the three
scenarios run side by side and each waits for CI once or twice. On 2026-12-28, with that day's binary, every scenario
got through its setup and failed at its first check of new behaviour; the stand-ins for `gh` and `claude` were tried apart from
that, except the `certify` phase.

```bash
# Three scenarios, each in a project of its own, side by side.
if [ $# = 0 ]; then
  P=$(mktemp -d); for k in plain broken workflow; do bash "$0" $k > "$P/$k" 2>&1 & done; wait
  tail -n 3 "$P"/*; if [ "$(cat "$P"/* | grep -c '^OK ')" = 3 ]; then echo "ALL OK"; exit 0; fi; exit 1
fi
set -eu
export KIND=$1; D=$(mktemp -d); mkdir "$D/bin" "$D/gh"; cp pickle "$D/bin/pickle-test"; ln -s pickle-test "$D/bin/pickle"
export HOME="$D/home" XDG_CONFIG_HOME="$D/home/.config" GIT_CONFIG_GLOBAL="$D/home/.gitconfig" GIT_CONFIG_NOSYSTEM=1
export PATH="$D/bin:$PATH" CALLS="$D/calls" GHD="$D/gh" REMOTE="$D/remote.git"; mkdir "$HOME"; : > "$CALLS"
git config --global user.name t; git config --global user.email t@localhost
git config --global init.defaultBranch main
cat > "$D/bin/gh" <<'SH'
#!/bin/sh
exec python3 -I "$GHD/gh.py" "$@"
SH
cat > "$GHD/gh.py" <<'PY'
# Stands in for gh: pull requests in prs.json, CI from the file "ci" (success, failure or once).
import json, os, subprocess, sys
D, R, a = os.environ["GHD"], os.environ["REMOTE"], sys.argv[1:]
def git(*c): return subprocess.run(["git", "-C", R, *c], capture_output=True, text=True).stdout.strip()
def load(n, d): return json.load(open(f"{D}/{n}")) if os.path.exists(f"{D}/{n}") else d
def dump(n, v): json.dump(v, open(f"{D}/{n}", "w"))
def opt(*n): return next((a[i + 1] for i, x in enumerate(a) if x in n), "")
prs = load("prs.json", [])
for p in prs:
    if p["state"] == "OPEN":
        p["headRefOid"] = git("rev-parse", "refs/heads/" + p["headRefName"])
        git("update-ref", f"refs/pull/{p['number']}/head", p["headRefOid"])
dump("prs.json", prs)
if a[:2] == ["repo", "view"]: print(json.dumps({"nameWithOwner": "o/demo", "viewerPermission": "ADMIN"}))
elif a[:2] == ["pr", "list"]: print(json.dumps([p for p in prs[::-1] if p["headRefName"] == opt("--head", "-H")]))
elif a[:2] == ["pr", "view"]: print(json.dumps(next(p for p in prs if p["url"] == a[2])))
elif a[:2] == ["pr", "create"]:
    n = len(prs) + 1; head = opt("--head", "-H"); url = f"https://github.com/o/demo/pull/{n}"
    sha = git("rev-parse", "refs/heads/" + head); git("update-ref", f"refs/pull/{n}/head", sha)
    prs.append({"number": n, "state": "OPEN", "headRefName": head, "headRefOid": sha, "baseRefName": "main",
                "isCrossRepository": False, "mergeCommit": None, "url": url, "title": opt("--title", "-t"), "body": sys.stdin.read()})
    dump("prs.json", prs); print(url)
elif a[:2] == ["run", "rerun"]: dump("attempt.json", 2); open(f"{D}/reruns", "a").write(a[2] + "\n")
elif a[:2] == ["run", "view"]: print("ci\tstep\tboom in CI")
elif a[0] == "api":
    path = next(x for x in a[1:] if x.startswith("repos/")).split("?")[0]
    ci, attempt = open(f"{D}/ci").read().strip(), load("attempt.json", 1)
    ok = "success" if ci == "success" or ci == "once" and attempt > 1 else "failure"
    run = {"id": 7, "name": "ci", "status": "completed", "conclusion": ok, "details_url": "https://github.com/o/demo/actions/runs/5/job/7",
           "app": {"id": 15368, "slug": "github-actions"}}
    if path.endswith("/check-runs"): print(json.dumps({"total_count": 1, "check_runs": [run]}))
    elif path.endswith("/check-suites"): print(json.dumps({"total_count": 1, "check_suites": [
        {"status": "completed", "conclusion": ok, "latest_check_runs_count": 1, "app": run["app"]}]}))
    elif path.endswith("/status"): print(json.dumps({"state": "pending", "total_count": 0, "statuses": []}))
    elif "/rules/branches/" in path: print(json.dumps([{"type": "required_status_checks", "parameters": {"required_status_checks": [{"context": "ci"}]}}]))
    elif "/actions/runs/" in path: print(json.dumps({"id": 5, "run_attempt": attempt, "status": "completed", "conclusion": ok}))
    elif "/branches/" in path: print(json.dumps({"protected": True, "protection": {"required_status_checks": {"contexts": []}}}))
    else: sys.exit("fake gh: " + path)
else: sys.exit("fake gh: not signed in or unknown: " + " ".join(a))
PY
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
s = s.replace(mark, "\n\n".join("#" * 3 + f" {h}\n\nx" for h in heads))
open(f, "w").write(s.replace("<!-- empty until IN REVIEW -->", "Reviewed."))
PY
  pickle ticket move "$id" ready >/dev/null; save "refine"; out=done ;;
implement)
  pickle ticket move "$id" in-development >/dev/null; save "pick up"
  git switch -qc "feat/$id-x" origin/main; echo "$id" > "code-$id"
  case $KIND in broken) touch broken ;; workflow) mkdir -p .github/workflows; echo "on: push" > .github/workflows/x.yml ;; esac
  git add .; git commit -qm "feat: x ($id)"
  git switch -q main; pickle ticket move "$id" in-review >/dev/null; save "implement"; out=done ;;
rework)
  git switch -q "feat/$id-x"; git rm -q broken; git commit -qm "fix: x ($id)"
  git switch -q main; pickle ticket move "$id" in-review --reason "findings fixed" >/dev/null; save "rework"; out=done ;;
validate|certify) out=clean ;;
esac
echo "{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"structured_output\":{\"outcome\":\"$out\",\"summary\":\"$verb\"}}"
SH
chmod +x "$D/bin/claude" "$D/bin/gh"
git init -q --bare "$REMOTE"; git clone -q "$REMOTE" "$D/demo" 2>/dev/null; cd "$D/demo"
git switch -qc main 2>/dev/null || true
p() { pickle-test "$@"; }
no() { if "$@" >/dev/null 2>&1; then echo "should have been refused: $*"; exit 1; fi; }
has() { grep -qF -- "$1" "$2" || { echo "missing in $2: $1"; cat "$2"; exit 1; }; }
save() { git add -A; git commit -qm "$1"; git push -q origin main; }
file() { git pull -q; ls tickets/*/"$1"-*.md; }
calls() { cut -d' ' -f1 "$CALLS" | tr '\n' ' '; : > "$CALLS"; }
pr() { python3 -I -c 'import json,sys; print(json.load(open(sys.argv[1]))[int(sys.argv[2])-1][sys.argv[3]])' "$GHD/prs.json" "$@"; }
# end <number> MERGED|CLOSED: what you do on GitHub
end() {
  gh pr list --head none >/dev/null # brings the head of open pull requests up to date
  if [ "$2" = MERGED ]; then git pull -q; git fetch -q origin "$(pr "$1" headRefName)"; git merge -q --no-ff -m "Merge pull request #$1" FETCH_HEAD; git push -q origin main; fi
  python3 -I - "$GHD/prs.json" "$1" "$2" "$(git rev-parse HEAD)" <<'PY'
import json, sys
f, n, state, sha = sys.argv[1:]; prs = json.load(open(f)); prs[int(n) - 1]["state"] = state
if state == "MERGED": prs[int(n) - 1]["mergeCommit"] = {"oid": sha}
json.dump(prs, open(f, "w"))
PY
}
p install --in-tree --project demo >/dev/null
printf 'build = "true"\ntest = "test ! -e broken"\nlint = "true"\n\n[unattended]\nsandbox = ["env"]\n' >> pickle.toml
new() { p ticket new "$1" --project demo >/dev/null; p ticket set "$2" --process unattended >/dev/null; save "$1"; }
new one T-001; url=https://github.com/o/demo/pull/1
case $KIND in
plain)
  # without a sign-in the run does not start
  mv "$GHD/gh.py" "$GHD/off"; no p run; mv "$GHD/off" "$GHD/gh.py"; test ! -s "$CALLS"
  # from TO DO to a certified pull request; CI fails once and is re-run once
  echo once > "$GHD/ci"; p run > "$D/out"; f=$(file T-001)
  test "$(calls)" = "refine implement validate certify "; test "$(wc -l < "$GHD/reruns" | tr -d ' ')" = 1
  sha=$(pr 1 headRefOid); test "$(pr 1 title)" = "feat: x (T-001)"
  has "run: certify 1 clean, leaves $sha" "$f"; has "run: certified $sha as $url" "$f"
  has 'merge:' "$D/out"; has "$url" "$D/out"; test -z "$(git ls-remote origin 'refs/pickle/*')"
  # a second run starts nothing; after your merge the ticket is done
  p run > "$D/out"; test -z "$(calls)"; test "$(git ls-remote origin refs/heads/feat/T-001-x | cut -f1)" = "$sha"
  end 1 MERGED; p run >/dev/null; f=$(file T-001); test "$(dirname "$f")" = tickets/6-done; test -z "$(calls)"
  has "run: merged $sha as $url" "$f"; has '— merged to main (PR #1, ' "$f" ;;
broken)
  # a failing command sends the ticket to rework before anything is pushed
  echo success > "$GHD/ci"; p run > "$D/out"; f=$(file T-001)
  test "$(calls)" = "refine implement validate rework validate certify "; test "$(pr 1 state)" = OPEN
  has 'run: checks 1 blocking, leaves ' "$f"; has 'test ! -e broken' "$f"; has 'run: certified ' "$f"
  # main gains code: the certificate no longer holds, and the same pull request gets the merge
  old=$(pr 1 headRefOid); echo y > other; save "feat: other"; p run >/dev/null; f=$(file T-001)
  test "$(calls)" = "certify "; has 'run: update 1 done, leaves ' "$f"; gh pr list --head none >/dev/null
  sha=$(pr 1 headRefOid); test "$sha" != "$old"; git fetch -q origin feat/T-001-x; git merge-base --is-ancestor "$old" FETCH_HEAD
  has "run: certified $sha as $url" "$f" ;;
workflow)
  # a branch that changes .github/ waits for your push
  echo success > "$GHD/ci"; p run > "$D/out"; test "$(calls)" = "refine implement validate certify "
  has 'push:' "$D/out"; test -z "$(git ls-remote origin 'refs/heads/feat/*')"
  eval "$(grep -o 'git fetch .*' "$D/out")"; git push -q origin feat/T-001-x
  p run > "$D/out"; test -z "$(calls)"; has "$url" "$D/out"
  # closing the pull request holds the ticket
  end 1 CLOSED; p run > "$D/out"; f=$(file T-001); test -z "$(calls)"
  has 'hold: ' "$f"; has 'PR #1 was closed without a merge' "$f"; test "$(dirname "$f")" = tickets/5-rework ;;
esac
p board audit >/dev/null
echo "OK $KIND"
```

**Live check**, once, run by the user after the first clean review. It costs about six sessions.

1. In `codcod/pickle-live-check`, add a small workflow on `pull_request` that runs `test.sh`, and push it to `main`. Rebuild the
   sandbox image with this branch's `pickle`.
2. File one small unattended ticket and run `pickle-test run --max-tickets 1 --budget 10`. Expect a pull request, a green check, a
   `run: certified` line with the pull request's head, and no lock left on GitHub.
3. Merge it on GitHub and run again. Expect the ticket in `6-done/` with a merge line.
4. Not covered there: required checks, because rulesets need a public repository or a paid plan. Read-only on this repository,
   `rules/branches/main` listed the three on 2026-12-28.

### Docs update

- `docs/user-manual/cli-reference.adoc`, `pickle run`: the introduction, the table of actions (`certify`, `publish`, `finish`), the limits, what it
  writes (feature branches and pull requests; the sentence that it never pushes one goes), exit codes, and the preview's example and lists.
- `docs/user-manual/concepts/lifecycle.adoc`, *Running the loop* and *Running one phase*:
  - `gh` on your machine, signed in with write access; never in the sandbox;
  - the sandbox needs `sh` and the tools of the project's commands;
  - replace the four publishing steps: merge the pull request, or push the branch under `push:`, then run again;
  - why `.github/` waits for you, and what that does not cover (decision 2); what closing a pull request does;
  - what ends a certificate, and that `[unattended]` lets the loop push although `child_publish_gated` is true.
- `docs/user-manual/configuration.adoc`: `merge`, `sandbox` (project commands run behind it as well) and `child_publish_gated`.
- `README.md`, *Is brine right for you?*: unattended tickets are pushed and get a pull request without you; merging still waits for you.
- `skill/resources/tickets-README.md` § 1: `pickle run` also records updates, checks, certificates and merges, and writes findings of its own
  into `## Review`. `skill/resources/procedure-rework.md` step 2: such a finding is in scope like any other, and a conflict is
  resolved by merging the remote base. Apply the foreign-workspace test from `CLAUDE.md`.
- `CHANGELOG.md`, `[Unreleased]`: an entry for pull requests and the certificate, and correct T-157's entries, which say
  that reviewed branches stay on your machine.
- On `main`: the design's status line. Its order of steps and the open check were corrected at refinement.

### Finish (mandatory)

1. Acceptance test green, and build, test, lint and docs checks clean.
2. Docs updated and `graphify update .` run.
3. Write a summary: files touched, decisions made, anything deferred, and the state of the live check.
4. Tidy the branch into a few atomic commits, for example `feat(run): certify the exact commit (T-158)` and
   `feat(cli): open pull requests for certified tickets with pickle run (T-158)`. No attribution trailers.
5. Do not push. Move the ticket to `4-in-review/` from `main`.

## Review

### Review 1 (2026-12-28) — commit 5ed0bf9

Verdict: blocking findings, to rework. Acceptance script `ALL OK`; build, test, lint and docs-check clean.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | An open pull request whose number appears in any `hold answered:` line is ignored, and the loop tries to open a second one, which GitHub refuses; every later run ends there | Reproduced: close PR #1, get held, reopen it, answer. Two pull requests in the stand-in, which accepts duplicates | Settle closed and merged pull requests only; the stand-in refuses duplicates |
| F2 | blocking | correctness | — | With two tickets in review, a certified ticket's `taken` ref is set to the other ticket's commit; after a rebase the ticket is then held for no reason | `unreproduced: needs two tickets and a rebase`: `runPhase` skips the fetch for certify but calls `markTaken`, which reads the shared `refs/pickle/origin/branch/` | Keep the fetched branches per ticket |
| F3 | blocking | correctness | — | `finish` runs the commands on a base that lacks the merge when you merge between the fetch and `gh pr list`; contradicts Task 5 | Reproduced: main broken by the merge, err nil, ticket in `6-done/` | Check that the base contains the merge commit |
| F4 | blocking | correctness | — | A ticket stays listed as certified after its branch on origin was forced back to an older commit; merging then brings the dropped commit back | Reproduced: listed at 35fc8c1, pull request head 213a3e4 | Hold and ask |
| F5 | blocking | correctness | — | A second, empty pull request follows when you merge while the loop has just merged the base into its branch. Mandated by T-158 decision 10, so the fix needs the user's sign-off | Reproduced: 2 pull requests, empty diff to main | Finish the ticket when its branch adds nothing to the base |
| F6 | blocking | correctness | — | With a GitHub Enterprise origin, `gh api` asks github.com | `GH_REPO=https://ghe.example.com/o/r GH_DEBUG=api gh api …` requests api.github.com | Set `GH_HOST` |
| F7 | blocking | correctness | — | A sandbox that stops working during `finish` is recorded as a broken base, and the merged ticket goes to rework | Reproduced: exit status 125 from the wrapper, ticket in `5-rework/` | Try the sandbox before recording a failure |
| F8 | blocking | correctness | — | The commands under `push:` are refused when a rework rewrote a branch that was pushed before | `unreproduced: git's documented rule`: `report` prints a plain fetch and push, both not fast-forward | Print commands that replace the old branch |
| F9 | blocking | correctness | — | A workflow that ended without a job as `action_required`, `cancelled` or `timed_out` counts as no check, and the commit is certified | Reproduced: `certified …, no checks` | Count every conclusion that is not a pass |
| F10 | blocking | correctness | — | Output of a failing command is committed and pushed with secrets in it, for example `CLAUDE_CODE_OAUTH_TOKEN`, which the manual passes into the sandbox | Reproduced by the delegated reviewer: the token in `git show main:tickets/5-rework/…` | Replace the values of credential variables; say in the manual that output is committed |
| F11 | non-blocking | docs-gap | fixed inline | The manual does not say that the `.github/` rule leaves out other CI systems, such as `.circleci/` | `lifecycle.adoc`, *Running the loop* | One clause |
| F12 | non-blocking | design | noted | Command output is buffered without a bound | `runCommand` in `certify.go`; sessions have the same pattern | — |
| F13 | non-blocking | stale-xref | fixed inline | A comment says that only sessions run behind `Sandbox` | `internal/config/config.go` | One clause |
| F14 | non-blocking | stale-xref | fixed inline | T-156 quotes the README line that this branch changed | T-156 § Scope | Patch T-156 |

Disposition summary: 10 blocking; 3 fixed inline, 1 noted, 0 tickets.
cost: estimated L, actual L

- [x] Reviewer independence: the orchestrator wrote the branch; steps 1 to 4a and angle 7 delegated to a fresh sub-agent. No delegated finding discarded.
- [x] In-tree stale-branch check: branch rebased onto main, `pickle doctor` without a stale-branch warning.
- [x] Implementation audit: acceptance test re-run by the delegated reviewer; Task 5 partially met (F3), the rest met.
- [x] Correctness hunt: host tool (Claude Code's code review, high) run by the orchestrator, 9 findings, 0 discarded; angle 7 ran separately.
- [x] Consistency audit and documentation audit: delegated; docs build clean.
- [ ] Docs-readability pass: skipped until the re-review, because the rework changes the same pages.

### Rework fix record — round 1 (commits 1148230..771ec8b)

Each fix except F6 has a test in `internal/run/certify_test.go` that fails without it. For F6 the stand-in for `gh` refuses a wrong host.

- F1: an open pull request is never settled by an answer; the stand-in for `gh` refuses a second one.
- F2: a ticket's branches on origin are fetched to a place of their own, `refs/pickle/origin/branch/<id>/`.
- F3: `finish` fetches the base again when it lacks the merge commit, and holds the ticket when it still does. The answer to that hold settles the pull request.
- F4: a branch moved back on origin holds the ticket with a question.
- F5: decision 10 changed with the user's approval. A merged pull request also finishes the ticket when merging the branch into the base as it is now changes nothing outside `tickets/`.
- F6: `GH_HOST` is set to the host that `gh repo view` reports for the origin.
- F7: after a failed command, `finish` tries `true` in the sandbox; if that fails too, the run ends and records nothing.
- F8: the printed commands fetch without a local branch and push with `--force-with-lease`.
- F9: `action_required` and `cancelled` without a job count as open, every other conclusion that is not a pass as failed.
- F10: the values of environment variables with names like credentials are replaced in all text the loop commits; the manual says that output is committed.
- F11, F13: fixed in the same commit. F14: T-156 patched on main.

### Review 2 (2026-12-28), scoped to 1148230..771ec8b

Verdict: F1–F14 are closed; the fixes brought new blocking findings, to rework. Acceptance script `ALL OK`; build, test, lint and docs-check clean.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F15 | blocking | correctness | — | A pull request closed to reject it is ignored once an answered hold named its number: closed, answered, reopened, certified, closed again | Reproduced: no hold, ticket still listed under `merge:` | Settle per event; a later certificate for the pull request ends it |
| F16 | blocking | correctness | — | After a squash merge, a rework that repairs the base by removing something is thrown away and the same question comes back | Reproduced: hold, repair, same hold, one pull request | Compare what the branch changed since the merged head |
| F17 | blocking | correctness | — | A branch moved back on origin is pushed again without a question when the loop's copy has an update or a rework on top | Reproduced: the dropped commit is back on origin | Compare origin with what the loop last pushed, in every phase |
| F18 | blocking | correctness | — | A duplicate workflow run that was cancelled before its first job blocks the certificate although its twin passed | Reproduced: `waiting: … a workflow without a job (cancelled)` | Ignore it when another run of the same workflow exists for the commit |
| F19 | blocking | correctness | — | The commands under `push:` are refused in the round after a rewritten one, because the user's local branch is old | Reproduced with git: both non-fast-forward | Never use the user's local branch |
| F20 | non-blocking | correctness | fixed inline | Part of a credential stays when it starts with another one's value; a value of several lines is missed in text put on one line | Reproduced: `***-prod-9f8e7d` | Longest first, and the one-line form too |
| F21 | non-blocking | docs-gap | fixed inline | The manual says "or similar", but `STRIPE_KEY`, `GH_PAT`, `MYSQL_PWD` and a password in a URL are not replaced | Reproduced by the delegated reviewer | Widen the pattern and print the exact list |
| F22 | non-blocking | design | fixed inline | Output in the error on the terminal is not masked | Reproduced by the delegated reviewer | Mask where the output is read |
| F23 | non-blocking | stale-xref | fixed inline | The CLI reference and the design describe the old decision 10 and the old rule for answered pull requests | `cli-reference.adoc`, `finish` condition; design § The loop, row 1 | Correct both |

Disposition summary: 5 blocking; 4 fixed inline, 0 noted, 0 tickets.
cost: estimated L, actual L

- [x] Reviewer independence: steps 1 to 4a and angle 7 delegated to a fresh sub-agent. No delegated finding discarded.
- [x] In-tree stale-branch check: branch rebased onto main, no stale-branch warning.
- [x] Implementation audit: acceptance test re-run by the delegated reviewer, who also removed each fix and saw a test fail.
- [x] Correctness hunt: host tool (Claude Code's code review, high) over the fix diff, run by the orchestrator, 7 findings, 0 discarded; angle 7 ran separately.
- [x] Consistency and documentation audit: delegated; docs build clean.
- [ ] Docs-readability pass: open until the next re-review.

### Rework fix record — round 2 (commit db2f6f3)

Every fix has a test in `internal/run/certify_test.go`; those for F15 to F20 were seen to fail without it.

- F15: a closed pull request is settled by its number and commit, and a later certificate for it ends that. Only the question of an answered hold counts, not the answer.
- F16: whether the branch adds something is judged by its changes since the merged head. The update after a squash merge also compares with that head, because git would bring the removed code back; not when the base lost the squashed content again, for example by a revert.
- F17: origin is compared with what the loop last pushed, before every session on the branch and before publishing.
- F18: a cancelled workflow without a job is ignored when the same workflow has another run for the commit.
- F19: from the second push on, the printed commands never use the user's local branch. The first ones are unchanged, as the acceptance test uses them.
- F20, F21, F22: longest value first, also on one line; more names, and passwords in URLs; masked where the output is read. The manual lists the names.
- F23: CLI reference corrected here, the design on main. The manual now asks for Git 2.40, which `git merge-tree --merge-base` needs.

### Review 3 (2026-12-28), scoped to db2f6f3

Verdict: F15–F23 are closed as reported; their fixes brought new blocking findings, to rework. Second rework round of this session, so it stops here. Acceptance script `ALL OK`; build, test, lint and docs-check clean.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F24 | blocking | correctness | — | After a squash merge, the update of a branch that had already merged newer base code conflicts for no reason, and the ticket goes to rework although all its work is merged | Reproduced: certified, base update, squash merge, base edits the same line: `main has new code that conflicts` | See the proposal below |
| F25 | blocking | correctness | — | A repair that removes something is still undone when the base has since changed another part of the squashed work | Reproduced: the removed file `y` and a file deleted on main are back on the branch, and the same hold returns | See the proposal below |
| F26 | blocking | correctness | — | A ticket goes to `6-done/` although its squash merge was reverted, once the branch has merged that base | Reproduced: in `6-done/`, `code` is not on main | See the proposal below |
| F27 | blocking | correctness | — | A branch moved back on origin is still listed as certified: with an old `taken` ref on a second machine, or when it is moved back from the same commit a second time | Reproduced: both: no hold, one certified ticket, pull request head without the certified commit | Prefer the certified commit over `taken`; a new certificate ends the old answer |
| F28 | blocking | correctness | — | The loop holds the ticket for a push that it asked for, when a rework dropped the last commits of a branch that you push | Reproduced: origin and the loop's copy are the same commit, and the hold says it was moved back | Ask only when origin differs from the loop's copy |
| F29 | blocking | correctness | — | A cancelled workflow run is ignored when its twin was only skipped, so a commit is certified although no job ran | Reproduced: `run: certified …`, without `no checks` | A skipped run is no twin |
| F30 | non-blocking | correctness | noted | Secrets that stay in committed output: a value with colour codes in it, a URL password with `@` or `/`, a token as the user name of a URL | Reproduced: `clip(fitToCommit(…))` returns the whole token; `postgres://me:***@ss@db/x`; `https://ghp_…@github.com` unchanged | Strip codes before masking; mask up to the last `@`, user name included |
| F31 | non-blocking | design | noted | A session's raw output in an error on the terminal is not masked | `readReply` and `ask` in `internal/run/session.go`; not committed | Mask there too |

Disposition summary: 6 blocking; 0 fixed inline, 2 noted, 0 tickets. F30 and F31 touch the lines that the next round changes or sit beside them; the user may put them in its scope.
cost: estimated L, actual XL — three reviews, mostly over squash merges

**Proposal for F24 to F26**, agreed by the user on 2026-12-28 and done in round 3: drop the rules that choose a merge base (`squashed`, `hasAll` with `from`). When a pull request was merged and the base does not contain its head, record the merge in the ticket's branch once, as a merge commit of the branch and the pull request's merge commit, compared with the merge of the pull request's head and the last base commit that the branch has. From then on plain git gives the right answers. A merge that was reverted on the base holds the ticket with a question.

- [x] Reviewer independence: steps 1 to 4a and angle 7 delegated to a fresh sub-agent. No delegated finding discarded.
- [x] In-tree stale-branch check: branch rebased onto main, no stale-branch warning.
- [x] Implementation audit: acceptance test re-run by the delegated reviewer, who removed the fixes for F15 to F20 and saw a test fail each time.
- [x] Correctness hunt: host tool (Claude Code's code review, high) over the fix diff, run by the orchestrator, 9 findings, 0 discarded, all reproduced; angle 7 ran separately.
- [x] Consistency and documentation audit: delegated; docs build clean.
- [x] Docs-readability pass: run by a sub-agent, 21 suggestions, 0 fabricated in the 20 passages checked, 1 outside the diff. Not applied yet; run it again after the next round, which changes the same pages.

### Rework fix record — round 3 (commit f1ae198)

Scope agreed by the user: F24 to F29 with the proposal above, F30 and F31, and the wording from the readability pass.
F24 to F29 and F31 each have a test in `internal/run/certify_test.go` that was seen to fail without the fix; F30 has new
cases in `TestFitToCommit`.

- F24, F25: the rules that chose a merge base are gone. After a squash or rebase merge, `joined` merges the pull request's
  merge commit into the branch once, compared with the merge of its head and the last base commit that the branch has.
  Whether the branch adds something is judged on that result with a plain merge.
- F26: `reverted` recognises a merge of which the base has nothing left, because taking the changes out again would
  change nothing. The ticket is then held with a question, whether or not the branch has that base. After the answer,
  an update that would take the changes off the branch becomes a finding.
- F27: for a certified ticket, origin is compared with the certified commit; a new certificate for a commit ends the
  answer about it.
- F28: no question when the branch on origin contains the last recorded commit.
- F29: a skipped run is no twin.
- F30: control characters are removed before masking; in a URL, the user name is masked with the password, which may contain
  `@` and `/`.
- F31: a session's output is masked where it is read.
- Wording: 19 of the 21 suggestions applied, one of them (8) with "must have reported"; 18 is outside the diff, and the
  second half of 21 had no proposal.

### Review 4 (2026-12-28), scoped to f1ae198

Verdict: F24–F31 are closed as reported; new blocking findings, five of the ten in how `reverted` judges a revert by
content. To rework. Acceptance script `ALL OK`; build, test, lint and docs-check clean.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F32 | blocking | correctness | — | A ticket goes to `6-done/` although its latest pull request was reverted, when an earlier one was merged too | Reproduced: PR #2 merged and reverted, ticket in `6-done/` through PR #1 | An older pull request never finishes a ticket whose newer one was reverted |
| F33 | blocking | correctness | — | Commits that you removed from the branch on origin are pushed again without a question, when only a failed review saw them | Reproduced twice, also by the delegated reviewer: no hold, origin has the removed commit | No question only when origin is at the loop's copy |
| F34 | blocking | correctness | — | A URL password with `<`, `>` or `"` is committed, which the old pattern masked; one that starts with digits and a slash still is | Reproduced with `fitToCommit` | Mask when in doubt |
| F35 | blocking | correctness | — | After the answer that reverted changes should stay out, the ticket cannot end: the loop opens an empty pull request, which GitHub refuses, in every run | Reproduced: pull request 2 with 0 commits | Name the way out in the question; finish a branch that has the revert and adds nothing |
| F36 | blocking | correctness | — | A pull request whose changes a later one of the ticket replaced is taken for a reverted one | Reproduced: hold for PR #1 | Recognise a revert by git's own line in the message |
| F37 | blocking | correctness | — | Masking a session's raw JSON can make it unreadable, which discards the session and ends the run | Reproduced: a numeric credential in a cost field | Mask after parsing |
| F38 | blocking | correctness | — | A full revert is missed when a later commit changed the same place, and the ticket goes to `6-done/` | Reproduced with a shared file | As F36 |
| F39 | non-blocking | correctness | fixed inline | After a fast-forward merge, a revert of the last commit counts as a revert of the pull request | Reproduced; the question then names a revert that covers only a part | As F36; the question is still asked, and says what was reverted |
| F40 | non-blocking | design | noted | After a partial revert on the base, the next update takes that part off the branch too | By reading. A merge commit always behaved so, and the base has the last word on what it contains | — |
| F41 | non-blocking | stale-xref | fixed inline | The design does not describe the recorded merge and the questions about a revert and a branch moved back | Design § The loop | Correct on main |

Disposition summary: 7 blocking; 2 fixed inline, 1 noted, 0 tickets.
cost: estimated L, actual XL

- [x] Reviewer independence: steps 1 to 4a and angle 7 delegated to a fresh sub-agent. No delegated finding discarded.
- [x] In-tree stale-branch check: branch rebased onto main, no stale-branch warning.
- [x] Implementation audit: acceptance test re-run by the delegated reviewer, who disabled each fix but F30 and saw a test fail.
- [x] Correctness hunt: host tool (Claude Code's code review, high) over the fix diff, run by the orchestrator, 10 findings, 0 discarded, 9 reproduced, F40 by reading; angle 7 ran separately.
- [x] Consistency and documentation audit: delegated; docs build clean.
- [x] Docs-readability pass: run by a sub-agent, 9 suggestions, 0 fabricated, 0 outside the diff. Applied in the next round.

### Rework fix record — round 4 (commit 97ab2a3)

F32, F33, F35, F36 and F38 have tests in `internal/run/certify_test.go`. Those for F32, F33, F35 and F36 were seen to fail
without the fix; F38, F34 and F37 were reproduced on the code before it.

- F32, F36, F38, F39: `reverted`, which judged by content, is replaced by `revertOf`: a later commit on the base that says
  `This reverts commit <merge>` and was not reverted itself. Only the newest merged pull request is asked about, and an older
  one never finishes a ticket whose newest was reverted. The question names the commit that was reverted. A revert whose
  message lacks that line is not seen; the manual says so.
- F33: no question only when origin is at the loop's own copy.
- F34: in a URL, everything from the login to the last `@` before a space is masked, even where it may be a port or a path.
- F35: the question names dropping the ticket as the way out. After the answer, a branch that has the revert and still adds
  nothing finishes the ticket.
- F37: a reply is parsed first, then its text is masked.
- Readability pass: all 9 suggestions applied, two of them reworded for the new rule.

### Review 5 (2026-12-28), scoped to 97ab2a3

Verdict: F32–F41 are closed as reported; new blocking findings, four of the five about reverted merges. Second rework round
of this session, so it stops here. Acceptance script `ALL OK`; build, test, lint and docs-check clean.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F42 | blocking | correctness | — | After the answer that reverted changes should come back, a rework that only merges the base ends in `6-done/` without them and without a review; an earlier answer that names the merge counts too | Reproduced, also by the delegated reviewer: `run: rework 1 done`, then DONE, `code` not on main | See the proposal below |
| F43 | blocking | correctness | — | A ticket is held although the reverted changes are back on main, by a revert that went through merged pull requests or by a cherry-pick | Reproduced: cherry-pick; the other by the delegated reviewer | See the proposal below |
| F44 | blocking | correctness | — | The loop still holds a ticket for a push that it asked for, when main gains code before the next run | Reproduced: `moved back from bdfe8af to 027c0d3` after an update | Record origin's commit as taken when it is the loop's own copy |
| F45 | blocking | correctness | — | A revert is missed when its message says `Reverts owner/repo#N`, which a squash merge can leave, or has a short sha from `git revert --reference` | Reproduced: in `6-done/`, `code` not on main | See the proposal below |
| F51 | blocking | correctness | — | When an older merged pull request is reverted while a newer one stands, the next update takes its code off the branch without a question | Reproduced: branch without `code` | See the proposal below |
| F46 | non-blocking | correctness | noted | With `log.showSignature` in the user's git config, words of the signature text are read as commits | Reproduced by the delegated reviewer; `git log` prints more than the id | `git rev-list`; look at `pullTitle` too |
| F47 | non-blocking | correctness | noted | A URL password with `/` is committed when the user name contains `@` | Reproduced: `postgres://***@corp.com:pa/ss@db/x`; older than this round | Allow `@` in the user name |
| F48 | non-blocking | test-gap | noted | No test fails when `session()` masks raw JSON again, or when `undoes` forgets that the branch has the revert | Delegated reviewer, by mutation | One test each, where the code stays |
| F49 | non-blocking | stale-xref | noted | The design says that a reverted merge does not finish the ticket; since F35 it can | Design § The loop | Correct with the decision below |
| F50 | non-blocking | spec-unclear | noted | The question and the manual do not say what happens when the answer is no and the rework removes the changes | Question in `branch.go`; `lifecycle.adoc` | As F49 |
| F52 | non-blocking | correctness | noted | After a revert, a revert of that and another revert, the question names the first one | Reproduced; the ticket is held as it should be | As F49 |

Disposition summary: 5 blocking; 0 fixed inline, 6 noted, 0 tickets.
cost: estimated L, actual XL

**Proposal, agreed by the user on 2026-12-28 and done in round 5.** Rounds 3 and 4 recognised a revert by content and by message, and both were wrong in several
cases. Remove it: the loop then treats a merged pull request as merged, whatever happens to it on the base later. That closes
F42, F43, F45, F51, F49, F50 and F52. The manual says what follows: after a revert, the ticket still goes to `6-done/`,
and a branch that goes on loses the changes at its next update, as git does; to bring them back, revert the
revert or file a new ticket. What stays is F44, F46 in `pullTitle`, F47 and the first half of F48. The record of squash merges had no finding
in reviews 4 and 5 and stays.

- [x] Reviewer independence: steps 1 to 4a and angle 7 delegated to a fresh sub-agent. No delegated finding discarded.
- [x] In-tree stale-branch check: branch rebased onto main, no stale-branch warning.
- [x] Implementation audit: acceptance test re-run by the delegated reviewer, who also undid fixes to see tests fail.
- [x] Correctness hunt: host tool (Claude Code's code review, high) over the fix diff, run by the orchestrator, 7 findings, 0 discarded; all reproduced but the outcome of F52, which is milder than reported; angle 7 ran separately.
- [x] Consistency and documentation audit: delegated; docs build clean.
- [ ] Docs-readability pass: open until the next re-review, because the round will change the same passages.

### Rework fix record — round 5 (commit 870bf97)

Scope agreed by the user: remove revert detection, F44, F46 to F48. The tests for F44 and F48 were seen to fail without the fix.

- F42, F43, F45, F51, F50, F52: `revertOf`, `undoes`, the question and the finding about reverts are gone. A test pins that a
  reverted merge finishes the ticket. The manual says that the loop does not notice a revert, that a branch which goes on can lose
  the reverted changes, and how to bring them back. This takes back the fix for F26 on purpose.
- F44: `update` records origin's commit as taken before it moves the loop's copy.
- F46: every git command of the loop runs with `log.showSignature=false`; checked by hand with a signed commit, no test.
- F47: the user name may contain `@`; new case in `TestFitToCommit`.
- F48: a session whose reply has a credential's digits in a number; the second half went away with `undoes`.
- F49: the design corrected on main.

### Review 6 (2026-12-28), scoped to 870bf97

Verdict: no blocking findings; F42–F52 are closed. Acceptance script `ALL OK`; build, test, lint and docs-check clean. The live check of
the acceptance test passed (below).

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F53 | non-blocking | docs-gap | fixed inline | The manual does not say that the loop starts dependent tickets after a merge that was reverted | By reading: `move.UnmetDependency` asks for a merge line only | One sentence, with the hold that prevents it |
| F54 | non-blocking | stale-xref | fixed inline | A comment says "taken back", which now reads like a revert | `lookAtPulls` in `internal/run/branch.go` | Name the forced push |
| F55 | non-blocking | test-gap | noted | No test covers `log.showSignature=false` | Checked by hand with a signed commit, twice | — |

Disposition summary: 0 blocking; 2 fixed inline, 1 noted, 0 tickets.
cost: estimated L, actual XL — five rework rounds, mostly over merges and reverts on the base

- [x] Reviewer independence: steps 1 to 4a and angle 7 delegated to a fresh sub-agent. No delegated finding discarded.
- [x] In-tree stale-branch check: branch rebased onto main, no stale-branch warning.
- [x] Implementation audit: acceptance test re-run by the delegated reviewer, who also undid fixes to see tests fail.
- [x] Live check: run by the user on 2026-12-28 at 2629b62, with a real token, Docker and the private repository `codcod/pickle-live-check`.
- [x] Correctness hunt: host tool (Claude Code's code review, high) over the fix diff, run by the orchestrator, 1 finding (F53), 0 discarded; angle 7 ran separately.
- [x] Consistency and documentation audit: delegated; docs build clean.
- [x] Docs-readability pass: run by a sub-agent, 5 suggestions, 0 fabricated, 0 outside the diff; all applied, the first one merged with F53.
- [x] Findings recorded with severity, class and disposition.
- [x] Moved to `6-done/`.
- [x] Other references: the design's status line updated; its rows were reconciled in the rework rounds.
- [x] Impact sweep: T-156 is the only open ticket that depends on this one; it gained a paragraph on reverts.
- [x] Commit messages and pull request text presented for approval; nothing pushed.

**Live check.** Compared with GitHub after each run:

- Run 1: T-002 there got a merge of `main`, a blocking certifying review, a rework, a clean review and a certificate at 1a769b5, which is
  the head of its pull request #1. CI was green, and no lock or container was left.
- The user merged #1 with a merge commit while run 2 was in its first session. The next turn ran the commands on `main` and moved T-002
  to `6-done/` with a merge line.
- Run 2 also took T-003 there from READY through a conflict with T-002 to a certificate at d5b65e4, the head of pull request #2, with
  green CI. No lock or container was left.
- Not covered: a squash merge, required checks, GitHub Enterprise.

## History

- 2026-12-26 — created (TO DO). source: chat: split from T-155 at its refinement, decided by the user
- 2026-12-28 — TO DO → READY: plan complete; three decisions by the user (pull request after the certifying review, the user pushes .github/ changes, gh required)
- 2026-12-28 — plan amended inline: applicability gate, approved by the user: `.github/` is compared with the base as well (decision 2), command output is indented in `## Review`, a failed command is repeated on the base with those before it, and a failed certify attempt keeps the stage and drops branch changes
- 2026-12-28 — READY → IN DEVELOPMENT: picked up; applicability gate: 3 blocking findings fixed inline, 4 non-blocking (3 fixed inline, 1 noted)
- 2026-12-28 — IN DEVELOPMENT → IN REVIEW: acceptance green; build, test, lint and docs-check clean; live check not run yet
- 2026-12-28 — IN REVIEW → REWORK: 10 blocking findings (F1–F10); F5 needs a decision by the user
- 2026-12-28 — plan amended inline: decision 10, a merged pull request also finishes the ticket when its branch adds nothing to the base outside `tickets/` (user decision on review finding F5)
- 2026-12-28 — REWORK → IN REVIEW: findings F1–F14 settled
- 2026-12-28 — IN REVIEW → REWORK: review 2: 5 blocking findings in the fixes (F15–F19)
- 2026-12-28 — REWORK → IN REVIEW: findings F15–F23 settled
- 2026-12-28 — IN REVIEW → REWORK: review 3: 6 blocking findings (F24–F29); two rework rounds used, needs a decision on squash merges
- 2026-12-28 — plan amended inline: decisions 10 and 11, a squash merge is recorded in the branch, and a merge that the base has lost holds the ticket (approved by the user, review findings F24 to F26)
- 2026-12-28 — REWORK → IN REVIEW: findings F24–F31 settled
- 2026-12-28 — IN REVIEW → REWORK: review 4: 7 blocking findings (F32–F38), five about how a revert is recognised
- 2026-12-28 — plan amended inline: decision 10, a revert is recognised by git's line in the commit message, not by content (review findings F32, F36 and F38)
- 2026-12-28 — REWORK → IN REVIEW: findings F32–F41 settled
- 2026-12-28 — IN REVIEW → REWORK: review 5: 5 blocking findings (F42–F45, F51), four about reverted merges; two rework rounds used, needs a decision on them
- 2026-12-28 — plan amended inline: decision 10, a merged pull request counts as merged even when it was reverted (decided by the user, review findings F42, F43, F45 and F51)
- 2026-12-28 — REWORK → IN REVIEW: findings F42–F52 settled, revert detection removed
- 2026-12-28 — IN REVIEW → DONE: review 6 clean: F42–F52 closed, 2 fixed inline (F53, F54), 1 noted (F55); live check passed; not published yet
- 2026-12-28 — published with user approval: PR #119, awaiting the human merge; branch tidied into a1cf2a0, f819194, 44e4786 and 6786d21, the commits named in the review are on the local branch backup/T-158-before-tidy
- 2026-12-28 — merged to main (fbf05aa, https://github.com/codcod/pickle/commit/fbf05aa)
