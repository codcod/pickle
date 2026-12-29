---
id: T-162
title: pickle run can use GitHub Copilot CLI for its sessions instead of Claude Code
project: pickle
depends-on: []
spawned-by: []
process: regular
impact: medium
complexity: medium
cost: M
---

# T-162 — pickle run can use GitHub Copilot CLI for its sessions instead of Claude Code

## Outcome

After this ships, a project whose team has GitHub Copilot but not Claude Code can work through its unattended
tickets with `pickle run`: `agent = "copilot"` in `pickle.toml` makes the loop start Copilot sessions. Projects that name
no agent keep running Claude Code.

## Description

`pickle run` starts every session as `claude -p … --output-format json --json-schema … --permission-mode
bypassPermissions`, and `[unattended]` has no key to change that. The design names this as a limit of version 1
(`tickets/design/2026-12-22-unattended-brine.md`, *Version 1 is limited*). The single-phase triggers
("implement ticket T-NNN, unattended") are plain instructions and are not tied to an agent, so only the loop is in scope.

### What assumes Claude Code today

- `internal/run/session.go`: `checkTools` requires `claude` in the sandbox (T-157 decision 12, which this ticket
  widens); `session` builds the command line; `readReply` reads the JSON that Claude Code prints.
- `internal/run/loop.go`: `Run` refuses to start unless origin has `.claude/skills/brine/SKILL.md`, and advises
  `pickle install --agent claude`.
- `docs/user-manual/concepts/lifecycle.adoc` (sandbox image and sign-in), `configuration.adoc` and the help text.

Selection, the clones, the lock, the checks of a session's work, project commands, pull requests and CI do not
depend on the agent and should not change.

### What Copilot CLI does

From GitHub's documentation, `copilot help` and small real sessions with version 1.0.117 on macOS on 2026-12-29. The
sessions used a tiny test skill, not brine, and ran outside a container.

| the loop needs | Claude Code | Copilot CLI |
|---|---|---|
| one prompt, then exit | `-p` | `-p` |
| no permission prompts | `--permission-mode bypassPermissions` | `--allow-all`, with `--no-ask-user` |
| an outcome in a fixed shape | `--json-schema` | nothing equivalent; asked for in the prompt, it came as asked in 2 of 2 sessions |
| a spending limit | `--max-budget-usd` | `--max-ai-credits`: 1 credit is $0.01, below 30 is refused, and one response may exceed it |
| a sign-in from the environment | `CLAUDE_CODE_OAUTH_TOKEN` | `COPILOT_GITHUB_TOKEN`, then `GH_TOKEN`, then `GITHUB_TOKEN`; a fine-grained token needs the "Copilot Requests" permission |
| the project's skill | `.claude/skills/` | `.agents/skills/`, among others; it also reads `AGENTS.md` |

`--output-format json` prints one record per line. The loop needs three types:

- `assistant.message`: the text is in `data.content`, which is empty when the message only calls tools.
- `session.error`: `data.errorType` and `data.message`. The schema in the package names the types `authentication`,
  `authorization`, `policy`, `quota`, `rate_limit`, `context_limit`, `query` and `session_limits` (credits used up).
- `result`: always the last record, with `exitCode` at the top level.

A record of a sub-agent carries a top-level `agentId`. A failed sub-agent leaves a `session.error` in a session that
itself succeeds with exit code 0 (observed), so such records must be skipped.

| case | exit | what was printed |
|---|---|---|
| success | 0 | messages, then `result` |
| no or wrong sign-in | 1 | only `result`; the reason is on stderr |
| no network | 1 | a few start records and `result`, no message; the reason is on stderr |
| unknown or unavailable model | 1 | `session.error` of type `query`, no message, `result` |
| flag refused, such as too few credits | 1 | nothing; the reason is on stderr |
| work done, but an empty last message | 1 | messages, `result`; "empty response" on stderr |
| SIGTERM | 143 | `abort`, `result` |

Not observed: a rate limit, a used-up credit limit, and a session in a container.

Three more things matter for the loop:

- **Copilot has a built-in GitHub MCP server that uses the sign-in token.** `--disable-builtin-mcps` switches it off.
- **`--secret-env-vars=NAME` hides a variable from the commands a session runs** (observed). Claude Code's token has no such protection.
- **Copilot picks a model itself unless told otherwise.** In the trial it picked `mai-code-2-flash`, a small one. It reads
  `COPILOT_MODEL` (observed).

### Not in scope

- Agents other than these two. Two known cases do not justify a configurable command template.
- `pickle install --agent copilot`. Copilot reads `.agents/skills/` and `AGENTS.md`, which every install writes.
- The `umbrella` layout, and hosts other than GitHub.

### Couplings

- **T-156** (automatic merge) also adds keys to `[unattended]`. Its evidence, the T-154 replay, was measured with Claude
  Code, so T-156 has to settle whether `merge = "auto"` is allowed with Copilot. Its Description says so.

## Implementation Plan

### 0. Feature branch (mandatory)

```
git fetch origin main
git checkout -b feat/T-162-copilot-in-pickle-run origin/main
```

Commit locally as you go. Ticket and board changes are committed on `main`, never on this branch. Do not push or open a
pull request without the user's approval.

### Prerequisite gate (hard)

- T-157 and T-158 are merged (both are).
- For the live check only, and only the user can provide them: a running Docker, a private throwaway GitHub repository, a
  fine-grained token with only the "Copilot Requests" permission, and a Copilot plan in which sub-agents work and a
  capable model is available. On the account of the trial, a sub-agent failed with `model_not_supported`. The rest of the ticket can be
  built and tested without them.

### Confirmed design decisions (do not deviate without asking)

1. **The setting is `agent` in `[unattended]`, with the values `"claude"` and `"copilot"`.** Decided by the user on
   2026-12-29 over a flag of `pickle run`. An absent key means `claude`. Any other value is refused when `pickle.toml` is
   loaded, with both legal values in the message.
2. **A Copilot session reports its outcome as a JSON object on the last line of its last message.** Decided by the user on
   2026-12-29 over a hidden pickle command. The loop accepts only the six known outcomes. Anything else is a failed
   attempt with the reason `reported no outcome`; the loop never infers one.
3. **`--budget` is converted to credits, 100 per dollar, and less than $0.30 is refused before any session starts.** Decided
   by the user on 2026-12-29 over refusing the flag.
4. **There is no setting for the model.** Decided by the user on 2026-12-29. The manual shows `COPILOT_MODEL` in the
   `sandbox` line and warns that Copilot may otherwise pick a small model.
5. **Copilot sessions get no GitHub access from the loop.** `--disable-builtin-mcps` is always passed, and
   `--secret-env-vars` names the three variables that Copilot takes a token from. The manual shows only `COPILOT_GITHUB_TOKEN`,
   because `gh` reads the other two.
6. **An error ends the run only when it says nothing about the ticket.** This applies T-157 decision 9 to Copilot; Task 3 has the
   rules. Otherwise a rate limit would hold the whole backlog, or one bad ticket would stop every run.
7. **T-157 decision 12 now reads: the sandbox must contain the configured agent, `git` and the same `pickle` version.** The other
   agent is not required.
8. **Two agents, no general mechanism.** No command template in `pickle.toml`, and no Go interface: a struct with the fields that
   differ is enough.

### Tasks

#### Task 1 — The `agent` key

In `internal/config/config.go`:

- Constants `AgentClaude` and `AgentCopilot`, a field `Agent string` with the tag `toml:"agent"` in `Unattended`, and a
  method `AgentName()` that returns `claude` for an empty value, like `ProcessName`.
- `Validate`: refuse any other value, in the style of the `merge` error.
- `Render`: write `agent` only when it is set, so that `pickle project add` keeps it and does not add it.

Tests: rows for absent, both values and an unknown one in `TestUnattendedSection`, with the round trip.

#### Task 2 — Start the configured agent

In `internal/run/session.go`, describe each agent in one struct: its command, the path of its skill, how to build its
arguments, and how to read its output. `session`, `checkTools` and the skill check in `loop.go` use it.

- Claude Code: arguments, skill path and messages stay exactly as they are.
- Copilot, after `pickle supervise <permit>`:

  ```
  copilot -p <prompt> --output-format json --allow-all --no-ask-user --trust-folder --no-auto-update
    --disable-builtin-mcps --secret-env-vars=COPILOT_GITHUB_TOKEN,GH_TOKEN,GITHUB_TOKEN [--max-ai-credits N]
  ```

- Its prompt is the trigger on a line of its own, as for Claude Code, then an empty line and the request for the outcome.
  Take the explanation of the outcomes out of `replySchema` into a constant that both use.
- Its skill is `.agents/skills/brine/SKILL.md` (`install.SkillDir`, or a literal as today if importing it makes a cycle).
  When it is missing on the base branch, advise `pickle install`, without `--agent claude`.
- `N` is `math.Round(budget * 100)`. In `Run`, after the first `prepare` and before `lockRemote`, refuse a budget above 0
  whose `N` is below 30 when the agent is `copilot`, and name the minimum in dollars. Claude Code still takes any budget.

#### Task 3 — Read Copilot's output

A function beside `readReply` with the same parameters and results. Every text it returns goes through `mask`, as there. Skip
records that have an `agentId`, and record types it does not know. Then the first rule that applies decides:

1. There is no `result` record: an error that ends the run, with the end of stderr.
2. `exitCode` is 0: take the last non-empty `data.content`, and in it the last line that starts with `{`. If it is a JSON object
   with a known outcome, that is the reply; `stopped` is a failed attempt, as for Claude Code. Otherwise `reported no outcome`.
3. The last `session.error`, unless an `assistant.message` follows it, decides by its `errorType`:
   - `session_limits`: failed attempt, `used up its budget`.
   - `context_limit` or `policy`: failed attempt with its message.
   - `authentication`, `authorization`, `quota` or `rate_limit`: an error that ends the run, with its message.
4. There is no `assistant.message` record: an error that ends the run, with the message of the last `session.error`, or else the
   end of stderr. This covers a wrong sign-in, no network and an unavailable model.
5. Otherwise: failed attempt, `ended with an error`, with the same text.

A timeout and Ctrl-C are handled before the output is read, so they need nothing here.

#### Task 4 — Tests in `internal/run`

- A table like `TestReadReply` with one case per row of the case table in the Description, one per `errorType` in Task 3, and:
  an unknown outcome, text before the JSON line, a code fence around it, a failed sub-agent in a session that succeeds, a
  sub-agent's message after the main agent's last one, and a secret in the summary that must come out masked.
- The exact arguments for both agents, with and without a budget. Claude Code's are the ones of today.
- A test beside `TestRun`, whose parallel cases share one stand-in for `claude`: a project with `agent = "copilot"` goes from READY to a certified pull request. The stand-in is `fakeClaude` with
  an `end` that prints an `assistant.message` and a `result` record. In that case the stand-in for `claude` fails, which proves that
  it is not needed. Further cases: the skill is missing, a budget of 0.29 is refused with no session started and no lock
  left on the origin, and a rate limit ends the run without a `run:` line.

### Acceptance test

Build first, then run the other three at the same time; all must be clean:

```bash
just build
just test
just lint
just docs-check
```

Then, from the repository root, this script must end with `ALL OK`:

```bash
set -eu
D=$(mktemp -d); cp pickle "$D/pickle-test"; cd "$D"
git init -q -b main demo; cd demo
../pickle-test install --in-tree --project demo >/dev/null
cp pickle.toml base.toml
with() { { cat base.toml; printf '\n[unattended]\nsandbox = ["env"]\n%s\n' "$1"; } > pickle.toml; }
for a in '' 'agent = "claude"' 'agent = "copilot"'; do
  with "$a"; ../pickle-test run --dry-run | grep -q 'next: nothing to do'
done
with 'agent = "codex"'
if ../pickle-test run --dry-run 2>err.txt; then echo "codex was accepted"; exit 1; fi
grep -q codex err.txt; grep -q claude err.txt; grep -q copilot err.txt
echo "ALL OK"
```

**Live check**, once, with what the prerequisite gate lists. It spends Copilot credits.

1. Build the manual's Copilot image with a Linux build of this branch's `pickle` in it, with the same version stamp as the host
   binary.
2. In the throwaway project, file one small unattended ticket and run `pickle-test run --max-tickets 1 --budget 10`.
3. Expect no probe warning, sessions that follow the brine skill and report their outcomes, and a certified pull request or a hold
   with a sensible question.
4. Run it again on a second ticket with `--timeout 1m`: the attempt is recorded, and `docker ps` shows no container.
5. Run it with a wrong token: the run ends with exit code 1, and no `run:` line is added.

If the user cannot provide the prerequisites, ask before moving on, and record in the ticket what stays unverified.

### Docs update (mandatory when user-facing)

- `docs/user-manual/configuration.adoc`: the `agent` key; the sandbox must contain the configured agent.
- `docs/user-manual/concepts/lifecycle.adoc`, § *Running the loop*: what differs for Copilot, next to the example for Claude Code:
  - the image installs `@github/copilot`, and the `sandbox` line passes `COPILOT_GITHUB_TOKEN` and `COPILOT_MODEL`;
  - the token has only the "Copilot Requests" permission, and why not to pass `GH_TOKEN`;
  - the warning about small models, and that the plan must allow the model for sub-agents too;
  - Copilot adds a `Co-authored-by` trailer to commits unless `includeCoAuthoredBy` is `false` in its settings.
- `docs/user-manual/cli-reference.adoc`, § `pickle run`: `--budget` with Copilot (conversion, minimum, may be exceeded), and the exit
  codes, which name only Claude today.
- `CHANGELOG.md`, `[Unreleased]`, `Added`: one entry for `agent` with `(T-162)`.
- On `main`: `tickets/design/2026-12-22-unattended-brine.md`, *Version 1 is limited*: Copilot CLI is now possible as well.
- Nothing in `skill/` changes: the triggers are the same for both agents.

### Finish (mandatory)

1. Acceptance test green, and build, test, lint and docs checks clean.
2. Docs updated, and `graphify update .` run.
3. Write a summary: files touched, decisions made, anything deferred, and the result of the live check.
4. Tidy the branch into a few atomic commits, for example `feat(config): choose the agent of pickle run (T-162)` and
   `feat(run): run sessions with GitHub Copilot CLI (T-162)`. No attribution trailers.
5. Do not push. Move the ticket to `4-in-review/` from `main`.

## Review

Round 1, 2026-12-29, of d457c00. Verdict: one blocking finding, so rework.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | An error that Copilot recovered from still decides how the session ended. `readCopilotReply` keeps the last `session.error` although the session went on. After a recovered `rate_limit`, a later exit 1 for another reason ends the whole run with the old message, instead of recording one failed attempt with the real reason. | Reproduced in a scratch copy: a message, `session.error` `rate_limit`, two messages, `result` 1 gives `copilot reported an error: MSG rate_limit`. Copilot's schema (1.0.117) says that a `rate_limit` error can be followed by a switch of the model, which the setting `continueOnAutoMode` (off by default) makes automatic. Task 3 prescribes "the last `session.error` decides"; no confirmed decision does. | Forget the error when a message of the main agent follows it. Amend Task 3. |
| F2 | non-blocking | docs-gap | fixed inline | The manual and a comment said that the loop hides the token from a session's commands. `--secret-env-vars` only takes it out of their environment. | A command under `pickle supervise` with its own environment cleaned read a dummy token from the parent with `ps -Eww` (macOS). `copilot help` says "remove from shell and MCP server environments". | 67eea75 |
| F3 | non-blocking | docs-gap | fixed inline | A connection lost after the first message counts as a failed attempt (Task 3, rule 5, accepted at pickup), but the manual said that such errors end the run uncounted. | Reproduced: a message, then `result` 1, gives a failed attempt. `cli-reference.adoc`, § Exit codes. | 67eea75 |
| F4 | non-blocking | spec-unclear | fixed inline | The manual did not say where `includeCoAuthoredBy` belongs. The user's own `~/.copilot` is not in the container. | `lifecycle.adoc`, § Running the loop with GitHub Copilot; `copilot help config`. | 67eea75 |
| F5 | non-blocking | docs-gap | fixed inline | The exit codes did not list the refusal of a `--budget` below Copilot's minimum. | `cli-reference.adoc`, § Exit codes; `loop.go`, `Run`. | 67eea75 |
| F6 | non-blocking | test-gap | noted | No test of `Run` shows that Claude Code still takes a budget below $0.30. Only the arguments are tested. | Removing the check for the agent in `loop.go` breaks no test (scratch copy). | One case of `TestRun` with `Budget = 0.29`. |

Dispositions: 4 fixed inline (F2, F3, F4, F5), 1 noted (F6), 0 folded, 0 new tickets.
cost: estimated M, actual M

**Unverified, by the user's decision of 2026-12-29 (the live check was not run):**

- a real Copilot session that follows the brine skill
- the outcome line with the final prompt
- the image in the manual
- a timeout in a container
- a wrong token from end to end
- whether `--secret-env-vars` also covers hooks of the repository

Checklist, round 1:

- [x] Reviewer independence (step 0): delegated to a fresh sub-agent, because this session wrote the branch. No finding of it was discarded
- [x] In-tree stale-branch check (step 0a): `pickle doctor` clean
- [x] Implementation audit: every task and decision met; build, test, lint and the acceptance script green. `just docs-check` fails on this machine on an unchanged `main` too (`racc` lacks its native extension) and is green with `racc` from a scratch directory
- [x] Correctness hunt (step 3): the host's code-review tool, run by the top-level session; angle 7 separately by the delegated reviewer. One of the tool's four findings was discarded: a `policy` error before any message should end the run. The codes the schema names for it, `misalignment_policy_violation` and `cyber_policy`, are about content, so the ticket is the likely cause and decision 6 wants a failed attempt. How Copilot reports an organisation's block was not observed
- [x] Consistency audit (step 4)
- [x] Documentation audit (step 4a): coverage complete after F2 to F5
- [ ] Docs-readability pass (step 4b): with the re-review
- [x] Findings recorded with severity, class and disposition; summary and cost lines present
- [x] Ticket moved to `5-rework/`
- [ ] Steps 7 to 9: after the re-review

### Rework fix record — round 1 (commit 6bd4721)

- F1: `readCopilotReply` forgets an error when a message of the main agent follows it. Two cases in
  `TestReadCopilotReply`; the first fails without the fix. Task 3, rule 3 is amended to say so.
- Build, test, lint, docs checks and the acceptance script are green (`docs-check` with `racc` from a scratch directory).

### Round 2 — scoped re-review of 67eea75 and 6bd4721

F1 to F5 are closed. One new finding:

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F7 | non-blocking | correctness | noted | A session that recovers from a rate limit and then finishes its phase counts as a failed attempt, with an empty reason, because Copilot exits 1 after every terminal `session.error`. | Reproduced on our side: a message, `rate_limit`, a message with a `done` line, `result` 1 and an empty stderr give `ended with an error: `. Copilot's side is unreproduced (it needs a real rate limit) and traced in `cli-main.js` 1.0.117: the headless run sets `hasError` and never resets it. The same file passes `continueOnAutoMode` only to interactive sessions, so `pickle run` probably never sees a recovered error; the native part was not checked. If it does, the work is repeated or held, never certified wrongly. | If it is ever seen: accept a valid outcome on exit 1 when every error was recovered from (Task 3, rule 2). |

That trace was not known in round 1. It means that F1 was probably unreachable as well; its fix stays, since it is right either way.

Dispositions, both rounds: 4 fixed inline (F2 to F5), 2 noted (F6, F7), 0 folded, 0 new tickets.
cost: estimated M, actual M

Checklist, round 2:

- [x] Reviewer independence (step 0): delegated to a fresh sub-agent. No finding discarded
- [x] In-tree stale-branch check (step 0a): `pickle doctor` clean
- [x] Implementation audit: the diff that closed the findings was read; build, test, lint, docs checks and the acceptance script green (`docs-check` with `racc` from a scratch directory). The hold answer was carried out: no live check, and the unverified list above stands
- [x] Correctness hunt (step 3): one pass over all eight angles by the delegated reviewer, no sub-agents
- [x] Consistency audit (step 4) and documentation audit (step 4a)
- [x] Docs-readability pass (step 4b): a fresh read-only sub-agent. 10 suggestions, every quote verified; 0 discarded as fabricated, 0 as outside the diff. They await the user's approval
- [x] Findings recorded; ticket moved to `6-done/`
- [x] Governing documents (step 7): the design note names Copilot CLI since the implementation
- [x] Impact sweep (step 8): only T-156 is concerned, and its Description already carries the coupling
- [x] Commits and pull request approved by the user (step 9), with all 10 wording suggestions applied. The branch was tidied into bb80103 and 58703cd; the commits named above are on the local branch `backup/T-162-before-tidy`

## History

- 2026-12-29 — created (TO DO). source: chat: user runs single phases with Copilot in WSL on a work computer, asked whether the whole process can run unattended there, and `pickle run` starts only Claude Code
- 2026-12-29 — TO DO → READY: plan complete; four decisions by the user, Copilot's output and failures tried with real sessions
- 2026-12-29 — plan amended inline: the budget minimum applies to Copilot only, because Claude Code accepts less today; the Copilot loop cases get a test of their own, because the cases of `TestRun` share one stand-in for `claude`
- 2026-12-29 — READY → IN DEVELOPMENT: picked up; applicability gate passed without blocking findings
- 2026-12-29 — implemented on `feat/T-162-copilot-in-pickle-run` at d457c00 (local, not pushed): `agent` in `internal/config`, both agents described by one struct in `internal/run/session.go`, tests in `internal/run/copilot_test.go`, the manual and the changelog. Build, test, lint, docs checks and the acceptance script are green; `docs-check` needed a compiled `racc` gem in a scratch directory, because this machine's Ruby fails it on an unchanged `main` too. Decided at pickup: a connection lost after the first message counts as a failed attempt (Task 3, rule 5), and the agent, skill and budget are checked at startup only
- 2026-12-29 — the live check was not run: no Docker daemon, no `COPILOT_GITHUB_TOKEN`, and it spends credits. Unverified: a real Copilot session that follows the brine skill, the outcome line with the final prompt, the image in the manual, a timeout in a container, and a wrong token from end to end
- 2026-12-29 — IN DEVELOPMENT → READY: held: The live check needs you: Docker, a throwaway GitHub repository, a "Copilot Requests" token, and credits. Run it now and answer with the result, or review without it and leave it recorded as unverified? Recommended: run it first, since no real Copilot session has run the flow.
- 2026-12-29 — hold answered: "The live check needs you: Docker, a throwaway GitHub repository, a "Copilot Requests" token, and credits. Run it now and answer with the result, or review without it and leave it recorded as unverified? Recommended: run it first, since no real Copilot session has run the flow." — review without the live check, record it as unverified
- 2026-12-29 — READY → IN DEVELOPMENT: continued on the existing branch after the answer; the live check stays unverified by the user's decision
- 2026-12-29 — IN DEVELOPMENT → IN REVIEW: acceptance green; live check not run, recorded as unverified
- 2026-12-29 — IN REVIEW → REWORK: 1 blocking finding (F1); 4 fixed inline, 1 noted
- 2026-12-29 — plan amended inline: Task 3, rule 3 ignores a `session.error` that a message follows, because Copilot can recover from a rate limit and go on (F1)
- 2026-12-29 — REWORK → IN REVIEW: findings fixed
- 2026-12-29 — pending publish: the branch is tidied into two commits (bb80103, 0927eaa) and waits for the user's approval to push
- 2026-12-29 — IN REVIEW → DONE: review clean after 1 rework round: 4 fixed inline, 2 noted; live check unverified by the user's decision
- 2026-12-29 — published: approved by the user, pushed as bb80103 and 58703cd, https://github.com/codcod/pickle/pull/120
- 2026-12-29 — merged to main (9117711, https://github.com/codcod/pickle/commit/9117711)
