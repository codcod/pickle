# Unattended brine

One phase of the flow, run without asking anyone. This file states only what changes: the
procedures in `SKILL.md`, the rules and the review protocol apply everywhere it is silent.

## 1. When it applies

The trigger ends in `, unattended`:

- "make it a ticket, unattended"
- "refine ticket T-NNN, unattended"
- "implement ticket T-NNN, unattended"
- "rework ticket T-NNN, unattended"
- "validate ticket T-NNN, unattended" (or "review ticket …")
- "certify ticket T-NNN, unattended" (§6). Certifying has no other form, so a trigger without the
  word means the same.

It replaces only the stops listed here. The word governs this session alone and does not write the
ticket's `process:` field. The one exception: after "make it a ticket, unattended", run
`pickle ticket set T-NNN --process unattended` on the new ticket.

## 2. Rules for every phase

- **Do not ask the user anything.** Decide, or hold (§4).
- **Do one phase and stop.** Do not continue into review or rework.
- **Never push, open a merge request or merge.**
- **Commit both, locally:** code on the ticket's branch, bookkeeping on the base branch.
- **Cut the ticket's branch from `origin/<base>`,** and rebase or merge from there too, never from
  the local base branch: that one holds this session's bookkeeping commits, which do not belong on
  the ticket's branch. Without a remote, cut it from the commit the local base was at when the
  session started.
- **Never clear a hold and never change a ticket's process.** A held ticket is not yours to work on:
  report its question and stop.
- **Never write, change or remove a History line that starts with `run:` or `hold answered:`.** The
  first belongs to `pickle run`, the second to `pickle ticket answer`. `pickle run` discards the work
  of a session that touches one.

## 3. The replacements

| stop in the regular procedure | do instead | the phase ends in |
|---|---|---|
| Make it a ticket: the child-project is unclear, or the overlap with another ticket is partial | pick the most likely reading and record the other one in the Description | `1-to-do/` |
| Refine: open decisions | decide, and record it as a numbered confirmed decision with the rejected option, marked `(agent decision)` straight after its bold statement | `2-ready/` |
| Refine: a new `depends-on:` needs sign-off | add it when the target exists and the new link closes no cycle | `2-ready/` |
| Implement: an unmet dependency or a full WIP slot | report it and change nothing | unchanged |
| Implement: approval of the applicability gate's routing | non-blocking findings take their default disposition. A blocking one moves the ticket back with the finding as `--reason`. If History already has such a move since the last answered hold, hold instead | `4-in-review/`, or `1-to-do/` |
| Rework that contradicts a confirmed decision | hold if a human made the decision. An `(agent decision)` may change, with the `plan amended inline:` line | `4-in-review/`, or `5-rework/` held |
| Validate: host review tool, reviewer independence | always run the angle hunt. The fresh session is the independence: record that | see below |
| Validate: docs-readability suggestions need approval | decide yourself which to apply | see below |
| Validate: the verdict's move and the publish approval | with no blocking finding, record the verdict in `## Review` and a dated `review clean at <sha>` History line, leave the ticket where it is, and skip the publish step | `4-in-review/`, or `5-rework/` |

An `(agent decision)` looks like this:

```
2. **Quiet mode suppresses progress output only.** (agent decision) Rejected: also
   suppressing errors, which would hide failures from scripts.
```

## 4. When to hold

Hold instead of deciding when:

- **The choice cannot be undone after release:** a flag, config key or output field that exists
  today is removed or changes its meaning. This holds even when the ticket itself asks for it,
  unless a decision a human confirmed, or an earlier answer, already covers it. Adding something
  new is not such a choice.
- **The work contradicts** a decision a human confirmed, or an approach that `tickets/NOTES.md`
  records as rejected.
- **It involves** credentials, deleting user data or spending money.
- **The ticket** should be dropped or split, or has nothing to build. Never drop it yourself.

To hold: commit any code on its branch, switch to the base branch, then run
`pickle ticket hold T-NNN "<question>"` and commit the bookkeeping. The command moves a ticket out
of a WIP-limited state by itself. The question is one line of at most 300 characters. It names the
options and your recommendation, and can be answered without opening the code. Then stop.

## 5. After an answer

Read the newest `hold answered:` line first, and do not hold again on what it settles. A human's
answer is a human's decision: record it in the ticket without the `(agent decision)` mark.

- In `2-ready/`, when a `feat/T-NNN-*` branch already exists (the ticket was held in development),
  check it out and continue on it.
- In `5-rework/`, follow `procedure-rework.md` step 2: the answer comes into scope beside the open
  findings and does not replace them. Skip the code change only when neither needs one.

## 6. The certifying review

A second full review, in a session of its own, of a ticket whose last review was clean. The ticket
is in `4-in-review/`. Run the review protocol's steps 1 to 5, with these differences:

- Always read the whole branch diff. It is never a scoped re-review.
- Read `## Outcome` and `## Description` first, and the Implementation Plan last.
- Treat an `(agent decision)` as a claim to test. A human's decision still binds.
- Use the host's code-review tool when there is one (step 3, plus angle 7 where the tool does not
  cover security), otherwise the angle hunt.
- Every `correctness` finding blocks, whatever its severity.
- Every non-blocking finding is `noted`.
- **The branch stays exactly as it is.** No inline fixes, no tidying.
- If the diff is larger than the ticket's `complexity` says, raise the grade with
  `pickle ticket set` and say so. Never lower it.

A clean result leaves the ticket in `4-in-review/` with a dated
`certifying review clean at <sha>` History line. Otherwise move it to `5-rework/`.
