# Procedure: switch this project to unattended

Follow this procedure when asked to "switch this project to unattended". It needs the user's approvals and a
sign-in, so it has no unattended form: when the trigger ends in `, unattended`, say so and stop.

Three rules hold for every step:

- **Never ask for a token in the chat and never write one to a file.**
- **Never propose `sandbox = ["env"]`, and never set it to make a check pass.** It means no isolation, so only
  the user may choose it.
- **Push only after the user's yes.** Approving the `[unattended]` section is not approving a push.

## 1. Ask what the user wants

Unless the user already said it, ask and wait:

- **Single phases without questions**, for example "implement ticket T-NNN, unattended". This needs nothing but
  a current skill.
- **The loop**, `pickle run`. It works through tickets by itself, up to open pull requests. It needs a GitHub origin,
  push rights on the base branch, a sandbox and a token.

Then, for both, run `pickle doctor`:

- If the binary is older than the project's payload, ask the user to update pickle, and do **not** run
  `pickle upgrade`, which would install the older skill.
- If the project's skill is the older one, or its files differ at the same version, propose `pickle upgrade`.
  It changes files, so run it only on the base branch, up to date with the origin. If the checkout is on another
  branch or contains the user's own changes, ask first. Afterwards, commit what it changed on the base branch, with
  explicit pathspecs.

## 2. Single phases

Explain the trigger with one of the project's own tickets as the example: any trigger ending in
`, unattended` runs that one phase without questions, then stops. `unattended.md` §1 lists them. Nothing else has to
change, so change nothing else and stop.

## 3. Can the loop work here?

Read `pickle.toml` and the origin's address. The command hides a password or token in it:

```sh
git remote get-url origin | sed 's#//[^/@]*@#//#'
```

The loop cannot work when:

- the origin is not on GitHub (GitHub Enterprise is fine), or there is none;
- the layout is `umbrella`, or a child is at another path than `.`;
- the child has `rick = true`.

If any of these applies, say which, offer single phases (step 2) and stop. Do not offer to change the layout:
`pickle install` refuses that.

Otherwise, work on the base branch, up to date with the origin. If the checkout is on another branch or contains
the user's own changes, ask first. If `pickle.toml` already has an `[unattended]` section, keep it, go to step 7
and repair only what the check reports.

## 4. Hand over the user's steps early

Ask the user to do these while you go on:

- Run `gh auth login` on the machine and in the environment where the loop will start. With an `https://` origin,
  `gh auth setup-git` lets `git` use the same sign-in.
- Look at the base branch's protection rules on GitHub. The loop pushes its bookkeeping there directly, and no check can
  see whether the rules allow it.

If the child's `build`, `test`, `lint` or `docs` command in `pickle.toml` is empty, fill it in together with the
user. The loop skips an empty command, so that command proves nothing about a ticket. Then run `pickle upgrade`,
because `AGENTS.md` shows these commands too.

## 5. Write `sandbox.Dockerfile` and build it

If Docker is not available, ask the user which isolation to use instead, and wait. Do not choose one yourself.

Look in the project's `build`, `test`, `lint` and `docs` commands and in its CI configuration for the tools it
needs. Pin the versions that the project pins. Then write `sandbox.Dockerfile` in the project's root from this
example, which is for Claude Code. If the file exists already, build on it.

<!-- tag::dockerfile[] -->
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
<!-- end::dockerfile[] -->

Keep the last line, because Claude Code refuses to run without permission prompts as root. Never copy a credential into the image.

Build it with the command below, but replace `pickle-sandbox` with a name of the image's own,
`<project>-sandbox`, because the tools differ per project. The command sends no files of the project to Docker,
so a `COPY` in the Dockerfile does not work.

<!-- tag::build[] -->
```sh
docker build -t pickle-sandbox --build-arg PICKLE_VERSION="$(pickle version | cut -d' ' -f2)" \
  --build-arg HOST_UID="$(id -u)" - < sandbox.Dockerfile
```
<!-- end::build[] -->

The image must hold the same version of `pickle` as the machine. A build of pickle that is not a release cannot be
downloaded: say so, and ask the user to install a release.

## 6. Propose the `[unattended]` section

Show the section and wait for approval before you write it to the end of `pickle.toml`. Say what it allows: the
loop pushes ticket branches and its bookkeeping, and opens pull requests, even when `child_publish_gated` is
`true`. It never merges. Replace `pickle-sandbox` with the image's name from step 5.

For Claude Code:

<!-- tag::claude[] -->
```toml
[unattended]
sandbox = [
  "docker", "run", "--rm", "--init",
  "-v", "{work}:{work}",
  "-v", "{trusted}:{trusted}:ro",
  "-w", "{work}",
  "-e", "CLAUDE_CODE_OAUTH_TOKEN",
  "pickle-sandbox",
]
```
<!-- end::claude[] -->

For GitHub Copilot:

<!-- tag::copilot[] -->
```toml
[unattended]
agent = "copilot"
sandbox = [
  "docker", "run", "--rm", "--init",
  "-v", "{work}:{work}",
  "-v", "{trusted}:{trusted}:ro",
  "-w", "{work}",
  "-e", "COPILOT_GITHUB_TOKEN",
  "-e", "COPILOT_MODEL",
  "pickle-sandbox",
]
```
<!-- end::copilot[] -->

`pickle run` fills in `{work}` and `{trusted}`: leave them as they are.

## 7. Repeat `pickle run --check`

Run it, repair what it reports, and run it again. It runs the project's commands in the sandbox, so it can take long: run it in
the background where the host can.

- Errors about files that are not on the remote yet stay until step 9. Every other error must be gone before you
  go on.
- An error about signing in or push rights is the user's to fix.
- Do not weaken the project's commands to make them pass. If one also fails outside the sandbox, tell the user.
- The check takes the commands from your `pickle.toml`, but runs them on the base branch as it is on the remote. If
  another file has to change, agree with the user how the fix gets there, and push only after their yes. Then run the
  check again.
- Tell the user about each warning that remains.

## 8. Choose one small ticket

Choose it with the user, in `1-to-do/` or `2-ready/`, and run `pickle ticket set T-NNN --process unattended`. Do not set
`process` in `pickle.toml`: the default for the whole project can wait until the user trusts the result.

The loop cannot be given a ticket. It takes the next one in board order, so check with `pickle run --dry-run`
that this ticket is `next`. If another ticket fills the development or review slot, that one has to be finished
first.

## 9. Commit and push

Commit on the base branch with explicit pathspecs: `sandbox.Dockerfile`, `pickle.toml`, the ticket, the board,
and the files that `pickle upgrade` changed. Show the user what would be pushed, including earlier commits, and
ask. Push only after the yes. Then run `pickle run --check` once more. It must report 0 errors.

## 10. Hand over

The user starts the first run in a terminal of their own, because that shell holds the token and yours must not.
Give the commands for the configured agent:

- Claude Code: `claude setup-token` prints a token. Then `export CLAUDE_CODE_OAUTH_TOKEN=<token>`.
- GitHub Copilot: a fine-grained personal access token with only the "Copilot Requests" permission. Then
  `export COPILOT_GITHUB_TOKEN=<token>` and `export COPILOT_MODEL=<model>`.
- Then, for either agent: `pickle run --max-tickets 1`.

Also say:

- The image must be built again after each update of pickle.
- Settings in the user's home directory do not reach the sandbox.
- The user merges the pull request, then starts `pickle run` again, which records the merge.
