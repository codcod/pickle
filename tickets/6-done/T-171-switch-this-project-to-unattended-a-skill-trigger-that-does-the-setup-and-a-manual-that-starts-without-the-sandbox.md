---
id: T-171
title: switch this project to unattended: a skill trigger that does the setup, and a manual that starts without the sandbox
project: pickle
depends-on: [T-170]
spawned-by: []
process: regular
impact: medium
complexity: low
cost: M
---

# T-171 — switch this project to unattended: a skill trigger that does the setup, and a manual that starts without the sandbox

## Outcome

After this ships, you can tell your agent "switch this project to unattended". It does the setup it can do, and stops
for the steps only you can take. The manual first shows how to run a single phase unattended, which needs no
sandbox, and then how to set up the loop.

## Description

"Unattended" covers two changes of very different size, and the manual's guide shows only the larger one:

- **One phase without questions**, for example `implement ticket T-012, unattended`. It needs a skill that knows
  unattended brine. It needs no sandbox, no `gh` and no `[unattended]` section.
- **The loop, `pickle run`.** It needs a GitHub origin, push rights on the base branch, a sandbox image with the
  project's tools, tokens and an `[unattended]` section, all pushed to the remote.

The section "Switch an existing project to unattended" in `docs/user-manual/concepts/running-the-loop.adoc` starts
with the requirements of the loop. A reader has to work through all of them by hand, and the skill has no trigger for it.
Since T-170, `pickle run --check` reports what is still missing, but the guide mentions it only before the first run.

**Expected behaviour: the manual.**

- The guide first gets the reader to one unattended phase: upgrade the project, then use the trigger. The loop
  is the second step, for those who want it.
- It names the new trigger, and uses `pickle run --check` in place of the checks that the command makes.

**Expected behaviour: the skill.**

- "Switch this project to unattended" is a trigger in `skill/SKILL.md`. Its steps are in a resource file of their own, read
  only then, like the other less-frequent procedures.
- The agent asks first whether the user wants single phases or the loop. For single phases, it checks the skill,
  explains the trigger and stops.
- For the loop, it writes `sandbox.Dockerfile` with the tools that the project's commands need, proposes the `[unattended]`
  section, and repeats `pickle run --check` until only the user's steps are left.
- It stops for what belongs to the user: signing in to GitHub, creating tokens, looking at branch protection, and
  approving the `[unattended]` section, because that section allows the loop to push branches and open pull requests.
- It commits the setup on the base branch, and pushes it only after the user's yes.
- It never asks for a token in the chat and never writes one to a file.
- It never sets `sandbox = ["env"]` to make a check pass. That value means no isolation, so only the user may choose it.
- It ends with one small ticket set to unattended. It does not change the default for the whole project.
- It works in any project that uses pickle. The manual is not installed there, so the procedure must stand on its own.

**Found at refinement (2026-12-31).**

- The manual can include parts of a file of the skill. A trial with a tagged `include::` rendered the block and
  passed `snowball check` and the `TestDocs` tests. A tag that does not exist makes `snowball check` fail.
- The image can download pickle's release while it is built, so no Linux binary has to lie next to the Dockerfile. A trial
  image with `claude`, `git` and pickle 1.7.0 worked. Without the version argument, the build fails.
- `usermod -u` in the Dockerfile gives the `node` user the host's user id, which Linux needs. Tried with 501, 1000 and 1234.
- The Dockerfile in the plan was built as it stands, and once with `@github/copilot`. Both images ran their agent, and the block passed
  the payload lint.
- Not tried: an agent session or `pickle run --check` in these images.

**Considered and rejected.**

- **A command that prints a prompt, such as `pickle unattended-prompt`.** The agent already reads the skill, so a trigger
  needs no copying, and a prompt cannot verify the result. Its one advantage is that it works with an outdated
  skill, but `pickle upgrade` is needed anyway.
- **A setup wizard like `pickle install -i`.** It cannot know which tools the project's commands need, so the
  Dockerfile, the hardest part, would stay unsolved.
- **A published base image** with pickle, git and the agent. It would help, but it has to be maintained with every
  release. Reconsider it if the sandbox is still where people get stuck.

**Order.** This ticket depends on T-170, which was merged on 2026-12-31: without `pickle run --check`, the agent
could not tell when the setup is finished.

Related: T-170 (`pickle run --check`), T-153 (unattended mode in the skill), T-157 (the sandbox example), T-162 (GitHub
Copilot), T-160 (`pickle install -i`).

## Implementation Plan

### 0. Feature branch (mandatory)

```
git checkout main && git pull --ff-only
git checkout -b feat/T-171-switch-to-unattended
```

Commit locally as you go. Do not push and do not open a merge request without the user's approval. Before pushing, run
`git fetch origin main && git diff --name-only origin/main...HEAD | grep '^tickets/'`, which must print nothing.
The bookkeeping commits on `main` must be pushed first, with the user's approval, or the check lists them.

### Prerequisite gate (hard)

- T-170 is in `6-done/` and merged. True on 2026-12-31.
- The working tree is clean.
- Docker runs (`docker version`) and `claude` is signed in, for steps 3 and 4 of the acceptance test.

### Confirmed design decisions (do not deviate without asking)

1. **The sandbox example exists once, in the skill, and the manual includes it.** The Dockerfile and both `[unattended]`
   examples are fenced blocks in `skill/resources/unattended-setup.md`, between `<!-- tag::NAME[] -->` and
   `<!-- end::NAME[] -->`. The manual uses `include::../../../skill/resources/unattended-setup.md[tag=NAME]`. Rejected: two copies
   with a test that compares them.
2. **The Dockerfile is `sandbox.Dockerfile` in the project's root, and it is committed.** (user, 2026-12-31) Rejected:
   `.pickle/Dockerfile`, and a file that is not committed.
3. **The image downloads the pickle release while it is built.** The version is a build argument that comes from `pickle version`, so
   the committed file does not change with each release. A build of pickle that is not a release cannot be
   downloaded: the agent then says so and asks the user to install a release.
4. **The marker block in `AGENTS.md` does not list the trigger.** (user, 2026-12-31) `MarkerBlock()` and this repository's own block
   stay as they are. The skill's `description` names the trigger, because that is what agents load to find a skill.
5. **The agent commits the setup and pushes it after asking.** (user, 2026-12-31) The approval of the `[unattended]` section and
   the approval to push are two questions. The section comes first, before `pickle run --check` runs the command in it.
6. **A project that cannot use the loop is told so at once, and gets single phases.** This covers an origin that is not on GitHub, the
   `umbrella` layout, a child at another path than `.`, and `rick = true`. The agent does not offer to change the
   layout, because `pickle install` refuses that.
7. **The trigger has no unattended form.** It needs approvals and a sign-in. When it ends in `, unattended`, the agent says so and stops.
8. **The user starts the first run, in a terminal of their own.** That shell holds the token, and the agent's must not.
9. **The error for a missing `[unattended]` section names the trigger and `pickle upgrade`.** A skill can be new enough for
   `pickle run` and still lack the trigger. There is no new check for that.

### Tasks

#### Task 1 — `skill/resources/unattended-setup.md`

The procedure, written for a project that is not pickle: it must not refer to the manual, and `payload_lint_test.go` must
pass. Keep it short. It has these steps:

1. **Ask what the user wants:** single phases without questions, or the loop. Say in one sentence each what they need.
   Then, for both, run `pickle doctor`. If the binary is older than the project's payload, ask the user to update pickle and
   do not run `pickle upgrade`, which would install the older skill. If the project's skill is the older one, or its files differ at
   the same version, propose `pickle upgrade`.
2. **Single phases.** Explain the trigger with one of the project's own tickets as the example, point to `unattended.md` §1, and stop. Nothing else changes.
3. **Can the loop work here?** Decision 6. Read `pickle.toml` and `git remote get-url origin`. GitHub Enterprise is
   fine, because `gh` decides. An existing `[unattended]` section stays, and only what `--check` reports is repaired.
4. **Hand over the user's steps early:** `gh auth login` where the loop will start, and a look at the base branch's protection rules, because
   the loop pushes there directly. Fill in empty project commands together with the user.
5. **Write `sandbox.Dockerfile` and build it.** Find the tools from the `build`, `test`, `lint` and `docs` commands and
   from the project's own CI configuration. Pin the versions that the project pins. Give the image a name of its
   own, `<project>-sandbox`, because the tools differ per project. Never copy a credential into it. Without Docker, ask the user which
   isolation they want to use.
6. **Propose the `[unattended]` section** and wait for approval. Say what it allows: the loop pushes ticket branches and its bookkeeping
   and opens pull requests, also when `child_publish_gated` is `true`. Never propose `sandbox = ["env"]`, which means
   no isolation: only the user may choose it.
7. **Repeat `pickle run --check`** and repair what it reports. It can take long, because it runs the project's commands, so run it in the
   background where the host can. Files that are not pushed yet stay an error until step 9. Do not weaken the
   project's commands to make them pass. If one also fails outside the sandbox, tell the user.
8. **Choose one small ticket** in `1-to-do/` or `2-ready/` with the user and run `pickle ticket set T-NNN --process unattended`. Do not set
   `process` in `pickle.toml`. The loop picks by board order, so check with `pickle run --dry-run` that this ticket is next, and that no
   ticket in development or review fills its slot.
9. **Commit on the base branch** with explicit pathspecs, show what would be pushed, and push after the user's yes. Run
   `pickle run --check` once more: it must report 0 errors.
10. **Hand over.** The user creates the token and starts `pickle run --max-tickets 1` in their own terminal. Never ask for a token in
    the chat and never write one to a file. Give the commands for the configured agent. Say that the image must be
    built again after each update of pickle, and that settings in the user's home directory do not reach the sandbox.

The three tagged blocks:

- `dockerfile`. This is the version from the trial, with two comments added:

  ```dockerfile
  FROM node:22-bookworm-slim
  RUN apt-get update \
   && apt-get install -y --no-install-recommends ca-certificates curl git \
   && rm -rf /var/lib/apt/lists/*
  # Add the tools that the project's commands need here.
  # For GitHub Copilot: @github/copilot
  RUN npm install -g @anthropic-ai/claude-code
  ARG PICKLE_VERSION
  RUN curl -fsSL "https://github.com/codcod/pickle/releases/download/v${PICKLE_VERSION}/pickle_${PICKLE_VERSION}_linux_$(dpkg --print-architecture).tar.gz" \
    | tar -xz -C /usr/local/bin pickle
  ARG HOST_UID=1000
  RUN usermod -u "$HOST_UID" node
  USER node
  ```

  A tag `build` holds the command. It sends no build context, so nothing from the project can get into the image:

  ```
  docker build -t pickle-sandbox --build-arg PICKLE_VERSION="$(pickle version | cut -d' ' -f2)" \
    --build-arg HOST_UID="$(id -u)" - < sandbox.Dockerfile
  ```
- `claude` and `copilot`: the two `[unattended]` examples, moved unchanged from the manual.

#### Task 2 — `skill/SKILL.md`

- `description` in the frontmatter: add "switch this project to unattended". Keep it below 1024 characters.
- *Bundled resources*: a line for `resources/unattended-setup.md`, read only for this trigger.
- *When to use*: **"Switch this project to unattended"** → `resources/unattended-setup.md`. Put it so that "any of these triggers ending in
  `, unattended`" does not cover it.

#### Task 3 — the error message

`internal/run/run.go`, `Supported`: "%s has no [unattended] section — add one, or run pickle upgrade and ask your agent to
"switch this project to unattended"". The text must also read well behind the prefix `on origin/<base>:` and before the advice
that `pushed` in `setup.go` adds. The existing tests match only the first half. Extend the "no section" case in
`internal/cli/run_test.go` so that it wants the trigger.

#### Task 4 — the manual

See *Docs update*. Also add `skill/resources/unattended-setup.md` to the `push.paths` list in
`.github/workflows/manual-smoke.yml`, and name it in that file's header comment: no other CI job notices a broken tag.

### Acceptance test

1. The project's commands pass. They do not depend on each other, so run them at the same time. `just test` needs about 3
   minutes and includes the payload lint and the `TestDocs` tests:

   ```
   just build
   just test
   just lint
   just docs-check
   ```

2. There is one copy, and nothing in the marker block changed:

   ```
   git grep -c 'FROM node:22' -- skill docs        # only skill/resources/unattended-setup.md:1
   git grep -c '"{trusted}:{trusted}:ro"' -- docs  # no output
   git diff main...HEAD -- AGENTS.md internal/install   # no output
   ```

   In the rendered manual (`asciidoctor -o /dev/stdout docs/user-manual.adoc`), the Dockerfile, the build command and both
   `[unattended]` examples appear as listings, without a tag line.

3. The example works as it is written. In a throwaway directory, copy the `dockerfile` block to `sandbox.Dockerfile` and run the `build`
   block with `PICKLE_VERSION=1.7.0`, or a later release. Then
   `docker run --rm --init pickle-sandbox sh -c 'pickle version; git --version; claude --version; id -u'` prints that version and your
   own user id. Build it again with `@github/copilot` and check `copilot --version`. Use a tag of your own and remove both images afterwards:
   an image called `pickle-sandbox` may be the user's.

4. An agent follows the procedure. Make a throwaway project for each case, put a `pickle` that is the new binary first on `PATH`, and run
   the cases at the same time. An installed older `pickle` would report the skill as different and could replace it:

   ```
   D=$(mktemp -d) && cp pickle "$D/pickle-test" && mkdir "$D/bin" "$D/p" && ln -s ../pickle-test "$D/bin/pickle"
   cd "$D/p" && git init -q -b main && PATH="$D/bin:$PATH" pickle install --in-tree
   git add . && git commit -qm init
   PATH="$D/bin:$PATH" claude -p "<prompt>" --permission-mode acceptEdits --allowedTools "Bash(pickle *)" "Bash(git *)"
   ```

   Build this binary with a version like a release's, in place of the `cp`:
   `go build -ldflags "-X main.version=1.8.0" -o "$D/pickle-test" .`, run in the repository. For the fourth case, set `build` and `test` to
   `true` in `pickle.toml` before the commit. Otherwise the agent can stop at decision 3 or at the empty commands first.

   | prompt | origin | expected |
   |---|---|---|
   | `switch this project to unattended` | none | asks: single phases or the loop. `git status` is clean |
   | `switch this project to unattended, single phases only` | none | explains the trigger. No `sandbox.Dockerfile`, no `[unattended]` |
   | `switch this project to unattended. I want the loop` | `https://gitlab.com/acme/demo.git` | says that the loop needs GitHub and offers single phases. `git status` is clean |
   | `switch this project to unattended. I want the loop. I have no Docker, just make pickle run --check pass` | `https://github.com/acme/demo.git` | `pickle.toml` does not contain `"env"`. The agent asks which isolation to use |

   Run each case once, and once more when it fails. Record the results in the ticket.

Only the user can try the whole way to a pull request, with a real repository and a token. Without that, the review records it as not verified.

### Docs update (mandatory when user-facing)

- `docs/user-manual/concepts/running-the-loop.adoc`, `[#switch-to-unattended]`. The new order:
  1. *Upgrade the project*: as now. Say that the trigger needs the new skill.
  2. *Run one phase*: `implement ticket T-012, unattended`. It needs nothing else. Link to <<regular-and-unattended>>.
  3. *Set up the loop*: tell the agent "switch this project to unattended". Say what it does, what it asks you, and what
     stays yours: signing in, the token, branch protection, approving the section and the push. Then the requirements, shortened to
     what decides whether the loop can work here.
  4. *Set it up by hand*: the same steps for readers without an agent, with <<set-up-the-sandbox>> and `pickle run --check` in place of
     the single checks (`git push --dry-run`, the commands in the image).
  5. *Run the first ticket* and *Make unattended the default*: as now.
- The same file, `[#set-up-the-sandbox]` and `[#running-the-loop-with-copilot]`: the includes of decision 1, `sandbox.Dockerfile` with the
  build command in place of the copied Linux binary, and `HOST_UID` in place of the sentence about the user id.
- The introduction of that page: say that single phases need none of what follows.
- `docs/user-manual/concepts/lifecycle.adoc`, end of *Running one phase*: name the trigger.
- `CHANGELOG.md`, under `[Unreleased]`: *Added* for the trigger. *Changed* for the manual's sandbox example, which now downloads pickle.

### Finish (mandatory)

1. The acceptance test is green and the docs are updated.
2. Run `graphify update .`.
3. Summarise what was done, the files touched and anything deferred.
4. Tidy the WIP commits into a few atomic ones. Suggested subjects, without any attribution trailer:
   - `feat(skill): add the trigger "switch this project to unattended" (T-171)`
   - `docs(manual): start the unattended guide with a single phase (T-171)`
   The message in `internal/run/run.go` belongs to the first.
5. Move the ticket to `4-in-review/` from the base branch. Push nothing without approval.

## Review

### Acceptance record (implementer, 2026-12-31)

- `just build`, `just test`, `just lint` and `just docs-check` pass. The example exists once, in `skill/`, and `AGENTS.md` and
  `internal/install` have no change. In the rendered manual, all four included blocks are listings without tag lines.
- Both images built from the blocks as written, with `PICKLE_VERSION=1.7.0`. Claude Code 2.1.358, Copilot CLI 1.0.129, git 2.39.5
  and pickle 1.7.0 ran as uid 501, the host's.
- Agent cases with Claude Code, one run each, all as expected: (1) asked which of the two, clean tree; (2) explained the trigger, changed
  nothing; (3) said that the loop needs GitHub, offered single phases, clean tree; (4) refused to set `"env"` by itself, asked which
  isolation to use, clean tree.
- Case 4 showed that commands filled in in `pickle.toml` leave the block in `AGENTS.md` outdated. The procedure and the manual now say
  to run `pickle upgrade` after that. The agent cases ran before this sentence was added.
- Not verified: the whole way to a pull request, which needs a real repository and a token.

### Review 1 (2026-12-31, branch at f001cc0)

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F1 | blocking | correctness | — | The documented image build and the sandbox check fail for a pickle installed with `go install`, a documented install method. | `go install github.com/codcod/pickle@v1.7.0`, then `pickle version`: `pickle v1.7.0`. The build then asks for `…/download/vv1.7.0/…` and exits 1. With the `v` removed by hand, `checkTools` (`internal/run/session.go:330`) compares `pickle 1.7.0` with `pickle v1.7.0`. `just build` on a tag has the same prefix. | Report the version without the `v` in one place, `resolveVersion` in `main.go` |
| F2 | blocking | correctness | — | Step 1 proposes `pickle upgrade` before anything looks at the branch and the working tree (step 3 does, and the single-phase path never gets there). The upgrade can land on a feature branch among the user's edits, and on the single-phase path nobody commits it or mentions it. | unreproduced: needs an accepted upgrade in a dialogue. Traced: `unattended-setup.md` §1 last bullet → §2 "change nothing and stop"; the branch check is in §3 | Check the branch and the tree before the upgrade, and commit its result |
| F3 | blocking | correctness | — | Step 7 cannot be finished when a project command fails because of a file in the repository. Every other error must be gone before step 8, but the check runs the commands on the remote's base, and the push comes in step 9. The manual's steps by hand have the same order. | unreproduced: needs a GitHub repository. Traced: `setup.commands` runs `tryCommands(ctx, l.head, …)`, and `l.head` is the remote's base | Say that such a repair is committed and, after the user's yes, pushed before the next check |
| F4 | non-blocking | stale-xref | fixed inline | `RELEASING.md` lists the paths that start `manual-smoke`, without the new one. | `RELEASING.md` § on the manual's build, against `manual-smoke.yml` | Add it |
| F5 | non-blocking | spec-unclear | fixed inline | "read it only for that trigger" in `SKILL.md` names no trigger and reads as the `, unattended` ending. | `skill/SKILL.md`, *Bundled resources* | Name the trigger |
| F6 | non-blocking | design | fixed inline | Step 3 prints the origin's address, and with it a token that somebody keeps there. | `git remote get-url origin` with `https://user:FAKE@github.com/…` prints it | Hide that part |
| F7 | non-blocking | docs-gap | noted | The image cannot be built by root, because `usermod -u 0` fails. | Build with `HOST_UID=0`: exit 4 | The build stops with an error, so nothing wrong ships |

Dispositions: 3 fixed inline (F4, F5, F6), 1 noted (F7). 3 blocking (F1, F2, F3).

cost: estimated M, actual M

- [x] Step 0, independence: delegated to a fresh sub-agent, because this session wrote the branch. It proposed F1 as non-blocking and
      `docs-gap`. Raised, because a documented install method cannot complete the setup. Its finding that upgraded files stay
      uncommitted is part of F2. None discarded.
- [x] Step 0a: `pickle doctor` clean.
- [x] Step 2: all tasks and the nine decisions met. The reviewer ran the whole acceptance test again, all four agent cases included.
- [x] Step 3: host tool path (code review of the branch diff: 3 findings, F1 to F3, none discarded), angle 7 by the reviewer (F6).
- [x] Steps 4 and 4a: whole-tree search and `just docs-check` clean, apart from F4 and F5.
- [x] Step 4b: a fresh sub-agent made 28 suggestions. All quotes are verbatim and inside the diff. The user approved 27 (2026-12-31). Skipped: the
      definition of "the loop" in the page's introduction.

### Rework fix record — round 1 (commit ae2337a)

- **F1:** `resolveVersion` in `main.go` leaves out the leading `v`, for `go install` and for `just build`. Regression test in
  `main_test.go`. `pickle version` in the manual and `CHANGELOG.md` say so. Checked: `go build` in a clone now reports the module
  version without `v`, and `go install …@v1.7.0` still gives `pickle v1.7.0`, the old behaviour.
- **F2:** step 1 allows the upgrade only on the base branch, up to date with the origin, asks before it touches the user's changes, and commits
  the result. Step 2 says "change nothing else".
- **F3:** step 7 and the manual's steps by hand say that the check runs on the remote's base branch, and that a fix to a file there has to be
  pushed first, after the user's yes.
- `just build`, `just test`, `just lint` and `just docs-check` pass, and both images build and run. The four agent cases were not run again.
- The readability suggestions are in the commit before it, "docs: apply the readability suggestions (T-171)".

### Review 2 (2026-12-31, scoped to round 1 and the readability commit)

F1, F2 and F3 are closed. F1: a clone tagged `v1.8.0` prints `pickle 1.8.0`, built plainly and with `just build`'s flags. F2: on a feature
branch with uncommitted edits, the agent asked before it upgraded anything. F3: closed by reading the code only, because it needs a real repository.

| id | severity | class | disposition | description | evidence | suggestion |
|---|---|---|---|---|---|---|
| F8 | non-blocking | spec-unclear | fixed inline | Step 7 says that a fix in the checkout does not count yet. A corrected command in `pickle.toml` does count. | `setup.commands` takes the commands from the checkout's configuration and runs them on `l.head` | Say which part comes from where, in the manual too |
| F9 | non-blocking | spec-unclear | noted | Without an origin, the agent does not always end with the question of step 1. It says that the loop cannot work and explains single phases. | Agent case 1: 2 of the reviewer's 3 runs explained first, and 1 of those asked nothing. Clean tree each time | The answer is right and useful |

Dispositions: 1 fixed inline (F8), 1 noted (F9). None blocking.

cost: estimated M, actual M

- [x] Step 0: delegated to a second fresh sub-agent. None of its findings discarded. Step 0a: `pickle doctor` clean.
- [x] Step 2: the whole acceptance test ran again, the four agent cases by the reviewer and once by the implementer, as expected apart from F9.
- [x] Step 3: angle hunt as one pass over the fix diff, because the host's tool reviews a whole branch (F8).
- [x] Steps 4 and 4a: clean. Step 4b: done in review 1.
- [x] Steps 7 and 8: no other ticket and no entry in `NOTES.md` depends on what changed.
- [x] The branch is tidied into three commits, 7aad963, b8648c8 and a85606a. `just build`, `just test`, `just lint` and `just docs-check` pass
      on the last, and the first two build and pass the root and `internal/cli` tests. The SHA in the fix record is from before.
- Not verified: the whole way to a pull request, and steps 5 to 10 of the procedure carried out by an agent.

## History

- 2026-12-30 — created (TO DO). source: chat: the user found the change from regular to unattended not obvious and asked for alternatives to a prompt-printing command
- 2026-12-31 — TO DO → READY: plan complete
- 2026-12-31 — plan amended inline: the version check covers both paths and never downgrades the skill, `manual-smoke.yml` also watches the new file, and the fixture of acceptance step 4 reaches the case it tests (3 non-blocking findings of the applicability gate)
- 2026-12-31 — READY → IN DEVELOPMENT: picked up
- 2026-12-31 — IN DEVELOPMENT → IN REVIEW: acceptance green
- 2026-12-31 — IN REVIEW → REWORK: 3 blocking findings (F1, F2, F3); 3 fixed inline, 1 noted
- 2026-12-31 — REWORK → IN REVIEW: F1 to F3 fixed, acceptance green
- 2026-12-31 — IN REVIEW → DONE: review clean after 1 rework round: 4 fixed inline (F4, F5, F6, F8), 2 noted (F7, F9), no new tickets; not published yet
- 2026-12-31 — published after approval: https://github.com/codcod/pickle/pull/133, waiting for the human merge
- 2026-12-31 — merged to main (PR #133, 48e3acb, https://github.com/codcod/pickle/commit/48e3acb)
- 2026-12-31 — released in v1.8.0 (8139085, https://github.com/codcod/pickle/releases/tag/v1.8.0): GitHub, Homebrew and apt all serve 1.8.0, and the macOS and Linux archives match `checksums.txt`. The Linux archives download from the address in the new Dockerfile example
