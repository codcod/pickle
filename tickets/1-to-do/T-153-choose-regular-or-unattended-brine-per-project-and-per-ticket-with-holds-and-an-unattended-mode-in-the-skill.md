---
id: T-153
title: choose regular or unattended brine per project and per ticket, with holds and an unattended mode in the skill
project: pickle
depends-on: []
spawned-by: []
impact: high
complexity: high
cost: L
---

# T-153 — choose regular or unattended brine per project and per ticket, with holds and an unattended mode in the skill

## Outcome

After this ships, you can mark a project or a single ticket as unattended, and an agent given a trigger
such as `implement ticket T-NNN, unattended` finishes that one phase without asking questions. A ticket
that needs a human carries a question you can answer from the CLI. Projects that set nothing keep today's
flow unchanged.

## Description

Build step 1 of unattended brine. `tickets/design/2026-12-22-unattended-brine.md` owns the design. This ticket
covers its sections *Choosing the process*, *What the human gates do today*, *One session per phase*, *The
certifying review* and *When a ticket is held*. Nothing here starts a session, pushes or merges; that is
T-155.

### Scope

- **The choice.** `process = "regular" | "unattended"` in `pickle.toml` (a missing key means `regular`), an
  optional `process:` frontmatter field that overrides it, and `pickle ticket set T-NNN --process <value>`.
  Switching to `unattended` is refused outside `1-to-do/` and `2-ready/`; switching to `regular` works in
  any state. Pickup writes the process into the ticket.
- **Holds.** A `hold:` field, set with `--hold "<question>"` and cleared with `--answer "<text>"`, which
  records the answer in `## History`. Setting a hold also moves the ticket from `3-in-development/` to
  `2-ready/` and from `4-in-review/` to `5-rework/`, so that a held ticket does not fill a WIP slot.
- **The skill.** A new `resources/unattended.md` with the replacement for each human stop, the rules for
  setting a hold, the `(agent decision)` mark and the certifying review. It is read only when the trigger
  says `unattended`. A plain trigger on an unattended ticket first sets it to `regular`.
- **The board** marks held tickets and tickets whose process differs from the project default.
- **Payload wording.** "Merging is always the human's" becomes the rule for regular brine. It stands today
  in `skill/SKILL.md`, `TEMPLATE.md`, `review-protocol.md`, `tickets-README.md` and the marker block text in
  `internal/install/install.go`. Until T-156 ships a human still merges every ticket.

The `[unattended]` section of `pickle.toml` is not part of this ticket: only the loop reads it.

### To settle at refinement

- `pickle ticket set` changes exactly one frontmatter field per call and compares lines to prove it (T-102
  decision 3 and decision 5). `--hold` also moves the file, and `--answer` also writes History. Decide
  whether they stay flags of `ticket set`, as the design document has it, or get their own verb.
- Whether a session started with `claude -p` can run the host's code-review tool. If it cannot, the
  certifying review uses the angle hunt.
- Which other readers of a ticket need the two fields: `pickle board state --json`, `pickle serve`.

### Constraints

`resources/unattended.md` is payload, so it must pass the foreign-workspace test in `AGENTS.md`. The marker
block of this repository is changed by hand in the same diff, per the self-modify policy.

## Implementation Plan

<!-- empty until refined; must meet the READY gate before moving to 2-ready/ -->

## Review

<!-- empty until IN REVIEW -->

## History

- 2026-12-22 — created (TO DO). source: chat: build step 1 of `tickets/design/2026-12-22-unattended-brine.md`, filed at the user's request with the other three steps
