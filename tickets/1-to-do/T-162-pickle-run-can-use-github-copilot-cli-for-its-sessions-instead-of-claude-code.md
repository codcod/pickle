---
id: T-162
title: pickle run can use GitHub Copilot CLI for its sessions instead of Claude Code
project: pickle
depends-on: []
spawned-by: []
impact: medium
complexity: medium-high
cost: M-L
---

# T-162 — pickle run can use GitHub Copilot CLI for its sessions instead of Claude Code

## Outcome

After this ships, a project whose team has GitHub Copilot but not Claude Code can work through its unattended
tickets with `pickle run`: you name the agent in `pickle.toml`, and the loop starts Copilot sessions. Projects that
name no agent keep running Claude Code.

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

### What Copilot CLI offers

Read from GitHub's documentation and `copilot --help` of version 1.0.117 on 2026-12-29. No session was run.

| the loop needs | Claude Code | Copilot CLI |
|---|---|---|
| one prompt, then exit | `-p` | `-p` |
| no permission prompts | `--permission-mode bypassPermissions` | `--allow-all`, with `--no-ask-user` |
| an outcome in a fixed shape | `--json-schema` | no equivalent found; `--output-format json` prints JSONL whose records the pages read do not describe |
| a spending limit | `--max-budget-usd` | `--max-ai-credits`: 1 credit is $0.01, minimum 30, and a response in progress may exceed it |
| a sign-in from the environment | `CLAUDE_CODE_OAUTH_TOKEN` | `COPILOT_GITHUB_TOKEN`, then `GH_TOKEN`, then `GITHUB_TOKEN`; a fine-grained token needs the "Copilot Requests" permission |
| the project's skill | `.claude/skills/` | `.github/skills/`, `.agents/skills/` or `.claude/skills/`; it also reads `AGENTS.md` |

### The hard part

- **The outcome.** The loop acts on one of six outcomes and must not guess one. Without a schema, the prompt has to ask for
  the outcome and the loop has to validate what comes back. A missing or malformed outcome is a failed attempt.
- **Service failure or failed attempt.** A rate limit or a failed sign-in must end the run without counting against the
  ticket (T-157 decision 9). For `-p`, the documentation describes a nonzero exit only for an interrupted run or an
  empty answer, so how Copilot reports these has to be observed.
- **The sign-in.** Copilot also accepts `GH_TOKEN`, but `gh` reads that variable too, so passing it into the sandbox could give
  sessions the GitHub access that the loop keeps from them. The manual should show `COPILOT_GITHUB_TOKEN` with
  a token that has no access to repositories.

### Open decisions for refinement

1. The name and place of the setting, for example `agent = "copilot"` in `[unattended]`. It must default to `claude`, and an
   unknown value must be refused.
2. How a Copilot session reports its outcome: a JSON object in its final answer, or a file or command that the loop
   reads. Try it with real sessions first; that needs a Copilot sign-in and spends credits.
3. What `--budget` means for Copilot: converted to credits and refused below the minimum, or refused altogether.
4. Whether the model can be chosen. Copilot offers models from several vendors, and brine has been tried only with
   Claude Code in the loop.

### Not in scope

- Agents other than these two. Two known cases do not justify a configurable command template.
- `pickle install --agent copilot`. Copilot reads `.agents/skills/` and `AGENTS.md`, which every install writes.
- The `umbrella` layout, and hosts other than GitHub.

### Couplings

- **T-156** (automatic merge) also adds keys to `[unattended]`. Its evidence, the T-154 replay, was measured with Claude
  Code, so refining whichever ticket comes second must settle whether `merge = "auto"` is allowed with Copilot.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-29 — created (TO DO). source: chat: user runs single phases with Copilot in WSL on a work computer, asked whether the whole process can run unattended there, and `pickle run` starts only Claude Code
